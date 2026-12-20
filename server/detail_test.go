package main

import (
	"bytes"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kvm/app/engine"
	"kvm/core/auth"
	"kvm/core/desktop"
	"kvm/core/detail"
	"kvm/core/encoder"
	"kvm/core/identity"
)

type detailSink struct {
	frames chan engine.Event
}

func (s *detailSink) OpenSession(string) uint64                      { return 1 }
func (s *detailSink) CloseSession(string, uint64)                    {}
func (s *detailSink) SetFeedback(func(string, uint64, uint64, bool)) {}
func (s *detailSink) ResetSession(string, uint64, uint64)            {}
func (s *detailSink) Close()                                         {}
func (s *detailSink) Submit(frame engine.Event) bool {
	select {
	case s.frames <- frame:
	default:
	}
	return true
}

func TestDirectDesktopDetail(t *testing.T) {
	_, server, _ := testHub(t)
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	pixels := bytes.Repeat([]byte{18, 42, 70, 255}, 64*64)
	factory := func(mgr *auth.AuthManager, ui desktop.HostUI) (*desktop.StreamHub, error) {
		enc, err := encoder.NewH264Encoder(64, 64, 30, 3500)
		if err != nil {
			return nil, err
		}
		return desktop.NewWithDevices(mgr, ui, desktop.Devices{Capture: &syntheticCapture{pixels}, Encoder: enc, Input: &syntheticInput{}})
	}
	start := func(services engine.Services) (*engine.Engine, string) {
		state, err := identity.LoadPath(filepath.Join(t.TempDir(), "state.bin"))
		if err != nil {
			t.Fatal(err)
		}
		state.Settings.Server = server.URL
		state.Settings.CAFile = ca
		state.Settings.Unattended = true
		state.Settings.StandardPassword = "detail-test"
		e, err := engine.NewWithServices(state, services)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(e.Close)
		e.Start()
		return e, waitEvent(t, e, "id").Text
	}
	_, id := start(engine.Services{HostFactory: factory})
	sink := &detailSink{frames: make(chan engine.Event, 32)}
	caller, _ := start(engine.Services{VideoSink: sink})
	if err := caller.Connect(id); err != nil {
		t.Fatal(err)
	}
	sid := waitEvent(t, caller, "open").Session
	waitEvent(t, caller, "ready")
	send := func(msg string) {
		if err := caller.Command(sid, []byte(msg)); err != nil {
			t.Fatal(err)
		}
	}
	send(`{"type":"auth_login","password":"detail-test"}`)
	controlOfType(t, caller, "auth_success")
	deadline := time.After(6 * time.Second)
	next := func() engine.Event {
		select {
		case event := <-sink.frames:
			return event
		case <-deadline:
			t.Fatal("video timed out")
			return engine.Event{}
		}
	}
	if len(next().Detail) != 0 {
		t.Fatal("sent extension without negotiation")
	}
	send(`{"type":"video_quality","quality":1}`)
	var receiver detail.Receiver
	out := make([]byte, len(pixels))
	for receiver.Apply(next().Detail, out, 64, 64) != 64 {
	}
	if !bytes.Equal(pixels, out) {
		t.Fatal("lossless data changed in transit")
	}
	send(`{"type":"video_quality","quality":2}`)
	for len(next().Detail) != 0 {
	}
}
