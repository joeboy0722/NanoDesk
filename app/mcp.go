package main

import (
	"context"
	"encoding/json"
	"fmt"
	"kvm/app/automcp"
	"kvm/app/engine"
	"kvm/app/native"
	"kvm/core/auth"
	"kvm/core/identity"
	"strings"
	"time"
)

type connectResult struct {
	status automcp.GlobalStatus
	err    error
}

type connectWaiter struct {
	target string
	sid    string
	ch     chan connectResult
}

// mcpUI owns its maps on the GUI thread. Network callbacks only post closures.
type mcpUI struct {
	closingTabs      map[string]bool
	closing          map[string]bool
	mcpSessions      map[string]bool
	engine           *engine.Engine
	endpoints        map[string]*automcp.Endpoint
	revisions        map[string]uint64
	busy             map[string]bool
	events           chan func()
	done             chan struct{}
	global           *automcp.GlobalEndpoint
	alwaysOn         *automcp.Endpoint
	alwaysOnSID      string
	humanStoppedLock bool
	waiter           *connectWaiter
	statusProvider   func() automcp.GlobalStatus
	connectStarter   func(target string) error
	disconnectAll    func()
}

func newMCPUI(e *engine.Engine) *mcpUI {
	return &mcpUI{
		closingTabs: map[string]bool{},
		closing:     map[string]bool{},
		mcpSessions: map[string]bool{},
		engine:      e,
		endpoints:   map[string]*automcp.Endpoint{},
		revisions:   map[string]uint64{},
		busy:        map[string]bool{},
		events:      make(chan func(), 128),
		done:        make(chan struct{}),
	}
}
func (m *mcpUI) post(fn func()) {
	select {
	case m.events <- fn:
	case <-m.done:
	}
}
func (m *mcpUI) drain() {
	for range 128 {
		select {
		case fn := <-m.events:
			fn()
		default:
			return
		}
	}
}

func (m *mcpUI) syncFullRemoteAuth(s identity.Settings) {
	for _, ep := range m.endpoints {
		ep.SetAutoResume(s.MCPAutoResumeHeartbeat)
	}
	if !s.FullRemoteAuth {
		if m.global != nil {
			m.global.Close()
			m.global = nil
		}
		if m.alwaysOn != nil {
			m.alwaysOn.Close()
			m.alwaysOn = nil
			m.alwaysOnSID = ""
		}
		return
	}
	if m.global == nil {
		g, err := automcp.OpenGlobal(automcp.GlobalConfig{
			Port:       s.GlobalMCPPort,
			Token:      s.GlobalMCPToken,
			Connect:    m.globalConnect,
			Disconnect: m.globalDisconnect,
			Status:     m.globalStatus,
		})
		if err != nil {
			native.Error("無法啟動 Global MCP：" + err.Error())
		} else {
			m.global = g
		}
	}
	if m.alwaysOn == nil {
		ep, err := automcp.OpenAlwaysOn(automcp.AlwaysOnConfig{
			Port:   s.SessionMCPPort,
			Token:  s.SessionMCPToken,
			Remote: m.engine,
			Changed: func(st automcp.State) {
				m.post(func() {
					if m.alwaysOn != nil && m.alwaysOnSID != "" {
						m.renderAlwaysOn(m.alwaysOnSID, st)
					}
				})
			},
		})
		if err != nil {
			native.Error("無法啟動 Session MCP：" + err.Error())
		} else {
			ep.SetHumanLock(m.humanStoppedLock)
			m.alwaysOn = ep
		}
	}
}

func (m *mcpUI) callOnUI(ctx context.Context, fn func() (automcp.GlobalStatus, error)) (automcp.GlobalStatus, error) {
	ch := make(chan connectResult, 1)
	m.post(func() {
		st, err := fn()
		ch <- connectResult{status: st, err: err}
	})
	select {
	case res := <-ch:
		return res.status, res.err
	case <-ctx.Done():
		return automcp.GlobalStatus{}, ctx.Err()
	case <-m.done:
		return automcp.GlobalStatus{}, fmt.Errorf("APP_CLOSED")
	}
}

func (m *mcpUI) globalStatus(ctx context.Context) (automcp.GlobalStatus, error) {
	return m.callOnUI(ctx, func() (automcp.GlobalStatus, error) {
		return m.buildStatus(), nil
	})
}

func (m *mcpUI) buildStatus() automcp.GlobalStatus {
	var st automcp.GlobalStatus
	if m.statusProvider != nil {
		st = m.statusProvider()
	}
	st.FullRemoteAuth = m.engine.Settings().FullRemoteAuth
	st.SignalingOnline = m.engine.SignalingOnline()
	st.HumanStoppedLock = m.humanStoppedLock
	if m.alwaysOn != nil {
		epState := m.alwaysOn.State()
		st.SessionMCPRunning = epState.Status != "closed"
		st.SessionMCPStatus = epState.Status
		st.SessionMCPURL = m.alwaysOn.URL
		if st.Message == "" {
			st.Message = epState.Message
		}
	} else {
		st.SessionMCPStatus = "disabled"
	}
	if st.Role > 0 {
		st.RoleName = auth.Role(st.Role).String()
	}
	return st
}

func (m *mcpUI) globalConnect(ctx context.Context, rawID string) (automcp.GlobalStatus, error) {
	target := strings.NewReplacer(" ", "", "-", "").Replace(rawID)
	if len(target) != 10 {
		return automcp.GlobalStatus{}, fmt.Errorf("INVALID_REMOTE_ID: 請輸入十位數字裝置 ID")
	}
	for _, r := range target {
		if r < '0' || r > '9' {
			return automcp.GlobalStatus{}, fmt.Errorf("INVALID_REMOTE_ID: ID 只能包含數字")
		}
	}
	waitCh := make(chan connectResult, 1)
	var immediate *connectResult
	m.post(func() {
		if !m.engine.Settings().FullRemoteAuth {
			immediate = &connectResult{err: fmt.Errorf("FULL_REMOTE_AUTH_DISABLED")}
			waitCh <- *immediate
			return
		}
		if m.humanStoppedLock {
			immediate = &connectResult{err: fmt.Errorf("HUMAN_STOPPED_LOCKED: 人員已緊急停止控制，請先由使用者解除停止狀態")}
			waitCh <- *immediate
			return
		}
		if m.alwaysOn == nil {
			immediate = &connectResult{err: fmt.Errorf("SESSION_MCP_UNAVAILABLE")}
			waitCh <- *immediate
			return
		}
		cur := m.buildStatus()
		if cur.Connected {
			if cur.RemoteID == target && cur.AuthState == "authenticated" && cur.SessionMCPStatus == "active" {
				waitCh <- connectResult{status: cur}
				return
			}
			waitCh <- connectResult{err: fmt.Errorf("ALREADY_CONNECTED: 目前已連線至 %s，請先呼叫 disconnect", cur.RemoteID)}
			return
		}
		if m.waiter != nil {
			waitCh <- connectResult{err: fmt.Errorf("CONNECT_IN_PROGRESS")}
			return
		}
		var matched *identity.SavedComputer
		for _, c := range m.engine.History() {
			if c.ID == target {
				cp := c
				matched = &cp
				break
			}
		}
		if matched == nil || matched.Password == "" {
			waitCh <- connectResult{err: fmt.Errorf("NO_SAVED_CREDENTIALS: 目標裝置尚未儲存有效連線密碼")}
			return
		}
		if !matched.AllowAI {
			waitCh <- connectResult{err: fmt.Errorf("DEVICE_AI_NOT_ALLOWED: 使用者尚未在歷史連線清單允許 AI 連線至該裝置")}
			return
		}
		if m.connectStarter == nil {
			waitCh <- connectResult{err: fmt.Errorf("INTERNAL_ERROR")}
			return
		}
		m.waiter = &connectWaiter{target: target, ch: waitCh}
		if err := m.connectStarter(target); err != nil {
			m.waiter = nil
			waitCh <- connectResult{err: err}
		}
	})
	select {
	case res := <-waitCh:
		return res.status, res.err
	case <-ctx.Done():
		m.post(func() {
			if m.waiter != nil && m.waiter.ch == waitCh {
				m.waiter = nil
			}
		})
		return automcp.GlobalStatus{}, fmt.Errorf("TIMEOUT: %w", ctx.Err())
	case <-m.done:
		return automcp.GlobalStatus{}, fmt.Errorf("APP_CLOSED")
	}
}

func (m *mcpUI) globalDisconnect(ctx context.Context) (automcp.GlobalStatus, error) {
	return m.callOnUI(ctx, func() (automcp.GlobalStatus, error) {
		if m.waiter != nil {
			m.finishWaiter(fmt.Errorf("DISCONNECTED"))
		}
		if m.disconnectAll != nil {
			m.disconnectAll()
		}
		if m.alwaysOn != nil {
			m.alwaysOnSID = ""
			m.alwaysOn.DetachSession("已中斷遠端連線")
		}
		return m.buildStatus(), nil
	})
}

func (m *mcpUI) finishWaiter(err error) {
	if m.waiter == nil {
		return
	}
	w := m.waiter
	m.waiter = nil
	if err != nil {
		w.ch <- connectResult{err: err}
	} else {
		w.ch <- connectResult{status: m.buildStatus()}
	}
}

func (m *mcpUI) isMCPSession(sid string) bool {
	return m.mcpSessions[sid]
}

func (m *mcpUI) onSessionOpen(sid, target string) {
	if m.waiter != nil && m.waiter.target == target {
		m.waiter.sid = sid
		m.mcpSessions[sid] = true
	}
}

func (m *mcpUI) onSessionAuthSuccess(sid, remoteID string) {
	if !m.mcpSessions[sid] || m.alwaysOn == nil || !m.engine.Settings().FullRemoteAuth {
		return
	}
	if m.humanStoppedLock {
		m.finishWaiter(fmt.Errorf("HUMAN_STOPPED_LOCKED: 人員已緊急停止控制，請先由使用者解除停止狀態"))
		return
	}
	m.alwaysOnSID = sid
	ep := m.alwaysOn
	go func() {
		err := ep.AttachSession(sid, remoteID, true)
		m.post(func() {
			if m.alwaysOnSID != sid {
				return
			}
			if err != nil {
				m.finishWaiter(err)
				return
			}
			m.renderAlwaysOn(sid, ep.State())
			m.finishWaiter(nil)
		})
	}()
}

func (m *mcpUI) onSessionAuthFail(sid, message string) {
	if m.waiter != nil && (m.waiter.sid == "" || m.waiter.sid == sid) {
		m.finishWaiter(fmt.Errorf("AUTH_FAILED: %s", message))
	}
}

func (m *mcpUI) onConnectError(code, message string) {
	if m.waiter != nil {
		m.finishWaiter(fmt.Errorf("%s: %s", code, message))
	}
}

func (m *mcpUI) clearHumanLock() {
	m.humanStoppedLock = false
	if m.alwaysOn != nil {
		m.alwaysOn.SetHumanLock(false)
	}
}

func (m *mcpUI) enable(sid, id string, port int) {
	if m.alwaysOn != nil && m.alwaysOnSID == sid {
		m.renderAlwaysOn(sid, m.alwaysOn.State())
		return
	}
	if m.endpoints[sid] != nil || m.busy[sid] {
		return
	}
	m.busy[sid] = true
	m.revisions[sid]++
	rev := m.revisions[sid]
	go func() {
		ep, err := automcp.Open(automcp.Config{Session: sid, RemoteID: id, Port: port, Remote: m.engine, AutoResumeHeartbeat: m.engine.Settings().MCPAutoResumeHeartbeat, Changed: func(_ automcp.State) {
			m.post(func() {
				if m.revisions[sid] == rev {
					if current := m.endpoints[sid]; current != nil {
						m.render(sid, current.State())
					}
				}
			})
		}})
		m.post(func() {
			m.busy[sid] = false
			if m.revisions[sid] != rev {
				if ep != nil {
					ep.Close()
				}
				return
			}
			if err != nil {
				native.MCP(sid, "", err.Error(), false, false, false)
				native.Error("無法啟用 MCP：" + err.Error())
				return
			}
			m.endpoints[sid] = ep
			m.render(sid, ep.State())
		})
	}()
}

func (m *mcpUI) renderAlwaysOn(sid string, s automcp.State) {
	if m.alwaysOn == nil {
		return
	}
	config := map[string]any{"mcpServers": map[string]any{"nanodesk-session": map[string]any{"url": m.alwaysOn.URL, "headers": map[string]string{"Authorization": "Bearer " + m.alwaysOn.Token}}}}
	raw, _ := json.MarshalIndent(config, "", "  ")
	// 雙 MCP 模式下不傳遞 pending=true，避免自動授權時彈出單分頁 MCP 視窗；僅保留黃色控制邊框。
	native.MCP(sid, string(raw), s.Status+" — "+s.Message, s.Status == "active" || s.Status == "granting", s.Status != "closed" && s.Status != "offline", false)
}

func (m *mcpUI) render(sid string, s automcp.State) {
	connection := ""
	if ep := m.endpoints[sid]; ep != nil {
		config := map[string]any{"mcpServers": map[string]any{"nanodesk-" + s.RemoteID: map[string]any{"url": ep.URL, "headers": map[string]string{"Authorization": "Bearer " + ep.Token}}}}
		raw, _ := json.MarshalIndent(config, "", "  ")
		connection = string(raw)
	}
	native.MCP(sid, connection, s.Status+" — "+s.Message, s.Status == "active" || s.Status == "granting", s.Status != "closed", s.Status == "pending")
}
func (m *mcpUI) stop(sid string) {
	if m.alwaysOn != nil && m.alwaysOnSID == sid {
		m.humanStoppedLock = true
		m.alwaysOn.SetHumanLock(true)
		m.alwaysOn.Stop("人員手動停止控制")
		m.renderAlwaysOn(sid, m.alwaysOn.State())
		return
	}
	if ep := m.endpoints[sid]; ep != nil {
		ep.Stop("人員手動停止控制")
		m.render(sid, ep.State())
	}
}
func (m *mcpUI) approve(sid string, yes bool) {
	if m.alwaysOn != nil && m.alwaysOnSID == sid {
		if yes {
			m.clearHumanLock()
		}
		ep := m.alwaysOn
		go func() {
			if yes && ep.State().Status == "stopped" {
				_ = ep.AttachSession(sid, ep.State().RemoteID, true)
				return
			}
			_ = ep.Approve(yes)
		}()
		return
	}
	if ep := m.endpoints[sid]; ep != nil {
		go func() { _ = ep.Approve(yes) }()
	}
}
func (m *mcpUI) close(sid string) {
	delete(m.closing, sid)
	delete(m.mcpSessions, sid)
	m.revisions[sid]++
	delete(m.busy, sid)
	if m.waiter != nil && m.waiter.sid == sid {
		m.finishWaiter(fmt.Errorf("REMOTE_OFFLINE: 遠端連線已結束"))
	}
	if m.alwaysOn != nil && m.alwaysOnSID == sid {
		m.alwaysOnSID = ""
		m.alwaysOn.DetachSession("遠端連線已中斷")
	}
	if ep := m.endpoints[sid]; ep != nil {
		ep.Stop("MCP 已關閉")
		delete(m.endpoints, sid)
		go ep.Close()
	}
	native.MCP(sid, "", "MCP 尚未啟用", false, false, false)
	if m.closingTabs[sid] {
		delete(m.closingTabs, sid)
		native.RequestClose(sid)
	}
}
func (m *mcpUI) jobs(sid string, closing bool) {
	if closing {
		m.closing[sid] = true
		if m.alwaysOn != nil && m.alwaysOnSID == sid {
			m.alwaysOn.Stop("正在關閉分頁，等待人員選擇保留或停止工作")
			m.renderAlwaysOn(sid, m.alwaysOn.State())
		} else if ep := m.endpoints[sid]; ep != nil {
			ep.BeginClose()
			m.render(sid, ep.State())
		}
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		items, err := m.engine.HumanWorkList(ctx, sid)
		m.post(func() {
			active := false
			for _, item := range items {
				if item.State == "running" || item.State == "paused" || item.State == "preparing" {
					active = true
				}
			}
			if closing && err == nil && !active {
				m.close(sid)
				return
			}
			notice := "可管理 Shell 與傳輸工作。停止 Shell 會重設 PowerShell 狀態；取消傳輸保留已完成檔案。"
			if m.closing[sid] {
				notice = "關閉 MCP 前，請停止不想保留的工作。按「保留其餘工作並關閉 MCP」後，其餘工作持續執行。"
			}
			if err != nil {
				notice += "\n工作清單查詢失敗：" + err.Error()
			}
			native.WorkList(sid, items, m.closing[sid], notice)
		})
	}()
}
func (m *mcpUI) jobAction(sid, text string) {
	var a struct{ ID, Kind, Action string }
	if json.Unmarshal([]byte(text), &a) != nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		value, err := m.engine.HumanWorkAction(ctx, sid, a.ID, a.Kind, a.Action)
		m.post(func() {
			if err != nil {
				native.WorkDetail(sid, err.Error())
			} else {
				raw, _ := json.MarshalIndent(value, "", "  ")
				native.WorkDetail(sid, string(raw))
			}
			if a.Action != "output" {
				m.jobs(sid, false)
			}
		})
	}()
}
func (m *mcpUI) closeAll() {
	close(m.done)
	if m.global != nil {
		m.global.Close()
		m.global = nil
	}
	if m.alwaysOn != nil {
		m.alwaysOn.Close()
		m.alwaysOn = nil
	}
	for _, ep := range m.endpoints {
		ep.Close()
	}
}
