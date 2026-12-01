package filework

import (
	"encoding/binary"
	"fmt"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf16"
	"unsafe"
)

// Pin every existing ancestor without FILE_SHARE_DELETE. Reparse points are
// rejected, including junctions: a checked path cannot be swapped while open.
func pinParents(path string) (func(), error) {
	if !filepath.IsAbs(path) || strings.HasPrefix(path, `\\`) {
		return nil, fmt.Errorf("PATH_REQUIRES_LOCAL_ABSOLUTE_DRIVE")
	}
	path = filepath.Clean(path)
	volume := filepath.VolumeName(path)
	if len(volume) != 2 || volume[1] != ':' {
		return nil, fmt.Errorf("INVALID_PATH")
	}
	var handles []windows.Handle
	closeAll := func() {
		for i := len(handles) - 1; i >= 0; i-- {
			windows.CloseHandle(handles[i])
		}
	}
	dir := volume + `\`
	parts := strings.Split(strings.TrimPrefix(filepath.Dir(path), dir), `\`)
	dirs := []string{dir}
	for _, part := range parts {
		if part != "" {
			dir = filepath.Join(dir, part)
			dirs = append(dirs, dir)
		}
	}
	for _, dir := range dirs {
		name, err := windows.UTF16PtrFromString(dir)
		if err != nil {
			closeAll()
			return nil, fmt.Errorf("PIN_PARENT %s: %w", dir, err)
		}
		h, err := windows.CreateFile(name, windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
		if err != nil {
			closeAll()
			return nil, &os.PathError{Op: "pin-parent", Path: dir, Err: err}
		}
		handles = append(handles, h)
		var info windows.ByHandleFileInformation
		if err = windows.GetFileInformationByHandle(h, &info); err != nil || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			closeAll()
			return nil, fmt.Errorf("REPARSE_POINT_OR_INVALID_PARENT")
		}
	}
	return closeAll, nil
}
func openStable(path string, write, create bool) (*os.File, func(), string, error) {
	unpin, err := pinParents(path)
	if err != nil {
		return nil, nil, "", err
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		unpin()
		return nil, nil, "", err
	}
	access := uint32(windows.GENERIC_READ)
	share := uint32(windows.FILE_SHARE_READ)
	disposition := uint32(windows.OPEN_EXISTING)
	if write {
		access |= windows.GENERIC_WRITE | windows.DELETE
		share = 0
	}
	if create {
		disposition = windows.CREATE_NEW
	}
	h, err := windows.CreateFile(name, access, share, nil, disposition, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		unpin()
		return nil, nil, "", &os.PathError{Op: "open-stable", Path: path, Err: err}
	}
	var info windows.ByHandleFileInformation
	if err = windows.GetFileInformationByHandle(h, &info); err != nil || info.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_DIRECTORY) != 0 {
		windows.CloseHandle(h)
		unpin()
		return nil, nil, "", fmt.Errorf("REPARSE_POINT_OR_INVALID_FILE")
	}
	id := fmt.Sprintf("%x-%x-%x", info.VolumeSerialNumber, info.FileIndexHigh, info.FileIndexLow)
	f := os.NewFile(uintptr(h), path)
	var once sync.Once
	return f, func() { once.Do(func() { f.Close(); unpin() }) }, id, nil
}
func replace(from, to string, overwrite bool) error {
	a, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	b, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	flags := uint32(windows.MOVEFILE_WRITE_THROUGH)
	if overwrite {
		flags |= windows.MOVEFILE_REPLACE_EXISTING
	}
	return windows.MoveFileEx(a, b, flags)
}

func removeOpen(f *os.File) error {
	flag := byte(1)
	return windows.SetFileInformationByHandle(windows.Handle(f.Fd()), windows.FileDispositionInfo, &flag, 1)
}

// Rename the verified open file itself, never a path that could be replaced
// between verification and commit. The destination ancestors remain pinned.
func commitOpen(f *os.File, destination string, overwrite bool) error {
	name := utf16.Encode([]rune(`\??\` + filepath.Clean(destination)))
	// FileNameLength excludes the terminator, but Win32 documents FileName as
	// NUL-terminated. Supply both so path parsing never reads adjacent memory.
	name = append(name, 0)
	type renameInfo struct {
		Flags  uint32
		Root   windows.Handle
		Length uint32
		Name   [1]uint16
	}
	var info renameInfo
	offset := int(unsafe.Offsetof(info.Name))
	data := make([]byte, offset+len(name)*2)
	if overwrite {
		data[0] = 1
	}
	binary.LittleEndian.PutUint32(data[int(unsafe.Offsetof(info.Length)):], uint32((len(name)-1)*2))
	for i, c := range name {
		binary.LittleEndian.PutUint16(data[offset+i*2:], c)
	}
	if err := windows.SetFileInformationByHandle(windows.Handle(f.Fd()), windows.FileRenameInfo, &data[0], uint32(len(data))); err != nil {
		return &os.PathError{Op: "commit-by-handle", Path: f.Name() + " -> " + destination, Err: err}
	}
	return nil
}
