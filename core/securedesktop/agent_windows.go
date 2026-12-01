package securedesktop

import (
	"context"
	"fmt"
	"golang.org/x/sys/windows"
	"kvm/core/capture"
	"kvm/core/input"
	"kvm/core/winstation"
	"os"
	"runtime"
	"sync"
	"time"
)

func isSystem() bool {
	t, err := windows.OpenCurrentProcessToken()
	if err != nil {
		return false
	}
	defer t.Close()
	u, err := t.GetTokenUser()
	return err == nil && u.User.Sid.IsWellKnown(windows.WinLocalSystemSid)
}

type agentResult struct {
	reply  response
	pixels []byte
}
type agentCall struct {
	request request
	done    chan agentResult
}
type captureWorker struct {
	epoch     uint64
	backend   string
	gdiFailed bool
	desktop   *winstation.Desktop
	capturer  capture.Capturer
}

func newCapture() (capture.Capturer, error) {
	c, _, err := createDesktopCapture(false, capture.NewDXGICapturer, capture.NewGDICapturer)
	return c, err
}
func (w *captureWorker) close() {
	if w.capturer != nil {
		w.capturer.Close()
		w.capturer = nil
	}
}
func (w *captureWorker) handle(r request) (reply response, pixels []byte) {
	reply.Version = protocolVersion
	d, err := winstation.OpenInput()
	if err != nil {
		reply.Error = err.Error()
		return
	}
	if w.desktop == nil || w.desktop.Name != d.Name {
		w.close()
		w.gdiFailed = false
		if err = d.Bind(); err != nil {
			d.Close()
			reply.Error = err.Error()
			return
		}
		if w.desktop != nil {
			w.desktop.Close()
		}
		w.desktop = d
	} else {
		d.Close()
	}
	reply.Desktop = w.desktop.Name
	if w.capturer == nil {
		w.capturer, w.backend, err = createDesktopCapture(w.desktop.Secure() && !w.gdiFailed, capture.NewDXGICapturer, capture.NewGDICapturer)
		if err != nil {
			reply.Error = err.Error()
			return
		}
		w.epoch++
	}
	reply.Epoch = w.epoch
	reply.Backend = w.backend
	if r.Op == "monitors" {
		reply.Monitors = w.capturer.GetMonitors()
		return
	}
	started := time.Now()
	frame, err := w.capturer.CaptureFrame(r.Monitor)
	reply.CaptureUS = time.Since(started).Microseconds()
	if err != nil {
		if w.desktop.Secure() && w.backend == "gdi" {
			w.gdiFailed = true
		}
		w.close()
		reply.Error = "桌面切換中，正在重新取得畫面"
		return
	}
	if frame == nil {
		reply.Error = "桌面畫面尚未就緒"
		return
	}
	reply.Width, reply.Height, reply.Bytes = frame.Width, frame.Height, len(frame.Data)
	reply.BlackPermille = blackPermille(frame.Data)
	reply.Fresh, reply.Timestamp, reply.Reused = frame.LastFreshMicro, frame.Timestamp, frame.Reused
	if err = validateFrame(reply); err != nil {
		reply.Error = err.Error()
		reply.Bytes = 0
		return
	}
	// Exactly one capture pipe instance is served sequentially. It cannot
	// dispatch the next capture until this buffer has finished writing.
	pixels = frame.Data
	return
}
func captureLoop(ctx context.Context, calls <-chan agentCall) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	w := &captureWorker{}
	defer w.close()
	for {
		select {
		case <-ctx.Done():
			return
		case call := <-calls:
			reply, pixels := w.handle(call.request)
			call.done <- agentResult{reply, pixels}
		}
	}
}
func inputLoop(ctx context.Context, calls <-chan agentCall) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	controller := input.NewBoundInputController()
	defer controller.ReleaseAllKeys()
	var bound *winstation.Desktop
	var physical int64
	bind := func() error {
		d, err := winstation.OpenInput()
		if err != nil {
			controller.ReleaseAllKeys()
			return err
		}
		if bound != nil && bound.Name == d.Name {
			d.Close()
			return nil
		}
		controller.ReleaseAllKeys()
		if err = d.Bind(); err != nil {
			d.Close()
			return err
		}
		if bound != nil {
			bound.Close()
		}
		bound = d
		controller.UpdateVirtualDesktopMetrics()
		return nil
	}
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			_ = bind()
			if seq := input.GetMasterOverride().PhysicalSequence(); seq != physical {
				physical = seq
				controller.ReleaseAllKeys()
			}
		case call := <-calls:
			reply := response{Version: protocolVersion}
			err := bind()
			r := call.request
			if err == nil {
				reply.Desktop = bound.Name
				switch r.Op {
				case "move":
					err = controller.MoveMouseAbsolute(r.MonX, r.MonY, r.MonW, r.MonH, r.X, r.Y)
				case "button":
					err = controller.MouseButton(r.Button, r.Down)
				case "wheel":
					err = controller.MouseWheel(r.DeltaX, r.DeltaY)
				case "key":
					err = controller.SendKeyExtended(r.Key, r.Down, r.Extended)
				case "app_command":
					err = controller.SendAppCommand(r.Command)
				case "text":
					err = controller.TypeText(r.Text)
				case "release":
					controller.ReleaseAllKeys()
				case "metrics":
					controller.UpdateVirtualDesktopMetrics()
				case "sas":
					err = requestSecureAttention()
				case "lock":
					controller.ReleaseAllKeys()
					err = controller.LockDesktop()
				}
			}
			reply.Physical = input.GetMasterOverride().PhysicalSequence()
			reply.Overridden = input.GetMasterOverride().IsOverridden()
			if err != nil {
				reply.Error = err.Error()
			}
			call.done <- agentResult{reply: reply}
		}
	}
}
func dispatch(ctx context.Context, calls chan<- agentCall, r request) (agentResult, error) {
	done := make(chan agentResult, 1)
	select {
	case calls <- agentCall{r, done}:
	case <-ctx.Done():
		return agentResult{}, ctx.Err()
	}
	select {
	case result := <-done:
		return result, nil
	case <-ctx.Done():
		return agentResult{}, ctx.Err()
	}
}
func serveChannel(ctx context.Context, session uint32, channel string, digest [32]byte, calls chan<- agentCall) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}
		p, err := newPipe(session, channel)
		if err != nil {
			return err
		}
		if err = p.accept(ctx.Done()); err != nil {
			p.Close()
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		func() {
			defer p.Close()
			if err = verifyPeer(p.handle, false, session, digest); err != nil {
				return
			}
			if channel == "input" {
				defer func() { _, _ = dispatch(ctx, calls, request{Version: protocolVersion, Op: "release"}) }()
			}
			for {
				var r request
				if readJSON(p, &r) != nil {
					return
				}
				if err = validateRequest(r, channel); err != nil {
					_ = writeJSON(p, response{Version: protocolVersion, Error: err.Error()})
					return
				}
				result, err := dispatch(ctx, calls, r)
				if err != nil {
					return
				}
				if err = writeJSON(p, result.reply); err != nil {
					return
				}
				if len(result.pixels) > 0 {
					if writeAll(p, result.pixels) != nil {
						return
					}
				}
			}
		}()
	}
}

// RunAgent is only entered by a SYSTEM service child in the interactive session.
// It has no signaling socket, device keys, saved passwords or file-transfer API.
func RunAgent(ctx context.Context, session uint32) error {
	if !isSystem() {
		return fmt.Errorf("desktop agent requires LocalSystem")
	}
	// Match the GUI's physical-pixel coordinates on mixed-DPI monitors even
	// when DXGI succeeds without passing through the GDI fallback initializer.
	dpi := windows.NewLazySystemDLL("user32.dll").NewProc("SetProcessDpiAwarenessContext")
	if dpi.Find() == nil {
		dpi.Call(^uintptr(3))
	}
	actual, err := sessionID()
	if err != nil || actual != session || session == 0 || session == 0xffffffff {
		return fmt.Errorf("invalid desktop agent session")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	digest, err := imageDigest(exe)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	var workers sync.WaitGroup
	defer func() { cancel(); workers.Wait() }()
	videoCalls, inputCalls := make(chan agentCall), make(chan agentCall)
	workers.Add(2)
	go func() { defer workers.Done(); captureLoop(ctx, videoCalls) }()
	go func() { defer workers.Done(); inputLoop(ctx, inputCalls) }()
	errors := make(chan error, 3)
	go func() { errors <- serveChannel(ctx, session, "capture", digest, videoCalls) }()
	go func() { errors <- serveChannel(ctx, session, "input", digest, inputCalls) }()
	go func() { errors <- serveChannel(ctx, session, "status", digest, inputCalls) }()
	select {
	case err := <-errors:
		return err
	case <-ctx.Done():
		return nil
	}
}
