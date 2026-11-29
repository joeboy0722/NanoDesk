package securedesktop

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"testing"
)

func TestBrokerRejectsCrossChannelAndUnboundedRequests(t *testing.T) {
	for _, tt := range []struct {
		r       request
		channel string
		ok      bool
	}{
		{request{Version: 1, Op: "frame", Monitor: 0}, "capture", true},
		{request{Version: 1, Op: "frame", Monitor: -1}, "capture", false},
		{request{Version: 1, Op: "key", Key: 65}, "capture", false},
		{request{Version: 2, Op: "frame"}, "capture", false},
		{request{Version: 1, Op: "ping"}, "status", true},
		{request{Version: 1, Op: "key", Key: 65}, "status", false},
		{request{Version: 1, Op: "key", Key: 0}, "input", false},
		{request{Version: 1, Op: "key", Key: 0xa0}, "input", true},
		{request{Version: 1, Op: "key", Key: 13, Extended: true}, "input", true},
		{request{Version: 1, Op: "button", Button: 3}, "input", true},
		{request{Version: 1, Op: "button", Button: 4}, "input", true},
		{request{Version: 1, Op: "button", Button: 5}, "input", false},
		{request{Version: 1, Op: "button", Button: -1}, "input", false},
		{request{Version: 1, Op: "app_command", Command: 44}, "input", true},
		{request{Version: 1, Op: "app_command", Command: 0}, "input", false},
		{request{Version: 1, Op: "app_command", Command: 55}, "input", false},
		{request{Version: 1, Op: "app_command", Command: 44}, "status", false},
		{request{Version: 1, Op: "frame"}, "input", false},
		{request{Version: 1, Op: "move", X: math.NaN(), MonW: 1920, MonH: 1080}, "input", false},
		{request{Version: 1, Op: "move", X: math.Inf(1), MonW: 1920, MonH: 1080}, "input", false},
		{request{Version: 1, Op: "move", X: .5, Y: .5, MonW: 1920, MonH: 1080}, "input", true},
		{request{Version: 1, Op: "text", Text: string(bytes.Repeat([]byte("x"), 16385))}, "input", false},
	} {
		if got := validateRequest(tt.r, tt.channel) == nil; got != tt.ok {
			t.Errorf("channel=%s op=%s valid=%v want=%v", tt.channel, tt.r.Op, got, tt.ok)
		}
	}
}
func TestBrokerFrameAndEnvelopeBounds(t *testing.T) {
	for _, r := range []response{
		{Version: 1, Width: 1920, Height: 1080, Bytes: 1},
		{Version: 1, Width: 16384, Height: 16384, Bytes: 16384 * 16384 * 4},
		{Version: 1, Width: -1, Height: 1080, Bytes: 0},
		{Version: 0, Width: 1, Height: 1, Bytes: 4},
	} {
		if validateFrame(r) == nil {
			t.Fatal("invalid frame accepted")
		}
	}
	if validateFrame(response{Version: 1, Width: 1920, Height: 1080, Bytes: 1920 * 1080 * 4}) != nil {
		t.Fatal("valid frame rejected")
	}
	for _, size := range []uint32{0, maxMessage + 1, 0xffffffff} {
		var data [4]byte
		binary.LittleEndian.PutUint32(data[:], size)
		var r request
		if readJSON(bytes.NewReader(data[:]), &r) == nil {
			t.Fatal("oversized envelope accepted")
		}
	}
	var buffer bytes.Buffer
	r := request{Version: 1, Op: "text", Text: "合法的文字\n\"\\"}
	if err := writeJSON(&buffer, r); err != nil {
		t.Fatal(err)
	}
	var got request
	if err := readJSON(&buffer, &got); err != nil || got.Text != r.Text {
		t.Fatal("framing round trip failed", err)
	}
	if err := writeAll(shortWriter{}, []byte("x")); err != io.ErrShortWrite {
		t.Fatal("zero-length write accepted", err)
	}
}

type shortWriter struct{}

func (shortWriter) Write([]byte) (int, error) { return 0, nil }
