package mock

import (
	"testing"
	"unsafe"

	"nanodesk-usb-redirect-sdk/usbdesc"
	"nanodesk-usb-redirect-sdk/usbipude"
	"nanodesk-usb-redirect-sdk/vboxusb"
)

func TestEndToEndMockControlFlow(t *testing.T) {
	// 1. 測試 Capture 端控制流程與指標生命週期
	buf := make([]byte, 18)
	capDev := &CaptureDeviceBackend{
		MockInData:  []byte{18, usbdesc.TypeDevice, 0x00, 0x02, 0x00, 0x00, 0x00, 64, 0x51, 0x09, 0x66, 0x16, 0x00, 0x01, 1, 2, 3, 1},
		ExpectedBuf: buf,
	}
	mon := vboxusb.NewMonitorClient(capDev)
	ver, err := mon.GetVersion()
	if err != nil || ver.Major != 5 || ver.Minor != 0 {
		t.Fatalf("Monitor GetVersion failed: ver=%+v err=%v", ver, err)
	}
	if err := mon.CaptureDevice(vboxusb.CaptureTarget{VendorID: 0x0951, ProductID: 0x1666}); err != nil {
		t.Fatalf("CaptureDevice failed: %v", err)
	}
	if err := mon.RunFilters(); err != nil {
		t.Fatalf("RunFilters failed: %v", err)
	}

	devClient := vboxusb.NewDeviceClient(capDev)
	if err := devClient.SetConfiguration(1); err != nil {
		t.Fatalf("SetConfiguration failed: %v", err)
	}
	resURB, err := devClient.SendURB(vboxusb.URB{
		Type:     vboxusb.TransferTypeCtrl,
		Endpoint: 0,
		Dir:      vboxusb.DirectionIn,
		Len:      18,
	}, buf)
	if err != nil || resURB.Error != vboxusb.XferOK {
		t.Fatalf("SendURB failed: urb=%+v err=%v", resURB, err)
	}
	wantPtr := uint64(uintptr(unsafe.Pointer(&buf[0])))
	if capDev.LastURB.BufPtr != wantPtr {
		t.Fatalf("pinned BufPtr mismatch: got 0x%X, want 0x%X", capDev.LastURB.BufPtr, wantPtr)
	}
	desc, err := usbdesc.ParseDeviceDescriptor(buf)
	if err != nil || desc.VendorID != 0x0951 || desc.ProductID != 0x1666 {
		t.Fatalf("ParseDeviceDescriptor failed: desc=%+v err=%v", desc, err)
	}

	// 2. 測試 Emulation 端 UDE 掛載與卸載流程
	udeDev := &UDEBackend{}
	vhci := usbipude.NewVHCIClient(udeDev)
	port, locHash, err := vhci.PluginOnce("127.0.0.1", "32400", "1-1", "", false)
	if err != nil || port != 1 || locHash == 0 {
		t.Fatalf("PluginOnce failed: port=%d hash=0x%X err=%v", port, locHash, err)
	}
	if udeDev.AttachedHost != "127.0.0.1" || udeDev.AttachedBusID != "1-1" {
		t.Fatalf("unexpected attached target: %+v", udeDev)
	}
	if err := vhci.Plugout(port); err != nil {
		t.Fatalf("Plugout failed: %v", err)
	}
	if udeDev.AttachedHost != "" {
		t.Fatalf("Plugout did not clear target")
	}
}
