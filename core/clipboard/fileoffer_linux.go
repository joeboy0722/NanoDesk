//go:build linux && !android

package clipboard

import (
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const maxFileDropPaths = 4096

type FileItem struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Directory bool   `json:"directory,omitempty"`
}

type FileOffer struct {
	items   []FileItem
	sources []fileSource
}

type fileSource struct {
	path string
	info fs.FileInfo
}

// NewFileOffer 盤點選取的檔案／資料夾清單（不預先讀取內容，拒絕符號連結與特殊裝置檔）。
func NewFileOffer(paths []string, maxBytes int64) (*FileOffer, error) {
	offer := &FileOffer{}
	names := make(map[string]bool)
	var total int64
	for _, root := range paths {
		root = filepath.Clean(root)
		if !filepath.IsAbs(root) || filepath.Dir(root) == root {
			return nil, fmt.Errorf("檔案剪貼簿來源路徑不支援: %s", root)
		}
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.Type()&fs.ModeSymlink != 0 {
				return fmt.Errorf("資料夾包含符號連結，基於安全限制不支援")
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() && !info.IsDir() {
				return fmt.Errorf("資料夾包含不支援的特殊檔案項目")
			}
			name, err := filepath.Rel(filepath.Dir(root), path)
			if err != nil {
				return fmt.Errorf("無法建立檔案剪貼簿相對路徑")
			}
			if names[name] {
				return fmt.Errorf("選取的資料夾包含重複項目")
			}
			if len(offer.items) >= maxFileDropPaths {
				return fmt.Errorf("檔案／資料夾超過 %d 項上限", maxFileDropPaths)
			}
			names[name] = true
			item := FileItem{Name: name, Directory: info.IsDir()}
			if !item.Directory {
				item.Size = info.Size()
				if item.Size < 0 || (maxBytes > 0 && item.Size > maxBytes-total) {
					return fmt.Errorf("檔案／資料夾總大小超過設定的傳輸上限")
				}
				total += item.Size
			}
			offer.items = append(offer.items, item)
			offer.sources = append(offer.sources, fileSource{path: path, info: info})
			return nil
		})
		if err != nil {
			var pathError *os.PathError
			if errors.As(err, &pathError) {
				return nil, fmt.Errorf("無法讀取來源檔案／資料夾：%w", pathError.Err)
			}
			return nil, err
		}
	}
	return offer, nil
}

func (offer *FileOffer) Items() []FileItem {
	if offer == nil {
		return nil
	}
	items := make([]FileItem, len(offer.items))
	copy(items, offer.items)
	return items
}

func (offer *FileOffer) Open(index int) (*os.File, error) {
	if offer == nil || index < 0 || index >= len(offer.sources) {
		return nil, fmt.Errorf("無效的檔案剪貼簿項目")
	}
	src := offer.sources[index]
	if src.info.IsDir() {
		return nil, fmt.Errorf("無法讀取資料夾內容")
	}
	if linfo, err := os.Lstat(src.path); err != nil {
		return nil, err
	} else if linfo.Mode()&fs.ModeSymlink != 0 || !linfo.Mode().IsRegular() {
		return nil, fmt.Errorf("來源檔案類型已變更")
	}
	return os.Open(src.path)
}

type ClipboardManifest struct {
	ID    string     `json:"id"`
	Items []FileItem `json:"items"`
}

func (m ClipboardManifest) Validate(limit int64) error {
	if len(m.ID) != 32 {
		return fmt.Errorf("無效的檔案剪貼簿識別碼")
	}
	if _, err := hex.DecodeString(m.ID); err != nil {
		return fmt.Errorf("無效的檔案剪貼簿識別碼")
	}
	if len(m.Items) == 0 || len(m.Items) > maxFileDropPaths {
		return fmt.Errorf("檔案剪貼簿項目數量無效")
	}
	seen := make(map[string]bool, len(m.Items))
	var total int64
	for _, item := range m.Items {
		clean := filepath.ToSlash(filepath.Clean(strings.ReplaceAll(item.Name, "\\", "/")))
		if clean == "." || clean == ".." || strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "../") || strings.Contains(clean, "\x00") {
			return fmt.Errorf("檔案剪貼簿項目路徑不合法: %s", item.Name)
		}
		if seen[clean] {
			return fmt.Errorf("檔案剪貼簿包含重複項目: %s", item.Name)
		}
		seen[clean] = true
		if item.Directory {
			if item.Size != 0 {
				return fmt.Errorf("資料夾大小不應為非零")
			}
			continue
		}
		if item.Size < 0 || (limit > 0 && item.Size > limit-total) {
			return fmt.Errorf("檔案剪貼簿總大小超過限制")
		}
		total += item.Size
	}
	return nil
}
