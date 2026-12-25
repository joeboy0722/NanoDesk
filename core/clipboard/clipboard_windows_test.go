//go:build windows

package clipboard

import (
	"sync"
	"testing"
)

func TestWindowsClipboardReadWriteAndBatchConcurrent(t *testing.T) {
	orig, _ := ReadText()
	defer func() {
		if orig != "" {
			_ = WriteText(orig)
		}
	}()

	const want = "NanoDesk_A6R5_測試剪貼簿_123"
	if err := WriteText(want); err != nil {
		t.Fatalf("WriteText failed: %v", err)
	}
	got, err := ReadText()
	if err != nil {
		t.Fatalf("ReadText failed: %v", err)
	}
	if got != want {
		t.Fatalf("ReadText mismatch: got %q, want %q", got, want)
	}

	batch, seq, err := ReadBatch()
	if err != nil {
		t.Fatalf("ReadBatch failed: %v", err)
	}
	if len(batch["UnicodeText"]) == 0 {
		t.Fatalf("ReadBatch UnicodeText empty")
	}

	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := ReadBatch(); err != nil {
				errs <- err
			}
			if _, err := ReadText(); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent clipboard read failed: %v", err)
	}
	_ = seq
}
