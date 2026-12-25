package desktop

import (
	"encoding/binary"
	"fmt"
	"sync/atomic"
	"time"

	"kvm/core/auth"
	"kvm/core/capture"
	"kvm/core/clipboard"
	"kvm/core/encoder"
)

// Transport is implemented by WebSocket and by the native encrypted session.
// Binary writes contain the existing keyframe/timestamp/Annex-B envelope.
const (
	MessageControl = 1
	MessageVideo   = 2
	MessageClose   = 8
	MessagePing    = 9
)

type Transport interface {
	WriteMessage(int, []byte) error
	WriteControl(int, []byte, time.Time) error
	SetWriteDeadline(time.Time) error
	SetReadLimit(int64)
	Close() error
}

type HostUI interface{ UpdateClientStats(int, string) }

// Devices permits alternate platform implementations and deterministic pipeline
// tests. The host owns these resources after successful construction.
type Devices struct {
	// CaptureFactory returns an initialized replacement, preserving a custom
	// desktop/service transport during display and secure-desktop recovery.
	CaptureFactory       func() (capture.Capturer, error)
	Capture              capture.Capturer
	Encoder              *encoder.H264Encoder
	Input                remoteInput
	ExternalEncodedVideo bool
	OnKeyframeRequest    func()
	Monitors             []capture.Monitor
	ClipboardManager     *clipboard.PlatformManager
}

func NewWithDevices(mgr *auth.AuthManager, ui HostUI, d Devices) (*StreamHub, error) {
	if mgr == nil || d.Input == nil || (!d.ExternalEncodedVideo && d.Capture == nil) {
		return nil, fmt.Errorf("missing desktop devices")
	}
	var monitors []capture.Monitor
	if d.Capture != nil {
		monitors = d.Capture.GetMonitors()
	} else if len(d.Monitors) > 0 {
		monitors = d.Monitors
	} else {
		monitors = []capture.Monitor{{Index: 0, Device: "external", IsPrimary: true}}
	}
	if len(monitors) == 0 {
		return nil, fmt.Errorf("no desktop monitors")
	}
	h := &StreamHub{
		done:                 make(chan struct{}),
		authMgr:              mgr,
		hostGUI:              ui,
		clients:              map[*Client]bool{},
		capEngine:            d.Capture,
		inputCtrl:            d.Input,
		monitors:             monitors,
		currentMonitor:       primaryMonitor(monitors),
		requestKeyNext:       true,
		externalEncodedVideo: d.ExternalEncodedVideo,
		onKeyframeRequest:    d.OnKeyframeRequest,
		clipMgr:              d.ClipboardManager,
	}
	h.captureFactory = d.CaptureFactory
	if d.Encoder != nil {
		h.encoder = d.Encoder
	}
	return h, nil
}

func NewHost(mgr *auth.AuthManager, ui HostUI) (*StreamHub, error) {
	h, err := newStreamHub()
	if err != nil {
		return nil, err
	}
	h.authMgr, h.hostGUI = mgr, ui
	return h, nil
}

func (h *StreamHub) Start() {
	h.startOnce.Do(func() {
		if !h.externalEncodedVideo {
			go h.startStreamingLoop()
		}
		h.clipManager().Start(100 * time.Millisecond)
		go h.watchCursorShape()
	})
}

// PushEncodedFrame 注入外部硬體編碼之 H.264 Annex-B NAL 單元（例如 Android MediaCodec），
// 直接封裝為 NanoDesk 視訊封包並廣播至已授權客戶端，避免原始像素 CPU 拷貝。
func (h *StreamHub) PushEncodedFrame(nalu []byte, isKey bool, timestampMs uint32) error {
	select {
	case <-h.done:
		return fmt.Errorf("stream hub closed")
	default:
	}
	if h.takeKeyframeRequest(time.Now()) && h.onKeyframeRequest != nil {
		h.onKeyframeRequest()
	}
	if len(nalu) == 0 {
		return nil
	}
	packet := make([]byte, 5+len(nalu))
	if isKey {
		packet[0] = 1
	} else {
		packet[0] = 0
	}
	binary.BigEndian.PutUint32(packet[1:5], timestampMs)
	copy(packet[5:], nalu)

	h.mu.Lock()
	rate := h.videoBitrateKbps
	h.mu.Unlock()
	if rate <= 0 {
		rate = 4000
	}
	h.broadcast(packet, nil, rate)
	return nil
}

func (h *StreamHub) Attach(t Transport, identity string) (*Client, error) {
	return h.AttachConnection(t, identity, identity, 90*time.Second, false)
}
func (h *StreamHub) AttachConnection(t Transport, identity, name string, timeout time.Duration, clipboardEnabled bool) (*Client, error) {
	h.mu.Lock()
	full := len(h.clients) >= 64
	h.mu.Unlock()
	if full {
		return nil, fmt.Errorf("連線數已滿")
	}
	seq := atomic.AddUint64(&clientSeq, 1)
	if name == "" {
		short := identity
		if len(short) > 15 {
			short = short[:15]
		}
		name = fmt.Sprintf("成員-%d (%s)", seq, short)
	}
	c := &Client{conn: t, id: fmt.Sprintf("C%d", seq), name: name, ip: identity,
		color: userColors[(seq-1)%uint64(len(userColors))], connected: time.Now(), approvalWindow: timeout,
		sendChan: make(chan []byte, 3), jsonChan: make(chan outboundMessage, 32), done: make(chan struct{}), needsKey: true, clipboardEnabled: clipboardEnabled}
	h.registerClient(c)
	go c.writePump(h)
	return c, nil
}

func (h *StreamHub) Command(c *Client, data []byte) { h.handleClientCommand(c, data) }
func (h *StreamHub) Detach(c *Client)               { h.unregisterClient(c) }
func (h *StreamHub) KickAll()                       { h.kickAllClients() }
func (h *StreamHub) RecoverDisplay()                { h.recoverCapture() }
func (h *StreamHub) Authorized(c *Client) bool      { return h.authorized(c) }

// NativeParticipant describes a currently authorized connection on the local desktop.
type NativeParticipant struct {
	Transport  Transport
	Role       auth.Role
	Controller bool
}

func (h *StreamHub) NativeParticipants() []NativeParticipant {
	h.mu.Lock()
	defer h.mu.Unlock()
	var participants []NativeParticipant
	now := time.Now()
	for c := range h.clients {
		if h.validLocked(c) {
			participants = append(participants, NativeParticipant{
				Transport: c.conn, Role: c.role,
				Controller: h.currentController == c && now.Before(h.controllerExpiry),
			})
		}
	}
	return participants
}

func (h *StreamHub) CanTransfer(c *Client) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.validLocked(c) && c.role >= auth.RoleStandard
}
func (h *StreamHub) Grant(c *Client, token string) bool {
	h.inputMu.Lock()
	defer h.inputMu.Unlock()
	role, ok := h.authMgr.ValidateTokenForIP(token, c.ip)
	if !ok {
		return false
	}
	h.mu.Lock()
	if !h.clients[c] {
		h.mu.Unlock()
		return false
	}
	if h.currentController == c {
		h.currentController = nil
		h.controllerExpiry = time.Time{}
		h.inputCtrl.ReleaseAllKeys()
	}
	if c.token != "" && c.token != token {
		h.authMgr.RevokeToken(c.token)
	}
	c.token, c.role, c.authed = token, role, true
	h.mu.Unlock()
	h.sendInitInfo(c)
	return true
}
func SetUploadLimit(gib int64) error {
	n, err := uploadLimitBytes(gib)
	if err == nil {
		maxUploadBytes.Store(n)
	}
	return err
}
func UploadLimit() int64                                  { return maxUploadBytes.Load() }
func DesktopPath() (string, error)                        { return desktopPath() }
func CommitUpload(temp, dir, name string) (string, error) { return commitUpload(temp, dir, name) }
