// Package usbdesc 獨立實作 USB 2.0/3.x 標準 Descriptor（Device / Configuration / Interface / Endpoint）二進位解析。
package usbdesc

import (
	"encoding/binary"
	"fmt"
)

const (
	TypeDevice        uint8 = 0x01
	TypeConfiguration uint8 = 0x02
	TypeInterface     uint8 = 0x04
	TypeEndpoint      uint8 = 0x05
)

// DeviceDescriptor 對應標準 18 bytes USB Device Descriptor
type DeviceDescriptor struct {
	Length            uint8
	DescriptorType    uint8
	BcdUSB            uint16
	DeviceClass       uint8
	DeviceSubClass    uint8
	DeviceProtocol    uint8
	MaxPacketSize0    uint8
	VendorID          uint16
	ProductID         uint16
	BcdDevice         uint16
	ManufacturerIdx   uint8
	ProductIdx        uint8
	SerialNumberIdx   uint8
	NumConfigurations uint8
}

// ParseDeviceDescriptor 解析 18 bytes Device Descriptor
func ParseDeviceDescriptor(b []byte) (DeviceDescriptor, error) {
	if len(b) < 18 {
		return DeviceDescriptor{}, fmt.Errorf("DeviceDescriptor 長度不足: %d", len(b))
	}
	if b[0] < 18 || b[1] != TypeDevice {
		return DeviceDescriptor{}, fmt.Errorf("無效的 DeviceDescriptor 表頭: len=%d, type=0x%02X", b[0], b[1])
	}
	return DeviceDescriptor{
		Length:            b[0],
		DescriptorType:    b[1],
		BcdUSB:            binary.LittleEndian.Uint16(b[2:4]),
		DeviceClass:       b[4],
		DeviceSubClass:    b[5],
		DeviceProtocol:    b[6],
		MaxPacketSize0:    b[7],
		VendorID:          binary.LittleEndian.Uint16(b[8:10]),
		ProductID:         binary.LittleEndian.Uint16(b[10:12]),
		BcdDevice:         binary.LittleEndian.Uint16(b[12:14]),
		ManufacturerIdx:   b[14],
		ProductIdx:        b[15],
		SerialNumberIdx:   b[16],
		NumConfigurations: b[17],
	}, nil
}

// EndpointDescriptor 對應標準 7 bytes USB Endpoint Descriptor
type EndpointDescriptor struct {
	EndpointAddress uint8
	Attributes      uint8
	MaxPacketSize   uint16
	Interval        uint8
}

// InterfaceDescriptor 對應標準 9 bytes USB Interface Descriptor 與其底下的 Endpoint 清單
type InterfaceDescriptor struct {
	InterfaceNumber   uint8
	AlternateSetting  uint8
	NumEndpoints      uint8
	InterfaceClass    uint8
	InterfaceSubClass uint8
	InterfaceProtocol uint8
	InterfaceIdx      uint8
	Endpoints         []EndpointDescriptor
}

// ConfigurationDescriptor 對應標準 9 bytes USB Configuration Descriptor 及其所有介面樹
type ConfigurationDescriptor struct {
	TotalLength        uint16
	NumInterfaces      uint8
	ConfigurationValue uint8
	ConfigurationIdx   uint8
	Attributes         uint8
	MaxPower           uint8
	Interfaces         []InterfaceDescriptor
}

// ParseConfigurationTree 解析完整的 Configuration Descriptor 位元組流，包含其後所有 Interface 與 Endpoint 描述符
func ParseConfigurationTree(b []byte) (ConfigurationDescriptor, error) {
	if len(b) < 9 || b[0] < 9 || b[1] != TypeConfiguration {
		return ConfigurationDescriptor{}, fmt.Errorf("無效的 ConfigurationDescriptor")
	}
	cfg := ConfigurationDescriptor{
		TotalLength:        binary.LittleEndian.Uint16(b[2:4]),
		NumInterfaces:      b[4],
		ConfigurationValue: b[5],
		ConfigurationIdx:   b[6],
		Attributes:         b[7],
		MaxPower:           b[8],
	}
	limit := int(cfg.TotalLength)
	if limit < int(b[0]) {
		return ConfigurationDescriptor{}, fmt.Errorf("Configuration TotalLength (%d) 小於表頭長度 (%d)", limit, b[0])
	}
	if limit > len(b) {
		return ConfigurationDescriptor{}, fmt.Errorf("Configuration TotalLength (%d) 超過緩衝區長度 (%d)", limit, len(b))
	}

	off := int(b[0])
	for off < limit {
		if off+2 > limit {
			return ConfigurationDescriptor{}, fmt.Errorf("描述符偏移 %d 發生截斷（剩餘 %d bytes）", off, limit-off)
		}
		dLen := int(b[off])
		dType := b[off+1]
		if dLen < 2 || off+dLen > limit {
			return ConfigurationDescriptor{}, fmt.Errorf("描述符偏移 %d 長度異常: %d", off, dLen)
		}
		switch dType {
		case TypeInterface:
			if dLen < 9 {
				return ConfigurationDescriptor{}, fmt.Errorf("InterfaceDescriptor 長度不足: %d", dLen)
			}
			cfg.Interfaces = append(cfg.Interfaces, InterfaceDescriptor{
				InterfaceNumber:   b[off+2],
				AlternateSetting:  b[off+3],
				NumEndpoints:      b[off+4],
				InterfaceClass:    b[off+5],
				InterfaceSubClass: b[off+6],
				InterfaceProtocol: b[off+7],
				InterfaceIdx:      b[off+8],
			})
		case TypeEndpoint:
			if dLen < 7 {
				return ConfigurationDescriptor{}, fmt.Errorf("EndpointDescriptor 長度不足: %d", dLen)
			}
			if len(cfg.Interfaces) == 0 {
				return ConfigurationDescriptor{}, fmt.Errorf("偏移 %d 出現無所屬 Interface 的孤立 EndpointDescriptor", off)
			}
			last := &cfg.Interfaces[len(cfg.Interfaces)-1]
			last.Endpoints = append(last.Endpoints, EndpointDescriptor{
				EndpointAddress: b[off+2],
				Attributes:      b[off+3],
				MaxPacketSize:   binary.LittleEndian.Uint16(b[off+4 : off+6]),
				Interval:        b[off+6],
			})
		}
		off += dLen
	}

	if off != limit {
		return ConfigurationDescriptor{}, fmt.Errorf("描述符總長度不一致: 解析偏移 %d != TotalLength %d", off, limit)
	}
	if len(cfg.Interfaces) < int(cfg.NumInterfaces) {
		return ConfigurationDescriptor{}, fmt.Errorf("Interface 數量不足: 實得 %d < 宣告 NumInterfaces %d", len(cfg.Interfaces), cfg.NumInterfaces)
	}
	for _, iface := range cfg.Interfaces {
		if len(iface.Endpoints) != int(iface.NumEndpoints) {
			return ConfigurationDescriptor{}, fmt.Errorf("Interface %d (Alt %d) Endpoint 數量不符: 實得 %d != 宣告 %d",
				iface.InterfaceNumber, iface.AlternateSetting, len(iface.Endpoints), iface.NumEndpoints)
		}
	}
	return cfg, nil
}
