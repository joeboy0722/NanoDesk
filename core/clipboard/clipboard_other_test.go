//go:build !windows

package clipboard

import (
	"testing"
)

func TestPlatformTextAndBatchRoundtrip(t *testing.T) {
	var stored string
	SetPlatformText(func() (string, error) {
		return stored, nil
	}, func(s string) error {
		stored = s
		return nil
	})
	defer SetPlatformText(nil, nil)

	want := "Hello 測試剪貼簿 123"
	if _, err := WriteBatch(FormatBatch{"UnicodeText": encodeUTF16LE(want)}, 0); err != nil {
		t.Fatalf("WriteBatch failed: %v", err)
	}
	if stored != want {
		t.Fatalf("stored=%q want=%q", stored, want)
	}
	gotBatch, _, err := ReadBatch()
	if err != nil {
		t.Fatalf("ReadBatch failed: %v", err)
	}
	if got := decodeUTF16LE(gotBatch["UnicodeText"]); got != want {
		t.Fatalf("decoded=%q want=%q", got, want)
	}
}
