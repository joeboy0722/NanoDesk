// Package usbipude 實作 usbip-win2 (usbip2_ude.sys) 的使用者態 IOCTL 與 ABI 介面。
package usbipude

import (
	"bytes"
	"fmt"
	"unsafe"

	"nanodesk-usb-redirect-sdk/ioctl"
	"nanodesk-usb-redirect-sdk/winapi"
)

// GUIDDevInterfaceUSBIPVHCI 對應 usbip::vhci::GUID_DEVINTERFACE_USBIP_VHCI:
// {B4030C06-DC5F-4FCC-87EB-E5515A0935C0}
var GUIDDevInterfaceUSBIPVHCI = winapi.GUID{
	Data1: 0xB4030C06,
	Data2: 0xDC5F,
	Data3: 0x4FCC,
	Data4: [8]byte{0x87, 0xEB, 0xE5, 0x51, 0x5A, 0x09, 0x35, 0xC0},
}

const (
	BusIDSize    = 32
	ServiceSize  = 32
	HostSize     = 1025
	SerialBufSz  = 16
	PortAll      = 0
	PortAllClose = -2
)

// usbip2_ude 使用者態 IOCTL 控制碼（METHOD_BUFFERED, FILE_READ_DATA | FILE_WRITE_DATA）
var (
	IoctlPluginHardware           = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x800, ioctl.MethodBuffered, ioctl.FileReadData|ioctl.FileWriteData)
	IoctlPlugoutHardware          = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x801, ioctl.MethodBuffered, ioctl.FileReadData|ioctl.FileWriteData)
	IoctlGetImportedDevices       = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x802, ioctl.MethodBuffered, ioctl.FileReadData|ioctl.FileWriteData)
	IoctlSetPersistent            = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x803, ioctl.MethodBuffered, ioctl.FileReadData|ioctl.FileWriteData)
	IoctlGetPersistent            = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x804, ioctl.MethodBuffered, ioctl.FileReadData|ioctl.FileWriteData)
	IoctlStopAttachAttempts       = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x805, ioctl.MethodBuffered, ioctl.FileReadData|ioctl.FileWriteData)
	IoctlPluginHardwareOnce       = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x806, ioctl.MethodBuffered, ioctl.FileReadData|ioctl.FileWriteData)
	IoctlPlugoutHardwareAndReatt  = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x807, ioctl.MethodBuffered, ioctl.FileReadData|ioctl.FileWriteData)
)

// PluginHardware 對應 usbip::vhci::ioctl::plugin_hardware（經 MSVC x64 官方 Header 驗證為 1124 bytes）
// 因 C++ 繼承 base (4B) 與 imported_device_location (1100B, 含尾部 3B padding)，Serial 位於 offset 1104。
type PluginHardware struct {
	Size         uint32            // IN: sizeof(PluginHardware) = 1124
	Port         int32             // OUT: >= 1
	LocationHash uint32            // OUT
	BusID        [BusIDSize]byte   // IN: UTF-8 null-terminated (offset 12)
	Service      [ServiceSize]byte // IN: TCP port 字串 (offset 44)
	Host         [HostSize]byte    // IN: 主機位址 (offset 76)
	_            [3]byte           // imported_device_location 尾部 4-byte 對齊填充
	Serial       [SerialBufSz]byte // IN: 選填序號 (offset 1104)
	WSKEvents    uint8             // IN: 0=zero_copy, 1=low_latency (offset 1120)
	_            [3]byte           // 結構體尾部 4-byte 對齊填充至 1124
}

// PlugoutHardware 對應 usbip::vhci::ioctl::plugout_hardware (8 bytes)
type PlugoutHardware struct {
	Size uint32
	Port int32
}

// StopAttachAttempts 對應 usbip::vhci::ioctl::stop_attach_attempts（經 MSVC x64 官方 Header 驗證為 1108 bytes）
type StopAttachAttempts struct {
	Size         uint32            // IN: sizeof(StopAttachAttempts) = 1108
	Port         int32             // OUT
	LocationHash uint32            // OUT
	BusID        [BusIDSize]byte   // IN: offset 12
	Service      [ServiceSize]byte // IN: offset 44
	Host         [HostSize]byte    // IN: offset 76
	_            [3]byte           // imported_device_location 尾部對齊填充
	Count        int32             // OUT: offset 1104
}

// ImportedDevice 對應 usbip::vhci::imported_device（Windows x64 自然對齊 1132 bytes）
type ImportedDevice struct {
	Port         int32
	LocationHash uint32
	BusID        [BusIDSize]byte
	Service      [ServiceSize]byte
	Host         [HostSize]byte
	_            [3]byte // 4-byte 對齊填充至 offset 1100
	DevID        uint32
	Speed        int32
	Vendor       uint16
	Product      uint16
	Serial       [SerialBufSz]byte
	ISerial      uint8
	WSKEvents    uint8
	_            [2]byte // 尾部對齊至 1132 bytes
}

// VHCIClient 封裝對 usbip2_ude.sys 虛擬主控制器的控制操作
type VHCIClient struct {
	dev winapi.Device
}

// NewVHCIClient 建立 UDE 控制端
func NewVHCIClient(dev winapi.Device) *VHCIClient {
	return &VHCIClient{dev: dev}
}

func copyCString(dst []byte, s string) error {
	if len(s) >= len(dst) {
		return fmt.Errorf("字串 %q 長度 (%d) 超過目標緩衝區 (%d)", s, len(s), len(dst))
	}
	copy(dst, s)
	dst[len(s)] = 0
	return nil
}

// ReadCString 讀取 null-terminated C 字串
func ReadCString(src []byte) string {
	if idx := bytes.IndexByte(src, 0); idx >= 0 {
		return string(src[:idx])
	}
	return string(src)
}

// PluginOnce 掛載遠端或本機代理之 USB/IP 裝置（單次嘗試，不啟用驅動端自動重連）
func (c *VHCIClient) PluginOnce(host, service, busID, serial string, lowLatency bool) (port int32, locHash uint32, err error) {
	var req PluginHardware
	req.Size = uint32(unsafe.Sizeof(req))
	if err := copyCString(req.Host[:], host); err != nil {
		return 0, 0, err
	}
	if err := copyCString(req.Service[:], service); err != nil {
		return 0, 0, err
	}
	if err := copyCString(req.BusID[:], busID); err != nil {
		return 0, 0, err
	}
	if serial != "" {
		if err := copyCString(req.Serial[:], serial); err != nil {
			return 0, 0, err
		}
	}
	if lowLatency {
		req.WSKEvents = 1
	}

	raw := unsafe.Slice((*byte)(unsafe.Pointer(&req)), unsafe.Sizeof(req))
	out := make([]byte, unsafe.Sizeof(req))
	n, err := c.dev.IoControl(IoctlPluginHardwareOnce, raw, out)
	if err != nil {
		return 0, 0, err
	}
	if n < uint32(unsafe.Sizeof(req)) {
		return 0, 0, fmt.Errorf("PluginOnce 回傳長度不足: %d", n)
	}
	resp := (*PluginHardware)(unsafe.Pointer(&out[0]))
	return resp.Port, resp.LocationHash, nil
}

// Plugout 依指定埠號卸載虛擬 USB 裝置
func (c *VHCIClient) Plugout(port int32) error {
	req := PlugoutHardware{
		Size: uint32(unsafe.Sizeof(PlugoutHardware{})),
		Port: port,
	}
	raw := unsafe.Slice((*byte)(unsafe.Pointer(&req)), unsafe.Sizeof(req))
	_, err := c.dev.IoControl(IoctlPlugoutHardware, raw, nil)
	return err
}
