//go:build !windows

package clipboard

import (
	"errors"
	"sync"
	"testing"
	"time"
)

func TestOtherAdapterAsyncListenerMultipleEchoesAndRecopy(t *testing.T) {
	var mu sync.Mutex
	curText := ""
	var readErr error
	SetPlatformText(func() (string, error) {
		mu.Lock()
		defer mu.Unlock()
		return curText, readErr
	}, func(s string) error {
		mu.Lock()
		curText = s
		mu.Unlock()
		return nil
	})
	defer SetPlatformText(nil, nil)

	adapter := NewPlatformAdapter()
	stopCh := make(chan struct{})
	defer close(stopCh)

	changed := make(chan uint32, 8)
	go adapter.Watch(stopCh, 200*time.Millisecond, func(seq uint32) {
		changed <- seq
	})

	// 1. 遠端寫入 "same-text"，系統在 250ms 內針對同一份剪貼簿連續觸發兩次非同步回呼：皆須吸收
	batch := FormatBatch{"UnicodeText": encodeUTF16LE("same-text")}
	if _, err := adapter.Write(UnifiedSnapshot{Batch: batch}, adapter.Sequence()); err != nil {
		t.Fatalf("Write failed: %v", err)
	}
	time.AfterFunc(20*time.Millisecond, func() { NotifyPlatformChanged() })
	time.AfterFunc(60*time.Millisecond, func() { NotifyPlatformChanged() })

	select {
	case seq := <-changed:
		t.Fatalf("async echo after Write should be suppressed, got seq=%d", seq)
	case <-time.After(280 * time.Millisecond):
	}

	// 2. 視窗期過後，使用者在手機再次複製完全相同的 "same-text" 觸發系統事件：必須推進序號！
	NotifyPlatformChanged()
	select {
	case seq := <-changed:
		if seq == 0 {
			t.Fatalf("expected non-zero seq for same-content recopy")
		}
	case <-time.After(300 * time.Millisecond):
		t.Fatalf("expected same-content recopy event to advance sequence")
	}

	// 3. 驗證 ErrRestricted 不誤判為 ReadEmpty
	mu.Lock()
	readErr = ErrRestricted
	mu.Unlock()
	_, outcome, _, err := adapter.Read(1024)
	if err != nil || outcome != ReadRestricted {
		t.Fatalf("expected ReadRestricted without error, got outcome=%v err=%v", outcome, err)
	}
}
