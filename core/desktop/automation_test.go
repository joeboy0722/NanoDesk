package desktop

import (
	"kvm/core/auth"
	"testing"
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
