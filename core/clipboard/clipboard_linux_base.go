//go:build linux && !android

package clipboard

import (
	"encoding/binary"
	"errors"
	"sync"
	"unicode/utf16"
)

var (
	platformClipMu          sync.RWMutex
	platformClipReadText    func() (string, error)
	platformClipWriteText   func(string) error
	platformClipReadPNG     func() ([]byte, error)
	platformClipWritePNG    func([]byte) error
	platformClipReadFiles   func() ([]string, error)
	platformClipWriteDrop   func(string) error
	platformClipSeqFn       func() uint32
	platformRemoteSeqMu     sync.Mutex
	platformRemoteSeq       uint32
)

func SetPlatformText(readFn func() (string, error), writeFn func(string) error) {
	platformClipMu.Lock()
	platformClipReadText = readFn
	platformClipWriteText = writeFn
	platformClipMu.Unlock()
}

func SetPlatformImage(readFn func() ([]byte, error), writeFn func([]byte) error) {
	platformClipMu.Lock()
	platformClipReadPNG = readFn
	platformClipWritePNG = writeFn
	platformClipMu.Unlock()
}

func SetPlatformFiles(readFn func() ([]string, error), writeDropFn func(string) error) {
	platformClipMu.Lock()
	platformClipReadFiles = readFn
	platformClipWriteDrop = writeDropFn
	platformClipMu.Unlock()
}

func SetPlatformSequence(seqFn func() uint32) {
	platformClipMu.Lock()
	platformClipSeqFn = seqFn
	platformClipMu.Unlock()
}

type FormatBatch map[string][]byte

type Snapshot struct {
	SyncMetadata
	Batch FormatBatch        `json:"batch,omitempty"`
	Files *ClipboardManifest `json:"files,omitempty"`
}

func (s Snapshot) Empty() bool { return len(s.Batch) == 0 && s.Files == nil }

func MarkRemoteSequence(seq uint32) {
	platformRemoteSeqMu.Lock()
	platformRemoteSeq = seq
	platformRemoteSeqMu.Unlock()
}

func IsRemoteSequence(seq uint32) bool {
	platformRemoteSeqMu.Lock()
	defer platformRemoteSeqMu.Unlock()
	return seq != 0 && seq == platformRemoteSeq
}

func GetSequenceNumber() uint32 {
	platformClipMu.RLock()
	fn := platformClipSeqFn
	platformClipMu.RUnlock()
	if fn != nil {
		return fn()
	}
	return 0
}

func ReadText() (string, error) {
	platformClipMu.RLock()
	fn := platformClipReadText
	platformClipMu.RUnlock()
	if fn != nil {
		return fn()
	}
	return "", errors.ErrUnsupported
}

func WriteText(text string) error {
	platformClipMu.RLock()
	fn := platformClipWriteText
	platformClipMu.RUnlock()
	if fn != nil {
		return fn(text)
	}
	return errors.ErrUnsupported
}

func WriteImagePNG(pngData []byte) error {
	platformClipMu.RLock()
	fn := platformClipWritePNG
	platformClipMu.RUnlock()
	if fn != nil {
		return fn(pngData)
	}
	return errors.ErrUnsupported
}

func ReadImagePNG() ([]byte, error) {
	platformClipMu.RLock()
	fn := platformClipReadPNG
	platformClipMu.RUnlock()
	if fn != nil {
		return fn()
	}
	return nil, errors.ErrUnsupported
}

func ReadFileDrop() ([]string, error) {
	platformClipMu.RLock()
	fn := platformClipReadFiles
	platformClipMu.RUnlock()
	if fn != nil {
		return fn()
	}
	return nil, errors.ErrUnsupported
}

func WriteFileDrop(filePath string) error {
	platformClipMu.RLock()
	fn := platformClipWriteDrop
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
	seq := GetSequenceNumber()
	if txt, err := ReadText(); err == nil && txt != "" {
		return FormatBatch{"UnicodeText": encodeUTF16LE(txt)}, seq, nil
	}
	if png, err := ReadImagePNG(); err == nil && len(png) > 0 {
		return FormatBatch{"PNG": png}, seq, nil
	}
	return FormatBatch{}, seq, nil
}

func WriteBatch(batch FormatBatch, expectedSeq uint32) (uint32, error) {
	if len(batch) == 0 {
		return GetSequenceNumber(), nil
	}
	if pngData, ok := batch["PNG"]; ok && len(pngData) > 0 {
		if err := WriteImagePNG(pngData); err != nil {
			return 0, err
		}
		seq := GetSequenceNumber()
		MarkRemoteSequence(seq)
		return seq, nil
	}
	if pngData, ok := batch["ImagePNG"]; ok && len(pngData) > 0 {
		if err := WriteImagePNG(pngData); err != nil {
			return 0, err
		}
		seq := GetSequenceNumber()
		MarkRemoteSequence(seq)
		return seq, nil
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
	seq := GetSequenceNumber()
	MarkRemoteSequence(seq)
	return seq, nil
}
