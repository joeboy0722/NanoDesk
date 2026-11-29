package desktop

import (
	"kvm/core/auth"
	"kvm/core/capture"
	"testing"
)

type secureTestInput struct {
	fakeInput
	sas, locks int
}

func (s *secureTestInput) SendSecureAttention() error { s.sas++; return nil }
func (s *secureTestInput) LockDesktop() error         { s.locks++; return nil }
func TestSecureAttentionRequiresAdminAndControl(t *testing.T) {
	for _, role := range []auth.Role{auth.RoleView, auth.RoleStandard, auth.RoleAdmin} {
		h := testHub(t)
		device := &secureTestInput{}
		h.inputCtrl = device
		client := testClient(t, h, role)
		h.handleClientCommand(client, []byte(`{"type":"special_key","key":"ctrl_alt_del"}`))
		h.handleClientCommand(client, []byte(`{"type":"special_key","key":"win_l"}`))
		want := 0
		if role == auth.RoleAdmin {
			want = 1
		}
		if device.sas != want || device.locks != want {
			t.Fatalf("role=%d secure attention calls=%d", role, device.sas)
		}
	}
	h := testHub(t)
	device := &secureTestInput{}
	h.inputCtrl = device
	c := testClient(t, h, auth.RoleAdmin)
	c.authed = false
	h.handleClientCommand(c, []byte(`{"type":"special_key","key":"ctrl_alt_del"}`))
	h.handleClientCommand(c, []byte(`{"type":"special_key","key":"win_l"}`))
	if device.sas != 0 || device.locks != 0 {
		t.Fatal("unauthorized secure attention reached broker")
	}
}

type recoveryCapture struct{ closed bool }

func (c *recoveryCapture) Init() error  { return nil }
func (c *recoveryCapture) Close() error { c.closed = true; return nil }
func (c *recoveryCapture) GetMonitors() []capture.Monitor {
	return []capture.Monitor{{Width: 64, Height: 64, IsPrimary: true}}
}
func (c *recoveryCapture) CaptureFrame(int) (*capture.Frame, error) { return nil, nil }
func TestRecoveryPreservesServiceCaptureFactory(t *testing.T) {
	h := testHub(t)
	h.done = make(chan struct{})
	old, next := &recoveryCapture{}, &recoveryCapture{}
	h.capEngine = old
	calls := 0
	h.captureFactory = func() (capture.Capturer, error) { calls++; return next, nil }
	h.recoverCapture()
	defer h.Close()
	if !old.closed || calls != 1 || h.capEngine != next {
		t.Fatal("recovery replaced the service capture with a local-only capturer")
	}
}
