//go:build windows

package clipboard

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var clipboardMu sync.Mutex

// openClipboardWithRetry 在已鎖定 OS 執行緒下開啟 Windows 剪貼簿，
// 針對他程式短暫占用 (ERROR_ACCESS_DENIED) 進行有限次數退避重試。
func openClipboardWithRetry(owner uintptr) error {
	const maxAttempts = 6
	var lastErr error
	for i := 0; i < maxAttempts; i++ {
		opened, _, err := procOpenClipboard.Call(owner)
		if opened != 0 {
			return nil
		}
		lastErr = err
		if !errors.Is(err, syscall.Errno(5)) {
			break
		}
		time.Sleep(time.Duration(10*(i+1)) * time.Millisecond)
	}
	return lastErr
}

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procOpenClipboard              = user32.NewProc("OpenClipboard")
	procCloseClipboard             = user32.NewProc("CloseClipboard")
	procEmptyClipboard             = user32.NewProc("EmptyClipboard")
	procGetClipboardData           = user32.NewProc("GetClipboardData")
	procSetClipboardData           = user32.NewProc("SetClipboardData")
	procIsClipboardFormatAvailable = user32.NewProc("IsClipboardFormatAvailable")
	procGetClipboardSequenceNumber = user32.NewProc("GetClipboardSequenceNumber")

	procGlobalAlloc  = kernel32.NewProc("GlobalAlloc")
	procGlobalLock   = kernel32.NewProc("GlobalLock")
	procGlobalUnlock = kernel32.NewProc("GlobalUnlock")
	procGlobalSize   = kernel32.NewProc("GlobalSize")
	procGlobalFree   = kernel32.NewProc("GlobalFree")
)

const (
	CF_DIB         = 8
	CF_UNICODETEXT = 13
	CF_HDROP       = 15
	GMEM_MOVEABLE  = 0x0002
)

type bitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

// DROPFILES 結構 (Win32 CF_HDROP 剪貼簿檔案清單)
type dropFiles struct {
	PFiles uint32 // 檔案名清單相對結構開頭的偏移量
	PtX    int32
	PtY    int32
	FNC    int32
	FWide  int32 // 1: 寬字元 (Unicode)
}

// ReadText 讀取 Windows 系統剪貼簿中的純文字
func ReadText() (string, error) {
	batch, _, err := ReadBatch()
	if err != nil {
		return "", err
	}
	raw := batch["UnicodeText"]
	if len(raw) < 2 {
		return "", nil
	}
	u := make([]uint16, 0, len(raw)/2)
	for i := 0; i+1 < len(raw); i += 2 {
		v := binary.LittleEndian.Uint16(raw[i : i+2])
		if v == 0 {
			break
		}
		u = append(u, v)
	}
	return syscall.UTF16ToString(u), nil
}

// WriteText 將指定字串寫入 Windows 系統剪貼簿
func WriteText(text string) error {
	utf16, err := syscall.UTF16FromString(text)
	if err != nil {
		return err
	}
	b := make([]byte, len(utf16)*2)
	for i, v := range utf16 {
		binary.LittleEndian.PutUint16(b[i*2:], v)
	}
	_, err = WriteBatch(FormatBatch{"UnicodeText": b}, GetSequenceNumber())
	return err
}

func setClipboardMem(format uintptr, data []byte) error {
	hMem, _, _ := procGlobalAlloc.Call(uintptr(GMEM_MOVEABLE), uintptr(len(data)))
	if hMem == 0 {
		return errors.New("allocate clipboard memory")
	}
	owned := true
	defer func() {
		if owned {
			procGlobalFree.Call(hMem)
		}
	}()
	pMem, _, _ := procGlobalLock.Call(hMem)
	if pMem == 0 {
		return errors.New("lock clipboard memory")
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(pMem)), len(data)), data)
	procGlobalUnlock.Call(hMem)

	if errOpen := openClipboardWithRetry(0); errOpen != nil {
		return fmt.Errorf("open clipboard: %w", errOpen)
	}
	defer procCloseClipboard.Call()
	procEmptyClipboard.Call()
	if retSet, _, _ := procSetClipboardData.Call(format, hMem); retSet == 0 {
		return errors.New("set clipboard data")
	}
	owned = false
	return nil
}

// WriteImagePNG 將 PNG 格式圖片解碼並寫入 Windows 系統剪貼簿 (CF_DIB 格式)
func WriteImagePNG(pngData []byte) error {
	clipboardMu.Lock()
	defer clipboardMu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if len(pngData) > 7*1024*1024 {
		return errors.New("PNG > 7 MiB")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(pngData))
	if err != nil || !validImageSize(cfg.Width, cfg.Height) {
		return errors.New("invalid PNG")
	}
	img, err := png.Decode(bytes.NewReader(pngData))
	if err != nil {
		return err
	}

	bounds := img.Bounds()
	w := bounds.Dx()
	h := bounds.Dy()

	// 轉為歸零原點的標準 RGBA 格式 (防止裁切圖片 Min 不為 0 導致取樣越界全黑)
	rect := image.Rect(0, 0, w, h)
	rgba := image.NewRGBA(rect)
	draw.Draw(rgba, rect, img, bounds.Min, draw.Src)

	// Windows DIB 要求每行長度需 4-byte 對齊
	rowPitch := ((w*3 + 3) / 4) * 4
	imageSize := rowPitch * h
	headerSize := int(unsafe.Sizeof(bitmapInfoHeader{}))
	totalSize := headerSize + imageSize

	buf := make([]byte, totalSize)
	header := (*bitmapInfoHeader)(unsafe.Pointer(&buf[0]))
	header.BiSize = uint32(headerSize)
	header.BiWidth = int32(w)
	header.BiHeight = int32(h)
	header.BiPlanes = 1
	header.BiBitCount = 24
	header.BiSizeImage = uint32(imageSize)

	pixels := buf[headerSize:]
	for y := 0; y < h; y++ {
		srcY := h - 1 - y
		dstRow := pixels[y*rowPitch : (y+1)*rowPitch]
		for x := 0; x < w; x++ {
			c := rgba.RGBAAt(x, srcY)
			dstPixel := dstRow[x*3 : x*3+3]
			dstPixel[0] = c.B
			dstPixel[1] = c.G
			dstPixel[2] = c.R
		}
	}
	return setClipboardMem(uintptr(CF_DIB), buf)
}

// ReadImagePNG 讀取 Windows 系統剪貼簿中的 DIB 圖片，並轉為 PNG 位元組流
func ReadImagePNG() ([]byte, error) {
	clipboardMu.Lock()
	defer clipboardMu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	avail, _, _ := procIsClipboardFormatAvailable.Call(uintptr(CF_DIB))
	if avail == 0 {
		return nil, nil // 當前無圖片
	}

	if err := openClipboardWithRetry(0); err != nil {
		return nil, fmt.Errorf("open clipboard: %w", err)
	}
	defer procCloseClipboard.Call()

	hData, _, _ := procGetClipboardData.Call(uintptr(CF_DIB))
	if hData == 0 {
		return nil, errors.New("get CF_DIB failed")
	}

	pData, _, _ := procGlobalLock.Call(hData)
	if pData == 0 {
		return nil, errors.New("lock CF_DIB failed")
	}
	defer procGlobalUnlock.Call(hData)

	size, _, _ := procGlobalSize.Call(hData)
	if size < 40 || size > 128*1024*1024 {
		return nil, errors.New("invalid DIB size")
	}
	img, err := decodeDIB(unsafe.Slice((*byte)(unsafe.Pointer(pData)), int(size)))
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err = png.Encode(&buf, img); err != nil {
		return nil, err
	}
	if buf.Len() > 7*1024*1024 {
		return nil, errors.New("image exceeds 7 MiB")
	}
	return buf.Bytes(), nil
}

func validImageSize(w, h int) bool {
	return w > 0 && h > 0 && w <= 16384 && h <= 16384 && int64(w)*int64(h) <= 16*1024*1024
}

func decodeDIB(data []byte) (*image.RGBA, error) {
	bad := func() (*image.RGBA, error) { return nil, errors.New("invalid DIB") }
	if len(data) < 40 {
		return bad()
	}
	header := int(binary.LittleEndian.Uint32(data))
	w := int(int32(binary.LittleEndian.Uint32(data[4:])))
	rawH := int(int32(binary.LittleEndian.Uint32(data[8:])))
	h := rawH
	if h < 0 {
		h = -h
	}
	bpp := int(binary.LittleEndian.Uint16(data[14:]))
	if !validImageSize(w, h) || (bpp != 24 && bpp != 32) || binary.LittleEndian.Uint16(data[12:]) != 1 || binary.LittleEndian.Uint32(data[16:]) != 0 || binary.LittleEndian.Uint32(data[32:]) != 0 || header < 40 || header > len(data) {
		return bad()
	}
	pitch := (w*(bpp/8) + 3) &^ 3
	if int64(header)+int64(pitch)*int64(h) > int64(len(data)) {
		return bad()
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		row := y
		if rawH > 0 {
			row = h - 1 - y
		}
		pixels := data[header+row*pitch : header+(row+1)*pitch]
		for x := 0; x < w; x++ {
			src := pixels[x*(bpp/8):]
			dst := img.Pix[y*img.Stride+x*4:]
			dst[0], dst[1], dst[2], dst[3] = src[2], src[1], src[0], 255
			if bpp == 32 && src[3] != 0 {
				dst[3] = src[3]
			}
		}
	}
	return img, nil
}

// WriteFileDrop 將檔案路徑寫入 Windows 系統剪貼簿 (CF_HDROP 格式)
func WriteFileDrop(filePath string) error {
	clipboardMu.Lock()
	defer clipboardMu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	utf16, err := syscall.UTF16FromString(filePath)
	if err != nil {
		return err
	}

	// DROPFILES 結構大小 (20 bytes) + 路徑寬字元 + 結尾雙空字元
	headerSize := int(unsafe.Sizeof(dropFiles{}))
	pathBytes := (len(utf16) + 1) * 2 // 多一個 null 寬字元構成雙 null 結尾
	totalSize := headerSize + pathBytes

	buf := make([]byte, totalSize)
	df := (*dropFiles)(unsafe.Pointer(&buf[0]))
	df.PFiles = uint32(headerSize)
	df.FWide = 1
	data := buf[headerSize:]
	for i, ch := range utf16 {
		binary.LittleEndian.PutUint16(data[i*2:], ch)
	}
	return setClipboardMem(uintptr(CF_HDROP), buf)
}

// GetSequenceNumber 取得 Windows 系統剪貼簿變更流水號
func GetSequenceNumber() uint32 {
	ret, _, _ := procGetClipboardSequenceNumber.Call()
	return uint32(ret)
}
