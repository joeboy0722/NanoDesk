// Package usbipproto 獨立實作 USB/IP v1.1.1 基礎協定表頭編解碼器（Header Codec，Big Endian）。
// 注意範圍：目前僅實作 8-byte OpCommon 與 48-byte USB/IP Header（CMD/RET_SUBMIT、CMD/RET_UNLINK）編解碼；
// 尚未實作完整 USB/IP Protocol Engine（包含 OP_REP_DEVLIST / OP_REP_IMPORT 裝置明細編解碼、
// Isochronous iso_packet_descriptor 陣列處理及 TCP 狀態機與 Unlink 追蹤）。
package usbipproto

import (
	"encoding/binary"
	"fmt"
	"io"
)

const (
	Version uint16 = 0x0111

	OpReqDevList uint16 = 0x8005
	OpRepDevList uint16 = 0x0005
	OpReqImport  uint16 = 0x8003
	OpRepImport  uint16 = 0x0003

	CmdSubmit uint32 = 1
	CmdUnlink uint32 = 2
	RetSubmit uint32 = 3
	RetUnlink uint32 = 4

	DirOut uint32 = 0
	DirIn  uint32 = 1

	HeaderSize = 48
)

// OpCommon 為 OP_REQ_* 與 OP_REP_* 的 8 bytes 共同表頭
type OpCommon struct {
	Version uint16
	Command uint16
	Status  uint32
}

// MarshalOpCommon 編碼 8 bytes OP 表頭
func MarshalOpCommon(op OpCommon) [8]byte {
	var b [8]byte
	binary.BigEndian.PutUint16(b[0:2], op.Version)
	binary.BigEndian.PutUint16(b[2:4], op.Command)
	binary.BigEndian.PutUint32(b[4:8], op.Status)
	return b
}

// ReadOpCommon 從串流讀取並解碼 8 bytes OP 表頭
func ReadOpCommon(r io.Reader) (OpCommon, error) {
	var b [8]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return OpCommon{}, err
	}
	return OpCommon{
		Version: binary.BigEndian.Uint16(b[0:2]),
		Command: binary.BigEndian.Uint16(b[2:4]),
		Status:  binary.BigEndian.Uint32(b[4:8]),
	}, nil
}

// Header 對應 USB/IP 48 bytes 傳輸表頭（CMD_SUBMIT / RET_SUBMIT / CMD_UNLINK / RET_UNLINK）
type Header struct {
	Command   uint32
	Seqnum    uint32
	Devid     uint32
	Direction uint32
	Endpoint  uint32

	// 依據 Command 對應不同欄位語意
	TransferFlags        uint32 // CMD_SUBMIT / RET_SUBMIT: Status
	TransferBufferLength int32  // CMD_SUBMIT / RET_SUBMIT: ActualLength
	StartFrame           int32
	NumberOfPackets      int32
	Interval             int32 // CMD_SUBMIT / RET_SUBMIT: ErrorCount
	Setup                [8]byte
	UnlinkSeqnum         uint32 // CMD_UNLINK
	UnlinkStatus         int32  // RET_UNLINK
}

// MarshalHeader 將 Header 編碼為 48 bytes USB/IP 網路位元組序格式
func MarshalHeader(h Header) ([HeaderSize]byte, error) {
	var b [HeaderSize]byte
	binary.BigEndian.PutUint32(b[0:4], h.Command)
	binary.BigEndian.PutUint32(b[4:8], h.Seqnum)
	binary.BigEndian.PutUint32(b[8:12], h.Devid)
	binary.BigEndian.PutUint32(b[12:16], h.Direction)
	binary.BigEndian.PutUint32(b[16:20], h.Endpoint)

	switch h.Command {
	case CmdSubmit, RetSubmit:
		binary.BigEndian.PutUint32(b[20:24], h.TransferFlags)
		binary.BigEndian.PutUint32(b[24:28], uint32(h.TransferBufferLength))
		binary.BigEndian.PutUint32(b[28:32], uint32(h.StartFrame))
		binary.BigEndian.PutUint32(b[32:36], uint32(h.NumberOfPackets))
		binary.BigEndian.PutUint32(b[36:40], uint32(h.Interval))
		if h.Command == CmdSubmit {
			copy(b[40:48], h.Setup[:])
		}
	case CmdUnlink:
		binary.BigEndian.PutUint32(b[20:24], h.UnlinkSeqnum)
	case RetUnlink:
		binary.BigEndian.PutUint32(b[20:24], uint32(h.UnlinkStatus))
	default:
		return b, fmt.Errorf("不支援的 USB/IP Command: %d", h.Command)
	}
	return b, nil
}

// UnmarshalHeader 解碼 48 bytes USB/IP 表頭
func UnmarshalHeader(b []byte) (Header, error) {
	if len(b) < HeaderSize {
		return Header{}, fmt.Errorf("USB/IP Header 長度不足: %d", len(b))
	}
	h := Header{
		Command:   binary.BigEndian.Uint32(b[0:4]),
		Seqnum:    binary.BigEndian.Uint32(b[4:8]),
		Devid:     binary.BigEndian.Uint32(b[8:12]),
		Direction: binary.BigEndian.Uint32(b[12:16]),
		Endpoint:  binary.BigEndian.Uint32(b[16:20]),
	}
	switch h.Command {
	case CmdSubmit, RetSubmit:
		h.TransferFlags = binary.BigEndian.Uint32(b[20:24])
		h.TransferBufferLength = int32(binary.BigEndian.Uint32(b[24:28]))
		h.StartFrame = int32(binary.BigEndian.Uint32(b[28:32]))
		h.NumberOfPackets = int32(binary.BigEndian.Uint32(b[32:36]))
		h.Interval = int32(binary.BigEndian.Uint32(b[36:40]))
		if h.Command == CmdSubmit {
			copy(h.Setup[:], b[40:48])
		}
	case CmdUnlink:
		h.UnlinkSeqnum = binary.BigEndian.Uint32(b[20:24])
	case RetUnlink:
		h.UnlinkStatus = int32(binary.BigEndian.Uint32(b[20:24]))
	default:
		return Header{}, fmt.Errorf("不支援的 USB/IP Command: %d", h.Command)
	}
	return h, nil
}
