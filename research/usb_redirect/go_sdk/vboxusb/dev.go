package vboxusb

import (
	"encoding/binary"
	"fmt"
	"runtime"
	"unsafe"

	"nanodesk-usb-redirect-sdk/ioctl"
	"nanodesk-usb-redirect-sdk/winapi"
)

// GUIDClassVBoxUSB 對應 VBoxUSB.sys 註冊的裝置介面 GUID:
// {00873fdf-cafe-80ee-aa5e-00c04fb1720b}
var GUIDClassVBoxUSB = winapi.GUID{
	Data1: 0x00873fdf,
	Data2: 0xCAFE,
	Data3: 0x80EE,
	Data4: [8]byte{0xAA, 0x5E, 0x00, 0xC0, 0x4F, 0xB1, 0x72, 0x0B},
}

const (
	USBDrvMajorVersion uint32 = 5
	USBDrvMinorVersion uint32 = 0
)

// VBoxUSB 使用者態 IOCTL 控制碼（皆使用 METHOD_BUFFERED 與 FILE_WRITE_ACCESS）
var (
	IoctlDevTest            = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x601, ioctl.MethodBuffered, ioctl.FileWriteAccess)
	IoctlDevGetDevice       = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x603, ioctl.MethodBuffered, ioctl.FileWriteAccess)
	IoctlDevSendURB         = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x607, ioctl.MethodBuffered, ioctl.FileWriteAccess)
	IoctlDevUSBReset        = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x608, ioctl.MethodBuffered, ioctl.FileWriteAccess)
	IoctlDevSelectInterface = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x609, ioctl.MethodBuffered, ioctl.FileWriteAccess)
	IoctlDevSetConfig       = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x60A, ioctl.MethodBuffered, ioctl.FileWriteAccess)
	IoctlDevClaimDevice     = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x60B, ioctl.MethodBuffered, ioctl.FileWriteAccess)
	IoctlDevReleaseDevice   = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x60C, ioctl.MethodBuffered, ioctl.FileWriteAccess)
	IoctlDevIsOperational   = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x60D, ioctl.MethodBuffered, ioctl.FileWriteAccess)
	IoctlDevClearEndpoint   = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x60E, ioctl.MethodBuffered, ioctl.FileWriteAccess)
	IoctlDevGetVersion      = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x60F, ioctl.MethodBuffered, ioctl.FileWriteAccess)
	IoctlDevAbortEndpoint   = ioctl.CtlCode(ioctl.FileDeviceUnknown, 0x610, ioctl.MethodBuffered, ioctl.FileWriteAccess)
)

// TransferType 對應 USBSUP_TRANSFER_TYPE
type TransferType uint32

const (
	TransferTypeCtrl TransferType = 0
	TransferTypeIsoc TransferType = 1
	TransferTypeBulk TransferType = 2
	TransferTypeIntr TransferType = 3
	TransferTypeMsg  TransferType = 4
)

// Direction 對應 USBSUP_DIRECTION
type Direction uint32

const (
	DirectionSetup Direction = 0
	DirectionIn    Direction = 1
	DirectionOut   Direction = 2
)

// TransferFlags 對應 USBSUP_XFER_FLAG
type TransferFlags uint32

const (
	FlagNone    TransferFlags = 0
	FlagShortOK TransferFlags = 1
)

// TransferError 對應 USBSUP_ERROR
type TransferError uint32

const (
	XferOK       TransferError = 0
	XferStall    TransferError = 1
	XferDNR      TransferError = 2
	XferCRC      TransferError = 3
	XferNAC      TransferError = 4
	XferUnderrun TransferError = 5
	XferOverrun  TransferError = 6
)

// IsoPacket 對應 USBSUP_ISOCPKT (8 bytes)
type IsoPacket struct {
	CB     uint16
	Offset uint16
	Stat   TransferError
}

// URBSizePack4 為 Windows x64 下 #pragma pack(4) 的 USBSUP_URB 確切位元組大小 (104 bytes)
const URBSizePack4 = 104

// URB 對應 USBSUP_URB 邏輯結構；因驅動端採 #pragma pack(4)，傳輸時須使用 Pack/Unpack 序列化為 104 bytes
type URB struct {
	Type       TransferType
	Endpoint   uint32
	Dir        Direction
	Flags      TransferFlags
	Error      TransferError
	Len        uint64
	BufPtr     uint64
	NumIsoPkts uint32
	IsoPkts    [8]IsoPacket
}

// Pack 將 URB 編碼為 Windows x64 #pragma pack(4) 相容的 104 bytes 二進位格式
func (u URB) Pack() [URBSizePack4]byte {
	var b [URBSizePack4]byte
	binary.LittleEndian.PutUint32(b[0:4], uint32(u.Type))
	binary.LittleEndian.PutUint32(b[4:8], u.Endpoint)
	binary.LittleEndian.PutUint32(b[8:12], uint32(u.Dir))
	binary.LittleEndian.PutUint32(b[12:16], uint32(u.Flags))
	binary.LittleEndian.PutUint32(b[16:20], uint32(u.Error))
	// pack(4) 下 size_t (offset 20) 與 void* (offset 28) 不補 8-byte 對齊填充
	binary.LittleEndian.PutUint64(b[20:28], u.Len)
	binary.LittleEndian.PutUint64(b[28:36], u.BufPtr)
	binary.LittleEndian.PutUint32(b[36:40], u.NumIsoPkts)
	for i := 0; i < 8; i++ {
		off := 40 + i*8
		binary.LittleEndian.PutUint16(b[off:off+2], u.IsoPkts[i].CB)
		binary.LittleEndian.PutUint16(b[off+2:off+4], u.IsoPkts[i].Offset)
		binary.LittleEndian.PutUint32(b[off+4:off+8], uint32(u.IsoPkts[i].Stat))
	}
	return b
}

// UnpackURB 從 104 bytes C #pragma pack(4) 緩衝區解碼 URB
func UnpackURB(b []byte) (URB, error) {
	if len(b) < URBSizePack4 {
		return URB{}, fmt.Errorf("USBSUP_URB 緩衝區長度不足: %d", len(b))
	}
	var u URB
	u.Type = TransferType(binary.LittleEndian.Uint32(b[0:4]))
	u.Endpoint = binary.LittleEndian.Uint32(b[4:8])
	u.Dir = Direction(binary.LittleEndian.Uint32(b[8:12]))
	u.Flags = TransferFlags(binary.LittleEndian.Uint32(b[12:16]))
	u.Error = TransferError(binary.LittleEndian.Uint32(b[16:20]))
	u.Len = binary.LittleEndian.Uint64(b[20:28])
	u.BufPtr = binary.LittleEndian.Uint64(b[28:36])
	u.NumIsoPkts = binary.LittleEndian.Uint32(b[36:40])
	for i := 0; i < 8; i++ {
		off := 40 + i*8
		u.IsoPkts[i] = IsoPacket{
			CB:     binary.LittleEndian.Uint16(b[off : off+2]),
			Offset: binary.LittleEndian.Uint16(b[off+2 : off+4]),
			Stat:   TransferError(binary.LittleEndian.Uint32(b[off+4 : off+8])),
		}
	}
	return u, nil
}

// SetConfig 對應 USBSUP_SET_CONFIG (1 byte)
type SetConfig struct {
	ConfigurationValue uint8
}

// SelectInterface 對應 USBSUP_SELECT_INTERFACE (2 bytes)
type SelectInterface struct {
	InterfaceNumber  uint8
	AlternateSetting uint8
}

// ClaimDevice 對應 USBSUP_CLAIMDEV (2 bytes)
type ClaimDevice struct {
	InterfaceNumber uint8
	Claimed         uint8
}

// DeviceClient 封裝對 VBoxUSB.sys 單一接管裝置的控制操作
type DeviceClient struct {
	dev winapi.Device
}

// NewDeviceClient 建立 VBoxUSB 裝置控制端
func NewDeviceClient(dev winapi.Device) *DeviceClient {
	return &DeviceClient{dev: dev}
}

// SendURB 同步傳送 URB 並安全固定 payload 緩衝區指標生命週期，避免 GC 在 DeviceIoControl 期間移動或回收
func (c *DeviceClient) SendURB(u URB, payload []byte) (URB, error) {
	var pinner runtime.Pinner
	defer pinner.Unpin()

	if len(payload) > 0 {
		pinner.Pin(&payload[0])
		u.BufPtr = uint64(uintptr(unsafe.Pointer(&payload[0])))
		if u.Len == 0 {
			u.Len = uint64(len(payload))
		}
	} else {
		u.BufPtr = 0
	}

	raw := u.Pack()
	var out [URBSizePack4]byte
	n, err := c.dev.IoControl(IoctlDevSendURB, raw[:], out[:])
	runtime.KeepAlive(payload)
	if err != nil {
		return URB{}, err
	}
	if n < URBSizePack4 {
		return URB{}, fmt.Errorf("SendURB 回傳長度不足: %d", n)
	}
	return UnpackURB(out[:])
}

// SetConfiguration 設定 USB 裝置的組態編號
func (c *DeviceClient) SetConfiguration(configVal uint8) error {
	in := []byte{configVal}
	_, err := c.dev.IoControl(IoctlDevSetConfig, in, nil)
	return err
}

// SelectInterface 切換 USB Interface 與 Alternate Setting
func (c *DeviceClient) SelectInterface(ifaceNum, altSetting uint8) error {
	in := []byte{ifaceNum, altSetting}
	_, err := c.dev.IoControl(IoctlDevSelectInterface, in, nil)
	return err
}

// ClaimInterface 聲明獨占指定 USB Interface
func (c *DeviceClient) ClaimInterface(ifaceNum uint8) (bool, error) {
	in := [2]byte{ifaceNum, 0}
	var out [2]byte
	n, err := c.dev.IoControl(IoctlDevClaimDevice, in[:], out[:])
	if err != nil {
		return false, err
	}
	if n < 2 {
		return false, fmt.Errorf("ClaimInterface 回傳長度不足: %d", n)
	}
	return out[1] != 0, nil
}
