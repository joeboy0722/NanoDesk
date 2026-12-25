package engine

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"kvm/core/auth"
	"kvm/core/capture"
	"kvm/core/desktop"
	"os"
	"runtime"
	"strings"
	"time"
)

func automationID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}
func (p *Peer) automationRole() auth.Role {
	p.mu.Lock()
	c := p.client
	p.mu.Unlock()
	h := p.engine.host.Load()
	if h == nil {
		return 0
	}
	return h.AutomationRole(c)
}
func (p *Peer) isAutomationControlling() bool {
	a := &p.automation
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.enabled && !a.closed
}
func automationLegacyInput(kind string) bool {
	switch kind {
	case "mouse_move", "mouse_button", "mouse_wheel", "key", "type_text", "release_all_keys", "switch_monitor", "take_control", "release_control", "app_command", "special_key", "clip_push", "clip_pull", "sas", "lock":
		return true
	}
	return false
}
func (p *Peer) executeAutomation(r AutomationReply) (reply AutomationReply) {
	reply = AutomationReply{ID: r.ID, Version: 1, Reply: true}
	defer func() {
		if recover() != nil {
			reply.Data = nil
			reply.Error = "INTERNAL_ERROR"
		}
	}()
	p.mu.Lock()
	c := p.client
	p.mu.Unlock()
	h := p.engine.host.Load()
	if h == nil || c == nil {
		reply.Error = "PERMISSION_DENIED"
		return
	}
	a := &p.automation
	var value any
	var err error
	if r.Action == "stop" {
		var args struct {
			Target uint64 `json:"target_generation"`
		}
		if json.Unmarshal(r.Args, &args) != nil {
			reply.Error = "INVALID_STOP"
			return
		}
		a.mu.Lock()
		if r.Generation <= a.remoteGeneration || (a.remoteGeneration > args.Target && a.grant != r.Grant) {
			a.mu.Unlock()
			value = map[string]any{"stopped": true}
		} else {
			a.remoteGeneration = r.Generation
			a.enabled = false
			a.grant = r.Grant
			a.mu.Unlock()
			h.AutomationRelease(c)
			value = map[string]any{"stopped": true}
		}
	} else if p.automationRole() == 0 {
		reply.Error = "PERMISSION_DENIED"
		return
	} else if r.Action == "human_jobs" || r.Action == "human_job_action" {
		value, err = p.humanJobs(r)
	} else if r.Action == "manual_begin" || strings.HasPrefix(r.Action, "work_") {
		value, err = p.automationFiles(r)
	} else if r.Action == "hello" {
		monitors, e := h.AutomationMonitors(c)
		err = e
		host, _ := os.Hostname()
		value = map[string]any{"version": 1, "role": p.automationRole(), "monitors": monitors, "name": host}
	} else if r.Action == "grant" {
		if len(r.Grant) != 32 || r.Generation == 0 {
			reply.Error = "INVALID_GRANT"
			return
		}
		if _, e := hex.DecodeString(r.Grant); e != nil {
			reply.Error = "INVALID_GRANT"
			return
		}
		a.mu.Lock()
		if r.Generation <= a.remoteGeneration {
			a.mu.Unlock()
			reply.Error = "STALE_GRANT"
			return
		}
		a.enabled = false
		a.remoteGeneration = r.Generation
		a.grant = r.Grant
		a.frames = map[string]automationFrame{}
		a.mu.Unlock()
		h.AutomationRelease(c)
		if err = h.AutomationAcquire(c); err == nil {
			a.mu.Lock()
			if a.remoteGeneration == r.Generation {
				a.enabled = true
			}
			a.mu.Unlock()
		}
		value = map[string]any{"generation": r.Generation, "role": p.automationRole()}
	} else {
		if !p.automationAllowed(r) {
			reply.Error = "HUMAN_STOPPED"
			return
		}
		switch r.Action {
		case "heartbeat":
			err = h.AutomationRenew(c)
			value = map[string]any{"role": p.automationRole()}
		case "info", "monitors":
			ms, e := h.AutomationMonitors(c)
			err = e
			host, _ := os.Hostname()
			shellKind := "/bin/sh"
			if runtime.GOOS == "windows" {
				shellKind = "powershell"
			} else if runtime.GOOS == "android" {
				shellKind = "/system/bin/sh"
			}
			value = map[string]any{
				"name":     host,
				"role":     p.automationRole(),
				"monitors": ms,
				"os":       runtime.GOOS,
				"shell":    shellKind,
				"capabilities": map[string]any{
					"capture": true,
					"input":   true,
					"shell":   true,
					"files":   true,
					"sandbox": runtime.GOOS == "android",
				},
			}
		case "capture":
			value, err = p.automationCapture(r, c)
		case "input":
			value, err = p.automationInput(r, c)
		case "release":
			h.AutomationRelease(c)
			value = map[string]any{"released": true}
		case "shell_execute", "shell_output", "shell_cancel":
			value, err = p.automationShell(r)
		case "file_begin", "file_offer":
			value, err = p.automationFiles(r)
		default:
			reply.Error = "UNSUPPORTED_OPERATION"
			return
		}
		if !p.automationAllowed(r) {
			reply.Error = "HUMAN_STOPPED"
			return
		}
	}
	if err != nil {
		reply.Error = err.Error()
		return
	}
	reply.Data, err = json.Marshal(value)
	if err != nil {
		reply.Error = "RESULT_ENCODING_FAILED"
	}
	return
}
func (p *Peer) automationCapture(r AutomationReply, c *desktop.Client) (any, error) {
	if !p.automation.captureMu.TryLock() {
		return nil, fmt.Errorf("AUTOMATION_BUSY")
	}
	defer p.automation.captureMu.Unlock()
	var args struct {
		MonitorID int `json:"monitor_id"`
	}
	if json.Unmarshal(r.Args, &args) != nil {
		return nil, fmt.Errorf("INVALID_ARGUMENTS")
	}
	h := p.engine.host.Load()
	f, mon, err := h.AutomationCapture(c, args.MonitorID)
	if err != nil {
		return nil, err
	}
	if f.Width <= 0 || f.Height <= 0 || int64(f.Width)*int64(f.Height) > 32*1024*1024 || f.Pitch < f.Width*4 || int64(f.Pitch)*int64(f.Height) > int64(len(f.Data)) {
		return nil, fmt.Errorf("INVALID_FRAME")
	}
	img := image.NewRGBA(image.Rect(0, 0, f.Width, f.Height))
	for y := 0; y < f.Height; y++ {
		for x := 0; x < f.Width; x++ {
			s := y*f.Pitch + x*4
			d := y*img.Stride + x*4
			img.Pix[d], img.Pix[d+1], img.Pix[d+2], img.Pix[d+3] = f.Data[s+2], f.Data[s+1], f.Data[s], 255
		}
	}
	var encoded bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	for {
		encoded.Reset()
		if err = enc.Encode(&encoded, img); err != nil {
			return nil, err
		}
		if encoded.Len() <= 4*1024*1024 {
			break
		}
		w, h := img.Bounds().Dx()/2, img.Bounds().Dy()/2
		if w < 1 || h < 1 {
			return nil, fmt.Errorf("RESULT_TOO_LARGE")
		}
		small := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				copy(small.Pix[y*small.Stride+x*4:y*small.Stride+x*4+4], img.Pix[y*2*img.Stride+x*8:y*2*img.Stride+x*8+4])
			}
		}
		img = small
	}
	ref := automationID()
	a := &p.automation
	a.mu.Lock()
	if a.frames == nil {
		a.frames = map[string]automationFrame{}
	}
	for id, f := range a.frames {
		if time.Since(f.At) > 2*time.Minute || len(a.frames) >= 16 {
			delete(a.frames, id)
		}
	}
	a.frames[ref] = automationFrame{Monitor: mon, Epoch: f.SourceEpoch, At: time.Now(), Width: img.Bounds().Dx(), Height: img.Bounds().Dy()}
	a.mu.Unlock()
	return map[string]any{"frame_ref": ref, "monitor_id": mon.Index, "width": img.Bounds().Dx(), "height": img.Bounds().Dy(), "monitor_width": mon.Width, "monitor_height": mon.Height, "captured_us": f.Timestamp, "source_epoch": f.SourceEpoch, "reused": f.Reused, "image": encoded.Bytes()}, nil
}
func (p *Peer) automationInput(r AutomationReply, c *desktop.Client) (any, error) {
	var args struct {
		FrameRef string                    `json:"frame_ref"`
		Ops      []desktop.AutomationInput `json:"ops"`
	}
	if json.Unmarshal(r.Args, &args) != nil || len(args.Ops) == 0 || len(args.Ops) > 256 {
		return nil, fmt.Errorf("INVALID_INPUT")
	}
	a := &p.automation
	a.inputMu.Lock()
	defer a.inputMu.Unlock()
	var mon *capture.Monitor
	var ref automationFrame
	if args.FrameRef != "" {
		a.mu.Lock()
		var ok bool
		ref, ok = a.frames[args.FrameRef]
		a.mu.Unlock()
		if !ok || time.Since(ref.At) > 2*time.Minute {
			return nil, fmt.Errorf("STALE_FRAME")
		}
		mon = &ref.Monitor
	}
	h := p.engine.host.Load()
	allowed := func() bool { return p.automationAllowed(r) }
	for _, op := range args.Ops {
		if op.Kind == "move" {
			if mon == nil || op.X < 0 || op.Y < 0 || op.X >= float64(ref.Width) || op.Y >= float64(ref.Height) {
				h.AutomationRelease(c)
				return nil, fmt.Errorf("INVALID_COORDINATES")
			}
			op.X = op.X * float64(mon.Width) / float64(ref.Width)
			op.Y = op.Y * float64(mon.Height) / float64(ref.Height)
		}
		if err := h.AutomationApply(c, mon, ref.Epoch, op, allowed); err != nil {
			h.AutomationRelease(c)
			return nil, err
		}
	}
	return map[string]any{"completed": true, "operation_id": r.ID}, nil
}
