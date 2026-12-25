//go:build !windows

package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
)

const gibibyte int64 = 1024 * 1024 * 1024

var maxUploadBytes atomic.Int64

func init() { maxUploadBytes.Store(gibibyte) }

func uploadLimitBytes(gib int64) (int64, error) {
	if gib < 1 || gib > ((1<<53)-1)/gibibyte {
		return 0, fmt.Errorf("傳輸上限必須是 1 至 %d 的整數（GiB）", ((1<<53)-1)/gibibyte)
	}
	return gib * gibibyte, nil
}

func uploadLimitLabel(limit int64) string {
	return fmt.Sprintf("%d GiB", limit/gibibyte)
}

func desktopPath() (string, error) {
	if runtime.GOOS == "linux" {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return "", fmt.Errorf("desktopPath: %w", err)
		}
		for _, sub := range []string{"Desktop", "桌面", "Downloads", "下載"} {
			p := filepath.Join(home, sub)
			if st, err := os.Stat(p); err == nil && st.IsDir() {
				return p, nil
			}
		}
		return home, nil
	}
	return "", fmt.Errorf("desktopPath: %w", errors.ErrUnsupported)
}

// commitUpload 於非 Windows 平台執行防覆寫安全提交（同檔名自動加序號，不覆蓋既有檔案）
func commitUpload(temp, dir, name string) (string, error) {
	if !filepath.IsLocal(name) || filepath.Base(name) != name || strings.ContainsAny(name, ":\\/") || strings.TrimRight(name, " .") != name {
		return "", fmt.Errorf("不合法的檔名")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 0; i < 10000; i++ {
		candidate := name
		if i > 0 {
			candidate = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		dst := filepath.Join(dir, candidate)
		if err := os.Link(temp, dst); err == nil {
			_ = os.Remove(temp)
			return dst, nil
		} else if !os.IsExist(err) {
			// 若跨檔案系統無法 hardlink，改以 O_CREATE|O_EXCL 獨占建立後搬移
			f, openErr := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if openErr == nil {
				_ = f.Close()
				if renErr := os.Rename(temp, dst); renErr != nil {
					_ = os.Remove(dst)
					return "", renErr
				}
				return dst, nil
			}
			if !os.IsExist(openErr) {
				return "", openErr
			}
		}
	}
	return "", fmt.Errorf("同名檔案過多")
}
