// Package securedesktop provides the local, authenticated capture/input broker
// used by the native APP while Windows displays a secure desktop.
package securedesktop

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"kvm/core/capture"
	"kvm/core/input"
	"math"
	"unicode/utf8"
)

const protocolVersion = 1
const maxMessage = 64 * 1024
const maxFrame = 64 * 1024 * 1024

type request struct {
	Version                int    `json:"v"`
	Op                     string `json:"op"`
	Monitor                int    `json:"monitor,omitempty"`
	X, Y                   float64
	MonX, MonY, MonW, MonH int
	Button, DeltaX, DeltaY int
	Key                    uint16
	Down                   bool
	Extended               bool   `json:"extended,omitempty"`
	Command                int    `json:"command,omitempty"`
	Text                   string `json:"text,omitempty"`
}
type response struct {
	Backend              string `json:"backend,omitempty"`
	CaptureUS            int64  `json:"capture_us,omitempty"`
	BlackPermille        int    `json:"black_permille,omitempty"`
	Epoch                uint64
	Physical             int64
	Overridden           bool
	Version              int               `json:"v"`
	Error                string            `json:"error,omitempty"`
	Desktop              string            `json:"desktop,omitempty"`
	Monitors             []capture.Monitor `json:"monitors,omitempty"`
	Width, Height, Bytes int
	Reused               bool
	Fresh, Timestamp     int64
}

func validateRequest(r request, channel string) error {
	if r.Version != protocolVersion {
		return fmt.Errorf("unsupported broker protocol")
	}
	if channel == "status" {
		if r.Op == "ping" {
			return nil
		}
		return fmt.Errorf("invalid broker status request")
	}
	if channel == "capture" {
		if (r.Op == "monitors" || r.Op == "frame") && r.Monitor >= 0 && r.Monitor < 64 {
			return nil
		}
		return fmt.Errorf("invalid capture request")
	}
	if channel != "input" {
		return fmt.Errorf("invalid broker channel")
	}
	switch r.Op {
	case "release", "metrics", "ping", "sas", "lock":
		return nil
	case "move":
		if !math.IsNaN(r.X) && !math.IsNaN(r.Y) && r.X >= 0 && r.X <= 1 && r.Y >= 0 && r.Y <= 1 && r.MonW > 0 && r.MonW <= 16384 && r.MonH > 0 && r.MonH <= 16384 && r.MonX >= -65536 && r.MonX <= 65536 && r.MonY >= -65536 && r.MonY <= 65536 {
			return nil
		}
	case "button":
		if r.Button >= 0 && r.Button <= 4 {
			return nil
		}
	case "wheel":
		if r.DeltaX >= -32768 && r.DeltaX <= 32767 && r.DeltaY >= -32768 && r.DeltaY <= 32767 {
			return nil
		}
	case "key":
		if r.Key > 0 && r.Key < 255 {
			return nil
		}
	case "app_command":
		if input.ValidAppCommand(r.Command) {
			return nil
		}
	case "text":
		if utf8.ValidString(r.Text) && len(r.Text) <= 16384 {
			return nil
		}
	}
	return fmt.Errorf("invalid input request")
}
func writeJSON(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(b) > maxMessage {
		return fmt.Errorf("broker message too large")
	}
	var header [4]byte
	binary.LittleEndian.PutUint32(header[:], uint32(len(b)))
	if err = writeAll(w, header[:]); err != nil {
		return err
	}
	return writeAll(w, b)
}
func writeAll(w io.Writer, b []byte) error {
	for len(b) > 0 {
		n, err := w.Write(b)
		if err != nil {
			return err
		}
		if n < 1 || n > len(b) {
			return io.ErrShortWrite
		}
		b = b[n:]
	}
	return nil
}
func readJSON(r io.Reader, v any) error {
	var header [4]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return err
	}
	n := binary.LittleEndian.Uint32(header[:])
	if n == 0 || n > maxMessage {
		return fmt.Errorf("invalid broker message length")
	}
	b := make([]byte, int(n))
	if _, err := io.ReadFull(r, b); err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}
func validateFrame(r response) error {
	if r.Version != protocolVersion || r.Width < 1 || r.Height < 1 || r.Width > 16384 || r.Height > 16384 || int64(r.Width)*int64(r.Height)*4 > maxFrame || r.Bytes != r.Width*r.Height*4 {
		return fmt.Errorf("invalid broker frame")
	}
	return nil
}
