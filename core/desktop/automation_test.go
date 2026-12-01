package desktop

import (
	"kvm/core/auth"
	"sync"
	"testing"
	"time"
)

func TestAutomationChecksCurrentGrantAndRoleAtInjection(t *testing.T) {
	h := testHub(t)
	c := testClient(t, h, auth.RoleStandard)
	f := h.inputCtrl.(*fakeInput)
	if err := h.AutomationAcquire(c); err != nil {
		t.Fatal(err)
	}
	op := AutomationInput{Kind: "key", Key: "KeyA", Down: true}
	if err := h.AutomationApply(c, nil, 0, op, func() bool { return false }); err == nil {
		t.Fatal("stopped input injected")
	}
	if f.keys != 0 {
		t.Fatal("stopped key injected")
	}
	if err := h.AutomationApply(c, nil, 0, op, func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	h.AutomationRelease(c)
	if f.released == 0 {
		t.Fatal("held inputs not released")
	}
	h.authMgr.RevokeToken(c.token)
	if err := h.AutomationApply(c, nil, 0, op, func() bool { return true }); err == nil {
		t.Fatal("revoked role injected")
	}
	if f.keys != 1 {
		t.Fatalf("key count %d", f.keys)
	}
	if err := h.AutomationAcquire(c); err == nil {
		t.Fatal("invalid role acquired")
	}
}

type stalledAutomationInput struct {
	fakeInput
	entered, release chan struct{}
}

func (f *stalledAutomationInput) SendKey(uint16, bool) error {
	close(f.entered)
	<-f.release
	return nil
}
func TestAutomationRenewDoesNotWaitForSlowInputDevice(t *testing.T) {
	h := testHub(t)
	c := testClient(t, h, auth.RoleStandard)
	device := &stalledAutomationInput{entered: make(chan struct{}), release: make(chan struct{})}
	h.inputCtrl = device
	var once sync.Once
	defer once.Do(func() { close(device.release) })
	if err := h.AutomationAcquire(c); err != nil {
		t.Fatal(err)
	}
	inputDone := make(chan error, 1)
	go func() {
		inputDone <- h.AutomationApply(c, nil, 0, AutomationInput{Kind: "key", Key: "KeyA", Down: true}, func() bool { return true })
	}()
	select {
	case <-device.entered:
	case <-time.After(time.Second):
		t.Fatal("input did not start")
	}
	renewed := make(chan error, 1)
	go func() { renewed <- h.AutomationRenew(c) }()
	select {
	case err := <-renewed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(300 * time.Millisecond):
		t.Fatal("heartbeat waited for stalled Windows input")
	}
	h.mu.Lock()
	remaining := time.Until(h.controllerExpiry)
	h.mu.Unlock()
	if remaining < 4*time.Second {
		t.Fatalf("AI heartbeat budget exceeds lease: %v", remaining)
	}
	once.Do(func() { close(device.release) })
	if err := <-inputDone; err != nil {
		t.Fatal(err)
	}
}

type automationSecureInput struct {
	fakeInput
	attention, locks int
}

func (f *automationSecureInput) SendSecureAttention() error { f.attention++; return nil }
func (f *automationSecureInput) LockDesktop() error         { f.locks++; return nil }
func TestAutomationPrivilegedChordsUseBrokerWithoutLocalInjection(t *testing.T) {
	h := testHub(t)
	device := &automationSecureInput{}
	h.inputCtrl = device
	std := testClient(t, h, auth.RoleStandard)
	if err := h.AutomationApply(std, nil, 0, AutomationInput{Kind: "secure_attention"}, func() bool { return true }); err == nil {
		t.Fatal("standard requested SAS")
	}
	admin := testClient(t, h, auth.RoleAdmin)
	for _, kind := range []string{"secure_attention", "lock"} {
		if err := h.AutomationApply(admin, nil, 0, AutomationInput{Kind: kind}, func() bool { return true }); err != nil {
			t.Fatal(err)
		}
	}
	if device.attention != 1 || device.locks != 1 || device.keys != 0 {
		t.Fatal("privileged chord did not use host device API")
	}
}
