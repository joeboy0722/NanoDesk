package automcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"kvm/app/engine"
)

type fakeRemote struct {
	mu        sync.Mutex
	calls     int
	gen       uint64
	block     chan struct{}
	heartbeat func(context.Context) (json.RawMessage, error)
}

func (f *fakeRemote) AutomationStartTransfer(context.Context, string, string, uint64, engine.TransferArgs, bool) (any, error) {
	return nil, nil
}
func (f *fakeRemote) AutomationTransfer(context.Context, string, string, string) (any, error) {
	return nil, nil
}

func (f *fakeRemote) AutomationCall(ctx context.Context, sid, grant string, generation uint64, action string, args any) (json.RawMessage, error) {
	if action == "hello" {
		return json.RawMessage(`{"version":1,"role":3}`), nil
	}
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	if action == "heartbeat" && f.heartbeat != nil {
		return f.heartbeat(ctx)
	}
	if action == "capture" && f.block != nil {
		<-f.block
	}
	return json.RawMessage(`{"role":3,"name":"test"}`), nil
}

func TestHeartbeatSurvivesBusyToolsAndSlowRoundTrip(t *testing.T) {
	f := &fakeRemote{block: make(chan struct{})}
	var release sync.Once
	defer release.Do(func() { close(f.block) })
	finished := make(chan struct{})
	var heartbeatCalls atomic.Int32
	f.heartbeat = func(ctx context.Context) (json.RawMessage, error) {
		if heartbeatCalls.Add(1) == 1 {
			select {
			case <-time.After(1200 * time.Millisecond):
				close(finished)
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return json.RawMessage(`{"role":3}`), nil
	}
	ep := openTest(t, f)
	ep.Request()
	if err := ep.Approve(true); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 4)
	for range 4 {
		go func() { _, err := ep.call(context.Background(), 1, "capture", nil); results <- err }()
	}
	deadline := time.Now().Add(time.Second)
	for {
		ep.mu.Lock()
		busy := ep.inflight == 4
		ep.mu.Unlock()
		if busy {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("four calls did not enter")
		}
		time.Sleep(time.Millisecond)
	}
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("heartbeat starved by user tools or one-second timeout")
	}
	if state := ep.State(); state.Status != "active" {
		t.Fatalf("short stall revoked permission: %+v", state)
	}
	release.Do(func() { close(f.block) })
	for range 4 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
}

func TestOldHeartbeatFailureCannotStopReapprovedGrant(t *testing.T) {
	started, release, next := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	defer releaseOnce.Do(func() { close(release) })
	f := &fakeRemote{}
	var calls atomic.Int32
	f.heartbeat = func(ctx context.Context) (json.RawMessage, error) {
		switch calls.Add(1) {
		case 1:
			close(started)
			<-release
			return nil, fmt.Errorf("UNKNOWN: delayed old heartbeat")
		case 2:
			close(next)
		}
		return json.RawMessage(`{"role":3}`), nil
	}
	ep := openTest(t, f)
	ep.Request()
	if err := ep.Approve(true); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("heartbeat did not start")
	}
	ep.Stop("人員手動停止控制")
	ep.Request()
	if err := ep.Approve(true); err != nil {
		t.Fatal(err)
	}
	releaseOnce.Do(func() { close(release) })
	select {
	case <-next:
	case <-time.After(3 * time.Second):
		t.Fatalf("old heartbeat stopped new authorization: %+v", ep.State())
	}
	if state := ep.State(); state.Status != "active" {
		t.Fatal(state)
	}
}

func TestHeartbeatFailureIsInterruptionAndRequiresReapproval(t *testing.T) {
	f := &fakeRemote{heartbeat: func(context.Context) (json.RawMessage, error) { return nil, fmt.Errorf("REMOTE_OFFLINE") }}
	ep := openTest(t, f)
	ep.Request()
	if err := ep.Approve(true); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for ep.State().Status == "active" {
		if time.Now().After(deadline) {
			t.Fatal("lost remote did not revoke permission")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if state := ep.State(); state.Status != "interrupted" {
		t.Fatal(state)
	}
	_, err := ep.call(context.Background(), 1, "info", nil)
	if err == nil || !strings.Contains(err.Error(), "CONTROL_INTERRUPTED") || strings.Contains(err.Error(), "HUMAN_STOPPED") {
		t.Fatalf("wrong cause: %v", err)
	}
	if state := ep.Request(); state.Status != "pending" {
		t.Fatal(state)
	}
}
func (f *fakeRemote) AutomationGrant(context.Context, string, string) (uint64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gen++
	return f.gen, nil
}
func (f *fakeRemote) AutomationStop(context.Context, string, string) error { return nil }

type bearerTransport struct{ token string }

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}
func openTest(t *testing.T, f *fakeRemote) *Endpoint {
	t.Helper()
	ep, err := Open(Config{Session: "fixed", RemoteID: "12345", Remote: f})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ep.Close)
	return ep
}
func TestHTTPProtectionAndSDKDiscovery(t *testing.T) {
	ep := openTest(t, &fakeRemote{})
	for _, tc := range []struct {
		token, origin, host string
		want                int
	}{{"", "", "", 401}, {ep.Token, "https://evil.invalid", "", 403}, {ep.Token, "", "evil.invalid", 403}} {
		req, _ := http.NewRequest("POST", ep.URL, strings.NewReader(`{}`))
		req.Header.Set("Authorization", "Bearer "+tc.token)
		req.Header.Set("Origin", tc.origin)
		if tc.host != "" {
			req.Host = tc.host
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != tc.want {
			t.Fatalf("status %d want %d", res.StatusCode, tc.want)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ep.URL, HTTPClient: &http.Client{Transport: bearerTransport{ep.Token}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools.Tools) != 24 {
		t.Fatalf("tools %d", len(tools.Tools))
	}
	got, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "get_remote_info", Arguments: map[string]any{}})
	if err != nil || !got.IsError {
		t.Fatalf("unapproved call: %v %v", got, err)
	}
	_, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "request_control", Arguments: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if ep.State().Status != "pending" {
		t.Fatal(ep.State())
	}
	if err = ep.Approve(true); err != nil {
		t.Fatal(err)
	}
	got, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "get_remote_info", Arguments: map[string]any{}})
	if err != nil || got.IsError {
		t.Fatalf("approved call: %v %v", got, err)
	}
	ep.Stop("人員手動停止控制")
	got, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "keyboard_key", Arguments: map[string]any{"key": "Escape", "down": true}})
	if err != nil || !got.IsError {
		t.Fatalf("stopped input: %v %v", got, err)
	}
}
func TestLateScreenshotDiscardedAfterStop(t *testing.T) {
	f := &fakeRemote{block: make(chan struct{})}
	ep := openTest(t, f)
	ep.Request()
	if err := ep.Approve(true); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := ep.call(context.Background(), 1, "capture", nil); done <- err }()
	deadline := time.Now().Add(time.Second)
	for {
		f.mu.Lock()
		called := f.calls > 0
		f.mu.Unlock()
		if called {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("call not started")
		}
		time.Sleep(time.Millisecond)
	}
	ep.Stop("人員手動停止控制")
	close(f.block)
	if err := <-done; err == nil || !strings.Contains(err.Error(), "HUMAN_STOPPED") {
		t.Fatal(err)
	}
	if ep.Request().Status != "pending" {
		t.Fatal("reapproval not required")
	}
	if _, err := ep.call(context.Background(), 1, "info", nil); err == nil {
		t.Fatal("pending request granted itself")
	}
}
