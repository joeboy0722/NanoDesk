//go:build windows

package clipboard

import (
	"errors"
	"strings"
	"syscall"
	"time"
)

type windowsAdapter struct{}

// NewPlatformAdapter 建立 Windows 剪貼簿平台適配器
func NewPlatformAdapter() PlatformAdapter {
	return &windowsAdapter{}
}

func (*windowsAdapter) Capabilities() Capabilities {
	return Capabilities{
		Text:      true,
		ImagePNG:  true,
		Files:     true,
		AutoWatch: true,
	}
}

func (*windowsAdapter) Sequence() uint32 {
	return GetSequenceNumber()
}

func wrapWindowsErr(err error) error {
	if err != nil && (errors.Is(err, syscall.Errno(5)) || strings.Contains(err.Error(), "changed")) {
		return ErrTransient
	}
	return err
}

func (*windowsAdapter) Read(maxBytes int64) (UnifiedSnapshot, ReadOutcome, uint32, error) {
	before := GetSequenceNumber()
	batch, seq, err := ReadBatch()
	if err != nil {
		return UnifiedSnapshot{}, ReadEmpty, 0, wrapWindowsErr(err)
	}
	if len(batch) == 0 {
		if imgBytes, imgErr := ReadImagePNG(); imgErr != nil {
			return UnifiedSnapshot{}, ReadEmpty, 0, wrapWindowsErr(imgErr)
		} else if len(imgBytes) > 0 && (maxBytes <= 0 || int64(len(imgBytes)) <= maxBytes) {
			batch = FormatBatch{"ImagePNG": imgBytes}
		}
	}
	if before != seq || seq != GetSequenceNumber() {
		return UnifiedSnapshot{}, ReadEmpty, 0, ErrTransient
	}
	if len(batch) == 0 {
		return UnifiedSnapshot{}, ReadEmpty, seq, nil
	}
	return UnifiedSnapshot{Batch: batch}, ReadOK, seq, nil
}

func (*windowsAdapter) Write(snap UnifiedSnapshot, expectedSeq uint32) (uint32, error) {
	if snap.Empty() {
		return GetSequenceNumber(), nil
	}
	if pngData, ok := snap.Batch["ImagePNG"]; ok && len(pngData) > 0 && len(snap.Batch) == 1 {
		if GetSequenceNumber() != expectedSeq {
			return 0, ErrTransient
		}
		if err := WriteImagePNG(pngData); err != nil {
			return 0, wrapWindowsErr(err)
		}
		newSeq := GetSequenceNumber()
		MarkRemoteSequence(newSeq)
		return newSeq, nil
	}
	seq, err := WriteBatch(snap.Batch, expectedSeq)
	return seq, wrapWindowsErr(err)
}

func (*windowsAdapter) Watch(stop <-chan struct{}, interval time.Duration, onChanged func(seq uint32)) {
	if interval <= 0 {
		interval = 100 * time.Millisecond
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
			if cur != lastSeq {
				lastSeq = cur
				if onChanged != nil {
					onChanged(cur)
				}
			}
		}
	}
}
