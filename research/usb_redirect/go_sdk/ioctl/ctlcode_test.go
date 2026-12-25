package ioctl

import "testing"

// TestCtlCode 驗證 CTL_CODE 計算結果是否完全符合 Windows WDK 位元配置
func TestCtlCode(t *testing.T) {
	// VBoxUSBMon SUPUSBFLT_IOCTL_GET_VERSION:
	// CTL_CODE(0x22, 0x610, METHOD_BUFFERED(0), FILE_WRITE_ACCESS(2))
	// = (0x22 << 16) | (2 << 14) | (0x610 << 2) | 0 = 0x00229840
	gotVBox := CtlCode(FileDeviceUnknown, 0x610, MethodBuffered, FileWriteAccess)
	if gotVBox != 0x00229840 {
		t.Fatalf("VBox GET_VERSION mismatch: got 0x%08X, want 0x00229840", gotVBox)
	}

	// usbip2_ude PLUGIN_HARDWARE:
	// CTL_CODE(0x22, 0x800, METHOD_BUFFERED(0), FILE_READ_DATA|FILE_WRITE_DATA(3))
	// = (0x22 << 16) | (3 << 14) | (0x800 << 2) | 0 = 0x0022E000
	gotUde := CtlCode(FileDeviceUnknown, 0x800, MethodBuffered, FileReadData|FileWriteData)
	if gotUde != 0x0022E000 {
		t.Fatalf("UDE PLUGIN_HARDWARE mismatch: got 0x%08X, want 0x0022E000", gotUde)
	}
}
