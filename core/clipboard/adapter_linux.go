//go:build linux && !android

package clipboard

import (
	"errors"
	"time"
)

type linuxAdapter struct{}

// NewPlatformAdapter 建立 Linux 剪貼簿平台適配器（使用 X11 Selection + XFixes 序號追蹤）。
func NewPlatformAdapter() PlatformAdapter {
	return &linuxAdapter{}
}

func (*linuxAdapter) Capabilities() Capabilities {
	return Capabilities{
		Text:      true,
		ImagePNG:  true,
		Files:     true,
		AutoWatch: true,
	}
}

func (*linuxAdapter) Sequence() uint32 {
	return GetSequenceNumber()
}

func (*linuxAdapter) Read(maxBytes int64) (UnifiedSnapshot, ReadOutcome, uint32, error) {
	seq := GetSequenceNumber()
	if txt, err := ReadText(); err == nil && txt != "" {
		batch := FormatBatch{"UnicodeText": encodeUTF16LE(txt)}
		return UnifiedSnapshot{
			ContentHash: ComputeContentHash(batch, nil),
			Batch:       batch,
		}, ReadOK, seq, nil
	}
	if png, err := ReadImagePNG(); err == nil && len(png) > 0 && (maxBytes <= 0 || int64(len(png)) <= maxBytes) {
		batch := FormatBatch{"PNG": png}
		return UnifiedSnapshot{
			ContentHash: ComputeContentHash(batch, nil),
			Batch:       batch,
		}, ReadOK, seq, nil
	}
	return UnifiedSnapshot{}, ReadEmpty, seq, nil
}

func (*linuxAdapter) Write(snap UnifiedSnapshot, expectedSeq uint32) (uint32, error) {
	if snap.Empty() {
		return GetSequenceNumber(), nil
	}
	return WriteBatch(snap.Batch, expectedSeq)
}

func (*linuxAdapter) Watch(stop <-chan struct{}, interval time.Duration, onChanged func(seq uint32)) {
	if interval <= 0 {
		interval = 250 * time.Millisecond
	}
	lastSeq := GetSequenceNumber()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			cur := GetSequenceNumber()
			if cur != lastSeq && !IsRemoteSequence(cur) {
				lastSeq = cur
				if onChanged != nil {
					onChanged(cur)
				}
			} else if cur != lastSeq {
				lastSeq = cur
			}
		}
	}
}

var _ = errors.ErrUnsupported
