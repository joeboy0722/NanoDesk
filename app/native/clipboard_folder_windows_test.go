package native

import (
	"bytes"
	"kvm/core/clipboard"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestClipboardFolderShellPaste(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if os.Getenv("NANODESK_ISOLATED_CLIPBOARD_TEST") == "1" {
		if result := testIsolateClipboard(); result < 0 {
			t.Fatalf("isolate clipboard: %#x", uint32(result))
		}
	}
	destination := t.TempDir()
	result := testClipboardFolderPaste(destination, func(item int, offset int64, data []byte) (int, error) {
		if item != 3 || offset < 0 || offset > 5 {
			t.Errorf("unexpected folder content request item=%d offset=%d", item, offset)
			return 0, nil
		}
		return copy(data, []byte("hello")[offset:]), nil
	})
	if result < 0 {
		t.Fatalf("Windows Shell rejected folder paste: HRESULT %#x", uint32(result))
	}
	if info, err := os.Stat(filepath.Join(destination, "folder", "empty")); err != nil || !info.IsDir() {
		t.Fatalf("empty folder not pasted: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(destination, "folder", "nested", "file.txt"))
	if err != nil || !bytes.Equal(data, []byte("hello")) {
		t.Fatalf("nested file not pasted: %q %v", data, err)
	}
}

func TestClipboardFolderViaOLEClipboard(t *testing.T) {
	if os.Getenv("NANODESK_ISOLATED_CLIPBOARD_TEST") == "1" {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	command := exec.Command(exe, "-test.run=^TestClipboardFolderShellPaste$", "-test.v", "-test.timeout=30s")
	command.Env = append(os.Environ(), "NANODESK_ISOLATED_CLIPBOARD_TEST=1")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("isolated OLE folder clipboard: %v\n%s", err, output)
	}
}

func TestClipboardFolderSourceToShell(t *testing.T) {
	if os.Getenv("NANODESK_ISOLATED_CLIPBOARD_TEST") != "1" {
		exe, _ := os.Executable()
		command := exec.Command(exe, "-test.run=^TestClipboardFolderSourceToShell$", "-test.v", "-test.timeout=30s")
		command.Env = append(os.Environ(), "NANODESK_ISOLATED_CLIPBOARD_TEST=1")
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("folder source to Shell: %v\n%s", err, output)
		}
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if result := testIsolateClipboard(); result < 0 {
		t.Fatalf("isolate: %#x", uint32(result))
	}
	if result := testClipboardOLEInit(); result < 0 {
		t.Fatalf("OLE init: %#x", uint32(result))
	}
	defer testClipboardOLEClose()
	root := filepath.Join(t.TempDir(), "中文資料夾")
	if err := os.MkdirAll(filepath.Join(root, "空資料夾"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "子資料夾"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "子資料夾", "file.txt"), []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	if result := testFolderSource(root); result < 0 {
		t.Fatalf("publish source: %#x", uint32(result))
	}
	batch, seq, err := clipboard.ReadBatch()
	if err != nil {
		t.Fatal(err)
	}
	paths, err := clipboard.ReadFileDrop()
	if err != nil || len(paths) != 1 {
		t.Fatalf("read folder source: %v %v", paths, err)
	}
	if err = batch.Validate(); err != nil {
		t.Fatal("auxiliary format blocked folder", err)
	}
	offer, err := clipboard.NewFileOffer(paths, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = PublishClipboardFiles(offer.Items(), batch, seq, func(item int, offset int64, data []byte) (int, error) {
		file, err := offer.Open(item)
		if err != nil {
			return 0, err
		}
		defer file.Close()
		return file.ReadAt(data, offset)
	}); err != nil {
		t.Fatal(err)
	}
	destination := t.TempDir()
	if result := testPasteCurrentClipboard(destination); result < 0 {
		t.Fatalf("paste folder: %#x", uint32(result))
	}
	if info, err := os.Stat(filepath.Join(destination, "中文資料夾", "空資料夾")); err != nil || !info.IsDir() {
		t.Fatalf("empty directory lost: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(destination, "中文資料夾", "子資料夾", "file.txt"))
	if err != nil || string(data) != "hello" {
		t.Fatalf("nested contents lost: %q %v", data, err)
	}
}

func TestClipboardRemoteOLEProvenance(t *testing.T) {
	if os.Getenv("NANODESK_ISOLATED_CLIPBOARD_TEST") != "1" {
		exe, _ := os.Executable()
		command := exec.Command(exe, "-test.run=^TestClipboardRemoteOLEProvenance$", "-test.v", "-test.timeout=30s")
		command.Env = append(os.Environ(), "NANODESK_ISOLATED_CLIPBOARD_TEST=1")
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("isolated clipboard provenance: %v\n%s", err, output)
		}
		t.Log(string(output))
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if result := testIsolateClipboard(); result < 0 {
		t.Fatalf("isolate: %#x", uint32(result))
	}
	if result := testClipboardOLEInit(); result < 0 {
		t.Fatalf("OLE init: %#x", uint32(result))
	}
	defer testClipboardOLEClose()
	items := []clipboard.FileItem{{Name: "folder", Directory: true}, {Name: "folder\\empty", Directory: true}, {Name: "folder\\file.txt", Size: 5}}
	if _, err := PublishClipboardFiles(items, clipboard.FormatBatch{"UnicodeText": {'x', 0, 0, 0}}, clipboard.GetSequenceNumber(), func(_ int, _ int64, _ []byte) (int, error) { return 0, nil }); err != nil {
		t.Fatal(err)
	}
	before := clipboard.GetSequenceNumber()
	for i := 0; i < 3; i++ {
		clipboard.ReadBatch()
		clipboard.ReadFileDrop()
	}
	after := clipboard.GetSequenceNumber()
	t.Logf("OLE sequence before reading=%d after reading=%d", before, after)
	if !clipboard.IsRemoteSequence(after) {
		t.Fatal("rendered remote clipboard was mistaken for a new local copy")
	}
	local := clipboard.FormatBatch{"UnicodeText": {'n', 0, 0, 0}}
	localSequence, err := clipboard.WriteBatch(local, after)
	if err != nil {
		t.Fatal(err)
	}
	clipboard.MarkRemoteSequence(0) // Simulate a user's new local copy.
	if localSequence != clipboard.GetSequenceNumber() {
		t.Fatal("clipboard sequence changed after committing formats")
	}
	if _, err = clipboard.WriteBatch(clipboard.FormatBatch{"UnicodeText": {'o', 0, 0, 0}}, after); err == nil {
		t.Fatal("stale packet replaced new local contents")
	}
	got, _, err := clipboard.ReadBatch()
	if err != nil || !bytes.Equal(got["UnicodeText"], local["UnicodeText"]) {
		t.Fatal("local copy lost to stale remote update", err)
	}
}
