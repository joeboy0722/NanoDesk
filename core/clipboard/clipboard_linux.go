//go:build linux && !android && cgo

package clipboard

/*
#cgo LDFLAGS: -ldl
#include "x11_clip_linux.h"
#include <stdlib.h>
*/
import "C"

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"
)

var (
	x11ClipInitOnce sync.Once
	x11ClipReady    bool
	clipStageMu     sync.Mutex
	clipStageDirs   []string
	clipStageSeq    atomic.Uint64
)

// RegisterLinuxClipboard 註冊基於 X11 Selection Owner + XFixes 的 Linux 剪貼簿實作。
// 支援文字、PNG 圖片與檔案（x-special/gnome-copied-files + text/uri-list），且無外部行程阻塞風險。
func RegisterLinuxClipboard() bool {
	if os.Getenv("DISPLAY") == "" {
		return false
	}
	x11ClipInitOnce.Do(func() {
		x11ClipReady = C.ND_X11ClipInit() != 0
	})
	if !x11ClipReady {
		return false
	}

	SetPlatformSequence(func() uint32 {
		return uint32(C.ND_X11ClipSequence())
	})
	SetPlatformText(
		func() (string, error) {
			buf := make([]byte, 1<<20)
			for _, tgt := range []string{"UTF8_STRING", "text/plain;charset=utf-8"} {
				pt := C.CString(tgt)
				n := int(C.ND_X11ClipReadTarget(pt, (*C.uint8_t)(unsafe.Pointer(&buf[0])), C.int(len(buf))))
				C.free(unsafe.Pointer(pt))
				if n > 0 {
					return string(buf[:n]), nil
				}
			}
			return "", nil
		},
		func(text string) error {
			var p *C.char
			if len(text) > 0 {
				p = C.CString(text)
				defer C.free(unsafe.Pointer(p))
			}
			seq := int(C.ND_X11ClipSetText(p, C.int(len(text))))
			if seq < 0 {
				return errors.ErrUnsupported
			}
			MarkRemoteSequence(uint32(seq))
			return nil
		},
	)
	SetPlatformImage(
		func() ([]byte, error) {
			buf := make([]byte, 16<<20)
			pt := C.CString("image/png")
			n := int(C.ND_X11ClipReadTarget(pt, (*C.uint8_t)(unsafe.Pointer(&buf[0])), C.int(len(buf))))
			C.free(unsafe.Pointer(pt))
			if n <= 0 {
				return nil, errors.ErrUnsupported
			}
			out := make([]byte, n)
			copy(out, buf[:n])
			return out, nil
		},
		func(pngData []byte) error {
			if len(pngData) == 0 {
				return nil
			}
			seq := int(C.ND_X11ClipSetPNG((*C.uint8_t)(unsafe.Pointer(&pngData[0])), C.int(len(pngData))))
			if seq < 0 {
				return errors.ErrUnsupported
			}
			MarkRemoteSequence(uint32(seq))
			return nil
		},
	)
	SetPlatformFiles(
		readX11FileDrop,
		func(filePath string) error {
			return PublishLinuxFilePaths([]string{filePath})
		},
	)
	return true
}

func readX11FileDrop() ([]string, error) {
	buf := make([]byte, 1<<20)
	for _, tgt := range []string{"x-special/gnome-copied-files", "text/uri-list"} {
		pt := C.CString(tgt)
		n := int(C.ND_X11ClipReadTarget(pt, (*C.uint8_t)(unsafe.Pointer(&buf[0])), C.int(len(buf))))
		C.free(unsafe.Pointer(pt))
		if n <= 0 {
			continue
		}
		lines := strings.Split(strings.ReplaceAll(string(buf[:n]), "\r\n", "\n"), "\n")
		var paths []string
		for i, line := range lines {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if tgt == "x-special/gnome-copied-files" && i == 0 && (line == "copy" || line == "cut") {
				continue
			}
			if !strings.HasPrefix(line, "file://") {
				continue
			}
			u, err := url.Parse(line)
			if err != nil || u.Scheme != "file" {
				continue
			}
			p := u.Path
			if p == "" {
				continue
			}
			if _, err := os.Lstat(p); err == nil {
				paths = append(paths, p)
			}
		}
		if len(paths) > 0 {
			return paths, nil
		}
	}
	return nil, nil
}

// PublishLinuxFilePaths 將本機檔案路徑清單以 GNOME 與標準 URI 格式發布至 X11 剪貼簿。
func PublishLinuxFilePaths(paths []string) error {
	if !x11ClipReady || len(paths) == 0 {
		return errors.ErrUnsupported
	}
	var uris []string
	for _, p := range paths {
		abs, err := filepath.Abs(p)
		if err != nil {
			return err
		}
		u := url.URL{Scheme: "file", Path: abs}
		uris = append(uris, u.String())
	}
	gnomeStr := "copy\n" + strings.Join(uris, "\n")
	uriStr := strings.Join(uris, "\r\n") + "\r\n"

	pg := C.CString(gnomeStr)
	defer C.free(unsafe.Pointer(pg))
	pu := C.CString(uriStr)
	defer C.free(unsafe.Pointer(pu))

	seq := int(C.ND_X11ClipSetFiles(pg, C.int(len(gnomeStr)), pu, C.int(len(uriStr))))
	if seq < 0 {
		return errors.ErrUnsupported
	}
	MarkRemoteSequence(uint32(seq))
	return nil
}

// PublishClipboardFiles 將遠端提供的檔案清單串流暫存至本機安全暫存目錄，並發布為 X11 剪貼簿項目供檔案管理器貼上。
func PublishClipboardFiles(items []FileItem, batch FormatBatch, expected uint32, read func(int, int64, []byte) (int, error)) (uint32, error) {
	if !x11ClipReady || len(items) == 0 {
		return 0, errors.ErrUnsupported
	}
	stageDir := filepath.Join(os.TempDir(), fmt.Sprintf("nanodesk-clip-%d-%d", os.Getpid(), clipStageSeq.Add(1)))
	if err := os.MkdirAll(stageDir, 0700); err != nil {
		return 0, err
	}

	var topPaths []string
	seenTop := map[string]bool{}
	buf := make([]byte, 256*1024)
	for idx, item := range items {
		clean := filepath.FromSlash(filepath.Clean(strings.ReplaceAll(item.Name, "\\", "/")))
		if !filepath.IsLocal(clean) || clean == "." {
			_ = os.RemoveAll(stageDir)
			return 0, fmt.Errorf("不合法的剪貼簿路徑: %s", item.Name)
		}
		dstPath := filepath.Join(stageDir, clean)
		top := strings.Split(clean, string(filepath.Separator))[0]
		if !seenTop[top] {
			seenTop[top] = true
			topPaths = append(topPaths, filepath.Join(stageDir, top))
		}
		if item.Directory {
			if err := os.MkdirAll(dstPath, 0700); err != nil {
				_ = os.RemoveAll(stageDir)
				return 0, err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dstPath), 0700); err != nil {
			_ = os.RemoveAll(stageDir)
			return 0, err
		}
		f, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
		if err != nil {
			_ = os.RemoveAll(stageDir)
			return 0, err
		}
		var offset int64
		for offset < item.Size {
			n, rerr := read(idx, offset, buf)
			if n > 0 {
				if _, werr := f.Write(buf[:n]); werr != nil {
					_ = f.Close()
					_ = os.RemoveAll(stageDir)
					return 0, werr
				}
				offset += int64(n)
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				_ = f.Close()
				_ = os.RemoveAll(stageDir)
				return 0, rerr
			}
			if n == 0 {
				break
			}
		}
		_ = f.Close()
	}

	if err := PublishLinuxFilePaths(topPaths); err != nil {
		_ = os.RemoveAll(stageDir)
		return 0, err
	}

	clipStageMu.Lock()
	clipStageDirs = append(clipStageDirs, stageDir)
	for len(clipStageDirs) > 4 {
		old := clipStageDirs[0]
		clipStageDirs = clipStageDirs[1:]
		_ = os.RemoveAll(old)
	}
	clipStageMu.Unlock()

	return GetSequenceNumber(), nil
}
