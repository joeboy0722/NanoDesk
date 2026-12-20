package main

import (
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kvm/app/engine"
	"kvm/core/auth"
	"kvm/core/desktop"
	"kvm/core/encoder"
	"kvm/core/identity"
	"kvm/core/protocol"
)

func TestRelayDisconnectThenRetry(t *testing.T) {
	h, server, dialer := testHub(t)
	setupSharedPool(t, h)
	hostState, err := identity.LoadPath(filepath.Join(t.TempDir(), "host.bin"))
	if err != nil {
		t.Fatal(err)
	}
	host, registered := registerPeer(t, server, dialer, hostState.Private)
	state, err := identity.LoadPath(filepath.Join(t.TempDir(), "state.bin"))
	if err != nil {
		t.Fatal(err)
	}
	state.Settings.Server = server.URL
	state.Settings.CAFile = filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(state.Settings.CAFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	caller, err := engine.New(state)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(caller.Close)
	caller.Start()
	waitEvent(t, caller, "id")
	const attempt = "first"
	if err := caller.ConnectAttempt(registered.ID, attempt); err != nil {
		t.Fatal(err)
	}
	var m protocol.Signal
	if err := host.ReadJSON(&m); err != nil {
		t.Fatal(err)
	}
	if m.Type != "session" || !m.RelayEnabled {
		t.Fatalf("expected relay session, got %s", m.Type)
	}
	if err := host.Close(); err != nil {
		t.Fatal(err)
	}
	failure := waitEvent(t, caller, "connect_error")
	if failure.Attempt != attempt || failure.Session != registered.ID {
		t.Fatalf("wrong failure: %+v", failure)
	}

	hostState.Settings.Server = server.URL
	hostState.Settings.CAFile = state.Settings.CAFile
	hostState.Settings.Unattended = true
	hostState.Settings.StandardPassword = "reconnect-test"
	fakeInput := &syntheticInput{}
	factory := func(mgr *auth.AuthManager, ui desktop.HostUI) (*desktop.StreamHub, error) {
		enc, err := encoder.NewH264Encoder(64, 64, 30, 1000)
		if err != nil {
			return nil, err
		}
		return desktop.NewWithDevices(mgr, ui, desktop.Devices{Capture: &syntheticCapture{make([]byte, 64*64*4)}, Encoder: enc, Input: fakeInput})
	}
	recovered, err := engine.NewWithServices(hostState, engine.Services{HostFactory: factory})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(recovered.Close)
	recovered.Start()
	if waitEvent(t, recovered, "id").Text != registered.ID {
		t.Fatal("host identity changed")
	}
	if err := caller.ConnectAttempt(registered.ID, "retry"); err != nil {
		t.Fatal(err)
	}
	opened := waitEvent(t, caller, "open")
	if opened.Attempt != "retry" || opened.Text != registered.ID {
		t.Fatal("wrong retry")
	}
	if waitEvent(t, caller, "ready").Session != opened.Session {
		t.Fatal("wrong control channel")
	}

	send := func(command string) {
		t.Helper()
		if err := caller.Command(opened.Session, []byte(command)); err != nil {
			t.Fatal(err)
		}
	}
	send(`{"type":"auth_login","password":"reconnect-test"}`)
	controlOfType(t, caller, "auth_success")
	controlOfType(t, caller, "init")
	send(`{"type":"key","code":"KeyA","isDown":true}`)
	send(`{"type":"key","code":"KeyA","isDown":false}`)
	deadline := time.Now().Add(3 * time.Second)
	for fakeInput.keys.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if fakeInput.keys.Load() != 2 {
		t.Fatal("keyboard input missing after reconnect")
	}
}
