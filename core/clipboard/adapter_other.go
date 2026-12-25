//go:build !windows && (!linux || android)

package clipboard

import (
	"crypto/sha256"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

const remoteWriteSuppressWindow = 250 * time.Millisecond

var (
	otherCapsMu   sync.RWMutex
	otherCaps     = Capabilities{Text: true, AutoWatch: true}
	otherNotifyMu sync.Mutex
	otherNotifyCh = make(chan struct{}, 1)
)

// SetPlatformCapabilities 設定非 Windows 平台能力（例如區分 Android API 28 與 API 29+）
func SetPlatformCapabilities(caps Capabilities) {
	otherCapsMu.Lock()
	otherCaps = caps
	otherCapsMu.Unlock()
}

// NotifyPlatformChanged 由 Android OnPrimaryClipChangedListener 等系統事件呼叫，
// 通知適配器立即處理變更（支援同內容重複複製偵測）。
func NotifyPlatformChanged() {
	otherNotifyMu.Lock()
	select {
	case otherNotifyCh <- struct{}{}:
	default:
	}
	otherNotifyMu.Unlock()
}

type otherAdapter struct {
	seq           atomic.Uint32
	mu            sync.Mutex
	lastHash      [32]byte
	hasLastHash   bool
	suppressHash  [32]byte
	suppressUntil time.Time
}

// NewPlatformAdapter 建立非 Windows（Android/Linux）剪貼簿平台適配器
func NewPlatformAdapter() PlatformAdapter {
	a := &otherAdapter{}
	a.seq.Store(1)
	return a
}

func (*otherAdapter) Capabilities() Capabilities {
	otherCapsMu.RLock()
	defer otherCapsMu.RUnlock()
	return otherCaps
}

func (a *otherAdapter) Sequence() uint32 {
	return a.seq.Load()
}

func (a *otherAdapter) Read(maxBytes int64) (UnifiedSnapshot, ReadOutcome, uint32, error) {
	caps := a.Capabilities()
	txt, err := ReadText()
	if err != nil {
		if errors.Is(err, ErrRestricted) {
			return UnifiedSnapshot{}, ReadRestricted, a.seq.Load(), nil
		}
		if !caps.ImagePNG {
			return UnifiedSnapshot{}, ReadEmpty, a.seq.Load(), err
		}
	}
	if txt != "" {
		batch := FormatBatch{"UnicodeText": encodeUTF16LE(txt)}
		return UnifiedSnapshot{
			ContentHash: ComputeContentHash(batch, nil),
			Batch:       batch,
		}, ReadOK, a.seq.Load(), nil
	}
	if caps.ImagePNG {
		if imgBytes, imgErr := ReadImagePNG(); imgErr == nil && len(imgBytes) > 0 && (maxBytes <= 0 || int64(len(imgBytes)) <= maxBytes) {
			batch := FormatBatch{"ImagePNG": imgBytes}
			return UnifiedSnapshot{
				ContentHash: ComputeContentHash(batch, nil),
				Batch:       batch,
			}, ReadOK, a.seq.Load(), nil
		}
	}
	return UnifiedSnapshot{}, ReadEmpty, a.seq.Load(), nil
}

func (a *otherAdapter) Write(snap UnifiedSnapshot, _ uint32) (uint32, error) {
	if snap.Empty() {
		return a.seq.Load(), nil
	}
	if pngData, ok := snap.Batch["ImagePNG"]; ok && len(pngData) > 0 && len(snap.Batch) == 1 {
		hash := sha256.Sum256(pngData)
		a.mu.Lock()
		a.suppressHash = hash
		a.suppressUntil = time.Now().Add(remoteWriteSuppressWindow)
		a.lastHash = hash
		a.hasLastHash = true
		a.mu.Unlock()
		if err := WriteImagePNG(pngData); err != nil {
			return 0, err
		}
		return a.seq.Add(1), nil
	}
	var txt string
	if raw, ok := snap.Batch["UnicodeText"]; ok && len(raw) > 0 {
		txt = decodeUTF16LE(raw)
	} else if raw, ok := snap.Batch["text/plain;charset=utf-8"]; ok && len(raw) > 0 {
		txt = string(raw)
	} else if raw, ok := snap.Batch["UTF8_STRING"]; ok && len(raw) > 0 {
		txt = string(raw)
	} else {
		return 0, errors.ErrUnsupported
	}

	hash := sha256.Sum256([]byte(txt))
	a.mu.Lock()
	a.suppressHash = hash
	a.suppressUntil = time.Now().Add(remoteWriteSuppressWindow)
	a.lastHash = hash
	a.hasLastHash = true
	a.mu.Unlock()

	if err := WriteText(txt); err != nil {
		return 0, err
	}
	return a.seq.Add(1), nil
}

func (a *otherAdapter) checkAndAdvance(fromSystemEvent bool) (uint32, bool) {
	txt, err := ReadText()
	if err != nil || txt == "" {
		return 0, false
	}
	hash := sha256.Sum256([]byte(txt))
	now := time.Now()

	a.mu.Lock()
	defer a.mu.Unlock()

	// 吸收 Write() 結束後 250ms 內系統針對同一份遠端剪貼簿觸發的單次或多次非同步回呼
	if !a.suppressUntil.IsZero() {
		if now.Before(a.suppressUntil) && hash == a.suppressHash {
			a.lastHash = hash
			a.hasLastHash = true
			return 0, false
		}
		a.suppressUntil = time.Time{}
		a.suppressHash = [32]byte{}
	}

	if fromSystemEvent {
		// 平台變更事件觸發（且非遠端 label 回呼）：即使內容與上次相同，亦無條件推進序號
		a.lastHash = hash
		a.hasLastHash = true
		return a.seq.Add(1), true
	}

	// 純輪詢保底：僅能偵測內容雜湊實質變更
	if a.hasLastHash && hash == a.lastHash {
		return 0, false
	}
	a.lastHash = hash
	a.hasLastHash = true
	return a.seq.Add(1), true
}

func (a *otherAdapter) Watch(stop <-chan struct{}, interval time.Duration, onChanged func(seq uint32)) {
	if interval <= 0 {
		interval = 300 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-otherNotifyCh:
			if seq, ok := a.checkAndAdvance(true); ok && onChanged != nil {
				onChanged(seq)
			}
		case <-ticker.C:
			if seq, ok := a.checkAndAdvance(false); ok && onChanged != nil {
				onChanged(seq)
			}
		}
	}
}
