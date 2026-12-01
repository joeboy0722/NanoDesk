package filework

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func checksum(data []byte) string { s := sha256.Sum256(data); return hex.EncodeToString(s[:]) }
func TestFolderResumeConflictAndCancel(t *testing.T) {
	source := filepath.Join(t.TempDir(), "資料夾")
	if err := os.MkdirAll(filepath.Join(source, "空資料夾"), 0700); err != nil {
		t.Fatal(err)
	}
	payload := bytes.Repeat([]byte("resume測試"), 40000)
	if err := os.WriteFile(filepath.Join(source, "內容.txt"), payload, 0600); err != nil {
		t.Fatal(err)
	}
	manifest, err := Snapshot(source, 1<<24)
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Items) != 3 {
		t.Fatalf("manifest %+v", manifest)
	}
	root := t.TempDir()
	dest := filepath.Join(root, "目標")
	ledger := t.TempDir()
	recv, err := NewReceiver(ledger)
	if err != nil {
		t.Fatal(err)
	}
	defer recv.PauseAll()
	id := strings.Repeat("a", 32)
	rec, err := recv.Begin("owner", id, dest, manifest, false, false, 1<<24, 3)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = recv.Begin("owner", strings.Repeat("b", 32), dest, manifest, false, false, 1<<24, 3); err == nil {
		t.Fatal("folder conflict not reported")
	}
	index := 0
	for i, item := range manifest.Items {
		if !item.Directory {
			index = i
		}
	}
	if _, err = recv.Write("other", id, index, 0, nil, checksum(nil)); err == nil {
		t.Fatal("owner bypass")
	}
	rec, err = recv.Write("owner", id, index, 0, payload[:ChunkSize], checksum(payload[:ChunkSize]))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = recv.Change("owner", id, "pause"); err != nil {
		t.Fatal(err)
	}
	restarted, err := NewReceiver(ledger)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.PauseAll()
	rec, err = restarted.Change("owner", id, "resume")
	if err != nil {
		t.Fatal(err)
	}
	for offset := rec.Progress[index].Offset; offset < int64(len(payload)); {
		end := min(offset+ChunkSize, int64(len(payload)))
		rec, err = restarted.Write("owner", id, index, offset, payload[offset:end], checksum(payload[offset:end]))
		if err != nil {
			t.Fatal(err)
		}
		offset = end
	}
	if rec.State != "completed" {
		t.Fatalf("state %s", rec.State)
	}
	got, err := os.ReadFile(filepath.Join(dest, "內容.txt"))
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatal("data mismatch", err)
	}
	if stat, err := os.Stat(filepath.Join(dest, "空資料夾")); err != nil || !stat.IsDir() {
		t.Fatal("empty directory lost", err)
	}
	if _, err = restarted.Change("owner", id, "cancel"); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(dest, "內容.txt")); err != nil {
		t.Fatal("cancel removed completed file")
	}
}
func TestResumeRejectsPartAndSourceChanges(t *testing.T) {
	source := filepath.Join(t.TempDir(), "data")
	payload := bytes.Repeat([]byte("x"), ChunkSize+20)
	os.WriteFile(source, payload, 0600)
	manifest, err := Snapshot(source, 1<<24)
	if err != nil {
		t.Fatal(err)
	}
	ledger := t.TempDir()
	recv, err := NewReceiver(ledger)
	if err != nil {
		t.Fatal(err)
	}
	defer recv.PauseAll()
	id := strings.Repeat("c", 32)
	dest := filepath.Join(t.TempDir(), "target")
	rec, err := recv.Begin("owner", id, dest, manifest, false, false, 1<<24, 3)
	if err != nil {
		t.Fatal(err)
	}
	rec, err = recv.Write("owner", id, 0, 0, payload[:ChunkSize], checksum(payload[:ChunkSize]))
	if err != nil {
		t.Fatal(err)
	}
	recv.Change("owner", id, "pause")
	part := rec.part(0)
	f, err := os.OpenFile(part, os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteAt([]byte("z"), 0)
	f.Close()
	recv.Change("owner", id, "resume")
	if _, err = recv.Write("owner", id, 0, ChunkSize, payload[ChunkSize:], checksum(payload[ChunkSize:])); err == nil {
		t.Fatal("changed prefix accepted")
	}
	os.WriteFile(source, bytes.Repeat([]byte("y"), len(payload)), 0600)
	if _, close, err := manifest.OpenSource(0); err == nil {
		close()
		t.Fatal("equal-size changed source accepted")
	}
}
func TestHandleCommitVariedUnicodeNamesAndOverwrite(t *testing.T) {
	source := filepath.Join(t.TempDir(), "source")
	payload := []byte("verified payload")
	if err := os.WriteFile(source, payload, 0600); err != nil {
		t.Fatal(err)
	}
	manifest, err := Snapshot(source, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	recv, err := NewReceiver(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer recv.PauseAll()
	base := t.TempDir()
	for i := 0; i < 100; i++ {
		destination := filepath.Join(base, fmt.Sprintf("檔案-%d-%s", i, strings.Repeat("x", i%40)))
		overwrite := i%2 == 1
		if overwrite {
			if err = os.WriteFile(destination, []byte("previous"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		id := fmt.Sprintf("%032x", i+1)
		if _, err = recv.Begin("owner", id, destination, manifest, overwrite, false, 1<<20, 3); err != nil {
			t.Fatal(err)
		}
		if _, err = recv.Write("owner", id, 0, 0, payload, checksum(payload)); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(destination)
		if err != nil || !bytes.Equal(got, payload) {
			t.Fatal("commit mismatch", err)
		}
		if _, err = recv.Change("owner", id, "cancel"); err != nil {
			t.Fatal(err)
		}
	}
}
