package automcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"kvm/app/engine"
)

func reserveFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func postMCP(t *testing.T, url, token string, body any) (*http.Response, map[string]any) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp, out
}

func TestGlobalEndpointToolsAndPortValidation(t *testing.T) {
	if _, err := OpenGlobal(GlobalConfig{
		Port:       0,
		Token:      "tok",
		Connect:    func(context.Context, string) (GlobalStatus, error) { return GlobalStatus{}, nil },
		Disconnect: func(context.Context) (GlobalStatus, error) { return GlobalStatus{}, nil },
		Status:     func(context.Context) (GlobalStatus, error) { return GlobalStatus{}, nil },
	}); err == nil {
		t.Fatal("expected port 0 rejection for Global MCP")
	}

	port := reserveFreePort(t)
	connected := false
	g, err := OpenGlobal(GlobalConfig{
		Port:  port,
		Token: "global-secret-token",
		Connect: func(_ context.Context, id string) (GlobalStatus, error) {
			connected = true
			return GlobalStatus{FullRemoteAuth: true, Connected: true, RemoteID: id, SessionMCPStatus: "active"}, nil
		},
		Disconnect: func(context.Context) (GlobalStatus, error) {
			connected = false
			return GlobalStatus{FullRemoteAuth: true, Connected: false, SessionMCPStatus: "offline"}, nil
		},
		Status: func(context.Context) (GlobalStatus, error) {
			return GlobalStatus{FullRemoteAuth: true, Connected: connected, SessionMCPStatus: "offline"}, nil
		},
	})
	if err != nil {
		t.Fatalf("OpenGlobal failed: %v", err)
	}
	defer g.Close()

	// 驗證連接埠衝突不會自動退回隨機連接埠
	if _, err := OpenGlobal(GlobalConfig{
		Port:       port,
		Token:      "tok2",
		Connect:    func(context.Context, string) (GlobalStatus, error) { return GlobalStatus{}, nil },
		Disconnect: func(context.Context) (GlobalStatus, error) { return GlobalStatus{}, nil },
		Status:     func(context.Context) (GlobalStatus, error) { return GlobalStatus{}, nil },
	}); err == nil || !strings.Contains(err.Error(), "GLOBAL_MCP_PORT_CONFLICT") {
		t.Fatalf("expected GLOBAL_MCP_PORT_CONFLICT, got %v", err)
	}

	// 驗證未帶 Bearer Token 被拒絕
	resp, _ := postMCP(t, g.URL, "", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", resp.StatusCode)
	}

	// 驗證僅暴露三個 Global MCP 工具
	resp, out := postMCP(t, g.URL, "global-secret-token", map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	tools := out["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 3 {
		t.Fatalf("expected 3 global tools, got %d", len(tools))
	}

	// 呼叫 connect / connection_status / disconnect
	_, out = postMCP(t, g.URL, "global-secret-token", map[string]any{
		"jsonrpc": "2.0", "id": 3, "method": "tools/call",
		"params": map[string]any{"name": "connect", "arguments": map[string]any{"remote_id": "1234567890"}},
	})
	resText := out["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(resText, `"connected":true`) {
		t.Fatalf("unexpected connect result: %s", resText)
	}
}

type sessionTrackingRemote struct {
	mu       sync.Mutex
	calls    []string
	block    chan struct{}
	entering chan struct{}
}

func (s *sessionTrackingRemote) AutomationCall(ctx context.Context, sid, grant string, generation uint64, action string, args any) (json.RawMessage, error) {
	if action == "hello" {
		return json.RawMessage(`{"version":1,"role":3}`), nil
	}
	if action == "info" && s.block != nil {
		if s.entering != nil {
			select {
			case s.entering <- struct{}{}:
			default:
			}
		}
		select {
		case <-s.block:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	s.mu.Lock()
	s.calls = append(s.calls, sid+":"+action)
	s.mu.Unlock()
	return json.RawMessage(`{"role":3,"name":"remote-host"}`), nil
}
func (s *sessionTrackingRemote) AutomationGrant(context.Context, string, string) (uint64, error) {
	return 1, nil
}
func (s *sessionTrackingRemote) AutomationStop(context.Context, string, string) error { return nil }
func (s *sessionTrackingRemote) AutomationStartTransfer(context.Context, string, string, uint64, engine.TransferArgs, bool) (any, error) {
	return nil, nil
}
func (s *sessionTrackingRemote) AutomationTransfer(context.Context, string, string, string) (any, error) {
	return nil, nil
}

func TestAlwaysOnSessionLifecycleAndHumanLock(t *testing.T) {
	if _, err := OpenAlwaysOn(AlwaysOnConfig{Port: 0, Token: "tok", Remote: &sessionTrackingRemote{}}); err == nil {
		t.Fatal("expected port 0 rejection for AlwaysOn Session MCP")
	}

	port := reserveFreePort(t)
	remote := &sessionTrackingRemote{block: make(chan struct{}), entering: make(chan struct{}, 1)}
	ep, err := OpenAlwaysOn(AlwaysOnConfig{Port: port, Token: "session-secret", Remote: remote})
	if err != nil {
		t.Fatalf("OpenAlwaysOn failed: %v", err)
	}
	defer ep.Close()

	// 未連線時工具應明確回報 REMOTE_OFFLINE
	_, out := postMCP(t, ep.URL, "session-secret", map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "get_remote_info", "arguments": map[string]any{}},
	})
	res := out["result"].(map[string]any)
	if res["isError"] != true || !strings.Contains(res["content"].([]any)[0].(map[string]any)["text"].(string), "REMOTE_OFFLINE") {
		t.Fatalf("expected REMOTE_OFFLINE when detached, got %+v", res)
	}

	// 綁定第一個工作階段並自動授權
	if err := ep.AttachSession("sid-1", "1111111111", true); err != nil {
		t.Fatalf("AttachSession failed: %v", err)
	}

	// 模擬進行中 RPC 在 DetachSession 時立即中止，且不送往新 Session
	inflightDone := make(chan error, 1)
	go func() {
		_, err := ep.call(context.Background(), 1, "info", nil)
		inflightDone <- err
	}()
	select {
	case <-remote.entering:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for inflight call")
	}
	ep.DetachSession("斷線")
	select {
	case err := <-inflightDone:
		if err == nil {
			t.Fatal("expected inflight call to fail after DetachSession")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("inflight call did not abort on DetachSession")
	}

	// 重新綁定第二個工作階段，確認可以正常呼叫
	close(remote.block)
	remote.block = nil
	if err := ep.AttachSession("sid-2", "2222222222", true); err != nil {
		t.Fatalf("AttachSession sid-2 failed: %v", err)
	}
	_, out = postMCP(t, ep.URL, "session-secret", map[string]any{
		"jsonrpc": "2.0", "id": 2, "method": "tools/call",
		"params": map[string]any{"name": "get_remote_info", "arguments": map[string]any{}},
	})
	if out["result"].(map[string]any)["isError"] == true {
		t.Fatalf("expected success on sid-2, got %+v", out)
	}

	// 人工緊急停止鎖定後，AttachSession 與 request_control 皆不可自行恢復
	ep.SetHumanLock(true)
	ep.Stop("人員手動停止控制")
	if err := ep.AttachSession("sid-3", "2222222222", true); err == nil || !strings.Contains(err.Error(), "HUMAN_STOPPED_LOCKED") {
		t.Fatalf("expected HUMAN_STOPPED_LOCKED, got %v", err)
	}
	if st := ep.Request(); st.Status == "pending" || st.Status == "active" {
		t.Fatalf("human lock must prevent Request(), got %+v", st)
	}
	ep.SetHumanLock(false)
	if err := ep.AttachSession("sid-3", "2222222222", true); err != nil {
		t.Fatalf("expected AttachSession to succeed after unlock, got %v", err)
	}
}

type flakyHeartbeatRemote struct {
	sessionTrackingRemote
	failNext atomic.Bool
	grants   atomic.Int32
}

func (f *flakyHeartbeatRemote) AutomationCall(ctx context.Context, sid, grant string, generation uint64, action string, args any) (json.RawMessage, error) {
	if action == "heartbeat" && f.failNext.Swap(false) {
		return nil, context.DeadlineExceeded
	}
	return f.sessionTrackingRemote.AutomationCall(ctx, sid, grant, generation, action, args)
}

func (f *flakyHeartbeatRemote) AutomationGrant(context.Context, string, string) (uint64, error) {
	return uint64(f.grants.Add(1)), nil
}

func TestAutoResumeAfterHeartbeatTimeout(t *testing.T) {
	remote := &flakyHeartbeatRemote{}
	ep, err := Open(Config{
		Session:             "sid-flaky",
		RemoteID:            "3333333333",
		Port:                0,
		Remote:              remote,
		AutoResumeHeartbeat: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ep.Close()

	ep.Request()
	if err := ep.Approve(true); err != nil {
		t.Fatal(err)
	}
	if ep.State().Status != "active" {
		t.Fatalf("expected active, got %+v", ep.State())
	}

	// 模擬一次心跳逾時
	remote.failNext.Store(true)
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if remote.grants.Load() >= 2 && ep.State().Status == "active" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if remote.grants.Load() < 2 || ep.State().Status != "active" {
		t.Fatalf("expected automatic re-grant after heartbeat timeout, grants=%d state=%+v", remote.grants.Load(), ep.State())
	}

	// 人工停止後不得自動恢復
	ep.Stop("人員手動停止控制")
	time.Sleep(700 * time.Millisecond)
	if ep.State().Status != "stopped" {
		t.Fatalf("human stop must remain stopped, got %+v", ep.State())
	}
}
