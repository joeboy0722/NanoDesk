package usbipproto

import (
	"bytes"
	"errors"
	"io"
	"testing"
)

func TestOpCommonAndHeaderRoundTrip(t *testing.T) {
	op := OpCommon{Version: Version, Command: OpReqImport, Status: 0}
	opBytes := MarshalOpCommon(op)
	gotOp, err := ReadOpCommon(bytes.NewReader(opBytes[:]))
	if err != nil {
		t.Fatalf("ReadOpCommon failed: %v", err)
	}
	if gotOp != op {
		t.Fatalf("OpCommon mismatch: got %+v, want %+v", gotOp, op)
	}

	hdr := Header{
		Command:              CmdSubmit,
		Seqnum:               42,
		Devid:                0x00010002,
		Direction:            DirIn,
		Endpoint:             0,
		TransferFlags:        0x00000001,
		TransferBufferLength: 18,
		NumberOfPackets:      -1,
		Setup:                [8]byte{0x80, 0x06, 0x00, 0x01, 0x00, 0x00, 0x12, 0x00},
	}
	raw, err := MarshalHeader(hdr)
	if err != nil {
		t.Fatalf("MarshalHeader failed: %v", err)
	}
	gotHdr, err := UnmarshalHeader(raw[:])
	if err != nil {
		t.Fatalf("UnmarshalHeader failed: %v", err)
	}
	if gotHdr != hdr {
		t.Fatalf("Header round-trip mismatch: got %+v, want %+v", gotHdr, hdr)
	}
}

func TestHeaderCodecBoundaryAndErrors(t *testing.T) {
	// 1. 截斷的 OpCommon 串流
	if _, err := ReadOpCommon(bytes.NewReader([]byte{0x01, 0x11, 0x80})); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("expected ErrUnexpectedEOF for truncated OpCommon, got %v", err)
	}

	// 2. 過短的 Header 緩衝區
	if _, err := UnmarshalHeader(make([]byte, 47)); err == nil {
		t.Fatal("expected error for 47-byte truncated header")
	}

	// 3. 未知 Command 編碼與解碼
	if _, err := MarshalHeader(Header{Command: 99}); err == nil {
		t.Fatal("expected error for unknown Command in MarshalHeader")
	}
	badRaw := make([]byte, HeaderSize)
	badRaw[3] = 99
	if _, err := UnmarshalHeader(badRaw); err == nil {
		t.Fatal("expected error for unknown Command in UnmarshalHeader")
	}

	// 4. CMD_UNLINK / RET_UNLINK Round-Trip
	unlinkCmd := Header{Command: CmdUnlink, Seqnum: 7, Devid: 1, Direction: DirOut, Endpoint: 1, UnlinkSeqnum: 6}
	raw, err := MarshalHeader(unlinkCmd)
	if err != nil {
		t.Fatalf("MarshalHeader(CmdUnlink) failed: %v", err)
	}
	got, err := UnmarshalHeader(raw[:])
	if err != nil || got != unlinkCmd {
		t.Fatalf("CmdUnlink round-trip mismatch: got=%+v err=%v", got, err)
	}
}
