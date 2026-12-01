package securedesktop

import (
	"errors"
	"kvm/core/capture"
	"testing"
)

type policyCapture struct {
	name  string
	fail  bool
	calls *[]string
}

func (c *policyCapture) Init() error {
	*c.calls = append(*c.calls, "init "+c.name)
	if c.fail {
		return errors.New(c.name)
	}
	return nil
}
func (c *policyCapture) Close() error                           { *c.calls = append(*c.calls, "close "+c.name); return nil }
func (*policyCapture) CaptureFrame(int) (*capture.Frame, error) { return nil, nil }
func (*policyCapture) GetMonitors() []capture.Monitor           { return nil }

func TestDesktopCapturePolicy(t *testing.T) {
	for _, tt := range []struct {
		name                    string
		secure, dxFail, gdiFail bool
		want                    string
		calls                   string
	}{
		{"ordinary", false, false, false, "dxgi", "init dxgi"},
		{"locked", true, false, false, "gdi", "init gdi"},
		{"locked gdi unavailable", true, false, true, "dxgi", "init gdi,close gdi,init dxgi"},
		{"ordinary dxgi unavailable", false, true, false, "gdi", "init dxgi,close dxgi,init gdi"},
		{"both fail", true, true, true, "", "init gdi,close gdi,init dxgi,close dxgi"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := []string{}
			dx := func() *policyCapture { return &policyCapture{"dxgi", tt.dxFail, &calls} }
			gd := func() *policyCapture { return &policyCapture{"gdi", tt.gdiFail, &calls} }
			c, backend, err := createDesktopCapture(tt.secure, dx, gd)
			if backend != tt.want || (err != nil) != (tt.want == "") || (c == nil) != (tt.want == "") {
				t.Fatalf("backend=%s err=%v", backend, err)
			}
			got := ""
			for _, v := range calls {
				if got != "" {
					got += ","
				}
				got += v
			}
			if got != tt.calls {
				t.Fatalf("calls=%s want=%s", got, tt.calls)
			}
		})
	}
}
func TestCaptureBlackMetadata(t *testing.T) {
	if blackPermille(nil) != 0 {
		t.Fatal("empty frame")
	}
	p := make([]byte, 64*64*4)
	if blackPermille(p) != 1000 {
		t.Fatal("black frame")
	}
	for i := 0; i < len(p); i += 4 {
		p[i], p[i+1], p[i+2] = 200, 100, 50
	}
	if blackPermille(p) != 0 {
		t.Fatal("color frame")
	}
	for i := 0; i < len(p)/2; i += 4 {
		p[i], p[i+1], p[i+2] = 0, 0, 0
	}
	if blackPermille(p) != 500 {
		t.Fatal("half black frame")
	}
}
