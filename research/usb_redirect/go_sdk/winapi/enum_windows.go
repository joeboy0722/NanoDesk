//go:build windows

package winapi

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	modSetupAPI                  = syscall.NewLazyDLL("setupapi.dll")
	procSetupDiGetClassDevsW     = modSetupAPI.NewProc("SetupDiGetClassDevsW")
	procSetupDiEnumDeviceIfaces  = modSetupAPI.NewProc("SetupDiEnumDeviceInterfaces")
	procSetupDiGetDeviceIfaceDet = modSetupAPI.NewProc("SetupDiGetDeviceInterfaceDetailW")
	procSetupDiDestroyDevInfo    = modSetupAPI.NewProc("SetupDiDestroyDeviceInfoList")
)

const (
	digcfPresent         = 0x00000002
	digcfDeviceInterface = 0x00000010
	errorNoMoreItems     = syscall.Errno(259)
	errorInsufficientBuf = syscall.Errno(122)
)

// spDeviceInterfaceData 對應 Windows SP_DEVICE_INTERFACE_DATA（64 位元）
type spDeviceInterfaceData struct {
	cbSize             uint32
	interfaceClassGuid GUID
	flags              uint32
	reserved           uintptr
}

// EnumerateDeviceInterfaces 透過 SetupAPI 列舉指定介面 GUID 的所有已啟用裝置路徑
func EnumerateDeviceInterfaces(classGUID GUID) ([]string, error) {
	hDevInfo, _, callErr := procSetupDiGetClassDevsW.Call(
		uintptr(unsafe.Pointer(&classGUID)),
		0,
		0,
		uintptr(digcfPresent|digcfDeviceInterface),
	)
	if hDevInfo == uintptr(syscall.InvalidHandle) {
		return nil, fmt.Errorf("SetupDiGetClassDevsW 失敗: %w", callErr)
	}
	defer procSetupDiDestroyDevInfo.Call(hDevInfo)

	var paths []string
	for index := uint32(0); ; index++ {
		var ifaceData spDeviceInterfaceData
		ifaceData.cbSize = uint32(unsafe.Sizeof(ifaceData))

		ok, _, err := procSetupDiEnumDeviceIfaces.Call(
			hDevInfo,
			0,
			uintptr(unsafe.Pointer(&classGUID)),
			uintptr(index),
			uintptr(unsafe.Pointer(&ifaceData)),
		)
		if ok == 0 {
			if err == errorNoMoreItems {
				break
			}
			return nil, fmt.Errorf("SetupDiEnumDeviceInterfaces[%d] 失敗: %w", index, err)
		}

		// 第一次呼叫取得所需緩衝區位元組數
		var requiredSize uint32
		procSetupDiGetDeviceIfaceDet.Call(
			hDevInfo,
			uintptr(unsafe.Pointer(&ifaceData)),
			0,
			0,
			uintptr(unsafe.Pointer(&requiredSize)),
			0,
		)
		if requiredSize <= 4 {
			continue
		}

		// SP_DEVICE_INTERFACE_DETAIL_DATA_W 在 amd64 上 cbSize 欄位固定為 8
		buf := make([]byte, requiredSize)
		*(*uint32)(unsafe.Pointer(&buf[0])) = 8

		okDet, _, detErr := procSetupDiGetDeviceIfaceDet.Call(
			hDevInfo,
			uintptr(unsafe.Pointer(&ifaceData)),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(requiredSize),
			0,
			0,
		)
		if okDet == 0 {
			return nil, fmt.Errorf("SetupDiGetDeviceInterfaceDetailW[%d] 失敗: %w", index, detErr)
		}

		// DevicePath 位於 offset 4 的 UTF-16LE 字串
		u16Slice := unsafe.Slice((*uint16)(unsafe.Pointer(&buf[4])), (len(buf)-4)/2)
		paths = append(paths, syscall.UTF16ToString(u16Slice))
	}

	return paths, nil
}
