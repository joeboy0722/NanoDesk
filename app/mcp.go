package main

import (
	"context"
	"encoding/json"
	"kvm/app/automcp"
	"kvm/app/engine"
	"kvm/app/native"
	"time"
)

// mcpUI owns its maps on the GUI thread. Network callbacks only post closures.
type mcpUI struct {
	closingTabs map[string]bool
	closing     map[string]bool
	engine      *engine.Engine
	endpoints   map[string]*automcp.Endpoint
	revisions   map[string]uint64
	busy        map[string]bool
	events      chan func()
	done        chan struct{}
}

func newMCPUI(e *engine.Engine) *mcpUI {
	return &mcpUI{closingTabs: map[string]bool{}, closing: map[string]bool{}, engine: e, endpoints: map[string]*automcp.Endpoint{}, revisions: map[string]uint64{}, busy: map[string]bool{}, events: make(chan func(), 128), done: make(chan struct{})}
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
func (m *mcpUI) enable(sid, id string, port int) {
	if m.endpoints[sid] != nil || m.busy[sid] {
		return
	}
	m.busy[sid] = true
	m.revisions[sid]++
	rev := m.revisions[sid]
	go func() {
		ep, err := automcp.Open(automcp.Config{Session: sid, RemoteID: id, Port: port, Remote: m.engine, Changed: func(_ automcp.State) {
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
	if ep := m.endpoints[sid]; ep != nil {
		ep.Stop("人員手動停止控制")
		m.render(sid, ep.State())
	}
}
func (m *mcpUI) approve(sid string, yes bool) {
	if ep := m.endpoints[sid]; ep != nil {
		go func() { _ = ep.Approve(yes) }()
	}
}
func (m *mcpUI) close(sid string) {
	delete(m.closing, sid)
	m.revisions[sid]++
	delete(m.busy, sid)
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
		if ep := m.endpoints[sid]; ep != nil {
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
	for _, ep := range m.endpoints {
		ep.Close()
	}
}
