package automcp

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// GlobalStatus 描述 Global MCP 回傳的整體連線與 Session MCP 狀態。
type GlobalStatus struct {
	FullRemoteAuth    bool   `json:"full_remote_auth"`
	SignalingOnline   bool   `json:"signaling_online"`
	Connected         bool   `json:"connected"`
	RemoteID          string `json:"remote_id,omitempty"`
	SessionID         string `json:"session_id,omitempty"`
	AuthState         string `json:"auth_state"`
	Role              int    `json:"role"`
	RoleName          string `json:"role_name,omitempty"`
	HumanStoppedLock  bool   `json:"human_stopped_lock"`
	SessionMCPRunning bool   `json:"session_mcp_running"`
	SessionMCPStatus  string `json:"session_mcp_status"`
	SessionMCPURL     string `json:"session_mcp_url,omitempty"`
	Message           string `json:"message,omitempty"`
}

// GlobalConfig 設定 Global MCP 的固定監聽埠、憑證與連線協調回呼。
type GlobalConfig struct {
	Port       int
	Token      string
	Connect    func(ctx context.Context, remoteID string) (GlobalStatus, error)
	Disconnect func(ctx context.Context) (GlobalStatus, error)
	Status     func(ctx context.Context) (GlobalStatus, error)
}

// GlobalEndpoint 提供獨立於遠端連線生命週期的 Global MCP Server。
type GlobalEndpoint struct {
	cfg       GlobalConfig
	listener  net.Listener
	server    *http.Server
	httpSlots chan struct{}
	URL       string
	once      sync.Once
}

type globalConnectArgs struct {
	RemoteID       string `json:"remote_id" jsonschema:"10-digit NanoDesk device ID (spaces or hyphens allowed)"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty" jsonschema:"Optional connection and auth timeout in seconds (default 25, max 60)"`
}

// OpenGlobal 啟動固定 Port 與持久化 Bearer Token 的 Global MCP Server。
func OpenGlobal(cfg GlobalConfig) (*GlobalEndpoint, error) {
	if cfg.Port < 1024 || cfg.Port > 65535 || cfg.Token == "" || cfg.Connect == nil || cfg.Disconnect == nil || cfg.Status == nil {
		return nil, fmt.Errorf("INVALID_GLOBAL_MCP_CONFIGURATION")
	}
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.Port)))
	if err != nil {
		return nil, fmt.Errorf("GLOBAL_MCP_PORT_CONFLICT (%d): %w", cfg.Port, err)
	}
	g := &GlobalEndpoint{
		cfg:       cfg,
		listener:  listener,
		httpSlots: make(chan struct{}, 16),
		URL:       "http://" + listener.Addr().String() + "/mcp",
	}
	srv := newMCPServer("NanoDesk-Global", "0.1.1")
	g.tools(srv)
	g.server = &http.Server{
		Handler:           protectHTTP(func() string { return g.listener.Addr().String() }, cfg.Token, g.httpSlots, srv),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	go func() { _ = g.server.Serve(listener) }()
	return g, nil
}

func (g *GlobalEndpoint) tools(s *mcpServer) {
	addTool(s, "connect", "Connect to an authorized remote NanoDesk device, authenticate using saved credentials, and bind Session MCP.", func(ctx context.Context, a globalConnectArgs) (*toolResult, error) {
		timeout := 25 * time.Second
		if a.TimeoutSeconds > 0 {
			if a.TimeoutSeconds > 60 {
				a.TimeoutSeconds = 60
			}
			timeout = time.Duration(a.TimeoutSeconds) * time.Second
		}
		callCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		status, err := g.cfg.Connect(callCtx, a.RemoteID)
		if err != nil {
			return nil, err
		}
		return result(status), nil
	})
	addTool(s, "disconnect", "Disconnect the active remote NanoDesk session while keeping Global MCP running.", func(ctx context.Context, _ empty) (*toolResult, error) {
		callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		status, err := g.cfg.Disconnect(callCtx)
		if err != nil {
			return nil, err
		}
		return result(status), nil
	})
	addTool(s, "connection_status", "Get current remote connection, authorization, human emergency stop lock, and Session MCP status.", func(ctx context.Context, _ empty) (*toolResult, error) {
		callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		status, err := g.cfg.Status(callCtx)
		if err != nil {
			return nil, err
		}
		return result(status), nil
	})
}

// Close 關閉 Global MCP HTTP Server。
func (g *GlobalEndpoint) Close() {
	g.once.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = g.server.Shutdown(ctx)
	})
}
