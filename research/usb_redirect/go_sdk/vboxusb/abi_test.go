package vboxusb

import (
	"testing"
	"unsafe"
)

// TestIOCTLCodes 驗證所有 VBoxUSBMon 與 VBoxUSB 控制碼均透過完整 CTL_CODE 計算，而非裸 Function Number
func TestIOCTLCodes(t *testing.T) {
	cases := []struct {
		name string
		code uint32
		want uint32
	}{
		{"SUPUSBFLT_IOCTL_GET_NUM_DEVICES", IoctlFltGetNumDevices, 0x00229808},
		{"SUPUSBFLT_IOCTL_USB_CHANGE", IoctlFltUSBChange, 0x00229810},
		{"SUPUSBFLT_IOCTL_DISABLE_CAPTURE", IoctlFltDisableCapture, 0x00229814},
		{"SUPUSBFLT_IOCTL_ENABLE_CAPTURE", IoctlFltEnableCapture, 0x00229818},
		{"SUPUSBFLT_IOCTL_IGNORE_DEVICE", IoctlFltIgnoreDevice, 0x0022983C},
		{"SUPUSBFLT_IOCTL_GET_VERSION", IoctlFltGetVersion, 0x00229840},
		{"SUPUSBFLT_IOCTL_ADD_FILTER", IoctlFltAddFilter, 0x00229844},
		{"SUPUSBFLT_IOCTL_REMOVE_FILTER", IoctlFltRemoveFilter, 0x00229848},
		{"SUPUSBFLT_IOCTL_CAPTURE_DEVICE", IoctlFltCaptureDevice, 0x0022984C},
		{"SUPUSBFLT_IOCTL_RELEASE_DEVICE", IoctlFltReleaseDevice, 0x00229850},
		{"SUPUSBFLT_IOCTL_RUN_FILTERS", IoctlFltRunFilters, 0x00229854},
		{"SUPUSBFLT_IOCTL_GET_DEVICE", IoctlFltGetDevice, 0x0022985C},
		{"SUPUSB_IOCTL_TEST", IoctlDevTest, 0x00229804},
		{"SUPUSB_IOCTL_GET_DEVICE", IoctlDevGetDevice, 0x0022980C},
		{"SUPUSB_IOCTL_SEND_URB", IoctlDevSendURB, 0x0022981C},
		{"SUPUSB_IOCTL_USB_RESET", IoctlDevUSBReset, 0x00229820},
		{"SUPUSB_IOCTL_USB_SELECT_INTERFACE", IoctlDevSelectInterface, 0x00229824},
		{"SUPUSB_IOCTL_USB_SET_CONFIG", IoctlDevSetConfig, 0x00229828},
		{"SUPUSB_IOCTL_USB_CLAIM_DEVICE", IoctlDevClaimDevice, 0x0022982C},
		{"SUPUSB_IOCTL_USB_RELEASE_DEVICE", IoctlDevReleaseDevice, 0x00229830},
		{"SUPUSB_IOCTL_IS_OPERATIONAL", IoctlDevIsOperational, 0x00229834},
		{"SUPUSB_IOCTL_USB_CLEAR_ENDPOINT", IoctlDevClearEndpoint, 0x00229838},
		{"SUPUSB_IOCTL_GET_VERSION", IoctlDevGetVersion, 0x0022983C},
		{"SUPUSB_IOCTL_USB_ABORT_ENDPOINT", IoctlDevAbortEndpoint, 0x00229840},
	}

	for _, tc := range cases {
		if tc.code != tc.want {
			t.Errorf("%s: got 0x%08X, want 0x%08X", tc.name, tc.code, tc.want)
		}
	}
}

// TestURBPack4ABI 驗證 USBSUP_URB 在 #pragma pack(4) 下的 104 bytes 精確佈局與往返解析
func TestURBPack4ABI(t *testing.T) {
	if unsafe.Sizeof(IsoPacket{}) != 8 {
		t.Fatalf("USBSUP_ISOCPKT size mismatch: got %d, want 8", unsafe.Sizeof(IsoPacket{}))
	}
	if unsafe.Sizeof(CaptureTarget{}) != 6 {
		t.Fatalf("USBSUP_CAPTURE size mismatch: got %d, want 6", unsafe.Sizeof(CaptureTarget{}))
	}
	if unsafe.Sizeof(GetDev{}) != 8 || unsafe.Offsetof(GetDev{}.Device) != 0 {
		t.Fatalf("USBSUP_GETDEV mismatch: size=%d", unsafe.Sizeof(GetDev{}))
	}
	if unsafe.Sizeof(GetDevMon{}) != 4 || unsafe.Offsetof(GetDevMon{}.State) != 0 {
		t.Fatalf("USBSUP_GETDEV_MON mismatch: size=%d", unsafe.Sizeof(GetDevMon{}))
	}
	if unsafe.Sizeof(USBChange{}) != 8 || unsafe.Offsetof(USBChange{}.USBStateChange) != 4 {
		t.Fatalf("USBSUP_USB_CHANGE mismatch: size=%d", unsafe.Sizeof(USBChange{}))
	}
	if unsafe.Sizeof(DevID{}) != 520 || unsafe.Offsetof(DevID{}.DrvKeyName) != 8 {
		t.Fatalf("USBSUP_DEVID mismatch: size=%d, off=%d", unsafe.Sizeof(DevID{}), unsafe.Offsetof(DevID{}.DrvKeyName))
	}
	var flt USBFilter
	if unsafe.Sizeof(flt) != USBFilterSize || unsafe.Offsetof(flt.Fields) != 8 || unsafe.Sizeof(flt.Fields) != 44 ||
		unsafe.Offsetof(flt.OffCurEnd) != 52 || unsafe.Offsetof(flt.StrTab) != 56 {
		t.Fatalf("USBFILTER mismatch: size=%d, fields=%d, offCurEnd=%d, strTab=%d",
			unsafe.Sizeof(flt), unsafe.Offsetof(flt.Fields), unsafe.Offsetof(flt.OffCurEnd), unsafe.Offsetof(flt.StrTab))
	}
	if unsafe.Sizeof(SetConfig{}) != 1 || unsafe.Sizeof(SelectInterface{}) != 2 || unsafe.Sizeof(ClaimDevice{}) != 2 {
		t.Fatalf("VBoxUSB control struct size mismatch")
	}

	in := URB{
		Type:       TransferTypeBulk,
		Endpoint:   2,
		Dir:        DirectionIn,
		Flags:      FlagShortOK,
		Error:      XferOK,
		Len:        512,
		BufPtr:     0x1122334455667788,
		NumIsoPkts: 1,
	}
	in.IsoPkts[0] = IsoPacket{CB: 64, Offset: 0, Stat: XferOK}

	packed := in.Pack()
	if len(packed) != 104 {
		t.Fatalf("USBSUP_URB packed size mismatch: got %d, want 104", len(packed))
	}

	out, err := UnpackURB(packed[:])
	if err != nil {
		t.Fatalf("UnpackURB failed: %v", err)
	}
	if out != in {
		t.Fatalf("URB round-trip mismatch: got %+v, want %+v", out, in)
	}
}
