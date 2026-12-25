// Package winapi 封裝 Windows 裝置開啟、DeviceIoControl 呼叫與裝置介面列舉。
package winapi

import (
	"fmt"
	"sync"
	"syscall"
	"unsafe"
)

// GUID 表示 Windows 128 位元通用唯一識別碼
type GUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

// Device 抽象化核心驅動裝置控制介面，便於離線 Mock 測試與實機 Win32 切換
type Device interface {
	// IoControl 傳送同步 IOCTL 指令至核心驅動並回傳實際寫入 output 緩衝區的位元組數
	IoControl(code uint32, inBuf []byte, outBuf []byte) (bytesReturned uint32, err error)
	// Close 關閉裝置控制代碼
	Close() error
}

// Opener 抽象化裝置開啟操作
type Opener interface {
	Open(devicePath string) (Device, error)
}

// Win32Device 使用 Windows API 實作真實的核心驅動裝置控制。
// 注意限制：目前僅支援同步 DeviceIoControl（未傳入 FILE_FLAG_OVERLAPPED），
// 不支援非同步取消（CancelIoEx）；若於同步阻塞期間呼叫 Close()，須等待該次系統呼叫結束後才會釋放 Handle。
type Win32Device struct {
	mu     sync.RWMutex
	handle syscall.Handle
}

// OpenWin32Device 開啟指定路徑的 Windows 核心裝置（如 `\\.\VBoxUSBMon` 或裝置介面路徑）
func OpenWin32Device(devicePath string) (*Win32Device, error) {
	pathPtr, err := syscall.UTF16PtrFromString(devicePath)
	if err != nil {
		return nil, fmt.Errorf("轉換裝置路徑失敗: %w", err)
	}

	h, err := syscall.CreateFile(
		pathPtr,
		syscall.GENERIC_READ|syscall.GENERIC_WRITE,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE,
		nil,
		syscall.OPEN_EXISTING,
		syscall.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		return nil, fmt.Errorf("開啟裝置 %s 失敗: %w", devicePath, err)
	}
	return &Win32Device{handle: h}, nil
}

// IoControl 執行 Windows 同步 DeviceIoControl 系統呼叫（以 RLock 保護 Handle 不在呼叫期間被關閉）
func (d *Win32Device) IoControl(code uint32, inBuf []byte, outBuf []byte) (uint32, error) {
	if d == nil {
		return 0, fmt.Errorf("無效的裝置控制代碼")
	}
	d.mu.RLock()
	defer d.mu.RUnlock()

	if d.handle == 0 || d.handle == syscall.InvalidHandle {
		return 0, fmt.Errorf("裝置控制代碼已關閉或無效")
	}

	var inPtr *byte
	var inLen uint32
	if len(inBuf) > 0 {
		inPtr = &inBuf[0]
		inLen = uint32(len(inBuf))
	}

	var outPtr *byte
	var outLen uint32
	if len(outBuf) > 0 {
		outPtr = &outBuf[0]
		outLen = uint32(len(outBuf))
	}

	var bytesReturned uint32
	err := syscall.DeviceIoControl(d.handle, code, inPtr, inLen, outPtr, outLen, &bytesReturned, nil)
	if err != nil {
		return bytesReturned, fmt.Errorf("DeviceIoControl (0x%08X) 失敗: %w", code, err)
	}
	return bytesReturned, nil
}

// Close 安全釋放 Windows 裝置控制代碼（以寫鎖確保與進行中的 IoControl 互斥）
func (d *Win32Device) Close() error {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.handle == 0 || d.handle == syscall.InvalidHandle {
		return nil
	}
	err := syscall.CloseHandle(d.handle)
	d.handle = syscall.InvalidHandle
	return err
}

// BytesToPtrUint64 安全取得 byte slice 起始指標位址（供內嵌指標結構體使用，呼叫端須搭配 runtime.Pinner 或 KeepAlive）
func BytesToPtrUint64(b []byte) uint64 {
	if len(b) == 0 {
		return 0
	}
	return uint64(uintptr(unsafe.Pointer(&b[0])))
}
