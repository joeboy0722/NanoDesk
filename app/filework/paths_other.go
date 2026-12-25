//go:build !windows

package filework

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// pinParents 檢查並拒絕應用程式目錄內之符號連結（Symlink），同時相容 Android 系統層 /data/user/0 符號連結
func pinParents(path string) (func(), error) {
	if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("PATH_REQUIRES_ABSOLUTE")
	}
	clean := filepath.Clean(path)
	cur := "/"
	parts := strings.Split(strings.TrimPrefix(filepath.Dir(clean), "/"), "/")
	for _, p := range parts {
		if p == "" {
			continue
		}
		cur = filepath.Join(cur, p)
		info, err := os.Lstat(cur)
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 && (strings.Contains(cur, "/files/") || strings.Contains(cur, "/cache/")) {
			return nil, fmt.Errorf("SYMLINK_PARENT_REJECTED")
		}
	}
	return func() {}, nil
}

func openStable(path string, write, create bool) (*os.File, func(), string, error) {
	unpin, err := pinParents(path)
	if err != nil {
		return nil, nil, "", err
	}
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		unpin()
		return nil, nil, "", fmt.Errorf("SYMLINK_TARGET_REJECTED")
	}
	flag := os.O_RDONLY
	if write {
		flag = os.O_RDWR
		if create {
			flag |= os.O_CREATE
		}
	}
	f, err := os.OpenFile(path, flag, 0600)
	if err != nil {
		unpin()
		return nil, nil, "", err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		unpin()
		return nil, nil, "", err
	}
	id := fmt.Sprintf("%d:%d", info.Size(), info.ModTime().UnixNano())
	return f, unpin, id, nil
}

func replace(from, to string, overwrite bool) error {
	if !overwrite {
		if err := os.Link(from, to); err == nil {
			_ = os.Remove(from)
			return nil
		} else if os.IsExist(err) {
			return err
		}
	}
	return os.Rename(from, to)
}

func removeOpen(f *os.File) error {
	if f == nil {
		return nil
	}
	name := f.Name()
	_ = f.Close()
	return os.Remove(name)
}

func commitOpen(f *os.File, destination string, overwrite bool) error {
	if f == nil {
		return fmt.Errorf("nil file")
	}
	name := f.Name()
	_ = f.Close()
	dir := filepath.Dir(destination)
	base := filepath.Base(destination)
	if idx := strings.LastIndexByte(base, '\\'); idx >= 0 {
		base = base[idx+1:]
	}
	if base == "" || base == "." || base == ".." {
		return fmt.Errorf("INVALID_DESTINATION_NAME")
	}
	return replace(name, filepath.Join(dir, base), overwrite)
}
