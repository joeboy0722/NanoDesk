package engine

import (
	"crypto/ed25519"
	"crypto/rand"
	"path/filepath"
	"testing"

	"kvm/core/identity"
	"kvm/core/protocol"
)

func TestSettingsValidationAndNoUnattendedByDefault(t *testing.T) {
	s, err := identity.LoadPath(filepath.Join(t.TempDir(), "state.bin"))
	if err != nil {
		t.Fatal(err)
	}
	e, err := New(s)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if _, _, ok := e.mgr.AuthenticateByPassword("123456", "test"); ok {
		t.Fatal("unexpected unattended password")
	}
	cfg := s.Settings
	cfg.Server = "http://example.com"
	if err = e.SaveSettings(cfg); err == nil {
		t.Fatal("plaintext signaling accepted")
	}
	cfg.Server = "https://example.com"
	cfg.Unattended = true
	if err = e.SaveSettings(cfg); err == nil {
		t.Fatal("empty unattended configuration accepted")
	}
	cfg.AdminPassword = "a-strong-test-password"
	if err = e.SaveSettings(cfg); err != nil {
		t.Fatal(err)
	}
	_, token, ok := e.mgr.AuthenticateByPassword(cfg.AdminPassword, "test")
	if !ok {
		t.Fatal("password not applied")
	}
	cfg.Unattended = false
	if err = e.SaveSettings(cfg); err != nil {
		t.Fatal(err)
	}
	if _, ok = e.mgr.ValidateToken(token); ok {
		t.Fatal("saving settings retained authorization")
	}
}
func TestSignalURLValidation(t *testing.T) {
	for _, s := range []string{"http://host", "https://user:pass@host", "https://host/path", "https://host?secret=1", "https://host#fragment", "garbage"} {
		if _, e := signalURL(s); e == nil {
			t.Errorf("accepted %q", s)
		}
	}
	if s, e := signalURL("https://example.com:443/"); e != nil || s != "wss://example.com:443/signal" {
		t.Fatal(s, e)
	}
}

func TestTOFUPublicKeyPinningAutoRemovesOnMismatch(t *testing.T) {
	s, err := identity.LoadPath(filepath.Join(t.TempDir(), "state.bin"))
	if err != nil {
		t.Fatal(err)
	}
	s.Settings.Server = "https://example.com"
	e, err := New(s)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()

	pub1, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pub2, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pwd := "secret"
	if err := e.RememberComputerWithKey(s.Settings.Server, "1234567890", &pwd, pub1); err != nil {
		t.Fatal(err)
	}
	if len(e.History()) != 1 {
		t.Fatal("expected saved computer")
	}
	// 當對端公鑰變更時，newPeer 必須拒絕連線、自動刪除舊紀錄與密碼、並發出 security_alert 事件
	if err := e.newPeer(protocol.Signal{Type: "session", Session: "sid-1", Target: "1234567890", Public: pub2, Caller: true}); err == nil {
		t.Fatal("expected TOFU mismatch to reject connection")
	}
	if len(e.History()) != 0 {
		t.Fatal("expected compromised history entry to be auto-removed")
	}
	select {
	case ev := <-e.Events:
		if ev.Kind != "security_alert" {
			t.Fatalf("expected security_alert event, got %q", ev.Kind)
		}
	default:
		t.Fatal("missing security_alert event")
	}
}
