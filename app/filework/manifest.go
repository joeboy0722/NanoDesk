// Package filework is the common durable transfer layer for manual and MCP work.
package filework

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const ChunkSize = 256 << 10
const MaxItems = 4096

type Item struct {
	Path      string `json:"path"`
	Directory bool   `json:"directory"`
	Size      int64  `json:"size"`
	Hash      string `json:"sha256,omitempty"`
	Identity  string `json:"identity,omitempty"`
}
type Manifest struct {
	Source string `json:"source"`
	Items  []Item `json:"items"`
	Total  int64  `json:"total"`
}

func hashReader(r io.Reader) (string, error) {
	h := sha256.New()
	_, err := io.Copy(h, r)
	return hex.EncodeToString(h.Sum(nil)), err
}
func Snapshot(source string, limit int64) (Manifest, error) {
	return SnapshotContext(context.Background(), source, limit)
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (c contextReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}
func SnapshotContext(ctx context.Context, source string, limit int64) (Manifest, error) {
	m := Manifest{Source: filepath.Clean(source)}
	if !filepath.IsAbs(source) {
		return m, fmt.Errorf("ABSOLUTE_SOURCE_REQUIRED")
	}
	info, err := os.Lstat(source)
	if err != nil {
		return m, err
	}
	rootDir := info.IsDir()
	err = filepath.WalkDir(source, func(path string, d fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			return walkErr
		}
		if len(m.Items) >= MaxItems {
			return fmt.Errorf("ITEM_LIMIT")
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		if !rootDir {
			rel = "."
		}
		item := Item{Path: rel, Directory: d.IsDir()}
		if item.Directory {
			// Pin this directory as a parent, rejecting junctions even when WalkDir
			// would otherwise report one as a non-directory entry.
			close, err := pinParents(filepath.Join(path, ".nanodesk-path-check"))
			if err != nil {
				return err
			}
			close()
		} else {
			f, close, id, err := openStable(path, false, false)
			if err != nil {
				return err
			}
			defer close()
			stat, err := f.Stat()
			if err != nil {
				return err
			}
			if !stat.Mode().IsRegular() {
				return fmt.Errorf("UNSUPPORTED_FILE")
			}
			item.Size = stat.Size()
			item.Identity = id
			if item.Size < 0 || item.Size > limit-m.Total {
				return fmt.Errorf("TRANSFER_SIZE_LIMIT")
			}
			item.Hash, err = hashReader(contextReader{ctx, f})
			if err != nil {
				return err
			}
			m.Total += item.Size
		}
		m.Items = append(m.Items, item)
		return nil
	})
	return m, err
}
func (m Manifest) Validate(limit int64) error {
	if len(m.Items) == 0 || len(m.Items) > MaxItems || m.Items[0].Path != "." {
		return fmt.Errorf("INVALID_MANIFEST")
	}
	var total int64
	seen := map[string]bool{}
	parents := map[string]bool{}
	for i, item := range m.Items {
		if item.Path != "." && (!filepath.IsLocal(item.Path) || strings.ContainsAny(item.Path, ":\x00") || strings.Contains(item.Path, "/")) {
			return fmt.Errorf("INVALID_ITEM_PATH")
		}
		for _, part := range strings.Split(item.Path, `\`) {
			if part != "." && (strings.TrimRight(part, " .") != part || part == "" || strings.ContainsAny(part, `<>"|?*`)) {
				return fmt.Errorf("INVALID_ITEM_PATH")
			}
		}
		key := strings.ToLower(filepath.Clean(item.Path))
		if seen[key] {
			return fmt.Errorf("DUPLICATE_ITEM")
		}
		seen[key] = true
		if i > 0 && !parents[strings.ToLower(filepath.Dir(item.Path))] {
			return fmt.Errorf("INVALID_ITEM_PARENT")
		}
		if item.Directory {
			parents[key] = true
			if item.Size != 0 {
				return fmt.Errorf("INVALID_DIRECTORY")
			}
		} else {
			if item.Size < 0 || item.Size > limit-total {
				return fmt.Errorf("TRANSFER_SIZE_LIMIT")
			}
			if b, err := hex.DecodeString(item.Hash); err != nil || len(b) != 32 {
				return fmt.Errorf("INVALID_HASH")
			}
			total += item.Size
		}
	}
	if total != m.Total {
		return fmt.Errorf("INVALID_TOTAL")
	}
	return nil
}
func (m Manifest) Read(index int, offset int64) ([]byte, error) {
	if index < 0 || index >= len(m.Items) {
		return nil, fmt.Errorf("INVALID_ITEM")
	}
	item := m.Items[index]
	if item.Directory || offset < 0 || offset > item.Size {
		return nil, fmt.Errorf("INVALID_OFFSET")
	}
	path := m.Source
	if item.Path != "." {
		path = filepath.Join(path, item.Path)
	}
	f, close, id, err := openStable(path, false, false)
	if err != nil {
		return nil, err
	}
	defer close()
	stat, err := f.Stat()
	if err != nil || stat.Size() != item.Size || id != item.Identity {
		return nil, fmt.Errorf("SOURCE_CHANGED")
	}
	// Revalidate content, not just size/mtime. This also protects reconnects when
	// an editor preserves timestamps or replaces a source with equal-size bytes.
	hash, err := hashReader(f)
	if err != nil || hash != item.Hash {
		return nil, fmt.Errorf("SOURCE_CHANGED")
	}
	data := make([]byte, min(int64(ChunkSize), item.Size-offset))
	_, err = f.ReadAt(data, offset)
	if err != nil && err != io.EOF {
		return nil, err
	}
	return data, nil
}

// OpenSource verifies the entire source once per connection/resume and keeps
// the Windows file and ancestors pinned against writes, replacement and moves.
func (m Manifest) OpenSource(index int) (*os.File, func(), error) {
	return m.OpenSourceContext(context.Background(), index)
}
func (m Manifest) OpenSourceContext(ctx context.Context, index int) (*os.File, func(), error) {
	if index < 0 || index >= len(m.Items) || m.Items[index].Directory {
		return nil, nil, fmt.Errorf("INVALID_ITEM")
	}
	item := m.Items[index]
	path := m.Source
	if item.Path != "." {
		path = filepath.Join(path, item.Path)
	}
	f, close, id, err := openStable(path, false, false)
	if err != nil {
		return nil, nil, err
	}
	stat, err := f.Stat()
	if err != nil || stat.Size() != item.Size || id != item.Identity {
		close()
		return nil, nil, fmt.Errorf("SOURCE_CHANGED")
	}
	hash, err := hashReader(contextReader{ctx, f})
	if err != nil || hash != item.Hash {
		close()
		return nil, nil, fmt.Errorf("SOURCE_CHANGED")
	}
	return f, close, nil
}
