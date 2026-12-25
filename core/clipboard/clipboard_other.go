//go:build !windows && (!linux || android)

package clipboard

import (
	"encoding/binary"
	"errors"
	"os"
	"sync"
	"unicode/utf16"
)

var (
	platformClipMu        sync.RWMutex
	platformClipReadText  func() (string, error)
	platformClipWriteText func(string) error
	platformClipReadPNG   func() ([]byte, error)
	platformClipWritePNG  func([]byte) error
	platformClipWriteFile func(string) error
)

// SetPlatformText 註冊非 Windows 平台之文字剪貼簿讀寫實作；傳入 nil 代表明確不支援。
func SetPlatformText(readFn func() (string, error), writeFn func(string) error) {
	platformClipMu.Lock()
	platformClipReadText = readFn
	platformClipWriteText = writeFn
	platformClipMu.Unlock()
}

// SetPlatformImage 註冊非 Windows 平台之 PNG 圖片剪貼簿讀寫實作。
func SetPlatformImage(readFn func() ([]byte, error), writeFn func([]byte) error) {
	platformClipMu.Lock()
	platformClipReadPNG = readFn
	platformClipWritePNG = writeFn
	platformClipMu.Unlock()
}

// SetPlatformFileDrop 註冊非 Windows 平台之檔案剪貼簿寫入實作。
func SetPlatformFileDrop(writeFn func(string) error) {
	platformClipMu.Lock()
	platformClipWriteFile = writeFn
	platformClipMu.Unlock()
}

type FormatBatch map[string][]byte

type FileItem struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Directory bool   `json:"directory,omitempty"`
}

type FileOffer struct{}

func NewFileOffer(paths []string, maxBytes int64) (*FileOffer, error) {
	return nil, errors.ErrUnsupported
}

func (offer *FileOffer) Items() []FileItem { return nil }

func (offer *FileOffer) Open(index int) (*os.File, error) {
	return nil, errors.ErrUnsupported
}

type ClipboardManifest struct {
	ID    string     `json:"id"`
	Items []FileItem `json:"items"`
}

func (m ClipboardManifest) Validate(limit int64) error {
	return errors.ErrUnsupported
}

type Snapshot struct {
	SyncMetadata
	Batch FormatBatch        `json:"batch,omitempty"`
	Files *ClipboardManifest `json:"files,omitempty"`
}

func (s Snapshot) Empty() bool { return len(s.Batch) == 0 && s.Files == nil }

func IsRemoteSequence(seq uint32) bool { return false }

// ReadText 讀取平台文字剪貼簿；未註冊實作時明確回報不支援。
func ReadText() (string, error) {
	platformClipMu.RLock()
	fn := platformClipReadText
	platformClipMu.RUnlock()
	if fn != nil {
		return fn()
	}
	return "", errors.ErrUnsupported
}

// WriteText 寫入平台文字剪貼簿；未註冊實作時明確回報不支援。
func WriteText(text string) error {
	platformClipMu.RLock()
	fn := platformClipWriteText
	platformClipMu.RUnlock()
	if fn != nil {
		return fn(text)
	}
	return errors.ErrUnsupported
}

// WriteImagePNG 寫入 PNG 圖片至平台剪貼簿；未實作時明確回報不支援
func WriteImagePNG(pngData []byte) error {
	platformClipMu.RLock()
	fn := platformClipWritePNG
	platformClipMu.RUnlock()
	if fn != nil {
		return fn(pngData)
	}
	return errors.ErrUnsupported
}

// ReadImagePNG 讀取平台剪貼簿中的 PNG 圖片；未實作時明確回報不支援
func ReadImagePNG() ([]byte, error) {
	platformClipMu.RLock()
	fn := platformClipReadPNG
	platformClipMu.RUnlock()
	if fn != nil {
		return fn()
	}
	return nil, errors.ErrUnsupported
}

// WriteFileDrop 將本地檔案路徑以平台格式寫入剪貼簿；未實作時明確回報不支援
func WriteFileDrop(filePath string) error {
	platformClipMu.RLock()
	fn := platformClipWriteFile
	platformClipMu.RUnlock()
	if fn != nil {
		return fn(filePath)
	}
	return errors.ErrUnsupported
}

func decodeUTF16LE(b []byte) string {
	if len(b) < 2 {
		return ""
	}
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		v := binary.LittleEndian.Uint16(b[i : i+2])
		if v == 0 {
			break
		}
		u = append(u, v)
	}
	return string(utf16.Decode(u))
}

func encodeUTF16LE(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := make([]byte, (len(u)+1)*2)
	for i, v := range u {
		binary.LittleEndian.PutUint16(b[i*2:], v)
	}
	return b
}

func ReadBatch() (FormatBatch, uint32, error) {
	txt, err := ReadText()
	if err != nil {
		return nil, 0, err
	}
	if txt == "" {
		return nil, 0, nil
	}
	return FormatBatch{"UnicodeText": encodeUTF16LE(txt)}, 0, nil
}

func ReadFileDrop() ([]string, error) {
	return nil, errors.ErrUnsupported
}

func WriteBatch(batch FormatBatch, expectedSeq uint32) (uint32, error) {
	if len(batch) == 0 {
		return 0, nil
	}
	var txt string
	if raw, ok := batch["UnicodeText"]; ok && len(raw) > 0 {
		txt = decodeUTF16LE(raw)
	} else if raw, ok := batch["text/plain;charset=utf-8"]; ok && len(raw) > 0 {
		txt = string(raw)
	} else if raw, ok := batch["UTF8_STRING"]; ok && len(raw) > 0 {
		txt = string(raw)
	} else {
		return 0, errors.ErrUnsupported
	}
	if err := WriteText(txt); err != nil {
		return 0, err
	}
	return 1, nil
}

// GetSequenceNumber 在無原生剪貼簿監聽之平台固定回傳 0
func GetSequenceNumber() uint32 {
	return 0
}
