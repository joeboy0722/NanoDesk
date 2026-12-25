package clipboard

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"strconv"
)

// 統一剪貼簿協議版本與訊息類型常數
const (
	UnifiedProtocolVersion = 3

	MsgClipHello = "clip_hello"
	MsgClipReady = "clip_ready"
	MsgClipAuto  = "clip_auto"
	MsgClipPush  = "clip_push"
	MsgClipAck   = "clip_ack"
	MsgClipNack  = "clip_nack"
	MsgClipPull  = "clip_pull"

	NackConflict = "conflict"
	NackRetry    = "retry"
	NackError    = "error"
)

var (
	// ErrTransient 代表暫態剪貼簿鎖定或讀取期間內容變更，可進行有限次退避重試
	ErrTransient = errors.New("transient clipboard error")
	// ErrRestricted 代表受平台焦點、權限或背景政策限制，不得視為空剪貼簿覆蓋遠端
	ErrRestricted = errors.New("clipboard access restricted")
)

// Capabilities 描述平台層支援的剪貼簿能力
type Capabilities struct {
	Text      bool `json:"text"`
	ImagePNG  bool `json:"imagePng"`
	Files     bool `json:"files"`
	AutoWatch bool `json:"autoWatch"`
}

// ReadOutcome 明確區分本機剪貼簿讀取結果，避免將受限誤判為空剪貼簿
type ReadOutcome uint8

const (
	ReadOK ReadOutcome = iota
	ReadEmpty
	ReadRestricted
)

// UnifiedSnapshot 為跨平台統一剪貼簿快照
type UnifiedSnapshot struct {
	ContentHash [32]byte           `json:"-"`
	Batch       FormatBatch        `json:"batch,omitempty"`
	Files       *ClipboardManifest `json:"files,omitempty"`
}

// Empty 回報快照是否不含任何格式或檔案清單
func (s UnifiedSnapshot) Empty() bool {
	return len(s.Batch) == 0 && s.Files == nil
}

// ComputeContentHash 對 Batch 與 Files 清單計算規範化 SHA-256 雜湊
func ComputeContentHash(batch FormatBatch, files *ClipboardManifest) [32]byte {
	h := sha256.New()
	var buf [8]byte
	for _, k := range []string{"UnicodeText", "ImagePNG", "text/plain;charset=utf-8", "UTF8_STRING"} {
		if val, ok := batch[k]; ok && len(val) > 0 {
			binary.LittleEndian.PutUint64(buf[:], uint64(len(k)))
			h.Write(buf[:])
			h.Write([]byte(k))
			binary.LittleEndian.PutUint64(buf[:], uint64(len(val)))
			h.Write(buf[:])
			h.Write(val)
		}
	}
	if files != nil {
		h.Write([]byte(files.ID))
		for _, item := range files.Items {
			h.Write([]byte(item.Name))
			binary.LittleEndian.PutUint64(buf[:], uint64(item.Size))
			h.Write(buf[:])
		}
	}
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

// ClipMessage 為統一剪貼簿協議之共用傳輸結構，所有 clip_* 訊息共用單一型別定義以減少反射體積
type ClipMessage struct {
	Type     string             `json:"type"`
	Protocol int                `json:"protocol,omitempty"`
	Enabled  bool               `json:"enabled,omitempty"`
	Base     uint32             `json:"base,omitempty"`
	Version  uint32             `json:"version,omitempty"`
	Change   string             `json:"change,omitempty"`
	Reason   string             `json:"reason,omitempty"`
	Message  string             `json:"message,omitempty"`
	Batch    FormatBatch        `json:"batch,omitempty"`
	Files    *ClipboardManifest `json:"files,omitempty"`
	Paste    bool               `json:"paste,omitempty"`
	Caps     *Capabilities      `json:"caps,omitempty"`
}

type (
	ClipHello = ClipMessage
	ClipReady = ClipMessage
	ClipAuto  = ClipMessage
	ClipPush  = ClipMessage
	ClipAck   = ClipMessage
	ClipNack  = ClipMessage
	ClipPull  = ClipMessage
)

var errInvalidChangeID = errors.New("invalid change id")

// ParseChangeID 驗證並解析十進位正整數 Change ID
func ParseChangeID(change string) (uint64, error) {
	if change == "" {
		return 0, errInvalidChangeID
	}
	v, err := strconv.ParseUint(change, 10, 64)
	if err != nil || v == 0 {
		return 0, errInvalidChangeID
	}
	return v, nil
}
