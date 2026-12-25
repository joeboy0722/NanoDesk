//go:build linux && !android && cgo

package main

import (
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"kvm/core/desktop"
)

var (
	reWinList  = regexp.MustCompile(`0x[0-9a-fA-F]+`)
	reGtkPath  = regexp.MustCompile(`_GTK_WINDOW_OBJECT_PATH\([^)]+\)\s*=\s*"([^"]+)"`)
	reNetTitle = regexp.MustCompile(`_NET_WM_NAME\([^)]+\)\s*=\s*"([^"]*)"`)
	reWinEntry = regexp.MustCompile(`'(/org/gnome/Nautilus/window/\d+)':\s*\[([^\]]*)\]`)
	reFileURI  = regexp.MustCompile(`'file://([^']*)'`)
)

// resolveLinuxReceiveDir 優先偵測目前作用中 Nautilus（GNOME Files）視窗及分頁的目錄；
// 若未開啟檔案管理器或處於 Headless 模式，則依序回退至指定接收目錄或 DesktopPath。
func resolveLinuxReceiveDir(explicitDir string) (string, error) {
	if explicitDir != "" {
		if st, err := os.Stat(explicitDir); err == nil && st.IsDir() {
			return explicitDir, nil
		}
		return "", os.ErrNotExist
	}
	if os.Getenv("DISPLAY") != "" {
		if dir := activeNautilusDir(); dir != "" {
			return dir, nil
		}
	}
	return desktop.DesktopPath()
}

func activeNautilusDir() string {
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer cancel()

	// 1. 取得 X11 視窗堆疊順序（由底至頂）
	out, err := exec.CommandContext(ctx, "xprop", "-root", "_NET_CLIENT_LIST_STACKING").Output()
	if err != nil {
		return ""
	}
	winIDs := reWinList.FindAllString(string(out), -1)
	if len(winIDs) == 0 {
		return ""
	}

	var activeObjPath, activeTitle string
	for i := len(winIDs) - 1; i >= 0; i-- {
		wOut, err := exec.CommandContext(ctx, "xprop", "-id", winIDs[i], "WM_CLASS", "_GTK_WINDOW_OBJECT_PATH", "_NET_WM_NAME").Output()
		if err != nil {
			continue
		}
		ws := string(wOut)
		if !strings.Contains(ws, "Nautilus") && !strings.Contains(ws, "nautilus") {
			continue
		}
		if m := reGtkPath.FindStringSubmatch(ws); len(m) == 2 {
			activeObjPath = m[1]
			if tm := reNetTitle.FindStringSubmatch(ws); len(tm) == 2 {
				activeTitle = tm[1]
			}
			break
		}
	}
	if activeObjPath == "" {
		return ""
	}

	// 2. 透過 org.freedesktop.FileManager1 查詢各視窗與分頁目錄
	dbOut, err := exec.CommandContext(ctx, "gdbus", "call", "--session",
		"--dest", "org.freedesktop.FileManager1",
		"--object-path", "/org/freedesktop/FileManager1",
		"--method", "org.freedesktop.DBus.Properties.Get",
		"org.freedesktop.FileManager1", "OpenWindowsWithLocations").Output()
	if err != nil {
		return ""
	}

	return matchNautilusWindowDir(string(dbOut), activeObjPath, activeTitle)
}

func matchNautilusWindowDir(dbusOut, targetObjPath, windowTitle string) string {
	matches := reWinEntry.FindAllStringSubmatch(dbusOut, -1)
	for _, m := range matches {
		if len(m) < 3 || m[1] != targetObjPath {
			continue
		}
		uriMatches := reFileURI.FindAllStringSubmatch(m[2], -1)
		var candidates []string
		for _, um := range uriMatches {
			if len(um) < 2 {
				continue
			}
			u, err := url.Parse("file://" + um[1])
			if err != nil || u.Path == "" {
				continue
			}
			if st, err := os.Stat(u.Path); err == nil && st.IsDir() {
				candidates = append(candidates, u.Path)
			}
		}
		if len(candidates) == 0 {
			return ""
		}
		if len(candidates) == 1 || windowTitle == "" {
			return candidates[0]
		}
		for _, dir := range candidates {
			if filepath.Base(dir) == windowTitle {
				return dir
			}
		}
		return candidates[0]
	}
	return ""
}
