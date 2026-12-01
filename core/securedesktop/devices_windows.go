package securedesktop

import (
	"fmt"
	"kvm/core/auth"
	"kvm/core/capture"
	"kvm/core/desktop"
	"kvm/core/encoder"
	"kvm/core/input"
	"kvm/core/streamtrace"
	"kvm/core/winstation"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

type devices struct {
	mu                 sync.Mutex
	remote             bool
	local              capture.Capturer
	monitors           []capture.Monitor
	video, control     *rpcClient
	localInput, policy *input.InputController
	stopHeartbeat      chan struct{}
	heartbeatDone      chan struct{}
	physical           atomic.Int64
}
type captureProxy struct{ d *devices }
type inputProxy struct{ d *devices }

func newDevices() (*devices, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	digest, err := imageDigest(exe)
	if err != nil {
		return nil, err
	}
	session, err := sessionID()
	if err != nil {
		return nil, err
	}
	return &devices{video: &rpcClient{session: session, digest: digest, channel: "capture"}, control: &rpcClient{session: session, digest: digest, channel: "input"}, localInput: input.NewInputController(), policy: input.NewInputState()}, nil
}
func (c *captureProxy) Init() error {
	d := c.d
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.local != nil {
		d.local.Close()
		d.local = nil
	}
	reply, _, err := d.video.call(request{Op: "monitors"})
	if err == nil && validMonitors(reply.Monitors) {
		d.remote = true
		d.monitors = reply.Monitors
		if d.stopHeartbeat == nil {
			d.stopHeartbeat = make(chan struct{})
			d.heartbeatDone = make(chan struct{})
			stop := d.stopHeartbeat
			done := d.heartbeatDone
			go func() {
				defer close(done)
				ticker := time.NewTicker(time.Second)
				defer ticker.Stop()
				for {
					select {
					case <-stop:
						return
					case <-ticker.C:
						reply, _, err := d.control.call(request{Op: "ping"})
						if err == nil {
							d.observe(reply)
						}
					}
				}
			}()
		}
		return nil
	}
	// No installed service: retain the ordinary portable APP behavior. Failure
	// on a secure desktop remains an error; never show stale pixels as current.
	d.remote = false
	active, err := winstation.OpenInput()
	if err != nil {
		return fmt.Errorf("無法存取目前桌面；請先啟用鎖定畫面支援服務：%w", err)
	}
	secure := active.Secure()
	active.Close()
	if secure {
		return fmt.Errorf("鎖定畫面支援服務尚未就緒")
	}
	d.local, err = newCapture()
	if err != nil {
		return err
	}
	d.monitors = d.local.GetMonitors()
	if !validMonitors(d.monitors) {
		d.local.Close()
		d.local = nil
		return fmt.Errorf("無效的桌面螢幕資訊")
	}
	return nil
}
func validMonitors(monitors []capture.Monitor) bool {
	if len(monitors) == 0 || len(monitors) > 64 {
		return false
	}
	for i, m := range monitors {
		if m.Index != i || m.Width < 1 || m.Height < 1 || m.Width > 16384 || m.Height > 16384 || int64(m.Width)*int64(m.Height)*4 > maxFrame {
			return false
		}
	}
	return true
}
func (c *captureProxy) GetMonitors() []capture.Monitor {
	c.d.mu.Lock()
	defer c.d.mu.Unlock()
	return append([]capture.Monitor(nil), c.d.monitors...)
}
func (c *captureProxy) CaptureFrame(index int) (*capture.Frame, error) {
	d := c.d
	d.mu.Lock()
	remote, local := d.remote, d.local
	d.mu.Unlock()
	if !remote {
		if local == nil {
			return nil, fmt.Errorf("desktop capture not initialized")
		}
		return local.CaptureFrame(index)
	}
	r, pixels, err := d.video.call(request{Op: "frame", Monitor: index})
	if err != nil {
		return nil, err
	}
	streamtrace.Emit(streamtrace.Event{Stage: "capture.broker." + r.Backend, Generation: r.Epoch, DurationUS: r.CaptureUS, Value: int64(r.BlackPermille)})
	return &capture.Frame{SourceEpoch: r.Epoch, Width: r.Width, Height: r.Height, Data: pixels, Pitch: r.Width * 4, Timestamp: r.Timestamp, LastFreshMicro: r.Fresh, Reused: r.Reused}, nil
}
func (c *captureProxy) Close() error {
	d := c.d
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.local != nil {
		d.local.Close()
		d.local = nil
	}
	if d.stopHeartbeat != nil {
		close(d.stopHeartbeat)
		<-d.heartbeatDone
		d.stopHeartbeat = nil
		d.heartbeatDone = nil
	}
	d.video.Close()
	d.control.Close()
	d.remote = false
	d.policy.ForgetKeys()
	return nil
}
func (p *inputProxy) useRemote() bool { p.d.mu.Lock(); defer p.d.mu.Unlock(); return p.d.remote }
func (d *devices) observe(r response) {
	for before := d.physical.Load(); r.Physical > before; before = d.physical.Load() {
		if d.physical.CompareAndSwap(before, r.Physical) {
			d.policy.ForgetKeys()
			break
		}
	}
	input.GetMasterOverride().ObservePhysical(r.Physical)
}
func (p *inputProxy) call(r request) error {
	reply, _, err := p.d.control.call(r)
	if err == nil {
		p.d.observe(reply)
	}
	return err
}
func (p *inputProxy) MoveMouseAbsolute(x, y, w, h int, nx, ny float64) error {
	if p.useRemote() {
		return p.call(request{Op: "move", MonX: x, MonY: y, MonW: w, MonH: h, X: nx, Y: ny})
	}
	return p.d.localInput.MoveMouseAbsolute(x, y, w, h, nx, ny)
}
func (p *inputProxy) MouseButton(button int, down bool) error {
	if p.useRemote() {
		return p.call(request{Op: "button", Button: button, Down: down})
	}
	return p.d.localInput.MouseButton(button, down)
}
func (p *inputProxy) MouseWheel(x, y int) error {
	if p.useRemote() {
		return p.call(request{Op: "wheel", DeltaX: x, DeltaY: y})
	}
	return p.d.localInput.MouseWheel(x, y)
}
func (p *inputProxy) SendAppCommand(command int) error {
	if p.useRemote() {
		return p.call(request{Op: "app_command", Command: command})
	}
	return p.d.localInput.SendAppCommand(command)
}
func (p *inputProxy) SendKey(key uint16, down bool) error {
	return p.sendKey(key, down, false)
}
func (p *inputProxy) SendKeyCode(code string, down bool) error {
	key, ok := input.CodeToVK(code)
	if !ok {
		return fmt.Errorf("unsupported key code %q", code)
	}
	return p.sendKey(key, down, code == "NumpadEnter")
}
func (p *inputProxy) sendKey(key uint16, down, extended bool) error {
	var err error
	if p.useRemote() {
		reply, _, callErr := p.d.control.call(request{Op: "key", Key: key, Down: down, Extended: extended})
		err = callErr
		if err == nil {
			p.d.observe(reply)
			if down && reply.Overridden {
				return nil
			}
		}
	} else {
		err = p.d.localInput.SendKeyExtended(key, down, extended)
	}
	if err == nil {
		p.d.policy.TrackKey(key, down)
	}
	return err
}
func (p *inputProxy) TypeText(text string) error {
	if p.useRemote() {
		// Match the host's 64 KiB limit without splitting a UTF-8 code point.
		for len(text) > 0 {
			n := min(len(text), 16000)
			for n < len(text) && text[n]&0xc0 == 0x80 {
				n--
			}
			if err := p.call(request{Op: "text", Text: text[:n]}); err != nil {
				return err
			}
			text = text[n:]
		}
		return nil
	}
	return p.d.localInput.TypeText(text)
}
func (p *inputProxy) ReleaseAllKeys() {
	if p.useRemote() {
		_ = p.call(request{Op: "release"})
	}
	p.d.localInput.ReleaseAllKeys()
	p.d.policy.ForgetKeys()
}
func (p *inputProxy) UpdateVirtualDesktopMetrics() {
	p.d.localInput.UpdateVirtualDesktopMetrics()
	if p.useRemote() {
		_ = p.call(request{Op: "metrics"})
	}
}
func (p *inputProxy) BlockedStandardKey(key uint16, down bool) bool {
	if !p.useRemote() {
		return p.d.localInput.BlockedStandardKey(key, down)
	}
	return p.d.policy.BlockedStandardKey(key, down)
}

func (p *inputProxy) SendSecureAttention() error {
	if !p.useRemote() {
		return fmt.Errorf("請先安裝並啟用鎖定畫面支援服務")
	}
	return p.call(request{Op: "sas"})
}
func (p *inputProxy) LockDesktop() error {
	if p.useRemote() {
		return p.call(request{Op: "lock"})
	}
	return p.d.localInput.LockDesktop()
}

// NewHost keeps all remote authorization in StreamHub. Only the APP process
// uses the private local broker; the service never accepts network commands.
func NewHost(manager *auth.AuthManager, ui desktop.HostUI) (*desktop.StreamHub, error) {
	d, err := newDevices()
	if err != nil {
		return nil, err
	}
	cap := &captureProxy{d: d}
	if err = cap.Init(); err != nil {
		cap.Close()
		return nil, err
	}
	monitors := cap.GetMonitors()
	m := monitors[0]
	for _, candidate := range monitors {
		if candidate.IsPrimary {
			m = candidate
			break
		}
	}
	enc, err := encoder.NewH264Encoder(m.Width, m.Height, 30, 3500)
	if err != nil {
		cap.Close()
		return nil, err
	}
	host, err := desktop.NewWithDevices(manager, ui, desktop.Devices{Capture: cap, Encoder: enc, Input: &inputProxy{d: d}, CaptureFactory: func() (capture.Capturer, error) {
		next := &captureProxy{d: d}
		if err := next.Init(); err != nil {
			return nil, err
		}
		return next, nil
	}})
	if err != nil {
		enc.Close()
		cap.Close()
		return nil, err
	}
	return host, nil
}
