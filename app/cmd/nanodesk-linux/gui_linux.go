//go:build linux && !android && cgo

package main

/*
#cgo CXXFLAGS: -std=c++17 -Os -fno-rtti -fno-exceptions
#cgo LDFLAGS: -ldl -lstdc++
#include "ui.h"
#include <stdlib.h>
*/
import "C"

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/skip2/go-qrcode"
	"kvm/app/automcp"
	"kvm/app/engine"
	"kvm/core/appprofile"
	"kvm/core/auth"
	"kvm/core/capture"
	"kvm/core/clipboard"
	"kvm/core/identity"
)

type guiVideoSink struct {
	mu         sync.Mutex
	feedback   func(string, uint64, uint64, bool)
	generation atomic.Uint64
	sessions   map[string]uint64
	epochs     map[string]uint64
	onFrame    func(ev engine.Event) bool
}

func (s *guiVideoSink) OpenSession(sid string) uint64 {
	gen := s.generation.Add(1)
	s.mu.Lock()
	if s.sessions == nil {
		s.sessions = map[string]uint64{}
		s.epochs = map[string]uint64{}
	}
	s.sessions[sid] = gen
	s.epochs[sid] = 1
	s.mu.Unlock()
	return gen
}
func (s *guiVideoSink) ResetSession(sid string, session, epoch uint64) {
	s.mu.Lock()
	if s.sessions[sid] == session && epoch > s.epochs[sid] {
		s.epochs[sid] = epoch
	}
	s.mu.Unlock()
}
func (s *guiVideoSink) CloseSession(sid string, session uint64) {
	s.mu.Lock()
	if s.sessions[sid] == session {
		delete(s.sessions, sid)
		delete(s.epochs, sid)
	}
	s.mu.Unlock()
}
func (s *guiVideoSink) Close() {}
func (s *guiVideoSink) SetFeedback(f func(string, uint64, uint64, bool)) {
	s.mu.Lock()
	s.feedback = f
	s.mu.Unlock()
}
func (s *guiVideoSink) notify(sid string, session, epoch uint64, decoded bool) {
	s.mu.Lock()
	f := s.feedback
	s.mu.Unlock()
	if f != nil {
		f(sid, session, epoch, decoded)
	}
}
func (s *guiVideoSink) isCurrent(sid string, session, epoch uint64) bool {
	s.mu.Lock()
	curS, ok := s.sessions[sid]
	curE := s.epochs[sid]
	s.mu.Unlock()
	return ok && curS == session && (epoch == 0 || epoch >= curE)
}
func (s *guiVideoSink) Submit(ev engine.Event) bool {
	if s.onFrame == nil || len(ev.Data) == 0 {
		return true
	}
	if !s.isCurrent(ev.Session, ev.VideoSession, ev.VideoEpoch) {
		return true
	}
	return s.onFrame(ev)
}

type guiRemoteTab struct {
	sid         string
	deviceID    string
	server      string
	password    string
	attemptPwd  *string
	role        int
	clipEnabled bool
	clipReady   bool
	clipAllowed atomic.Bool
	clipGen     atomic.Uint64
	clipCoord   *clipboard.SyncCoordinator
	monCount    int
	curMon      int
}

func (t *guiRemoteTab) setClipAllowed(allowed bool) {
	if t.clipAllowed.Swap(allowed) != allowed {
		t.clipGen.Add(1)
	}
}

func (t *guiRemoteTab) clipGrant() func() bool {
	gen := t.clipGen.Load()
	return func() bool {
		return t.clipAllowed.Load() && t.clipGen.Load() == gen
	}
}

func cStr(s string) (*C.char, func()) {
	p := C.CString(s)
	return p, func() { C.free(unsafe.Pointer(p)) }
}

func initGUIBackend(sink *guiVideoSink) (chan<- engine.Event, error) {
	if rc := int(C.ND_LuiInit()); rc != 0 {
		switch rc {
		case -10:
			return nil, fmt.Errorf("找不到 libSDL2-2.0.so.0 或 libSDL2_ttf-2.0.so.0，無法啟動 GUI")
		case -5:
			return nil, fmt.Errorf("找不到 libopenh264.so，無法初始化 GUI 視訊解碼器")
		default:
			return nil, fmt.Errorf("SDL2 GUI 初始化失敗 (code=%d)", rc)
		}
	}
	videoCh := make(chan engine.Event, 64)
	go func() {
		for ev := range videoCh {
			if !sink.isCurrent(ev.Session, ev.VideoSession, ev.VideoEpoch) {
				continue
			}
			ps, fs := cStr(ev.Session)
			rc := int(C.ND_LuiRenderFrame(ps, (*C.uint8_t)(unsafe.Pointer(&ev.Data[0])), C.int(len(ev.Data))))
			fs()
			if rc > 0 {
				sink.notify(ev.Session, ev.VideoSession, ev.VideoEpoch, true)
			} else if rc < 0 {
				sink.notify(ev.Session, ev.VideoSession, ev.VideoEpoch, false)
			}
		}
	}()
	sink.onFrame = func(ev engine.Event) bool {
		ev.Data = append([]byte(nil), ev.Data...)
		select {
		case videoCh <- ev:
			return true
		default:
			return false
		}
	}
	return videoCh, nil
}

func runGUILoop(eng *engine.Engine, state *identity.State, clipMgr *clipboard.PlatformManager, autoApprove bool, autoConnect, autoPass string) {
	defer C.ND_LuiShutdown()

	mcp := newMCPUI(eng)
	defer mcp.closeAll()

	setSettings := func(s identity.Settings) {
		raw, err := json.Marshal(s)
		if err == nil {
			p, f := cStr(string(raw))
			C.ND_LuiSetSettingsJSON(p)
			f()
		}
	}
	refreshHistory := func() {
		C.ND_LuiHistoryBegin()
		for _, h := range eng.History() {
			ps, fs := cStr(h.Server)
			pi, fi := cStr(h.ID)
			pp, fp := cStr(h.Password)
			hasWP := 0
			if len(h.Wallpaper) > 0 {
				hasWP = 1
			}
			C.ND_LuiHistoryAdd(ps, pi, pp, C.int(hasWP))
			fs()
			fi()
			fp()
		}
		C.ND_LuiHistoryEnd()
	}

	setSettings(eng.Settings())
	C.ND_LuiSetAutostart(boolToCInt(isAutostartEnabled()))
	refreshHistory()
	mcp.syncFullRemoteAuth(eng.Settings())

	tabs := map[string]*guiRemoteTab{}
	pendingPasswords := map[string]string{}
	attemptSeq := 0
	var localIDStr string

	mcp.statusProvider = func() automcp.GlobalStatus {
		for sid, t := range tabs {
			if mcp.mcpSessions[sid] {
				authState := "connected"
				if t.role > 0 {
					authState = "authenticated"
				}
				return automcp.GlobalStatus{Connected: true, RemoteID: t.deviceID, SessionID: sid, AuthState: authState, Role: t.role}
			}
		}
		return automcp.GlobalStatus{Connected: false, AuthState: "disconnected"}
	}
	mcp.connectStarter = func(target string) error {
		attemptSeq++
		att := fmt.Sprintf("mcp-%d", attemptSeq)
		return eng.ConnectAttempt(target, att)
	}
	mcp.disconnectAll = func() {
		for sid := range tabs {
			eng.Disconnect(sid)
			mcp.close(sid)
		}
	}

	sendCmd := func(sid string, msg any) {
		if sid == "" {
			return
		}
		if b, err := json.Marshal(msg); err == nil {
			_ = eng.Command(sid, b)
		}
	}

	updateClip := func(t *guiRemoteTab) {
		allowed := t.clipReady && t.clipEnabled && t.role >= int(auth.RoleStandard)
		t.setClipAllowed(allowed)
		if t.clipCoord != nil {
			t.clipCoord.SetAutoEnabled(allowed)
		}
		sendCmd(t.sid, clipboard.ClipAuto{Type: clipboard.MsgClipAuto, Enabled: t.clipEnabled})
	}

	startConnect := func(target, pass string) {
		target = strings.NewReplacer(" ", "", "-", "").Replace(target)
		if target == "" {
			return
		}
		attemptSeq++
		att := fmt.Sprintf("gui-%d", attemptSeq)
		pendingPasswords[att] = pass
		if err := eng.ConnectAttempt(target, att); err != nil {
			delete(pendingPasswords, att)
			p, f := cStr(err.Error())
			C.ND_LuiSetStatus(p)
			f()
		}
	}

	var inboundCache []engine.InboundSession
	nextInbound := time.Now()
	updateInbound := func() {
		nextInbound = time.Now().Add(300 * time.Millisecond)
		cur := eng.InboundSessions()
		if slices.Equal(cur, inboundCache) {
			return
		}
		inboundCache = cur
		C.ND_LuiInboundBegin()
		for _, s := range cur {
			ps, fs := cStr(s.Session)
			pd, fd := cStr(s.Device)
			pr, fr := cStr(s.Role)
			ctrl := 0
			if s.Controller {
				ctrl = 1
			}
			C.ND_LuiInboundAdd(ps, pd, pr, C.int(ctrl))
			fs()
			fd()
			fr()
		}
		C.ND_LuiInboundEnd()
	}

	autoTriggered := false

	for {
		mcp.drain()
		if time.Now().After(nextInbound) {
			updateInbound()
		}
	drain:
		for {
			select {
			case ev, ok := <-eng.Events:
				if !ok {
					return
				}
				switch ev.Kind {
				case "id":
					localIDStr = ev.Text
					if state.LastID != ev.Text {
						state.LastID = ev.Text
						_ = state.Save()
					}
					p, f := cStr(ev.Text)
					C.ND_LuiSetLocalID(p)
					f()
					if !autoTriggered && autoConnect != "" {
						autoTriggered = true
						startConnect(autoConnect, autoPass)
					}
				case "status", "error":
					p, f := cStr(ev.Text)
					C.ND_LuiSetStatus(p)
					f()
					if ev.Kind == "error" {
						mcp.onConnectError("ERROR", ev.Text)
					}
				case "approval":
					parts := strings.SplitN(ev.Text, "|", 3)
					if len(parts) >= 3 {
						if autoApprove {
							eng.Approve(ev.Session, parts[0], int(auth.RoleAdmin))
						} else {
							ps, fs := cStr(ev.Session)
							pr, fr := cStr(parts[0])
							pi, fi := cStr(parts[1] + " / " + parts[2])
							C.ND_LuiShowApproval(ps, pr, pi)
							fs()
							fr()
							fi()
						}
					}
				case "approval_close":
					ps, fs := cStr(ev.Session)
					C.ND_LuiCloseApproval(ps)
					fs()
				case "open":
					pw := pendingPasswords[ev.Attempt]
					delete(pendingPasswords, ev.Attempt)
					t := &guiRemoteTab{
						sid:         ev.Session,
						deviceID:    ev.Text,
						server:      eng.Settings().Server,
						password:    pw,
						clipEnabled: eng.Settings().Clipboard,
					}
					sidCopy := ev.Session
					tabCopy := t
					t.clipCoord = clipboard.NewSyncCoordinator(clipboard.CoordinatorConfig{
						SessionID: sidCopy,
						IsHost:    false,
						Manager:   clipMgr,
						MaxBytes:  eng.Settings().UploadGiB << 30,
						Allowed: func() bool {
							return tabCopy.clipAllowed.Load()
						},
						ReadOverride: func(maxBytes int64) (clipboard.UnifiedSnapshot, clipboard.ReadOutcome, uint32, error) {
							snap, seq, err := eng.CaptureClipboard(sidCopy, eng.ClipboardLimit(sidCopy), tabCopy.clipGrant())
							if err != nil {
								return clipboard.UnifiedSnapshot{}, clipboard.ReadEmpty, 0, err
							}
							if snap.Empty() {
								return clipboard.UnifiedSnapshot{}, clipboard.ReadEmpty, seq, nil
							}
							return clipboard.UnifiedSnapshot{
								ContentHash: clipboard.ComputeContentHash(snap.Batch, snap.Files),
								Batch:       snap.Batch,
								Files:       snap.Files,
							}, clipboard.ReadOK, seq, nil
						},
						WriteOverride: func(u clipboard.UnifiedSnapshot, expectedSeq uint32) (uint32, error) {
							if u.Files == nil {
								return 0, fmt.Errorf("missing files manifest")
							}
							id := u.Files.ID
							grant := tabCopy.clipGrant()
							return clipboard.PublishClipboardFiles(u.Files.Items, u.Batch, expectedSeq, func(item int, offset int64, data []byte) (int, error) {
								return eng.ReadClipboardFile(sidCopy, id, item, offset, data, grant)
							})
						},
						Send: func(m any) error {
							raw, err := json.Marshal(m)
							if err != nil {
								return err
							}
							return eng.Command(sidCopy, raw)
						},
					})
					tabs[ev.Session] = t
					mcp.onSessionOpen(ev.Session, ev.Text)
					ps, fs := cStr(ev.Session)
					pt, ft := cStr(ev.Text)
					C.ND_LuiOpenTab(ps, pt)
					fs()
					ft()
				case "ready":
					if t := tabs[ev.Session]; t != nil {
						if t.password != "" {
							pw := t.password
							t.password = ""
							t.attemptPwd = &pw
							sendCmd(ev.Session, map[string]any{"type": "auth_login", "password": pw})
						} else {
							sendCmd(ev.Session, map[string]any{"type": "auth_request"})
						}
					}
				case "control":
					if t := tabs[ev.Session]; t != nil {
						var hdr struct {
							Type         string                       `json:"type"`
							Role         int                          `json:"role"`
							Monitors     []capture.Monitor            `json:"monitors"`
							MonitorIndex int                          `json:"monitor_index"`
							Enabled      bool                         `json:"enabled"`
							Version      uint32                       `json:"version"`
							Base         uint32                       `json:"base"`
							Change       string                       `json:"change"`
							Reason       string                       `json:"reason"`
							Message      string                       `json:"message"`
							Text         string                       `json:"text"`
							Data         string                       `json:"data"`
							ID           string                       `json:"id"`
							Name         string                       `json:"name"`
							Color        string                       `json:"color"`
							X            float64                      `json:"x"`
							Y            float64                      `json:"y"`
							Controller   bool                         `json:"is_controller"`
							LocalActive  bool                         `json:"local_active"`
							Batch        clipboard.FormatBatch        `json:"batch"`
							Files        *clipboard.ClipboardManifest `json:"files"`
							Paste        bool                         `json:"paste"`
						}
						if json.Unmarshal(ev.Data, &hdr) == nil {
							switch hdr.Type {
							case "auth_success":
								t.role = hdr.Role
								_ = eng.RememberComputer(t.server, t.deviceID, t.attemptPwd)
								t.attemptPwd = nil
								refreshHistory()
								sendCmd(ev.Session, map[string]any{"type": "history_wallpaper_request"})
								caps := clipMgr.Capabilities()
								sendCmd(ev.Session, clipboard.ClipHello{
									Type:     clipboard.MsgClipHello,
									Protocol: clipboard.UnifiedProtocolVersion,
									Caps:     &caps,
								})
								updateClip(t)
								mcp.onSessionAuthSuccess(ev.Session, t.deviceID, hdr.Role)
							case "auth_fail":
								msg := hdr.Message
								if msg == "" {
									msg = "密碼錯誤或授權失敗"
								}
								pm, fm := cStr(msg)
								C.ND_LuiSetStatus(pm)
								fm()
								mcp.onSessionAuthFail(ev.Session, msg)
								eng.Disconnect(ev.Session)
								delete(tabs, ev.Session)
								ps, fs := cStr(ev.Session)
								C.ND_LuiCloseTab(ps)
								fs()
							case "control_status":
								ps, fs := cStr(ev.Session)
								C.ND_LuiSetTabControl(ps, boolToCInt(hdr.Controller), boolToCInt(hdr.LocalActive))
								fs()
							case "control_denied", "operation_error":
								if hdr.Message != "" {
									ps, fs := cStr(ev.Session)
									pm, fm := cStr(hdr.Message)
									C.ND_LuiSetTabStatus(ps, pm)
									fs()
									fm()
								}
							case "init":
								t.monCount = max(1, len(hdr.Monitors))
								t.curMon = hdr.MonitorIndex
								ps, fs := cStr(ev.Session)
								C.ND_LuiSetTabMonitors(ps, C.int(t.curMon), C.int(t.monCount))
								fs()
							case "history_wallpaper":
								if t.role > 0 && hdr.Data != "" {
									if wp, err := base64.StdEncoding.DecodeString(hdr.Data); err == nil && len(wp) <= identity.MaxWallpaperBytes {
										_ = eng.RememberWallpaper(t.server, t.deviceID, wp)
										refreshHistory()
									}
								}
							case "session_chat":
								if t.role > 0 && engine.ValidChat(hdr.Text) {
									ps, fs := cStr(ev.Session)
									pt, ft := cStr(hdr.Text)
									C.ND_LuiChatAdd(ps, pt, 0)
									fs()
									ft()
								}
							case "laser_pointer":
								ps, fs := cStr(ev.Session)
								pi, fi := cStr(hdr.ID)
								pn, fn := cStr(hdr.Name)
								pc, fc := cStr(hdr.Color)
								C.ND_LuiSetLaser(ps, pi, pn, pc, C.double(hdr.X), C.double(hdr.Y))
								fs()
								fi()
								fn()
								fc()
							case "clip_ready":
								t.clipReady = true
								if t.clipCoord != nil {
									t.clipCoord.OnReady(hdr.Version)
								}
								updateClip(t)
							case clipboard.MsgClipAck:
								if t.clipCoord != nil {
									t.clipCoord.HandleAck(clipboard.ClipAck{Type: hdr.Type, Version: hdr.Version, Change: hdr.Change})
								}
							case clipboard.MsgClipNack:
								if t.clipCoord != nil {
									t.clipCoord.HandleNack(clipboard.ClipNack{Type: hdr.Type, Reason: hdr.Reason, Version: hdr.Version, Change: hdr.Change, Message: hdr.Message})
								}
							case clipboard.MsgClipPush:
								if t.clipCoord != nil {
									t.clipCoord.HandlePush(clipboard.ClipPush{Type: hdr.Type, Base: hdr.Base, Change: hdr.Change, Batch: hdr.Batch, Files: hdr.Files, Paste: hdr.Paste})
								}
							}
						}
					}
				case "peer_status":
					ps, fs := cStr(ev.Session)
					pst, fst := cStr(ev.Text)
					C.ND_LuiSetTabStatus(ps, pst)
					fs()
					fst()
				case "file_status":
					ps, fs := cStr(ev.Session)
					pst, fst := cStr(ev.Text)
					C.ND_LuiSetTabFileStatus(ps, pst)
					fs()
					fst()
				case "clipboard_install":
					if ev.Run != nil {
						go ev.Run()
					}
				case "closed":
					mcp.close(ev.Session)
					if t := tabs[ev.Session]; t != nil {
						t.setClipAllowed(false)
						if t.clipCoord != nil {
							t.clipCoord.Close()
						}
						delete(tabs, ev.Session)
					}
					ps, fs := cStr(ev.Session)
					C.ND_LuiCloseTab(ps)
					fs()
				}
			default:
				break drain
			}
		}

		var ev C.NDLuiEvent
		if C.ND_LuiPoll(&ev) == 0 {
			continue
		}
		sid := C.GoString(&ev.session[0])
		text := C.GoString(&ev.text[0])
		switch int(ev.kind) {
		case 1: // quit
			return
		case 2: // connect
			parts := strings.SplitN(text, "|", 2)
			pw := ""
			if len(parts) > 1 {
				pw = parts[1]
			}
			startConnect(parts[0], pw)
		case 3: // disconnect
			if sid != "" {
				eng.Disconnect(sid)
				mcp.close(sid)
				delete(tabs, sid)
				ps, fs := cStr(sid)
				C.ND_LuiCloseTab(ps)
				fs()
			}
		case 4: // save_settings (JSON)
			var next identity.Settings
			if err := json.Unmarshal([]byte(text), &next); err == nil {
				cur := eng.Settings()
				next.AccessKey = cur.AccessKey
				next.GlobalMCPToken = cur.GlobalMCPToken
				next.SessionMCPToken = cur.SessionMCPToken
				if err := eng.SaveSettings(next); err != nil {
					p, f := cStr("儲存失敗：" + err.Error())
					C.ND_LuiSetStatus(p)
					f()
				} else {
					setSettings(eng.Settings())
					mcp.syncFullRemoteAuth(eng.Settings())
					p, f := cStr("設定已儲存")
					C.ND_LuiSetStatus(p)
					f()
				}
			}
		case 5:
			sendCmd(sid, map[string]any{"type": "mouse_move", "x": float64(ev.x), "y": float64(ev.y)})
		case 6:
			sendCmd(sid, map[string]any{"type": "mouse_button", "button": int(ev.a), "isDown": ev.b != 0})
		case 7:
			sendCmd(sid, map[string]any{"type": "mouse_wheel", "deltaX": int(ev.a), "deltaY": int(ev.b)})
		case 8:
			sendCmd(sid, map[string]any{"type": "key", "code": text, "isDown": ev.a != 0})
		case 9:
			sendCmd(sid, map[string]any{"type": "type_text", "text": text})
		case 10:
			if sid != "" {
				_ = eng.SetAudioEnabled(sid, ev.a != 0)
			}
		case 11:
			sendCmd(sid, map[string]any{"type": "switch_monitor", "index": int(ev.a)})
		case 12:
			if t := tabs[sid]; t != nil {
				t.clipEnabled = ev.a != 0
				updateClip(t)
			}
		case 13:
			if err := setAutostartEnabled(ev.a != 0); err != nil {
				p, f := cStr(err.Error())
				C.ND_LuiSetStatus(p)
				f()
			}
			C.ND_LuiSetAutostart(boolToCInt(isAutostartEnabled()))
		case 14: // copy_local_id
			if localIDStr != "" {
				_ = clipboard.WriteText(localIDStr)
				p, f := cStr("已複製本機 ID：" + localIDStr)
				C.ND_LuiSetStatus(p)
				f()
			}
		case 15: // approval_decision
			eng.Approve(sid, text, int(ev.a))
			if int(ev.a) == 0 {
				eng.Disconnect(sid)
			}
		case 16: // disconnect_inbound
			eng.Disconnect(sid)
		case 17: // history_connect
			parts := strings.SplitN(text, "|", 3)
			if len(parts) >= 2 {
				pw := ""
				if len(parts) == 3 {
					pw = parts[2]
				}
				startConnect(parts[1], pw)
			}
		case 18: // history_delete
			parts := strings.SplitN(text, "|", 2)
			if len(parts) == 2 {
				_ = eng.RemoveComputer(parts[1])
				refreshHistory()
			}
		case 19: // send_files
			if sid != "" && text != "" {
				if err := eng.SendFiles(sid, strings.Split(text, "\n")); err != nil {
					ps, fs := cStr(sid)
					pe, fe := cStr(err.Error())
					C.ND_LuiSetTabFileStatus(ps, pe)
					fs()
					fe()
				}
			}
		case 20: // cancel_files
			eng.CancelFiles(sid)
		case 21: // paste_clipboard
			if t := tabs[sid]; t != nil && t.clipCoord != nil && t.clipAllowed.Load() {
				_ = t.clipCoord.TriggerManualPush(true)
			}
		case 22: // send_chat
			if err := eng.SendChat(sid, text); err == nil {
				ps, fs := cStr(sid)
				pt, ft := cStr(text)
				C.ND_LuiChatAdd(ps, pt, 1)
				fs()
				ft()
			}
		case 23: // laser_move
			sendCmd(sid, map[string]any{"type": "laser_move", "x": float64(ev.x), "y": float64(ev.y)})
		case 24: // lock_desktop
			sendCmd(sid, map[string]any{"type": "lock_desktop"})
		case 25: // mcp_toggle
			if t := tabs[sid]; t != nil {
				mcp.enable(sid, t.deviceID, int(ev.a))
			}
		case 26: // mcp_approve
			mcp.approve(sid, ev.a != 0)
		case 27: // mcp_stop
			mcp.stop(sid)
		case 28: // mcp_emergency_unlock
			mcp.clearHumanLock()
			p, f := cStr("已解除 AI 緊急停止鎖定")
			C.ND_LuiSetStatus(p)
			f()
		case 29: // profile_export
			if p, err := buildShareProfile(eng.Settings(), ev.a != 0); err != nil {
				pm, fm := cStr(err.Error())
				C.ND_LuiSetStatus(pm)
				fm()
			} else if raw, err := appprofile.EncodeNDProfile(p); err != nil {
				pm, fm := cStr(err.Error())
				C.ND_LuiSetStatus(pm)
				fm()
			} else if err := os.WriteFile(text, raw, 0600); err != nil {
				pm, fm := cStr(err.Error())
				C.ND_LuiSetStatus(pm)
				fm()
			} else {
				pm, fm := cStr("已匯出設定檔：" + text)
				C.ND_LuiSetStatus(pm)
				fm()
			}
		case 30: // profile_import
			var (
				prof *appprofile.Profile
				err  error
			)
			if strings.HasPrefix(strings.TrimSpace(text), "NDPROFILE:") {
				prof, err = appprofile.DecodeNDProfile([]byte(strings.TrimSpace(text)))
			} else {
				var raw []byte
				raw, err = os.ReadFile(strings.TrimSpace(text))
				if err == nil {
					prof, err = appprofile.DecodeNDProfile(raw)
				}
			}
			if err != nil {
				pm, fm := cStr("匯入失敗：" + err.Error())
				C.ND_LuiSetStatus(pm)
				fm()
			} else {
				s := eng.Settings()
				s.Server = prof.Server
				if prof.CAPEM != "" {
					caOut := filepath.Join(filepath.Dir(state.Path), "imported-ca.crt")
					if werr := os.WriteFile(caOut, []byte(prof.CAPEM), 0600); werr == nil {
						s.CAFile = caOut
					}
				}
				if prof.AccessKey != "" {
					s.AccessKey = prof.AccessKey
				}
				_ = eng.SaveSettings(s)
				setSettings(eng.Settings())
				pm, fm := cStr("已匯入設定檔並套用伺服器：" + s.Server)
				C.ND_LuiSetStatus(pm)
				fm()
			}
		case 31: // profile_qr
			if p, err := buildShareProfile(eng.Settings(), ev.a != 0); err != nil {
				pm, fm := cStr(err.Error())
				C.ND_LuiSetStatus(pm)
				fm()
			} else if payload, _, err := appprofile.EncodeQRPayload(p); err != nil {
				pm, fm := cStr(err.Error())
				C.ND_LuiSetStatus(pm)
				fm()
			} else if q, err := qrcode.New(payload, qrcode.Medium); err == nil {
				bm := q.Bitmap()
				var sb strings.Builder
				for y := 0; y < len(bm); y++ {
					for x := 0; x < len(bm); x++ {
						if bm[y][x] {
							sb.WriteByte('1')
						} else {
							sb.WriteByte('0')
						}
					}
				}
				pm, fm := cStr(sb.String())
				ps, fs := cStr(p.Server)
				C.ND_LuiShowQR(pm, C.int(len(bm)), ps)
				fm()
				fs()
			}
		}
	}
}

func buildShareProfile(s identity.Settings, includeKey bool) (appprofile.Profile, error) {
	if strings.TrimSpace(s.Server) == "" {
		return appprofile.Profile{}, fmt.Errorf("請先設定伺服器網址")
	}
	caPEM := s.EmbeddedCA
	if caPEM == "" && strings.TrimSpace(s.CAFile) != "" {
		b, err := os.ReadFile(s.CAFile)
		if err != nil {
			return appprofile.Profile{}, fmt.Errorf("讀取 CA 憑證失敗：%w", err)
		}
		caPEM = string(b)
	}
	if strings.TrimSpace(caPEM) == "" {
		return appprofile.Profile{}, fmt.Errorf("目前未設定自訂公開 CA 憑證，無需匯出憑證")
	}
	p := appprofile.Profile{Version: 1, Server: s.Server, CAPEM: caPEM}
	if includeKey {
		p.AccessKey = s.AccessKey
	}
	return p, p.Validate()
}

func boolToCInt(b bool) C.int {
	if b {
		return 1
	}
	return 0
}

func autostartPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "autostart", "nanodesk.desktop"), nil
}

func isAutostartEnabled() bool {
	p, err := autostartPath()
	if err != nil {
		return false
	}
	_, err = os.Stat(p)
	return err == nil
}

func setAutostartEnabled(enabled bool) error {
	p, err := autostartPath()
	if err != nil {
		return err
	}
	if !enabled {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil || exe == "" {
		exe = "/usr/bin/nanodesk-linux"
	}
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		return err
	}
	entry := fmt.Sprintf("[Desktop Entry]\nType=Application\nName=NanoDesk\nComment=NanoDesk Remote Desktop\nExec=%s\nIcon=nanodesk\nTerminal=false\nX-GNOME-Autostart-enabled=true\n", exe)
	return os.WriteFile(p, []byte(entry), 0644)
}
