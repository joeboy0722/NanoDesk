package engine

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"kvm/app/ndlink"
	"kvm/core/capture"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const automationMaxMessage = 8 * 1024 * 1024

func automationPriority(r AutomationReply) bool {
	return r.Action == "stop" || r.Action == "heartbeat" || r.Action == "release" || (r.Action == "input" && len(r.Args) <= 12000)
}

type AutomationReply struct {
	ID         uint64          `json:"id"`
	Version    int             `json:"v"`
	Reply      bool            `json:"reply,omitempty"`
	Action     string          `json:"action,omitempty"`
	Grant      string          `json:"grant,omitempty"`
	Generation uint64          `json:"generation,omitempty"`
	Args       json.RawMessage `json:"args,omitempty"`
	Data       json.RawMessage `json:"data,omitempty"`
	Error      string          `json:"error,omitempty"`
}
type automationFrame struct {
	Monitor       capture.Monitor
	Epoch         uint64
	At            time.Time
	Width, Height int
}
type automationCall struct {
	digest [32]byte
	done   chan struct{}
	reply  AutomationReply
}
type automationPeer struct {
	mu               sync.Mutex
	sendMu           sync.Mutex
	inputMu          sync.Mutex
	captureMu        sync.Mutex
	channel, stop    *ndlink.DataChannel
	fragments        []byte
	pending          map[uint64]chan AutomationReply
	next             atomic.Uint64
	localGeneration  atomic.Uint64
	localGrants      map[string]uint64
	remoteGeneration uint64
	grant            string
	enabled          bool
	frames           map[string]automationFrame
	calls            map[uint64]*automationCall
	retired          uint64
	closed           bool
}

func (p *Peer) openAutomationChannels() error {
	for _, name := range []string{"automation", "automation-stop"} {
		d := p.link.Channel(name)
		if d == nil {
			return fmt.Errorf("自動化通道不可用")
		}
		p.setAutomationChannel(d)
	}
	return nil
}
func (p *Peer) setAutomationChannel(d *ndlink.DataChannel) {
	a := &p.automation
	a.mu.Lock()
	if d.Label() == "automation-stop" {
		if a.stop != nil {
			a.mu.Unlock()
			d.Close()
			return
		}
		a.stop = d
	} else {
		if a.channel != nil {
			a.mu.Unlock()
			d.Close()
			return
		}
		a.channel = d
	}
	a.mu.Unlock()
	p.setupFileChannel(d)
	d.OnMessage(func(m ndlink.DataMessage) {
		if !p.caller && p.automationRole() == 0 {
			// 未通過授權前，被控端拒絕任何自動化通道封包與分段組裝
			return
		}
		isFrag := len(m.Data) > 0 && m.Data[0] <= 2
		if d.Label() == "automation-stop" && isFrag {
			return
		}
		data := m.Data
		if isFrag {
			a.mu.Lock()
			if len(data) == 0 {
				a.mu.Unlock()
				return
			}
			switch data[0] {
			case 0:
				a.fragments = nil
				fallthrough
			case 1:
				if len(a.fragments)+len(data)-1 > automationMaxMessage {
					a.fragments = nil
					a.mu.Unlock()
					go p.Close()
					return
				}
				a.fragments = append(a.fragments, data[1:]...)
				a.mu.Unlock()
				return
			case 2:
				data = append([]byte(nil), a.fragments...)
				a.fragments = nil
			default:
				a.mu.Unlock()
				return
			}
			a.mu.Unlock()
		}
		if len(data) > automationMaxMessage {
			return
		}
		var r AutomationReply
		if json.Unmarshal(data, &r) != nil || r.ID == 0 || r.Version != 1 {
			return
		}
		if p.caller {
			if !r.Reply {
				return
			}
			a.mu.Lock()
			ch := a.pending[r.ID]
			a.mu.Unlock()
			if ch != nil {
				select {
				case ch <- r:
				default:
				}
			}
			return
		}
		if r.Reply {
			return
		}
		if d.Label() == "automation-stop" && !automationPriority(r) {
			return
		}
		if r.Action == "stop" || r.Action == "heartbeat" {
			go p.serveAutomation(r, true)
			return
		}
		go p.serveAutomation(r, false)
	})
}
func (p *Peer) sendAutomation(ctx context.Context, r AutomationReply, priority bool, valid func() bool) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if len(data) > automationMaxMessage {
		return fmt.Errorf("RESULT_TOO_LARGE")
	}
	a := &p.automation
	if !priority {
		a.sendMu.Lock()
		defer a.sendMu.Unlock()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	a.mu.Lock()
	d := a.channel
	if priority {
		d = a.stop
	}
	closed := a.closed
	a.mu.Unlock()
	if closed || d == nil || d.ReadyState() != ndlink.ChannelStateOpen {
		return fmt.Errorf("AUTOMATION_UNAVAILABLE: 兩端需更新 APP")
	}
	if len(data) <= 16000 {
		if valid != nil && !valid() {
			return fmt.Errorf("HUMAN_STOPPED")
		}
		if d.BufferedAmount() > 128*1024 {
			return fmt.Errorf("AUTOMATION_BUSY")
		}
		return d.Send(data)
	}
	for offset := 0; offset < len(data); offset += 16000 {
		end := min(len(data), offset+16000)
		kind := byte(1)
		if offset == 0 {
			kind = 0
		}
		if err := p.sendBulkOn(d, append([]byte{kind}, data[offset:end]...), ctx.Done(), valid); err != nil {
			return err
		}
	}
	return p.sendBulkOn(d, []byte{2}, ctx.Done(), valid)
}
func (e *Engine) AutomationCall(ctx context.Context, sid, grant string, generation uint64, action string, args any) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p := e.get(sid)
	if p == nil {
		return nil, fmt.Errorf("REMOTE_OFFLINE")
	}
	data, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	r := AutomationReply{ID: p.automation.next.Add(1), Version: 1, Action: action, Grant: grant, Generation: generation, Args: data}
	ch := make(chan AutomationReply, 1)
	a := &p.automation
	a.mu.Lock()
	if a.closed || (len(a.pending) >= 32 && action != "stop") {
		a.mu.Unlock()
		return nil, fmt.Errorf("AUTOMATION_BUSY")
	}
	if a.pending == nil {
		a.pending = map[uint64]chan AutomationReply{}
	}
	a.pending[r.ID] = ch
	a.mu.Unlock()
	defer func() { a.mu.Lock(); delete(a.pending, r.ID); a.mu.Unlock() }()
	if err = p.sendAutomation(ctx, r, automationPriority(r), nil); err != nil {
		return nil, err
	}
	select {
	case result := <-ch:
		if result.Error != "" {
			return nil, fmt.Errorf("%s", result.Error)
		}
		return result.Data, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("UNKNOWN: %w", ctx.Err())
	case <-e.ctx.Done():
		return nil, fmt.Errorf("REMOTE_OFFLINE")
	}
}
func (e *Engine) AutomationGrant(ctx context.Context, sid, grant string) (uint64, error) {
	p := e.get(sid)
	if p == nil {
		return 0, fmt.Errorf("REMOTE_OFFLINE")
	}
	generation := p.automation.localGeneration.Add(1)
	a := &p.automation
	a.mu.Lock()
	if a.localGrants == nil {
		a.localGrants = map[string]uint64{}
	}
	if len(a.localGrants) >= 16 {
		var oldest string
		var before uint64
		for id, g := range a.localGrants {
			if oldest == "" || g < before {
				oldest, before = id, g
			}
		}
		delete(a.localGrants, oldest)
	}
	a.localGrants[grant] = generation
	a.mu.Unlock()
	_, err := e.AutomationCall(ctx, sid, grant, generation, "grant", nil)
	return generation, err
}
func (e *Engine) AutomationStop(ctx context.Context, sid, grant string) error {
	p := e.get(sid)
	if p == nil {
		return nil
	}
	p.automation.mu.Lock()
	target := p.automation.localGrants[grant]
	p.automation.mu.Unlock()
	_, err := e.AutomationCall(ctx, sid, grant, p.automation.localGeneration.Add(1), "stop", map[string]uint64{"target_generation": target})
	return err
}
func (p *Peer) automationAllowed(r AutomationReply) bool {
	a := &p.automation
	a.mu.Lock()
	ok := !a.closed && a.enabled && a.grant == r.Grant && a.remoteGeneration == r.Generation
	a.mu.Unlock()
	return ok && p.automationRole() > 0
}
func (p *Peer) closeAutomation() {
	a := &p.automation
	a.mu.Lock()
	a.closed = true
	a.enabled = false
	a.fragments = nil
	for id, ch := range a.pending {
		select {
		case ch <- AutomationReply{ID: id, Error: "REMOTE_OFFLINE"}:
		default:
		}
	}
	a.mu.Unlock()
	if p.engine.transfers != nil {
		p.engine.transfers.pauseOwner(p.automationOwner)
	}
}
func (p *Peer) serveAutomation(r AutomationReply, priority bool) {
	a := &p.automation
	// Stop has an independent channel and invalidates the grant before release.
	if priority {
		result := p.executeAutomation(r)
		_ = p.sendAutomation(p.engine.ctx, result, true, nil)
		return
	}
	raw, _ := json.Marshal(r)
	digest := sha256.Sum256(raw)
	a.mu.Lock()
	if a.calls == nil {
		a.calls = map[uint64]*automationCall{}
	}
	if old := a.calls[r.ID]; old != nil {
		if old.digest != digest {
			a.mu.Unlock()
			return
		}
		a.mu.Unlock()
		select {
		case <-old.done:
			cached := old.reply
			if r.Action != "hello" && !p.automationAllowed(r) {
				cached.Data = nil
				cached.Error = "HUMAN_STOPPED"
			}
			_ = p.sendAutomation(p.engine.ctx, cached, automationPriority(r), nil)
		case <-p.engine.ctx.Done():
		}
		return
	}
	if r.ID <= a.retired {
		a.mu.Unlock()
		_ = p.sendAutomation(p.engine.ctx, AutomationReply{ID: r.ID, Version: 1, Reply: true, Error: "UNKNOWN: operation record expired"}, false, nil)
		return
	}
	if len(a.calls) >= 64 {
		var oldest uint64
		for id, c := range a.calls {
			select {
			case <-c.done:
				if oldest == 0 || id < oldest {
					oldest = id
				}
			default:
			}
		}
		if oldest == 0 {
			a.mu.Unlock()
			return
		}
		delete(a.calls, oldest)
		a.retired = max(a.retired, oldest)
	}
	call := &automationCall{digest: digest, done: make(chan struct{})}
	a.calls[r.ID] = call
	a.mu.Unlock()
	result := p.executeAutomation(r)
	a.mu.Lock()
	call.reply = result
	if len(result.Data) > 32768 {
		call.reply.Data = nil
		call.reply.Error = "UNKNOWN: large response not retained"
	}
	close(call.done)
	a.mu.Unlock()
	valid := func() bool { return p.automationAllowed(r) }
	if r.Action == "grant" || r.Action == "hello" || r.Action == "manual_begin" || strings.HasPrefix(r.Action, "human_") || strings.HasPrefix(r.Action, "work_") || result.Error != "" {
		valid = nil
	}
	_ = p.sendAutomation(p.engine.ctx, result, automationPriority(r), valid)
}
