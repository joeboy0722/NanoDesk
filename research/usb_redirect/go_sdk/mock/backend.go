// Package mock 提供離線模擬 Core Driver Backend，用於在未安裝核心驅動的情況下驗證 SDK 控制流程。
package mock

import (
	"encoding/binary"
	"fmt"
	"unsafe"

	"nanodesk-usb-redirect-sdk/usbipude"
	"nanodesk-usb-redirect-sdk/vboxusb"
)

// CaptureDeviceBackend 模擬 VBoxUSBMon + VBoxUSB 核心驅動的 IOCTL 回應
type CaptureDeviceBackend struct {
	CapturedVID   uint16
	CapturedPID   uint16
	ConfigVal     uint8
	LastURB       vboxusb.URB
	LastPayload   []byte
	MockInData    []byte
	ExpectedBuf   []byte // 若設定，mock 將直接寫入此 slice 以模擬核心 DMA/Copy
}

// IoControl 實作 winapi.Device 介面
func (b *CaptureDeviceBackend) IoControl(code uint32, inBuf []byte, outBuf []byte) (uint32, error) {
	switch code {
	case vboxusb.IoctlFltGetVersion:
		binary.LittleEndian.PutUint32(outBuf[0:4], vboxusb.USBMonMajorVersion)
		binary.LittleEndian.PutUint32(outBuf[4:8], vboxusb.USBMonMinorVersion)
		return 8, nil
	case vboxusb.IoctlFltCaptureDevice:
		b.CapturedVID = binary.LittleEndian.Uint16(inBuf[0:2])
		b.CapturedPID = binary.LittleEndian.Uint16(inBuf[2:4])
		return 0, nil
	case vboxusb.IoctlFltReleaseDevice:
		b.CapturedVID, b.CapturedPID = 0, 0
		return 0, nil
	case vboxusb.IoctlFltRunFilters:
		return 0, nil
	case vboxusb.IoctlDevSetConfig:
		b.ConfigVal = inBuf[0]
		return 0, nil
	case vboxusb.IoctlDevSendURB:
		u, err := vboxusb.UnpackURB(inBuf)
		if err != nil {
			return 0, err
		}
		b.LastURB = u
		if u.BufPtr != 0 && u.Len > 0 && len(b.ExpectedBuf) > 0 {
			if u.Dir == vboxusb.DirectionIn && len(b.MockInData) > 0 {
				n := copy(b.ExpectedBuf, b.MockInData)
				u.Len = uint64(n)
			} else {
				b.LastPayload = append([]byte(nil), b.ExpectedBuf...)
			}
		}
		u.Error = vboxusb.XferOK
		packed := u.Pack()
		copy(outBuf, packed[:])
		return uint32(len(packed)), nil
	default:
		return 0, fmt.Errorf("未模擬的 Capture IOCTL: 0x%08X", code)
	}
}

func (b *CaptureDeviceBackend) Close() error { return nil }

// UDEBackend 模擬 usbip2_ude.sys 的 IOCTL 回應
type UDEBackend struct {
	AttachedHost    string
	AttachedService string
	AttachedBusID   string
	NextPort        int32
}

// IoControl 實作 winapi.Device 介面
func (u *UDEBackend) IoControl(code uint32, inBuf []byte, outBuf []byte) (uint32, error) {
	switch code {
	case usbipude.IoctlPluginHardwareOnce:
		req := (*usbipude.PluginHardware)(unsafe.Pointer(&inBuf[0]))
		u.AttachedHost = usbipude.ReadCString(req.Host[:])
		u.AttachedService = usbipude.ReadCString(req.Service[:])
		u.AttachedBusID = usbipude.ReadCString(req.BusID[:])
		if u.NextPort == 0 {
			u.NextPort = 1
		}
		resp := *req
		resp.Port = u.NextPort
		resp.LocationHash = 0x12345678
		rawResp := unsafe.Slice((*byte)(unsafe.Pointer(&resp)), unsafe.Sizeof(resp))
		copy(outBuf, rawResp)
		return uint32(len(rawResp)), nil
	case usbipude.IoctlPlugoutHardware:
		u.AttachedHost, u.AttachedService, u.AttachedBusID = "", "", ""
		return 0, nil
	default:
		return 0, fmt.Errorf("未模擬的 UDE IOCTL: 0x%08X", code)
	}
}

func (u *UDEBackend) Close() error { return nil }
