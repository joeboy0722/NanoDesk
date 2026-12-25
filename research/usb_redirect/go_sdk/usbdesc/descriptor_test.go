package usbdesc

import "testing"

func TestParseDeviceAndConfiguration(t *testing.T) {
	// 模擬標準 USB 2.0 隨身碟 Device Descriptor (VID=0x0951, PID=0x1666)
	devRaw := []byte{
		18, TypeDevice, 0x00, 0x02, 0x00, 0x00, 0x00, 64,
		0x51, 0x09, 0x66, 0x16, 0x00, 0x01, 1, 2, 3, 1,
	}
	dev, err := ParseDeviceDescriptor(devRaw)
	if err != nil {
		t.Fatalf("ParseDeviceDescriptor failed: %v", err)
	}
	if dev.VendorID != 0x0951 || dev.ProductID != 0x1666 || dev.BcdUSB != 0x0200 {
		t.Fatalf("unexpected DeviceDescriptor: %+v", dev)
	}

	// 模擬 Mass Storage Configuration (9 + 9 + 7 + 7 = 32 bytes)
	cfgRaw := []byte{
		9, TypeConfiguration, 32, 0, 1, 1, 0, 0x80, 100,
		9, TypeInterface, 0, 0, 2, 0x08, 0x06, 0x50, 0,
		7, TypeEndpoint, 0x81, 0x02, 0x00, 0x02, 0,
		7, TypeEndpoint, 0x02, 0x02, 0x00, 0x02, 0,
	}
	cfg, err := ParseConfigurationTree(cfgRaw)
	if err != nil {
		t.Fatalf("ParseConfigurationTree failed: %v", err)
	}
	if len(cfg.Interfaces) != 1 || len(cfg.Interfaces[0].Endpoints) != 2 {
		t.Fatalf("unexpected configuration tree: %+v", cfg)
	}
	if cfg.Interfaces[0].InterfaceClass != 0x08 || cfg.Interfaces[0].Endpoints[0].MaxPacketSize != 512 {
		t.Fatalf("unexpected interface/endpoint values: %+v", cfg.Interfaces[0])
	}
}

func TestParseDescriptorMalformedInputs(t *testing.T) {
	// 1. 截斷的 Device Descriptor
	if _, err := ParseDeviceDescriptor([]byte{18, TypeDevice, 0x00}); err == nil {
		t.Fatal("expected error for truncated device descriptor")
	}

	// 2. TotalLength 小於表頭長度
	if _, err := ParseConfigurationTree([]byte{9, TypeConfiguration, 5, 0, 1, 1, 0, 0x80, 100}); err == nil {
		t.Fatal("expected error for TotalLength < header length")
	}

	// 3. 孤立 EndpointDescriptor（無前置 InterfaceDescriptor）
	orphanEP := []byte{
		9, TypeConfiguration, 16, 0, 0, 1, 0, 0x80, 100,
		7, TypeEndpoint, 0x81, 0x02, 0x00, 0x02, 0,
	}
	if _, err := ParseConfigurationTree(orphanEP); err == nil {
		t.Fatal("expected error for orphan endpoint descriptor")
	}

	// 4. Endpoint 數量與 Interface.NumEndpoints 不一致
	epMismatch := []byte{
		9, TypeConfiguration, 25, 0, 1, 1, 0, 0x80, 100,
		9, TypeInterface, 0, 0, 2, 0x08, 0x06, 0x50, 0, // 宣告 2 個 endpoint，實際只有 1 個
		7, TypeEndpoint, 0x81, 0x02, 0x00, 0x02, 0,
	}
	if _, err := ParseConfigurationTree(epMismatch); err == nil {
		t.Fatal("expected error for endpoint count mismatch")
	}

	// 5. 截斷 1 byte 殘留
	trailingByte := []byte{
		9, TypeConfiguration, 10, 0, 0, 1, 0, 0x80, 100,
		0xFF,
	}
	if _, err := ParseConfigurationTree(trailingByte); err == nil {
		t.Fatal("expected error for trailing truncated byte")
	}
}

func FuzzParseDeviceDescriptor(f *testing.F) {
	f.Add([]byte{18, TypeDevice, 0x00, 0x02, 0x00, 0x00, 0x00, 64, 0x51, 0x09, 0x66, 0x16, 0x00, 0x01, 1, 2, 3, 1})
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = ParseDeviceDescriptor(data)
	})
}

func FuzzParseConfigurationTree(f *testing.F) {
	f.Add([]byte{
		9, TypeConfiguration, 32, 0, 1, 1, 0, 0x80, 100,
		9, TypeInterface, 0, 0, 2, 0x08, 0x06, 0x50, 0,
		7, TypeEndpoint, 0x81, 0x02, 0x00, 0x02, 0,
		7, TypeEndpoint, 0x02, 0x02, 0x00, 0x02, 0,
	})
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = ParseConfigurationTree(data)
	})
}
