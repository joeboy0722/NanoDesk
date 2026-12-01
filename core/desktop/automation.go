package desktop

import (
	"fmt"
	"kvm/core/auth"
	"kvm/core/capture"
	"kvm/core/input"
	"math"
	"time"
)

// Keep the AI lease longer than one heartbeat round trip; manual input keeps
// its existing two-second lease. Esc and token revocation still release at once.
const automationLeaseDuration = 5 * time.Second

func (h *StreamHub) automationExtendLease(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.currentController == c {
		h.controllerExpiry = time.Now().Add(automationLeaseDuration)
	}
}

func (h *StreamHub) AutomationCredential(c *Client) (string, auth.Role) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if c == nil || !h.validLocked(c) {
		return "", 0
	}
	return c.token, c.role
}
func (h *StreamHub) AutomationAcquire(c *Client) error {
	h.inputMu.Lock()
	defer h.inputMu.Unlock()
	role := h.AutomationRole(c)
	if role == 0 {
		return fmt.Errorf("PERMISSION_DENIED")
	}
	if role < auth.RoleStandard {
		return nil
	}
	if ok, reason := h.tryAcquireControl(c); !ok {
		return fmt.Errorf("CONTROL_DENIED: %s", reason)
	}
	h.automationExtendLease(c)
	return nil
}
func (h *StreamHub) AutomationRenew(c *Client) error {
	// Renewal does not inject input. It must remain responsive while a Windows
	// input/broker call holds inputMu; the ownership and expiry are guarded by mu.
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.validLocked(c) {
		return fmt.Errorf("PERMISSION_DENIED")
	}
	if c.role < auth.RoleStandard {
		return nil
	}
	if h.currentController != c || input.GetMasterOverride().IsOverridden() {
		return fmt.Errorf("CONTROL_LOST")
	}
	h.controllerExpiry = time.Now().Add(automationLeaseDuration)
	return nil
}

// AutomationRole validates the host token, not a caller-supplied role.
func (h *StreamHub) AutomationRole(c *Client) auth.Role {
	h.mu.Lock()
	defer h.mu.Unlock()
	if c == nil || !h.validLocked(c) {
		return 0
	}
	return c.role
}
func (h *StreamHub) AutomationMonitors(c *Client) ([]capture.Monitor, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if c == nil || !h.validLocked(c) {
		return nil, fmt.Errorf("PERMISSION_DENIED")
	}
	return append([]capture.Monitor(nil), h.monitors...), nil
}

// Capture is serialized with the video producer; buffers never escape borrowed.
func (h *StreamHub) AutomationCapture(c *Client, index int) (*capture.Frame, capture.Monitor, error) {
	h.streamMu.Lock()
	defer h.streamMu.Unlock()
	h.mu.Lock()
	if c == nil || !h.validLocked(c) {
		h.mu.Unlock()
		return nil, capture.Monitor{}, fmt.Errorf("PERMISSION_DENIED")
	}
	if index < 0 || index >= len(h.monitors) {
		h.mu.Unlock()
		return nil, capture.Monitor{}, fmt.Errorf("INVALID_MONITOR")
	}
	mon := h.monitors[index]
	h.mu.Unlock()
	if h.capEngine == nil {
		return nil, mon, fmt.Errorf("CAPTURE_UNAVAILABLE")
	}
	f, err := h.capEngine.CaptureFrame(index)
	if err != nil {
		return nil, mon, err
	}
	if f == nil {
		return nil, mon, fmt.Errorf("FRAME_NOT_READY")
	}
	copyFrame := *f
	copyFrame.Data = append([]byte(nil), f.Data...)
	return &copyFrame, mon, nil
}

type AutomationInput struct {
	Kind           string `json:"kind"`
	X, Y           float64
	Button         int  `json:"button"`
	Down           bool `json:"down"`
	DeltaX, DeltaY int
	Key            string `json:"key"`
	Text           string `json:"text"`
}

// allowed is checked while holding the same lock as actual Windows injection.
// Stop invalidates the grant before waiting for this lock and releasing inputs.
func (h *StreamHub) AutomationApply(c *Client, mon *capture.Monitor, epoch uint64, op AutomationInput, allowed func() bool) error {
	h.inputMu.Lock()
	defer h.inputMu.Unlock()
	if allowed == nil || !allowed() {
		return fmt.Errorf("HUMAN_STOPPED")
	}
	role := h.AutomationRole(c)
	if role < auth.RoleStandard {
		return fmt.Errorf("PERMISSION_DENIED")
	}
	if ok, reason := h.tryAcquireControl(c); !ok {
		return fmt.Errorf("CONTROL_DENIED: %s", reason)
	}
	h.automationExtendLease(c)
	if mon != nil {
		h.streamMu.Lock()
		h.mu.Lock()
		valid := mon.Index >= 0 && mon.Index < len(h.monitors) && h.monitors[mon.Index] == *mon
		h.mu.Unlock()
		if !valid {
			h.streamMu.Unlock()
			return fmt.Errorf("STALE_FRAME")
		}
		if op.Kind == "move" && h.capEngine != nil {
			f, err := h.capEngine.CaptureFrame(mon.Index)
			if err != nil || f == nil || f.SourceEpoch != epoch {
				h.streamMu.Unlock()
				return fmt.Errorf("STALE_FRAME")
			}
		}
		h.streamMu.Unlock()
	}
	if !allowed() {
		return fmt.Errorf("HUMAN_STOPPED")
	}
	switch op.Kind {
	case "secure_attention":
		if role != auth.RoleAdmin {
			return fmt.Errorf("PERMISSION_DENIED")
		}
		if device, ok := h.inputCtrl.(interface{ SendSecureAttention() error }); ok {
			return device.SendSecureAttention()
		}
		return fmt.Errorf("SECURE_DESKTOP_SERVICE_REQUIRED")
	case "lock":
		if role != auth.RoleAdmin {
			return fmt.Errorf("PERMISSION_DENIED")
		}
		if device, ok := h.inputCtrl.(interface{ LockDesktop() error }); ok {
			return device.LockDesktop()
		}
		return fmt.Errorf("LOCK_UNAVAILABLE")
	case "move":
		if mon == nil || math.IsNaN(op.X) || math.IsNaN(op.Y) || op.X < 0 || op.Y < 0 || op.X >= float64(mon.Width) || op.Y >= float64(mon.Height) {
			return fmt.Errorf("INVALID_COORDINATES")
		}
		return h.inputCtrl.MoveMouseAbsolute(mon.X, mon.Y, mon.Width, mon.Height, op.X/float64(max(1, mon.Width-1)), op.Y/float64(max(1, mon.Height-1)))
	case "button":
		if op.Button < 0 || op.Button > 4 {
			return fmt.Errorf("INVALID_BUTTON")
		}
		return h.inputCtrl.MouseButton(op.Button, op.Down)
	case "scroll":
		if op.DeltaX < -32768 || op.DeltaX > 32767 || op.DeltaY < -32768 || op.DeltaY > 32767 {
			return fmt.Errorf("INVALID_SCROLL")
		}
		return h.inputCtrl.MouseWheel(op.DeltaX, op.DeltaY)
	case "key":
		vk, ok := input.CodeToVK(op.Key)
		if !ok {
			return fmt.Errorf("INVALID_KEY")
		}
		if role < auth.RoleAdmin && h.inputCtrl.BlockedStandardKey(vk, op.Down) {
			return fmt.Errorf("PERMISSION_DENIED")
		}
		if k, ok := h.inputCtrl.(interface{ SendKeyCode(string, bool) error }); ok {
			return k.SendKeyCode(op.Key, op.Down)
		}
		return h.inputCtrl.SendKey(vk, op.Down)
	case "text":
		if len([]rune(op.Text)) > 32 {
			return fmt.Errorf("TEXT_CHUNK_TOO_LARGE")
		}
		return h.inputCtrl.TypeText(op.Text)
	default:
		return fmt.Errorf("INVALID_INPUT")
	}
}
func (h *StreamHub) AutomationRelease(c *Client) {
	h.inputMu.Lock()
	defer h.inputMu.Unlock()
	h.mu.Lock()
	owns := h.currentController == c
	h.mu.Unlock()
	if owns {
		h.inputCtrl.ReleaseAllKeys()
	}
}
