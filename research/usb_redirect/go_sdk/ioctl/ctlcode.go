// Package ioctl 提供 Windows 核心驅動 IOCTL 控制碼的完整 CTL_CODE 計算工具。
package ioctl

// Windows 裝置類型常數
const (
	FileDeviceUnknown uint32 = 0x00000022
)

// Windows IOCTL 傳輸緩衝方式 (Method)
const (
	MethodBuffered  uint32 = 0
	MethodInDirect  uint32 = 1
	MethodOutDirect uint32 = 2
	MethodNeither   uint32 = 3
)

// Windows IOCTL 存取權限 (Access)
const (
	FileAnyAccess   uint32 = 0
	FileReadAccess  uint32 = 0x0001
	FileWriteAccess uint32 = 0x0002
	FileReadData    uint32 = 0x0001
	FileWriteData   uint32 = 0x0002
)

// CtlCode 依照 Windows WDK 巨集定義計算完整 32 位元 IOCTL 控制碼：
// ((DeviceType) << 16) | ((Access) << 14) | ((Function) << 2) | (Method)
func CtlCode(deviceType, function, method, access uint32) uint32 {
	return (deviceType << 16) | (access << 14) | (function << 2) | method
}
