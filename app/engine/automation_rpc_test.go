package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
	"kvm/core/auth"
	"kvm/core/capture"
	"kvm/core/desktop"
	"kvm/core/identity"
)

type automationTestInput struct {
	mu   sync.Mutex
	keys int
}

func TestAutomationDedupAndPriorityStop(t *testing.T) {
	e, host, left, right, ctx, device := automationPair(t)
	grant := strings.Repeat("d", 32)
	generation, err := e.AutomationGrant(ctx, "fixed", grant)
	if err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"ops": []map[string]any{{"kind": "key", "key": "KeyA", "down": true}}}
	left.automation.next.Store(19)
	if _, err = e.AutomationCall(ctx, "fixed", grant, generation, "input", args); err != nil {
		t.Fatal(err)
	}
	device.mu.Lock()
	keys := device.keys
	device.mu.Unlock()
	if keys != 1 {
		t.Fatalf("duplicate operation injected %d keys", keys)
	}
	left.automation.next.Store(19)
	if _, err = e.AutomationCall(ctx, "fixed", grant, generation, "input", args); err != nil {
		t.Fatal(err)
	}
	// Stop must bypass a saturated/locked screenshot response sender.
	device.mu.Lock()
	keys = device.keys
	device.mu.Unlock()
	if keys != 1 {
		t.Fatalf("replayed operation injected %d keys", keys)
	}
	right.automation.sendMu.Lock()
	if _, err = e.AutomationCall(ctx, "fixed", grant, generation, "input", args); err != nil {
		right.automation.sendMu.Unlock()
		t.Fatal("input blocked by bulk sender", err)
	}
	if err = e.AutomationStop(ctx, "fixed", grant); err != nil {
		right.automation.sendMu.Unlock()
		t.Fatal(err)
	}
	right.automation.sendMu.Unlock()
	if _, err = e.AutomationCall(ctx, "fixed", grant, generation, "input", args); err == nil {
		t.Fatal("stopped input accepted")
	}
	_, viewToken, ok := host.mgr.AuthenticateByPassword("view", "test")
	if !ok {
		t.Fatal("view login")
	}
	if !host.host.Load().Grant(right.client, viewToken) {
		t.Fatal("view grant")
	}
	if _, err = e.AutomationCall(ctx, "fixed", grant, generation, "shell_execute", map[string]string{"script": "'must not run'"}); err == nil {
		t.Fatal("view executed shell")
	}
}
func TestDelayedStopCannotRevokeNewEndpointGrant(t *testing.T) {
	e, _, _, _, ctx, _ := automationPair(t)
	old := strings.Repeat("1", 32)
	newer := strings.Repeat("2", 32)
	if _, err := e.AutomationGrant(ctx, "fixed", old); err != nil {
		t.Fatal(err)
	}
	generation, err := e.AutomationGrant(ctx, "fixed", newer)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.AutomationStop(ctx, "fixed", old); err != nil {
		t.Fatal(err)
	}
	if _, err = e.AutomationCall(ctx, "fixed", newer, generation, "info", nil); err != nil {
		t.Fatal("old endpoint revoked fresh permission", err)
	}
}

func TestAutomationShellNetworkLossAndRevocation(t *testing.T) {
	e, host, _, right, ctx, _ := automationPair(t)
	grant := strings.Repeat("e", 32)
	generation, err := e.AutomationGrant(ctx, "fixed", grant)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := e.AutomationCall(ctx, "fixed", grant, generation, "shell_execute", map[string]string{"script": "Start-Sleep -Milliseconds 500; 'survived'"})
	if err != nil {
		t.Fatal(err)
	}
	var started struct {
		ID string `json:"job_id"`
	}
	if err = json.Unmarshal(raw, &started); err != nil {
		t.Fatal(err)
	}
	token, _ := host.host.Load().AutomationCredential(right.client)
	right.pc.Close()
	deadline := time.Now().Add(6 * time.Second)
	for {
		value, err := host.shell.output(right.automationOwner, started.ID, 0)
		if err != nil {
			t.Fatal(err)
		}
		job := value.(shellJob)
		if job.State == "finished" {
			if job.Success == nil || !*job.Success {
				t.Fatalf("job failed: %+v", job)
			}
			break
		}
		if job.State == "stopped" {
			t.Fatalf("network loss killed shell: %+v", job)
		}
		if time.Now().After(deadline) {
			t.Fatal("shell completion timeout")
		}
		time.Sleep(10 * time.Millisecond)
	}
	value, err := host.shell.execute(right.automationOwner, token, "Start-Sleep -Seconds 60", func() bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	id := value.(map[string]any)["job_id"].(string)
	host.mgr.RevokeToken(token)
	deadline = time.Now().Add(2 * time.Second)
	for {
		value, err = host.shell.output(right.automationOwner, id, 0)
		if err != nil {
			t.Fatal(err)
		}
		job := value.(shellJob)
		if job.State == "stopped" {
			if job.Error != "PERMISSION_REVOKED" {
				t.Fatal(job.Error)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("revocation failed to stop shell")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestAutomationTransferCheckpointReload(t *testing.T) {
	e, _, left, _, ctx, _ := automationPair(t)
	grant := strings.Repeat("f", 32)
	generation, err := e.AutomationGrant(ctx, "fixed", grant)
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "source")
	payload := bytes.Repeat([]byte("checkpoint"), 250000)
	if err = os.WriteFile(source, payload, 0600); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(t.TempDir(), "destination")
	value, err := e.AutomationStartTransfer(ctx, "fixed", grant, generation, TransferArgs{Source: source, Destination: destination}, false)
	if err != nil {
		t.Fatal(err)
	}
	id := value.(map[string]any)["transfer_id"].(string)
	if _, err = e.AutomationTransfer(ctx, "fixed", id, "pause"); err != nil {
		t.Fatal(err)
	}
	// Reload coordinator records as a restarted controller would. The remote
	// identity and its receiver checkpoint remain the authority for resume.
	restarted := &Engine{ctx: ctx, state: e.state, peers: map[string]*Peer{"fixed": left}, Events: make(chan Event, 256)}
	t.Cleanup(func() {
		if restarted.transfers != nil {
			restarted.transfers.close()
		}
	})
	if _, err = restarted.AutomationTransfer(ctx, "fixed", id, "resume"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		value, err = restarted.AutomationTransfer(ctx, "fixed", id, "status")
		if err != nil {
			t.Fatal(err)
		}
		j := value.(transferJob)
		if j.State == "completed" {
			break
		}
		if j.State == "paused" {
			t.Fatal(j.Error)
		}
		if time.Now().After(deadline) {
			t.Fatal("resume timeout")
		}
		time.Sleep(10 * time.Millisecond)
	}
	got, err := os.ReadFile(destination)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatal("resumed data mismatch", err)
	}
}

func TestManualFolderUsesResumableReceiverWithStandardRole(t *testing.T) {
	e, host, _, right, ctx, _ := automationPair(t)
	receiveDir := t.TempDir()
	host.services.ReceiveDirectory = func() (string, error) { return receiveDir, nil }
	_, token, ok := host.mgr.AuthenticateByPassword("standard", "test")
	if !ok || !host.host.Load().Grant(right.client, token) {
		t.Fatal("standard grant")
	}
	source := filepath.Join(t.TempDir(), "manual-folder")
	if err := os.MkdirAll(filepath.Join(source, "empty"), 0700); err != nil {
		t.Fatal(err)
	}
	payload := []byte("manual resumable folder")
	if err := os.WriteFile(filepath.Join(source, "file"), payload, 0600); err != nil {
		t.Fatal(err)
	}
	if err := e.SendFiles("fixed", []string{source}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(receiveDir, "manual-folder", "file")
	deadline := time.Now().Add(10 * time.Second)
	for {
		data, err := os.ReadFile(path)
		if err == nil && bytes.Equal(data, payload) {
			break
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			t.Fatal("manual folder not delivered", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if stat, err := os.Stat(filepath.Join(receiveDir, "manual-folder", "empty")); err != nil || !stat.IsDir() {
		t.Fatal("empty manual folder lost", err)
	}
}

func (f *automationTestInput) MoveMouseAbsolute(int, int, int, int, float64, float64) error {
	return nil
}
func (f *automationTestInput) MouseButton(int, bool) error { return nil }
func (f *automationTestInput) MouseWheel(int, int) error   { return nil }
func (f *automationTestInput) SendKey(uint16, bool) error {
	f.mu.Lock()
	f.keys++
	f.mu.Unlock()
	return nil
}
func (f *automationTestInput) TypeText(string) error                { return nil }
func (f *automationTestInput) ReleaseAllKeys()                      {}
func (f *automationTestInput) UpdateVirtualDesktopMetrics()         {}
func (f *automationTestInput) BlockedStandardKey(uint16, bool) bool { return false }

type automationTestCapture struct{}

func (automationTestCapture) Init() error  { return nil }
func (automationTestCapture) Close() error { return nil }
func (automationTestCapture) GetMonitors() []capture.Monitor {
	return []capture.Monitor{{Index: 0, Width: 32, Height: 32}, {Index: 1, X: 32, Width: 32, Height: 32}}
}
func (automationTestCapture) CaptureFrame(index int) (*capture.Frame, error) {
	return &capture.Frame{Width: 32, Height: 32, Pitch: 128, Data: make([]byte, 4096), SourceEpoch: 1}, nil
}
func automationPair(t *testing.T) (*Engine, *Engine, *Peer, *Peer, context.Context, *automationTestInput) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	t.Cleanup(cancel)
	makeEngine := func() *Engine {
		e := &Engine{ctx: ctx, cancel: func() {}, peers: map[string]*Peer{}, Events: make(chan Event, 256), state: &identity.State{Path: filepath.Join(t.TempDir(), "state.bin")}}
		return e
	}
	leftE, rightE := makeEngine(), makeEngine()
	rightE.mgr = auth.NewAuthManager(nil)
	if err := rightE.mgr.InitPasswords("view", "standard", "admin"); err != nil {
		t.Fatal(err)
	}
	device := &automationTestInput{}
	h, err := desktop.NewWithDevices(rightE.mgr, nil, desktop.Devices{Capture: automationTestCapture{}, Input: device})
	if err != nil {
		t.Fatal(err)
	}
	rightE.host.Store(h)
	makePeer := func(e *Engine, caller bool) *Peer {
		pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { pc.Close() })
		p := &Peer{sid: "fixed", automationOwner: "stable-public-key", engine: e, pc: pc, caller: caller}
		e.peers[p.sid] = p
		return p
	}
	left, right := makePeer(leftE, true), makePeer(rightE, false)
	opened := make(chan struct{}, 6)
	right.pc.OnDataChannel(func(d *webrtc.DataChannel) {
		if d.Label() == "control" {
			right.setControl(d)
		} else {
			right.setAutomationChannel(d)
		}
		d.OnOpen(func() { opened <- struct{}{} })
	})
	d, err := left.pc.CreateDataChannel("control", nil)
	if err != nil {
		t.Fatal(err)
	}
	left.setControl(d)
	d.OnOpen(func() { opened <- struct{}{} })
	if err = left.openAutomationChannels(); err != nil {
		t.Fatal(err)
	}
	for _, d := range []*webrtc.DataChannel{left.automation.channel, left.automation.stop} {
		d.OnOpen(func() { opened <- struct{}{} })
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	setLocal := func(pc *webrtc.PeerConnection, desc webrtc.SessionDescription) {
		t.Helper()
		ready := webrtc.GatheringCompletePromise(pc)
		check(pc.SetLocalDescription(desc))
		select {
		case <-ready:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	offer, err := left.pc.CreateOffer(nil)
	check(err)
	setLocal(left.pc, offer)
	check(right.pc.SetRemoteDescription(*left.pc.LocalDescription()))
	answer, err := right.pc.CreateAnswer(nil)
	check(err)
	setLocal(right.pc, answer)
	check(left.pc.SetRemoteDescription(*right.pc.LocalDescription()))
	for range 6 {
		select {
		case <-opened:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	c, err := h.Attach(right, "test")
	check(err)
	right.client = c
	_, token, ok := rightE.mgr.AuthenticateByPassword("admin", "test")
	if !ok || !h.Grant(c, token) {
		t.Fatal("grant failed")
	}
	t.Cleanup(func() {
		if leftE.transfers != nil {
			leftE.transfers.close()
		}
		if rightE.transfers != nil {
			rightE.transfers.close()
		}
		if rightE.shell != nil {
			rightE.shell.close()
		}
		h.Detach(c)
	})
	return leftE, rightE, left, right, ctx, device
}
func TestAutomationWebRTCGrantStopAndTransfer(t *testing.T) {
	e, _, _, _, ctx, _ := automationPair(t)
	grant := strings.Repeat("a", 32)
	generation, err := e.AutomationGrant(ctx, "fixed", grant)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.AutomationCall(ctx, "fixed", grant, generation, "capture", map[string]int{"monitor_id": 1}); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "source")
	os.MkdirAll(filepath.Join(source, "空資料夾"), 0700)
	payload := bytes.Repeat([]byte("stream"), 100000)
	os.WriteFile(filepath.Join(source, "內容"), payload, 0600)
	dest := filepath.Join(t.TempDir(), "destination")
	value, err := e.AutomationStartTransfer(ctx, "fixed", grant, generation, TransferArgs{Source: source, Destination: dest}, false)
	if err != nil {
		t.Fatal(err)
	}
	id := value.(map[string]any)["transfer_id"].(string)
	// Esc revokes UI/screenshot calls but an already-started transfer continues.
	if err = e.AutomationStop(ctx, "fixed", grant); err != nil {
		t.Fatal(err)
	}
	if _, err = e.AutomationCall(ctx, "fixed", grant, generation, "capture", map[string]int{"monitor_id": 0}); err == nil {
		t.Fatal("old grant survived stop")
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		value, err = e.AutomationTransfer(ctx, "fixed", id, "status")
		if err != nil {
			t.Fatal(err)
		}
		job := value.(transferJob)
		if job.State == "completed" {
			break
		}
		if job.State == "paused" {
			t.Fatalf("transfer paused: %s", job.Error)
		}
		if time.Now().After(deadline) {
			t.Fatal("transfer timeout")
		}
		time.Sleep(10 * time.Millisecond)
	}
	got, err := os.ReadFile(filepath.Join(dest, "內容"))
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatal("upload mismatch", err)
	}
	generation, err = e.AutomationGrant(ctx, "fixed", strings.Repeat("b", 32))
	if err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(t.TempDir(), "download")
	value, err = e.AutomationStartTransfer(ctx, "fixed", strings.Repeat("b", 32), generation, TransferArgs{Source: dest, Destination: local, Download: true}, false)
	if err != nil {
		t.Fatal(err)
	}
	id = value.(map[string]any)["transfer_id"].(string)
	for deadline = time.Now().Add(15 * time.Second); ; {
		value, err = e.AutomationTransfer(ctx, "fixed", id, "status")
		if err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal(value)
		var job transferJob
		json.Unmarshal(data, &job)
		if job.State == "completed" {
			break
		}
		if job.State == "paused" {
			t.Fatalf("download paused: %s", job.Error)
		}
		if time.Now().After(deadline) {
			t.Fatal("download timeout")
		}
		time.Sleep(10 * time.Millisecond)
	}
	got, err = os.ReadFile(filepath.Join(local, "內容"))
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatal("download mismatch", err)
	}
}
