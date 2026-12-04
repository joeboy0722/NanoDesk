package desktop

import (
	"kvm/core/streamtrace"
	"time"

	"kvm/core/auth"
	"kvm/core/capture"
	"kvm/core/input"
)

func (c *Client) close() {
	c.closeOnce.Do(func() {
		close(c.done)
		if c.conn != nil {
			c.conn.Close()
		}
	})
}

// Never close the video channel: a snapshot broadcaster may still hold this client.
// On loss, discard the dependent GOP and wait for a fresh keyframe.
func (c *Client) enqueueFrame(data []byte) bool {
	c.queueMu.Lock()
	defer c.queueMu.Unlock()
	select {
	case <-c.done:
		return false
	default:
	}

	streamtrace.Emit(streamtrace.Event{Stage: "host.queue_depth", Object: c.traceObject(), Value: int64(len(c.sendChan))})
	if c.needsKey && data[0] != 1 {
		streamtrace.Emit(streamtrace.Event{Stage: "host.wait_idr", Object: c.traceObject()})
		return false
	}
	select {
	case c.sendChan <- data:
		if streamtrace.Enabled() {
			if c.traceQueued == nil {
				c.traceQueued = map[uint32]time.Time{}
			}
			c.traceQueued[tracePacketID(data)] = time.Now()
		}
		c.needsKey = false
		return false
	default:
		streamtrace.Emit(streamtrace.Event{Stage: "host.queue_overflow", Object: c.traceObject()})
		for {
			select {
			case dropped := <-c.sendChan:
				delete(c.traceQueued, tracePacketID(dropped))
			default:
				c.needsKey = true
				// An incoming IDR is independent of the discarded GOP. Keep it
				// instead of throwing away the recovery and requesting another
				// one behind the host's keyframe cooldown.
				if data[0] == 1 {
					select {
					case c.sendChan <- data:
						c.needsKey = false
						if streamtrace.Enabled() {
							if c.traceQueued == nil {
								c.traceQueued = map[uint32]time.Time{}
							}
							c.traceQueued[tracePacketID(data)] = time.Now()
						}
						streamtrace.Emit(streamtrace.Event{Stage: "host.queue_recovery_key_kept", Object: c.traceObject(), Frame: uint64(tracePacketID(data))})
						return false
					default:
					}
				}
				return true
			}
		}
	}
}

// All mutable client metadata is protected by h.mu, independently of socket writes.
func (h *StreamHub) validLocked(c *Client) bool {
	if !c.authed || !h.clients[c] {
		return false
	}
	role, ok := h.authMgr.ValidateTokenForIP(c.token, c.ip)
	return ok && role == c.role && role >= auth.RoleView
}

func (h *StreamHub) authorized(c *Client) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.validLocked(c)
}

func (h *StreamHub) clientAlive(c *Client) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.clients[c] {
		return false
	}
	if !c.authed {
		window := c.approvalWindow
		if window == 0 {
			window = 10 * time.Second
		}
		return time.Since(c.connected) < window
	}
	return h.validLocked(c)
}

func (h *StreamHub) isController(c *Client) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.currentController == c && time.Now().Before(h.controllerExpiry) && h.validLocked(c)
}

func (h *StreamHub) clipboardAllowedLocked(c *Client) bool {
	return h.validLocked(c) && c.role >= auth.RoleStandard && c.clipboardEnabled && h.currentController == c && time.Now().Before(h.controllerExpiry) && !input.GetMasterOverride().IsOverridden()
}

func (h *StreamHub) clipboardAllowed(c *Client) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.clipboardAllowedLocked(c)
}

func (h *StreamHub) expireControl() {
	h.inputMu.Lock()
	h.mu.Lock()
	c := h.currentController
	local := input.GetMasterOverride().IsOverridden()
	changed := false
	if c != nil && (time.Now().After(h.controllerExpiry) || !h.validLocked(c) || local) {
		h.inputCtrl.ReleaseAllKeys()
		h.currentController = nil
		h.controllerExpiry = time.Time{}
		changed = true
	}
	// All clients have a heartbeat; publish one shared state update per interval.
	publish := changed || local != h.lastLocalOverride || time.Since(h.lastControlBroadcast) >= 800*time.Millisecond
	if publish {
		h.lastControlBroadcast = time.Now()
		h.lastLocalOverride = local
	}
	h.mu.Unlock()
	h.inputMu.Unlock()
	if publish {
		h.broadcastControlState()
	}
}

func (h *StreamHub) broadcastInit() {
	h.mu.Lock()
	msg := map[string]interface{}{"type": "init", "monitors": h.monitors, "current": h.currentMonitor, "max_upload_bytes": maxUploadBytes.Load()}
	clients := make([]*Client, 0, len(h.clients))
	for c := range h.clients {
		if h.validLocked(c) {
			clients = append(clients, c)
		}
	}
	h.mu.Unlock()
	for _, c := range clients {
		c.safeSendJSON(msg)
	}
}

// Called by the stream owner; preserve inputMu -> streamMu -> mu lock order.
func (h *StreamHub) recoverCapture() {
	h.inputMu.Lock()
	defer h.inputMu.Unlock()
	h.streamMu.Lock()
	defer h.streamMu.Unlock()
	select {
	case <-h.done:
		return
	default:
	}
	if time.Since(h.lastRecovery) < 2*time.Second {
		return
	}
	h.lastRecovery = time.Now()
	h.capEngine.Close()
	var next capture.Capturer
	if h.captureFactory != nil {
		var err error
		next, err = h.captureFactory()
		if err != nil || next == nil {
			return
		}
	} else {
		next = capture.NewDXGICapturer()
		if err := next.Init(); err != nil {
			next.Close()
			next = capture.NewGDICapturer()
			if err = next.Init(); err != nil {
				next.Close()
				return
			}
		}
	}
	monitors := next.GetMonitors()
	if len(monitors) == 0 {
		next.Close()
		return
	}
	h.mu.Lock()
	h.capEngine = next
	h.monitors = monitors
	if h.currentMonitor >= len(monitors) {
		h.currentMonitor = 0
	}
	h.inputCtrl.ReleaseAllKeys()
	h.inputCtrl.UpdateVirtualDesktopMetrics()
	h.initEncoderForCurrentMonitor()
	h.mu.Unlock()
	go h.broadcastInit()
}

func primaryMonitor(monitors []capture.Monitor) int {
	for i, m := range monitors {
		if m.IsPrimary {
			return i
		}
	}
	return 0
}

func (h *StreamHub) broadcastUploadLimit() {
	h.mu.Lock()
	clients := make([]*Client, 0, len(h.clients))
	for c := range h.clients {
		if h.validLocked(c) {
			clients = append(clients, c)
		}
	}
	h.mu.Unlock()
	msg := map[string]interface{}{"type": "upload_limits", "max_upload_bytes": maxUploadBytes.Load()}
	for _, c := range clients {
		c.safeSendJSON(msg)
	}
}

func (c *Client) reject() {
	if c.conn != nil {
		c.conn.WriteControl(MessageClose, append([]byte{3, 240}, []byte("授權已失效")...), time.Now().Add(time.Second))
	}
	c.close()
}

type outboundMessage struct {
	data    []byte
	private bool
}

type remoteInput interface {
	MoveMouseAbsolute(int, int, int, int, float64, float64) error
	MouseButton(int, bool) error
	MouseWheel(int, int) error
	SendKey(uint16, bool) error
	TypeText(string) error
	ReleaseAllKeys()
	UpdateVirtualDesktopMetrics()
	BlockedStandardKey(uint16, bool) bool
}

func (h *StreamHub) reportInputError(c *Client, err error) {
	if err != nil {
		c.safeSendJSON(map[string]interface{}{"type": "operation_error", "message": err.Error()})
	}
}
