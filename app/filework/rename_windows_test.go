package filework

import (
	"encoding/binary"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"testing"
	"unicode/utf16"
	"unsafe"
)

func TestWin32RenamePathTermination(t *testing.T) {
	dir := t.TempDir()
	f, close, _, err := openStable(filepath.Join(dir, "part"), true, true)
	if err != nil {
		t.Fatal(err)
	}
	defer close()
	name := utf16.Encode([]rune(`\??\` + filepath.Join(dir, "target")))
	type info struct {
		Flags  uint32
		Root   windows.Handle
		Length uint32
		Name   [1]uint16
	}
	var v info
	offset := int(unsafe.Offsetof(v.Name))
	n := offset + len(name)*2
	data := make([]byte, n+4)
	binary.LittleEndian.PutUint32(data[int(unsafe.Offsetof(v.Length)):], uint32(len(name)*2))
	for i, c := range name {
		binary.LittleEndian.PutUint16(data[offset+i*2:], c)
	}
	// Keep the adjacent bytes allocated and terminated so this OS diagnostic
	// never relies on reading beyond our allocation. Some Win32 versions parse
	// FileName as NUL-terminated despite the length-delimited field description.
	binary.LittleEndian.PutUint16(data[n:], '?')
	err = windows.SetFileInformationByHandle(windows.Handle(f.Fd()), windows.FileRenameInfo, &data[0], uint32(n))
	t.Logf("unterminated length-delimited path with adjacent suffix: %v", err)
	destination := filepath.Join(dir, "verified")
	if err = commitOpen(f, destination, false); err != nil {
		t.Fatal("terminated handle commit", err)
	}
	if _, err = os.Stat(destination); err != nil {
		t.Fatal(err)
	}
}
