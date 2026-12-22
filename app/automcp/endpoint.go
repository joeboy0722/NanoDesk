// Package automcp exposes one already-connected remote through loopback MCP.
// It is deliberately APP-only: no SDK dependency belongs in Web or the broker.
package automcp

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"kvm/app/engine"
)

type Remote interface {
	AutomationCall(context.Context, string, string, uint64, string, any) (json.RawMessage, error)
	AutomationGrant(context.Context, string, string) (uint64, error)
	AutomationStop(context.Context, string, string) error
	AutomationStartTransfer(context.Context, string, string, uint64, engine.TransferArgs, bool) (any, error)
	AutomationTransfer(context.Context, string, string, string) (any, error)
}
type State struct {
	Status   string `json:"status"`
	RemoteID string `json:"remote_id"`
	Role     int    `json:"role"`
	Message  string `json:"message,omitempty"`
}
type Config struct {
	Session, RemoteID   string
	Port                int
	Remote              Remote
	AutoResumeHeartbeat bool
	// Callbacks run off the GUI thread and must enqueue UI work, never call Win32.
	Changed func(State)
	Request func()
}
type Endpoint struct {
	mu          sync.Mutex
	transition  sync.Mutex
	cfg         Config
	state       State
	grant       string
	generation  uint64
	revision    uint64
	stopDone    chan struct{}
	inflight    int
	active      context.Context
	cancel      context.CancelFunc
	server      *http.Server
	listener    net.Listener
	URL, Token  string
	done        chan struct{}
	httpSlots   chan struct{}
	once        sync.Once
	alwaysOn    bool
	humanLocked bool
	autoResume  bool
}

// AlwaysOnConfig 設定常駐 Session MCP 的固定連接埠與持久化憑證。
type AlwaysOnConfig struct {
	Port    int
	Token   string
	Remote  Remote
	Changed func(State)
	Request func()
}

func randomID() string {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}
func Open(cfg Config) (*Endpoint, error) {
	if cfg.Remote == nil || cfg.Session == "" || cfg.RemoteID == "" || cfg.Port < 0 || cfg.Port > 65535 {
		return nil, fmt.Errorf("INVALID_CONFIGURATION")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	raw, err := cfg.Remote.AutomationCall(ctx, cfg.Session, "", 0, "hello", nil)
	if err != nil {
		return nil, err
	}
	var hello struct {
		Role    int `json:"role"`
		Version int `json:"version"`
	}
	if json.Unmarshal(raw, &hello) != nil || hello.Version != 1 || hello.Role < 1 {
		return nil, fmt.Errorf("REMOTE_NOT_AUTHENTICATED")
	}
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.Port)))
	if err != nil {
		return nil, err
	}
	ep := &Endpoint{cfg: cfg, listener: listener, Token: randomID(), done: make(chan struct{}), httpSlots: make(chan struct{}, 16), state: State{Status: "waiting", RemoteID: cfg.RemoteID, Role: hello.Role}, autoResume: cfg.AutoResumeHeartbeat}
	ep.URL = "http://" + listener.Addr().String() + "/mcp"
	srv := newMCPServer("NanoDesk-"+cfg.RemoteID, "0.1.1")
	ep.tools(srv)
	ep.server = &http.Server{Handler: ep.protect(srv), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	go func() { _ = ep.server.Serve(listener) }()
	go ep.heartbeat()
	ep.changed()
	return ep, nil
}
// OpenAlwaysOn 啟動固定 Port 與 Token 的常駐 Session MCP Server，初始為 offline 狀態。
func OpenAlwaysOn(cfg AlwaysOnConfig) (*Endpoint, error) {
	if cfg.Remote == nil || cfg.Port < 1024 || cfg.Port > 65535 || cfg.Token == "" {
		return nil, fmt.Errorf("INVALID_SESSION_MCP_CONFIGURATION")
	}
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.Port)))
	if err != nil {
		return nil, fmt.Errorf("SESSION_MCP_PORT_CONFLICT (%d): %w", cfg.Port, err)
	}
	ep := &Endpoint{
		cfg:        Config{Port: cfg.Port, Remote: cfg.Remote, Changed: cfg.Changed, Request: cfg.Request},
		listener:   listener,
		Token:      cfg.Token,
		done:       make(chan struct{}),
		httpSlots:  make(chan struct{}, 16),
		state:      State{Status: "offline", Message: "尚未連線至遠端裝置"},
		alwaysOn:   true,
		autoResume: true,
	}
	ep.URL = "http://" + listener.Addr().String() + "/mcp"
	srv := newMCPServer("NanoDesk-Session", "0.1.1")
	ep.tools(srv)
	ep.server = &http.Server{Handler: ep.protect(srv), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	go func() { _ = ep.server.Serve(listener) }()
	go ep.heartbeat()
	ep.changed()
	return ep, nil
}

// AttachSession 將已通過遠端驗證的 Session 綁定至常駐 Session MCP，並在 autoApprove 時自動完成本機授權。
func (e *Endpoint) AttachSession(sid, remoteID string, autoApprove bool) error {
	if sid == "" || remoteID == "" {
		return fmt.Errorf("INVALID_SESSION")
	}
	e.DetachSession("切換遠端工作階段")

	e.mu.Lock()
	if e.humanLocked {
		e.mu.Unlock()
		return fmt.Errorf("HUMAN_STOPPED_LOCKED: 人員已緊急停止 AI 控制，請先由使用者解除停止狀態")
	}
	remote := e.cfg.Remote
	e.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	raw, err := remote.AutomationCall(ctx, sid, "", 0, "hello", nil)
	if err != nil {
		return err
	}
	var hello struct {
		Role    int `json:"role"`
		Version int `json:"version"`
	}
	if json.Unmarshal(raw, &hello) != nil || hello.Version != 1 || hello.Role < 1 {
		return fmt.Errorf("REMOTE_NOT_AUTHENTICATED")
	}

	e.mu.Lock()
	if e.state.Status == "closed" {
		e.mu.Unlock()
		return fmt.Errorf("MCP_CLOSED")
	}
	if e.humanLocked {
		e.mu.Unlock()
		return fmt.Errorf("HUMAN_STOPPED_LOCKED: 人員已緊急停止 AI 控制，請先由使用者解除停止狀態")
	}
	e.revision++
	e.cfg.Session = sid
	e.cfg.RemoteID = remoteID
	e.grant = ""
	e.generation = 0
	e.state = State{Status: "waiting", RemoteID: remoteID, Role: hello.Role, Message: "等待授權"}
	if autoApprove {
		e.state.Status = "pending"
		e.state.Message = "自動完成本機授權中"
	}
	e.mu.Unlock()
	e.changed()

	if autoApprove {
		return e.Approve(true)
	}
	return nil
}

// DetachSession 解除當前綁定的遠端 Session（保留 HTTP Listener 繼續運行），並取消所有進行中的 RPC。
func (e *Endpoint) DetachSession(message string) {
	e.mu.Lock()
	if e.state.Status == "closed" {
		e.mu.Unlock()
		return
	}
	prevSession := e.cfg.Session
	prevGrant := e.grant
	wasActive := e.state.Status == "active" || e.state.Status == "granting"
	e.revision++
	if e.cancel != nil {
		e.cancel()
		e.cancel = nil
	}
	e.cfg.Session = ""
	e.cfg.RemoteID = ""
	e.grant = ""
	e.generation = 0
	e.state = State{Status: "offline", Message: message}
	remote := e.cfg.Remote
	e.mu.Unlock()
	e.changed()

	if wasActive && prevSession != "" && prevGrant != "" && remote != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = remote.AutomationStop(ctx, prevSession, prevGrant)
		}()
	}
}

// SetHumanLock 設定或解除「人工緊急停止」鎖定狀態。
func (e *Endpoint) SetHumanLock(locked bool) {
	e.mu.Lock()
	e.humanLocked = locked
	e.mu.Unlock()
}

// HumanLocked 回傳目前是否處於人工緊急停止鎖定狀態。
func (e *Endpoint) HumanLocked() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.humanLocked
}

// SetAutoResume 設定心跳逾時後是否自動恢復控制（無需重新人工許可）。
func (e *Endpoint) SetAutoResume(enabled bool) {
	e.mu.Lock()
	e.autoResume = enabled
	e.mu.Unlock()
}

func protectHTTP(addr func() string, expectedToken string, slots chan struct{}, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil || host != "127.0.0.1" || r.Host != addr() {
			http.Error(w, "loopback only", http.StatusForbidden)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+addr() {
			http.Error(w, "invalid origin", http.StatusForbidden)
			return
		}
		auth := r.Header.Get("Authorization")
		token := strings.TrimPrefix(auth, "Bearer ")
		if !strings.HasPrefix(auth, "Bearer ") || subtle.ConstantTimeCompare([]byte(token), []byte(expectedToken)) != 1 {
			http.Error(w, "bearer token required", http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/mcp" {
			http.NotFound(w, r)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "MCP busy", http.StatusTooManyRequests)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func (e *Endpoint) protect(next http.Handler) http.Handler {
	return protectHTTP(func() string { return e.listener.Addr().String() }, e.Token, e.httpSlots, next)
}
func (e *Endpoint) State() State { e.mu.Lock(); defer e.mu.Unlock(); return e.state }
func (e *Endpoint) changed() {
	if f := e.cfg.Changed; f != nil {
		f(e.State())
	}
}
func (e *Endpoint) Request() State {
	e.mu.Lock()
	if e.humanLocked || e.cfg.Session == "" || e.state.Status == "offline" || e.state.Status == "closed" || e.state.Status == "closing" || e.state.Status == "pending" || e.state.Status == "active" || e.state.Status == "granting" {
		s := e.state
		if e.humanLocked {
			s.Message = "人員已緊急停止控制，請先由使用者解除停止狀態"
		}
		e.mu.Unlock()
		return s
	}
	if e.state.Status == "interrupted" && e.autoResume {
		e.mu.Unlock()
		e.tryAutoResume()
		return e.State()
	}
	e.revision++
	e.state.Status = "pending"
	e.state.Message = "等待人員確認"
	e.mu.Unlock()
	e.changed()
	if e.cfg.Request != nil {
		e.cfg.Request()
	}
	return e.State()
}

// Approve is called only from the human UI, never exposed as an MCP tool.
func (e *Endpoint) Approve(approved bool) error {
	e.mu.Lock()
	stopped := e.stopDone
	e.mu.Unlock()
	if stopped != nil {
		select {
		case <-stopped:
		case <-time.After(6 * time.Second):
			return fmt.Errorf("STOP_NOT_CONFIRMED")
		}
	}
	e.transition.Lock()
	defer e.transition.Unlock()
	e.mu.Lock()
	if e.state.Status != "pending" || e.cfg.Session == "" {
		e.mu.Unlock()
		return fmt.Errorf("NO_PENDING_REQUEST")
	}
	if approved && e.humanLocked {
		e.mu.Unlock()
		return fmt.Errorf("HUMAN_STOPPED_LOCKED: 人員已緊急停止 AI 控制，請先由使用者解除停止狀態")
	}
	if !approved {
		e.state.Status = "denied"
		e.state.Message = "人員拒絕控制"
		e.mu.Unlock()
		e.changed()
		return nil
	}
	revision := e.revision
	sid := e.cfg.Session
	grant := randomID()[:32]
	e.grant = grant
	e.state.Status = "granting"
	e.mu.Unlock()
	e.changed()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	generation, err := e.cfg.Remote.AutomationGrant(ctx, sid, grant)
	e.mu.Lock()
	if e.revision != revision || e.state.Status != "granting" {
		e.mu.Unlock()
		return fmt.Errorf("HUMAN_STOPPED: 人員手動停止控制")
	}
	if err != nil {
		e.state.Status = "offline"
		e.state.Message = err.Error()
	} else {
		e.generation = generation
		e.active, e.cancel = context.WithCancel(context.Background())
		e.state.Status = "active"
		e.state.Message = "AI 正在控制，Esc 停止"
	}
	e.mu.Unlock()
	e.changed()
	return err
}

// Stop invalidates local calls synchronously; remote stop uses an independent lane.
func (e *Endpoint) Stop(message string) {
	e.stop("stopped", message, nil)
}
func (e *Endpoint) stop(status, message string, revision *uint64) {
	e.mu.Lock()
	if e.state.Status == "closed" || (revision != nil && (e.state.Status != "active" || e.revision != *revision)) {
		e.mu.Unlock()
		return
	}
	e.revision++
	if e.cancel != nil {
		e.cancel()
		e.cancel = nil
	}
	sid := e.cfg.Session
	grant := e.grant
	done := make(chan struct{})
	e.stopDone = done
	e.state.Status = status
	e.state.Message = message
	e.mu.Unlock()
	e.changed()
	go func() {
		defer close(done)
		if sid == "" {
			return
		}
		e.transition.Lock()
		defer e.transition.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = e.cfg.Remote.AutomationStop(ctx, sid, grant)
	}()
}
func (e *Endpoint) Close() {
	e.once.Do(func() {
		e.Stop("MCP 已關閉")
		e.mu.Lock()
		e.state.Status = "closed"
		e.mu.Unlock()
		close(e.done)
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = e.server.Shutdown(ctx)
		e.changed()
	})
}
func (e *Endpoint) BeginClose() {
	e.Stop("正在關閉 MCP，等待人員選擇保留或停止工作")
	e.mu.Lock()
	if e.state.Status != "closed" {
		e.state.Status = "closing"
	}
	e.mu.Unlock()
	e.changed()
}
func (e *Endpoint) sessionID() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg.Session
}
func (e *Endpoint) call(ctx context.Context, role int, action string, args any) (json.RawMessage, error) {
	return e.invoke(ctx, role, func(ctx context.Context, grant string, generation uint64) (json.RawMessage, error) {
		sid := e.sessionID()
		if sid == "" {
			return nil, fmt.Errorf("REMOTE_OFFLINE")
		}
		return e.cfg.Remote.AutomationCall(ctx, sid, grant, generation, action, args)
	})
}
func (e *Endpoint) invoke(ctx context.Context, role int, fn func(context.Context, string, uint64) (json.RawMessage, error)) (json.RawMessage, error) {
	e.mu.Lock()
	if e.state.Status != "active" {
		state := e.state
		e.mu.Unlock()
		return nil, controlFailure(state)
	}
	if e.state.Role < role {
		e.mu.Unlock()
		return nil, fmt.Errorf("PERMISSION_DENIED")
	}
	if e.inflight >= 4 {
		e.mu.Unlock()
		return nil, fmt.Errorf("MCP_BUSY")
	}
	e.inflight++
	defer func() { e.mu.Lock(); e.inflight--; e.mu.Unlock() }()
	grant, generation, revision, active := e.grant, e.generation, e.revision, e.active
	e.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	stop := context.AfterFunc(active, cancel)
	defer stop()
	data, err := fn(ctx, grant, generation)
	e.mu.Lock()
	valid := e.state.Status == "active" && e.revision == revision
	state := e.state
	e.mu.Unlock()
	if !valid {
		return nil, controlFailure(state)
	}
	return data, err
}
func controlFailure(state State) error {
	if state.Status == "offline" {
		return fmt.Errorf("REMOTE_OFFLINE: %s", state.Message)
	}
	if state.Status == "interrupted" {
		return fmt.Errorf("CONTROL_INTERRUPTED: %s", state.Message)
	}
	return fmt.Errorf("HUMAN_STOPPED: 人員手動停止控制；請 request_control 並等待人員確認")
}

func (e *Endpoint) tryAutoResume() {
	e.mu.Lock()
	stopped := e.stopDone
	e.mu.Unlock()
	if stopped != nil {
		select {
		case <-stopped:
		case <-time.After(6 * time.Second):
			return
		}
	}
	e.transition.Lock()
	defer e.transition.Unlock()
	e.mu.Lock()
	if e.state.Status != "interrupted" || !e.autoResume || e.humanLocked || e.cfg.Session == "" {
		e.mu.Unlock()
		return
	}
	sid := e.cfg.Session
	revision := e.revision
	grant := randomID()[:32]
	e.grant = grant
	e.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	generation, err := e.cfg.Remote.AutomationGrant(ctx, sid, grant)
	if err != nil {
		return
	}
	e.mu.Lock()
	if e.revision != revision || e.state.Status != "interrupted" || e.humanLocked {
		e.mu.Unlock()
		return
	}
	e.generation = generation
	e.active, e.cancel = context.WithCancel(context.Background())
	e.state.Status = "active"
	e.state.Message = "AI 正在控制，Esc 停止"
	e.mu.Unlock()
	e.changed()
}

// Heartbeats have their own execution budget. Four concurrent user tools must
// not prevent lease renewal, and delayed results belong only to their grant.
func (e *Endpoint) renewHeartbeat() {
	e.mu.Lock()
	if e.state.Status == "interrupted" {
		shouldResume := e.autoResume && !e.humanLocked && e.cfg.Session != ""
		e.mu.Unlock()
		if shouldResume {
			e.tryAutoResume()
		}
		return
	}
	if e.state.Status != "active" {
		e.mu.Unlock()
		return
	}
	sid, grant, generation, revision, active, autoResume := e.cfg.Session, e.grant, e.generation, e.revision, e.active, e.autoResume
	e.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	stop := context.AfterFunc(active, cancel)
	defer stop()
	raw, err := e.cfg.Remote.AutomationCall(ctx, sid, grant, generation, "heartbeat", nil)
	var value struct {
		Role int `json:"role"`
	}
	if err == nil && (json.Unmarshal(raw, &value) != nil || value.Role < 1 || value.Role > 3) {
		err = fmt.Errorf("INVALID_HEARTBEAT_RESPONSE")
	}
	if err != nil {
		msg := "心跳確認失敗，控制已暫停，請重新申請：" + err.Error()
		if autoResume {
			msg = "心跳逾時，正在自動恢復控制：" + err.Error()
		}
		e.stop("interrupted", msg, &revision)
		return
	}
	e.mu.Lock()
	if e.state.Status == "active" && e.revision == revision {
		e.state.Role = value.Role
	}
	e.mu.Unlock()
}
func (e *Endpoint) heartbeat() {
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-e.done:
			return
		case <-tick.C:
			e.renewHeartbeat()
		}
	}
}
