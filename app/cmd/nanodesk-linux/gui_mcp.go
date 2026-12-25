//go:build linux && !android && cgo

package main

/*
#include "ui.h"
*/
import "C"

import (
	"context"
	"fmt"
	"strings"

	"kvm/app/automcp"
	"kvm/app/engine"
	"kvm/core/auth"
	"kvm/core/identity"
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
	if m.alwaysOn != nil {
		m.alwaysOn.SetAutoResume(s.MCPAutoResumeHeartbeat)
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
		if err == nil {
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
						m.renderState(m.alwaysOnSID, st)
					}
				})
			},
		})
		if err == nil {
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

func (m *mcpUI) globalConnect(ctx context.Context, targetID string) (automcp.GlobalStatus, error) {
	target := strings.NewReplacer(" ", "", "-", "").Replace(targetID)
	if len(target) == 0 {
		return automcp.GlobalStatus{}, fmt.Errorf("INVALID_TARGET_ID")
	}
	ch := make(chan connectResult, 1)
	m.post(func() {
		if m.waiter != nil {
			ch <- connectResult{err: fmt.Errorf("CONNECT_IN_PROGRESS")}
			return
		}
		if m.connectStarter == nil {
			ch <- connectResult{err: fmt.Errorf("CONNECT_UNAVAILABLE")}
			return
		}
		if err := m.connectStarter(target); err != nil {
			ch <- connectResult{err: err}
			return
		}
		m.waiter = &connectWaiter{target: target, ch: ch}
	})
	select {
	case res := <-ch:
		return res.status, res.err
	case <-ctx.Done():
		m.post(func() {
			if m.waiter != nil && m.waiter.ch == ch {
				m.waiter = nil
			}
		})
		return automcp.GlobalStatus{}, ctx.Err()
	case <-m.done:
		return automcp.GlobalStatus{}, fmt.Errorf("APP_CLOSED")
	}
}

func (m *mcpUI) globalDisconnect(ctx context.Context) (automcp.GlobalStatus, error) {
	return m.callOnUI(ctx, func() (automcp.GlobalStatus, error) {
		if m.disconnectAll != nil {
			m.disconnectAll()
		}
		if m.alwaysOn != nil {
			m.alwaysOn.DetachSession("已中斷遠端連線")
		}
		return m.buildStatus(), nil
	})
}

func (m *mcpUI) onSessionOpen(sid, remoteID string) {
	if m.waiter != nil && m.waiter.target == remoteID && m.waiter.sid == "" {
		m.waiter.sid = sid
		m.mcpSessions[sid] = true
	}
	if m.alwaysOn != nil {
		m.alwaysOnSID = sid
		m.alwaysOn.AttachSession(sid, remoteID, false)
	}
}

func (m *mcpUI) onSessionAuthSuccess(sid, remoteID string, role int) {
	if m.alwaysOn != nil && m.alwaysOnSID == sid {
		m.alwaysOn.AttachSession(sid, remoteID, role >= int(auth.RoleAdmin))
	}
	if m.waiter != nil && m.waiter.sid == sid {
		w := m.waiter
		m.waiter = nil
		w.ch <- connectResult{status: m.buildStatus()}
	}
}

func (m *mcpUI) onConnectError(code, msg string) {
	if m.waiter != nil {
		w := m.waiter
		m.waiter = nil
		w.ch <- connectResult{err: fmt.Errorf("%s: %s", code, msg)}
	}
}

func (m *mcpUI) onSessionAuthFail(sid, msg string) {
	if m.waiter != nil && m.waiter.sid == sid {
		w := m.waiter
		m.waiter = nil
		w.ch <- connectResult{err: fmt.Errorf("AUTH_FAILED: %s", msg)}
	}
}

func (m *mcpUI) enable(sid, remote string, mode int) {
	if mode == 0 {
		m.stop(sid)
		return
	}
	m.humanStoppedLock = false
	if m.alwaysOn != nil {
		m.alwaysOn.SetHumanLock(false)
		m.renderState(sid, m.alwaysOn.State())
		return
	}
	if m.endpoints[sid] != nil || m.busy[sid] {
		return
	}
	m.busy[sid] = true
	m.revisions[sid]++
	rev := m.revisions[sid]
	go func() {
		ep, err := automcp.Open(automcp.Config{
			Session:             sid,
			RemoteID:            remote,
			Remote:              m.engine,
			AutoResumeHeartbeat: m.engine.Settings().MCPAutoResumeHeartbeat,
			Changed: func(_ automcp.State) {
				m.post(func() {
					if m.revisions[sid] == rev {
						if cur := m.endpoints[sid]; cur != nil {
							m.renderState(sid, cur.State())
						}
					}
				})
			},
		})
		m.post(func() {
			m.busy[sid] = false
			if m.revisions[sid] != rev {
				if ep != nil {
					ep.Close()
				}
				return
			}
			if err != nil {
				ps, fs := cStr(sid)
				pl, fl := cStr("AI:錯誤")
				pd, fd := cStr(err.Error())
				C.ND_LuiSetMCP(ps, pl, pd, 0, 0, 0)
				fs()
				fl()
				fd()
				return
			}
			m.endpoints[sid] = ep
			m.renderState(sid, ep.State())
		})
	}()
}

func (m *mcpUI) approve(sid string, allow bool) {
	if ep := m.endpoints[sid]; ep != nil {
		go func() { _ = ep.Approve(allow) }()
	}
}

func (m *mcpUI) stop(sid string) {
	m.humanStoppedLock = true
	if m.alwaysOn != nil && m.alwaysOnSID == sid {
		m.alwaysOn.SetHumanLock(true)
		m.alwaysOn.Stop("人員手動停止控制")
		m.renderState(sid, m.alwaysOn.State())
		return
	}
	if ep := m.endpoints[sid]; ep != nil {
		ep.Stop("人員手動停止控制")
		m.renderState(sid, ep.State())
	}
}

func (m *mcpUI) clearHumanLock() {
	m.humanStoppedLock = false
	if m.alwaysOn != nil {
		m.alwaysOn.SetHumanLock(false)
	}
}

func (m *mcpUI) close(sid string) {
	delete(m.mcpSessions, sid)
	delete(m.closingTabs, sid)
	if m.alwaysOn != nil && m.alwaysOnSID == sid {
		m.alwaysOn.DetachSession("遠端連線已中斷")
		m.alwaysOnSID = ""
	}
	if ep := m.endpoints[sid]; ep != nil {
		delete(m.endpoints, sid)
		ep.Stop("MCP 已關閉")
	}
}

func (m *mcpUI) closeAll() {
	select {
	case <-m.done:
		return
	default:
		close(m.done)
	}
	if m.global != nil {
		m.global.Close()
		m.global = nil
	}
	if m.alwaysOn != nil {
		m.alwaysOn.Close()
		m.alwaysOn = nil
	}
	for sid, ep := range m.endpoints {
		delete(m.endpoints, sid)
		ep.Stop("APP 已關閉")
	}
}

func (m *mcpUI) renderState(sid string, st automcp.State) {
	label := "AI:關閉"
	enabled := 0
	pending := 0
	busy := 0
	switch st.Status {
	case "pending":
		label = "AI:待核准"
		enabled = 1
		pending = 1
	case "ready", "active":
		label = "AI:就緒"
		enabled = 1
		if st.Status == "active" {
			label = "AI:執行"
			busy = 1
		}
	case "stopped":
		label = "AI:已停止"
	}
	detail := st.Message
	ps, fs := cStr(sid)
	pl, fl := cStr(label)
	pd, fd := cStr(detail)
	C.ND_LuiSetMCP(ps, pl, pd, C.int(enabled), C.int(pending), C.int(busy))
	fs()
	fl()
	fd()
}
