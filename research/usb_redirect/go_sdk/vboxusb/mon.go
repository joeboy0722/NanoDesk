// Package vboxusb 實作 VirtualBox VBoxUSBMon.sys 與 VBoxUSB.sys 的使用者態 IOCTL 與 ABI 介面。
// 所有常數與結構佈局皆依公開驅動介面規格獨立以 MIT 授權實作。
package vboxusb

import (
	"encoding/binary"
	"fmt"
	"unsafe"

	"nanodesk-usb-redirect-sdk/ioctl"
	"nanodesk-usb-redirect-sdk/winapi"
)

const (
	// USBMonDeviceName 為 VBoxUSBMon.sys 的使用者態符號連結路徑
	USBMonDeviceName = `\\.\VBoxUSBMon`

	// USBMonMajorVersion 與 USBMonMinorVersion 對應 USBMON_MAJOR_VERSION / USBMON_MINOR_VERSION
	USBMonMajorVersion uint32 = 5
	USBMonMinorVersion uint32 = 0
)

// VBoxUSBMon 使用者態 IOCTL 控制碼（皆使用 METHOD_BUFFERED 與 FILE_WRITE_ACCESS）
var (
	IoctlFltGetNumDevices  = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x602, ioctl.MethodBuffered, ioctl.FileWriteAccess)
	IoctlFltUSBChange      = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x604, ioctl.MethodBuffered, ioctl.FileWriteAccess)
	IoctlFltDisableCapture = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x605, ioctl.MethodBuffered, ioctl.FileWriteAccess)
	IoctlFltEnableCapture  = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x606, ioctl.MethodBuffered, ioctl.FileWriteAccess)
	IoctlFltIgnoreDevice   = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x60F, ioctl.MethodBuffered, ioctl.FileWriteAccess)
	IoctlFltGetVersion     = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x610, ioctl.MethodBuffered, ioctl.FileWriteAccess)
	IoctlFltAddFilter      = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x611, ioctl.MethodBuffered, ioctl.FileWriteAccess)
	IoctlFltRemoveFilter   = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x612, ioctl.MethodBuffered, ioctl.FileWriteAccess)
	IoctlFltCaptureDevice  = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x613, ioctl.MethodBuffered, ioctl.FileWriteAccess)
	IoctlFltReleaseDevice  = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x614, ioctl.MethodBuffered, ioctl.FileWriteAccess)
	IoctlFltRunFilters     = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x615, ioctl.MethodBuffered, ioctl.FileWriteAccess)
	IoctlFltGetDevice      = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x617, ioctl.MethodBuffered, ioctl.FileWriteAccess)
)

// Version 對應 USBSUP_VERSION (8 bytes)
type Version struct {
	Major uint32
	Minor uint32
}

// GetNumDevices 對應 USBSUP_GETNUMDEV (4 bytes)
type GetNumDevices struct {
	USBDevices uint32
}

// GetDev 對應 USBSUP_GETDEV (8 bytes, x64 pointer)
type GetDev struct {
	Device uint64
}

// GetDevMon 對應 USBSUP_GETDEV_MON (4 bytes)
type GetDevMon struct {
	State uint32
}

// USBChange 對應 USBSUP_USB_CHANGE (8 bytes, pack(4): uint8 + 3B padding + uint32)
type USBChange struct {
	USBChange       uint8
	_               [3]byte
	USBStateChange  uint32
}

// DevID 對應 USBSUP_DEVID (520 bytes, pack(4))
type DevID struct {
	VendorID   uint16
	ProductID  uint16
	Revision   uint16
	Alignment  uint16
	DrvKeyName [512]byte
}

const (
	// USBFilterMagic 對應 USBFILTER_MAGIC
	USBFilterMagic uint32 = 0x19670408
	// USBFilterSize 對應 USBFILTER 結構總大小 (312 bytes)
	USBFilterSize = 312
)

// USBFilterField 對應 USBFILTERFIELD (4 bytes: uint16 enmMatch + uint16 u16Value)
type USBFilterField struct {
	Match uint16
	Value uint16
}

// USBFilter 對應 USBFILTER (312 bytes, 4-byte aligned)
type USBFilter struct {
	Magic     uint32
	Type      uint32
	Fields    [11]USBFilterField // USBFILTERIDX_END = 11 (44 bytes)
	OffCurEnd uint32
	StrTab    [256]byte
}

// CaptureTarget 對應 USBSUP_CAPTURE / USBSUP_RELEASE (6 bytes, pack(4))
type CaptureTarget struct {
	VendorID  uint16
	ProductID uint16
	Revision  uint16
}

// FilterAddOut 對應 USBSUP_FLTADDOUT（64 位元下大小為 16 bytes，pack(4) 下為 12 bytes）
type FilterAddOut struct {
	ID uint64
	RC int32
}

// MarshalFilterAddOut 將結構序列化為符合 C #pragma pack(4) 的 12 bytes 緩衝區
func MarshalFilterAddOut(v FilterAddOut) [12]byte {
	var b [12]byte
	binary.LittleEndian.PutUint64(b[0:8], v.ID)
	binary.LittleEndian.PutUint32(b[8:12], uint32(v.RC))
	return b
}

// UnmarshalFilterAddOut 解析 12 bytes C #pragma pack(4) 緩衝區
func UnmarshalFilterAddOut(b []byte) (FilterAddOut, error) {
	if len(b) < 12 {
		return FilterAddOut{}, fmt.Errorf("USBSUP_FLTADDOUT 緩衝區長度不足: %d", len(b))
	}
	return FilterAddOut{
		ID: binary.LittleEndian.Uint64(b[0:8]),
		RC: int32(binary.LittleEndian.Uint32(b[8:12])),
	}, nil
}

// MonitorClient 封裝對 VBoxUSBMon.sys 的控制呼叫
type MonitorClient struct {
	dev winapi.Device
}

// NewMonitorClient 建立 VBoxUSBMon 控制端
func NewMonitorClient(dev winapi.Device) *MonitorClient {
	return &MonitorClient{dev: dev}
}

// GetVersion 查詢 VBoxUSBMon 驅動介面版本
func (m *MonitorClient) GetVersion() (Version, error) {
	var out [8]byte
	n, err := m.dev.IoControl(IoctlFltGetVersion, nil, out[:])
	if err != nil {
		return Version{}, err
	}
	if n < 8 {
		return Version{}, fmt.Errorf("GetVersion 回傳長度不足: %d", n)
	}
	return Version{
		Major: binary.LittleEndian.Uint32(out[0:4]),
		Minor: binary.LittleEndian.Uint32(out[4:8]),
	}, nil
}

// GetNumDevices 取得目前監控到的 USB 裝置數量
func (m *MonitorClient) GetNumDevices() (uint32, error) {
	var out [4]byte
	n, err := m.dev.IoControl(IoctlFltGetNumDevices, nil, out[:])
	if err != nil {
		return 0, err
	}
	if n < 4 {
		return 0, fmt.Errorf("GetNumDevices 回傳長度不足: %d", n)
	}
	return binary.LittleEndian.Uint32(out[:4]), nil
}

// RunFilters 通知 VBoxUSBMon 立即套用已註冊的接管過濾規則
func (m *MonitorClient) RunFilters() error {
	_, err := m.dev.IoControl(IoctlFltRunFilters, nil, nil)
	return err
}

// CaptureDevice 依 VID/PID/Revision 請求接管特定實體 USB 裝置
func (m *MonitorClient) CaptureDevice(t CaptureTarget) error {
	in := make([]byte, unsafe.Sizeof(t))
	binary.LittleEndian.PutUint16(in[0:2], t.VendorID)
	binary.LittleEndian.PutUint16(in[2:4], t.ProductID)
	binary.LittleEndian.PutUint16(in[4:6], t.Revision)
	_, err := m.dev.IoControl(IoctlFltCaptureDevice, in, nil)
	return err
}

// ReleaseDevice 依 VID/PID/Revision 請求釋放特定實體 USB 裝置
func (m *MonitorClient) ReleaseDevice(t CaptureTarget) error {
	in := make([]byte, unsafe.Sizeof(t))
	binary.LittleEndian.PutUint16(in[0:2], t.VendorID)
	binary.LittleEndian.PutUint16(in[2:4], t.ProductID)
	binary.LittleEndian.PutUint16(in[4:6], t.Revision)
	_, err := m.dev.IoControl(IoctlFltReleaseDevice, in, nil)
	return err
}
