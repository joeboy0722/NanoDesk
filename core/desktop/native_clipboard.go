package desktop

import (
	"encoding/json"
	"runtime"

	"kvm/core/auth"
	"kvm/core/clipboard"
	"kvm/core/input"
)

type nativeClipboardTransport interface {
	CaptureNativeClipboard(int64, func() bool) (clipboard.Snapshot, uint32, error)
	InstallNativeClipboard(clipboard.Snapshot, uint32, func() bool) (uint32, error)
	ReadNativeClipboardFile(string, int, int64, []byte, func() bool) (int, error)
	RelayNativeClipboardFiles(*clipboard.ClipboardManifest, func() bool, func(int, int64, []byte) (int, error))
}

func (h *StreamHub) clipManager() *clipboard.PlatformManager {
	if h.clipMgr != nil {
		return h.clipMgr
	}
	return clipboard.DefaultPlatformManager()
}

func (h *StreamHub) clipboardDeliveryAllowed(c *Client) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	// 僅驗證連線有效性、RoleStandard 以上權限與雙向同步開關；不因本機實體鍵鼠保護期誤回 not authorized 或阻斷本機複製同步
	return h.validLocked(c) && c.role >= auth.RoleStandard && c.clipboardEnabled
}

func (h *StreamHub) ensureClipCoordinator(c *Client) *clipboard.SyncCoordinator {
	h.mu.Lock()
	if !h.validLocked(c) || c.role < auth.RoleStandard {
		h.mu.Unlock()
		return nil
	}
	if c.clipCoord != nil {
		coord := c.clipCoord
		h.mu.Unlock()
		return coord
	}
	sid := c.id
	mgr := h.clipManager()
	transport, hasTransport := c.conn.(nativeClipboardTransport)
	h.mu.Unlock()

	var readOverride func(int64) (clipboard.UnifiedSnapshot, clipboard.ReadOutcome, uint32, error)
	var writeOverride func(clipboard.UnifiedSnapshot, uint32) (uint32, error)
	if hasTransport && (runtime.GOOS == "windows" || runtime.GOOS == "linux") {
		allowedFn := func() bool { return h.clipboardDeliveryAllowed(c) }
		readOverride = func(maxBytes int64) (clipboard.UnifiedSnapshot, clipboard.ReadOutcome, uint32, error) {
			snap, seq, err := transport.CaptureNativeClipboard(maxBytes, allowedFn)
			if err != nil {
				return clipboard.UnifiedSnapshot{}, clipboard.ReadEmpty, 0, err
			}
			if snap.Empty() {
				return clipboard.UnifiedSnapshot{}, clipboard.ReadEmpty, seq, nil
			}
			return clipboard.UnifiedSnapshot{Batch: snap.Batch, Files: snap.Files}, clipboard.ReadOK, seq, nil
		}
		writeOverride = func(u clipboard.UnifiedSnapshot, expectedSeq uint32) (uint32, error) {
			return transport.InstallNativeClipboard(clipboard.Snapshot{Batch: u.Batch, Files: u.Files}, expectedSeq, allowedFn)
		}
	}

	coord := clipboard.NewSyncCoordinator(clipboard.CoordinatorConfig{
		SessionID:     sid,
		IsHost:        true,
		Manager:       mgr,
		MaxBytes:      maxUploadBytes.Load(),
		ReadOverride:  readOverride,
		WriteOverride: writeOverride,
		Allowed:       func() bool { return h.clipboardDeliveryAllowed(c) },
		OnPaste: func() {
			h.inputMu.Lock()
			defer h.inputMu.Unlock()
			if h.isController(c) && !input.GetMasterOverride().IsOverridden() {
				for _, ev := range [4]struct {
					vk   uint16
					down bool
				}{{0x11, true}, {0x56, true}, {0x56, false}, {0x11, false}} {
					h.reportInputError(c, h.inputCtrl.SendKey(ev.vk, ev.down))
				}
			}
		},
		Send:    c.safeSendJSON,
		OnError: func(err error) { c.safeSendJSON(map[string]any{"type": "operation_error", "message": err.Error()}) },
	})

	h.mu.Lock()
	if !h.validLocked(c) || c.clipCoord != nil {
		existing := c.clipCoord
		h.mu.Unlock()
		coord.Close()
		return existing
	}
	coord.SetAutoEnabled(c.clipboardEnabled)
	c.clipCoord = coord
	h.mu.Unlock()
	return coord
}

// HandleClipCommand 統一處理新版 clip_* 剪貼簿協議訊息
func (h *StreamHub) HandleClipCommand(c *Client, kind string, data []byte) bool {
	switch kind {
	case clipboard.MsgClipHello, clipboard.MsgClipAuto, clipboard.MsgClipPush,
		clipboard.MsgClipAck, clipboard.MsgClipNack, clipboard.MsgClipPull:
	default:
		return false
	}

	var pkt clipboard.ClipMessage
	if json.Unmarshal(data, &pkt) != nil {
		c.safeSendJSON(clipboard.ClipNack{Type: clipboard.MsgClipNack, Reason: clipboard.NackError, Version: h.clipManager().HostVersion(), Message: "invalid payload"})
		return true
	}

	if kind == clipboard.MsgClipHello {
		if coord := h.ensureClipCoordinator(c); coord != nil {
			mgr := h.clipManager()
			caps := mgr.Capabilities()
			c.safeSendJSON(clipboard.ClipReady{Type: clipboard.MsgClipReady, Protocol: clipboard.UnifiedProtocolVersion, Version: mgr.HostVersion(), Caps: &caps})
		}
		return true
	}

	if kind == clipboard.MsgClipAuto {
		h.mu.Lock()
		c.clipboardEnabled = pkt.Enabled
		coord := c.clipCoord
		h.mu.Unlock()
		if coord != nil {
			coord.SetAutoEnabled(pkt.Enabled)
		}
		return true
	}

	coord := h.ensureClipCoordinator(c)
	if coord == nil {
		return true
	}
	switch kind {
	case clipboard.MsgClipPush:
		coord.HandlePush(pkt)
		if pkt.Files != nil {
			h.relayClipFilesToPeers(c, pkt.Files)
		}
	case clipboard.MsgClipAck:
		coord.HandleAck(pkt)
	case clipboard.MsgClipNack:
		coord.HandleNack(pkt)
	case clipboard.MsgClipPull:
		coord.HandlePull(pkt)
	}
	return true
}

func (h *StreamHub) relayClipFilesToPeers(source *Client, manifest *clipboard.ClipboardManifest) {
	sourceTransport, ok := source.conn.(nativeClipboardTransport)
	if !ok {
		return
	}
	h.mu.Lock()
	peers := make([]*Client, 0, len(h.clients))
	for client := range h.clients {
		if client != source && h.validLocked(client) && client.role >= auth.RoleStandard {
			peers = append(peers, client)
		}
	}
	h.mu.Unlock()

	for _, peer := range peers {
		if tr, ok := peer.conn.(nativeClipboardTransport); ok {
			tr.RelayNativeClipboardFiles(manifest, func() bool {
				return h.clipboardDeliveryAllowed(peer) && h.clipboardDeliveryAllowed(source)
			}, func(item int, offset int64, buf []byte) (int, error) {
				return sourceTransport.ReadNativeClipboardFile(manifest.ID, item, offset, buf, func() bool {
					return h.clipboardDeliveryAllowed(peer) && h.clipboardDeliveryAllowed(source)
				})
			})
		}
	}
}
