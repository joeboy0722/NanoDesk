package usbipude

import (
	"testing"
	"unsafe"
)

// TestUDEABIAndIOCTL 驗證 usbip2_ude 的結構體大小、欄位偏移與 CTL_CODE 計算
func TestUDEABIAndIOCTL(t *testing.T) {
	if IoctlPluginHardware != 0x0022E000 {
		t.Fatalf("IoctlPluginHardware mismatch: got 0x%08X", IoctlPluginHardware)
	}
	if IoctlPlugoutHardware != 0x0022E004 {
		t.Fatalf("IoctlPlugoutHardware mismatch: got 0x%08X", IoctlPlugoutHardware)
	}
	if IoctlGetImportedDevices != 0x0022E008 {
		t.Fatalf("IoctlGetImportedDevices mismatch: got 0x%08X", IoctlGetImportedDevices)
	}
	if IoctlSetPersistent != 0x0022E00C {
		t.Fatalf("IoctlSetPersistent mismatch: got 0x%08X", IoctlSetPersistent)
	}
	if IoctlGetPersistent != 0x0022E010 {
		t.Fatalf("IoctlGetPersistent mismatch: got 0x%08X", IoctlGetPersistent)
	}
	if IoctlStopAttachAttempts != 0x0022E014 {
		t.Fatalf("IoctlStopAttachAttempts mismatch: got 0x%08X", IoctlStopAttachAttempts)
	}
	if IoctlPluginHardwareOnce != 0x0022E018 {
		t.Fatalf("IoctlPluginHardwareOnce mismatch: got 0x%08X", IoctlPluginHardwareOnce)
	}

	var ph PluginHardware
	if got := unsafe.Sizeof(ph); got != 1124 {
		t.Fatalf("PluginHardware size mismatch: got %d, want 1124", got)
	}
	if off := unsafe.Offsetof(ph.BusID); off != 12 {
		t.Fatalf("PluginHardware.BusID offset mismatch: got %d, want 12", off)
	}
	if off := unsafe.Offsetof(ph.Host); off != 76 {
		t.Fatalf("PluginHardware.Host offset mismatch: got %d, want 76", off)
	}
	if off := unsafe.Offsetof(ph.Serial); off != 1104 {
		t.Fatalf("PluginHardware.Serial offset mismatch: got %d, want 1104", off)
	}
	if off := unsafe.Offsetof(ph.WSKEvents); off != 1120 {
		t.Fatalf("PluginHardware.WSKEvents offset mismatch: got %d, want 1120", off)
	}

	var id ImportedDevice
	if got := unsafe.Sizeof(id); got != 1132 {
		t.Fatalf("ImportedDevice size mismatch: got %d, want 1132", got)
	}
	if off := unsafe.Offsetof(id.DevID); off != 1100 {
		t.Fatalf("ImportedDevice.DevID offset mismatch: got %d, want 1100", off)
	}
	if off := unsafe.Offsetof(id.WSKEvents); off != 1129 {
		t.Fatalf("ImportedDevice.WSKEvents offset mismatch: got %d, want 1129", off)
	}

	var po PlugoutHardware
	if got := unsafe.Sizeof(po); got != 8 {
		t.Fatalf("PlugoutHardware size mismatch: got %d, want 8", got)
	}

	var sa StopAttachAttempts
	if got := unsafe.Sizeof(sa); got != 1108 || unsafe.Offsetof(sa.BusID) != 12 ||
		unsafe.Offsetof(sa.Host) != 76 || unsafe.Offsetof(sa.Count) != 1104 {
		t.Fatalf("StopAttachAttempts mismatch: size=%d, busid=%d, host=%d, count=%d",
			got, unsafe.Offsetof(sa.BusID), unsafe.Offsetof(sa.Host), unsafe.Offsetof(sa.Count))
	}
}
