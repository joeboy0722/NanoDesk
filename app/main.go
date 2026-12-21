package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"kvm/core/streamtrace"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"kvm/app/automcp"
	"kvm/app/engine"
	"kvm/app/native"
	"kvm/core/appprofile"
	"kvm/core/auth"
	"kvm/core/capture"
	"kvm/core/clipboard"
	"kvm/core/identity"
	"kvm/core/input"
	"kvm/core/securedesktop"
)

type viewState struct {
	statsAt, pingAt     time.Time
	samples, videoBytes uint64
	videoStats          string
	deviceID            string
	server              string
	autoPassword        string
	attemptPassword     *string
	authPending         bool
	myID                string
	controller          bool
	active              bool
	clip                bool
	clipBatch           bool
	clipAllowed         atomic.Bool
	clipGeneration      atomic.Uint64
	clipPublished       uint32
	clipErrorSeq        uint32
	clipError           string
	clipSync            clipboard.SyncSender
	clipControls        uint8
	clipV               bool
	monitors            []capture.Monitor
	current             int
	numbers             map[string]int
	next                int
	role                int
}

func (v *viewState) setClipboardAllowed(allowed bool) {
	if v.clipAllowed.Swap(allowed) != allowed {
		v.clipGeneration.Add(1)
	}
}

func (v *viewState) clipboardGrant() func() bool {
	generation := v.clipGeneration.Load()
	return func() bool {
		return v.clipAllowed.Load() && v.clipGeneration.Load() == generation
	}
}

func main() {
	if handled, err := securedesktop.HandleMode(os.Args[1:]); handled {
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	defer streamtrace.Close()
	runtime.LockOSThread()
	defer func() {
		if r := recover(); r != nil {
			native.Error(fmt.Sprintf("NanoDesk 發生錯誤：%v", r))
		}
	}()
	unlock, err := identity.Lock()
	if err != nil {
		native.Error(err.Error())
		return
	}
	defer unlock()
	state, err := identity.Load()
	if err != nil {
		native.Error(err.Error())
		return
	}
	executable, err := os.Executable()
	if err != nil {
		native.Error(err.Error())
		return
	}
	profile, err := appprofile.Read(executable)
	if err == nil && profile != nil {
		err = state.ApplyProfile(*profile)
	}
	if err != nil {
		native.Error(err.Error())
		return
	}
	e, err := engine.NewWithServices(state, engine.Services{VideoSink: native.NewVideoSink(), Wallpaper: native.Wallpaper, HostFactory: securedesktop.NewHost})
	if err != nil {
		native.Error(err.Error())
		return
	}
	defer e.Close()
	if !native.Init() {
		native.Error("無法初始化 Win32／Media Foundation")
		return
	}
	native.Settings(state.Settings)
	native.History(e.History())
	if len(os.Args) > 1 && os.Args[1] == "--autostart" {
		native.MainText(5, "")
	}
	type serviceResult struct {
		action                      int
		installed, running, startup bool
		err                         error
	}
	serviceResults := make(chan serviceResult, 1)
	serviceBusy := true
	serviceInstalled, serviceRunning, startupEnabled := false, false, false
	updateService := func(action int, enabled bool) {
		go func() {
			var changeErr error
			switch action {
			case 46:
				changeErr = securedesktop.Install()
			case 47:
				changeErr = securedesktop.Uninstall()
			case 48:
				changeErr = securedesktop.SetStartup(enabled)
			}
			installed, running, err := securedesktop.ServiceStatus()
			if changeErr == nil {
				changeErr = err
			}
			if running {
				if _, err := securedesktop.Probe(false); err != nil {
					running = false
					if changeErr == nil {
						changeErr = err
					}
				}
			}
			startup, err := securedesktop.StartupEnabled()
			if changeErr == nil {
				changeErr = err
			}
			serviceResults <- serviceResult{action: action, installed: installed, running: running, startup: startup, err: changeErr}
		}()
	}
	updateService(0, false)
	if state.LastID != "" {
		native.MainText(0, state.LastID)
	}
	e.SetClipboardPublisher(func(items []clipboard.FileItem, batch clipboard.FormatBatch, seq uint32, read func(int, int64, []byte) (int, error)) (uint32, error) {
		return native.PublishClipboardFiles(items, batch, seq, read)
	})
	e.Start()
	views := map[string]*viewState{}
	mcpUI := newMCPUI(e)
	defer mcpUI.closeAll()
	var pending pendingConnection
	var pendingNumber int
	failPending := func(message string) {
		if pending.tab != "" {
			native.Text(pending.tab, message)
			native.Close(pending.tab)
		}
		pending.clear()
	}
	connect := func(id string, saved bool) error {
		if pending.tab != "" {
			return fmt.Errorf("正在等待伺服器確認上一個連線")
		}
		target := strings.NewReplacer(" ", "", "-", "").Replace(id)
		pendingNumber++
		tab := fmt.Sprintf("pending-%d", pendingNumber)
		if err := e.ConnectAttempt(target, tab); err != nil {
			return err
		}
		pending.begin(tab, target, e.Settings().Server, time.Now())
		if saved {
			for _, c := range e.History() {
				if c.ID == target {
					pending.password = c.Password
					break
				}
			}
		}
		native.Open(pending.tab, pending.target)
		return nil
	}
	inbound := 0
	summary := func() { native.MainText(2, fmt.Sprintf("連入：%d 台　連出：%d 台", inbound, len(views))) }
	mcpUI.statusProvider = func() automcp.GlobalStatus {
		if pending.tab != "" && mcpUI.waiter != nil {
			return automcp.GlobalStatus{Connected: false, RemoteID: pending.target, AuthState: "connecting", Message: "正在建立連線"}
		}
		for sid, v := range views {
			if !mcpUI.isMCPSession(sid) {
				continue
			}
			authState := "unauthenticated"
			if v.authPending {
				authState = "authenticating"
			} else if v.role > 0 {
				authState = "authenticated"
			}
			return automcp.GlobalStatus{Connected: true, RemoteID: v.deviceID, SessionID: sid, AuthState: authState, Role: v.role}
		}
		return automcp.GlobalStatus{Connected: false, AuthState: "disconnected"}
	}
	mcpUI.connectStarter = func(target string) error {
		return connect(target, true)
	}
	mcpUI.disconnectAll = func() {
		if pending.tab != "" && mcpUI.waiter != nil {
			e.CancelAttempt(pending.tab)
			failPending("已取消連線")
		}
		for sid := range views {
			if !mcpUI.isMCPSession(sid) {
				continue
			}
			mcpUI.close(sid)
			e.Disconnect(sid)
			delete(views, sid)
			native.Forget(sid)
		}
		summary()
	}
	mcpUI.syncFullRemoteAuth(e.Settings())
	refreshHistory := func() { native.History(e.History()) }
	var inboundSessions []engine.InboundSession
	var nextInbound time.Time
	updateInbound := func() {
		nextInbound = time.Now().Add(250 * time.Millisecond)
		sessions := e.InboundSessions()
		if slices.Equal(sessions, inboundSessions) {
			return
		}
		inboundSessions = sessions
		native.InboundBegin()
		for _, session := range sessions {
			native.InboundAdd(session.Session, session.Device, session.Role, session.Controller)
		}
		native.InboundEnd()
	}
	lastClipboard := clipboard.GetSequenceNumber()
	clipTimer := time.Now()
	send := func(sid string, m any) error {
		b, er := json.Marshal(m)
		if er != nil {
			return er
		}
		return e.Command(sid, b)
	}
	login := func(sid, password string) {
		v := views[sid]
		if v == nil {
			return
		}
		if v.authPending {
			native.Text(sid, "正在等待授權結果，請稍候")
			return
		}
		if err := send(sid, map[string]any{"type": "auth_login", "password": password}); err != nil {
			native.Text(sid, err.Error())
			return
		}
		v.authPending = true
		v.attemptPassword = &password
	}
	sendClipboard := func(sid, kind string, snapshot clipboard.Snapshot, observed uint32) error {
		v := views[sid]
		if v == nil {
			return fmt.Errorf("連線已結束")
		}
		if !snapshot.Empty() {
			snapshot.SyncMetadata = v.clipSync.Stamp(observed)
		}
		data, err := json.Marshal(struct {
			Type string `json:"type"`
			clipboard.Snapshot
		}{kind, snapshot})
		if err != nil {
			return err
		}
		if err = e.Command(sid, data); err != nil {
			return err
		}
		if !snapshot.Empty() {
			v.clipPublished = observed
			if !v.clipSync.Versioned {
				lastClipboard = observed
			}
		}
		return nil
	}
	updateClipboard := func(sid string, v *viewState) {
		v.setClipboardAllowed(v.clipBatch && v.clip && v.role >= int(auth.RoleStandard))
		send(sid, map[string]any{"type": "clipboard_auto", "enabled": v.clip})
	}
	pasteClipboard := func(sid, kind string, v *viewState) {
		var snapshot clipboard.Snapshot
		var err error
		observed := clipboard.GetSequenceNumber()
		if !clipboard.IsRemoteSequence(observed) && (kind != "clipboard_batch_key" || observed != v.clipPublished) {
			snapshot, observed, err = e.CaptureClipboard(sid, e.ClipboardLimit(sid), v.clipboardGrant())
		}
		if err == nil {
			err = sendClipboard(sid, kind, snapshot, observed)
		}
		if err != nil {
			native.Text(sid, err.Error())
		}
	}
	monitors := func(sid string, v *viewState) {
		native.ClearMonitors(sid)
		for i, m := range v.monitors {
			key := m.Device
			if key == "" {
				key = fmt.Sprint(m.Index)
			}
			n := v.numbers[key]
			if n == 0 {
				v.next++
				n = v.next
				v.numbers[key] = n
			}
			native.Monitor(sid, i, n, m.Width, m.Height, m.IsPrimary, i == v.current)
		}
	}
	for {
		mcpUI.drain()
		ev, result := native.Poll()
		if result < 0 {
			return
		}
		select {
		case service := <-serviceResults:
			serviceBusy = false
			serviceInstalled, serviceRunning, startupEnabled = service.installed, service.running, service.startup
			message := ""
			if service.err != nil {
				message = "設定未完成：" + service.err.Error()
			}
			native.DesktopService(serviceInstalled, serviceRunning, startupEnabled, false, message)
			if service.action != 0 && service.err != nil {
				native.Error(message)
			}
			e.DisplayChanged()
		default:
		}
		if pending.expired(time.Now()) {
			e.CancelAttempt(pending.tab)
			failPending("連線逾時，請重新連線")
			mcpUI.onConnectError("TIMEOUT", "連線逾時，請重新連線")
		}
		if time.Now().After(nextInbound) {
			updateInbound()
		}
		if result > 0 {
			switch ev.Kind {
			case 50:
				if v := views[ev.Session]; v != nil && v.role > 0 {
					mcpUI.enable(ev.Session, v.deviceID, ev.A)
				}
			case 51:
				mcpUI.jobs(ev.Session, true)
			case 52:
				mcpUI.approve(ev.Session, ev.A != 0)
			case 53:
				mcpUI.stop(ev.Session)
			case 54:
				mcpUI.jobs(ev.Session, false)
			case 56:
				mcpUI.jobAction(ev.Session, ev.Text)
			case 57:
				mcpUI.close(ev.Session)
			case 58:
				mcpUI.clearHumanLock()
				native.MainText(1, "已解除 AI 緊急停止鎖定")
			case 59:
				mcpUI.closingTabs[ev.Session] = true
				mcpUI.jobs(ev.Session, true)
			case 61:
				if v := views[ev.Session]; v != nil && v.role > 0 {
					now := time.Now()
					frames, bytes := e.VideoCounters(ev.Session)
					if elapsed := now.Sub(v.statsAt).Seconds(); !v.statsAt.IsZero() && elapsed > 0 {
						v.videoStats = fmt.Sprintf("%.1f FPS · %.2f Mbps", float64(frames-v.samples)/elapsed, float64(bytes-v.videoBytes)*8/elapsed/1e6)
						native.Panel(ev.Session, v.videoStats, false)
					}
					v.samples, v.videoBytes, v.statsAt = frames, bytes, now
					v.pingAt = now
					send(ev.Session, map[string]any{"type": "video_ping", "text": strconv.FormatInt(now.UnixNano(), 10)})
				}
			case 60:
				if err := e.SetAudioEnabled(ev.Session, ev.A != 0); err != nil {
					native.Text(ev.Session, "音訊無法啟用："+err.Error())
				}
			case 46, 47, 48:
				if !serviceBusy {
					serviceBusy = true
					native.DesktopService(serviceInstalled, serviceRunning, startupEnabled, true, "")
					updateService(ev.Kind, ev.A != 0)
				}
			case 1:
				if err := connect(ev.Text, false); err != nil {
					native.Error(err.Error())
				}
			case 44:
				if err := connect(ev.Text, true); err != nil {
					native.Error(err.Error())
				}
			case 43:
				var edited struct {
					Server, ID, Name, Password string
					AllowAI                    bool `json:"allow_ai"`
				}
				if json.Unmarshal([]byte(ev.Text), &edited) == nil {
					if edited.Server != e.Settings().Server {
						native.Error("伺服器已變更，請重新編輯連線紀錄")
						break
					}
					for _, c := range e.History() {
						if c.ID == edited.ID {
							c.Name, c.Password, c.AllowAI = strings.TrimSpace(edited.Name), edited.Password, edited.AllowAI
							if err := e.UpdateComputer(c); err != nil {
								native.Error("無法儲存連線紀錄：" + err.Error())
							}
							break
						}
					}
				}
				refreshHistory()
			case 45:
				if err := e.RemoveComputer(ev.Text); err != nil {
					native.Error("無法移除連線紀錄：" + err.Error())
				}
				refreshHistory()
			case 2:
				clipboard.WriteText(ev.Text)
			case 3:
				return
			case 4:
				e.DisconnectAll()
			case 5:
				e.DisplayChanged()
			case 10:
				var s identity.Settings
				if err = json.Unmarshal([]byte(ev.Text), &s); err == nil {
					err = e.SaveSettings(s)
				}
				if err != nil {
					native.MainText(7, "")
					native.Error("無法儲存設定：" + err.Error())
				} else {
					saved := e.Settings()
					native.Settings(saved)
					mcpUI.syncFullRemoteAuth(saved)
					refreshHistory()
					native.MainText(1, "設定已儲存")
					if ev.A != 0 {
						native.MainText(4, "")
					}
					native.MainText(6, "")
				}
			case 11:
				native.Settings(e.Settings())
			case 20:
				kind := "mouse_move"
				if ev.A != 0 {
					kind = "laser_move"
				}
				send(ev.Session, map[string]any{"type": kind, "x": ev.X, "y": ev.Y})
			case 21:
				send(ev.Session, map[string]any{"type": "mouse_button", "button": ev.A, "isDown": ev.B != 0})
			case 22:
				send(ev.Session, map[string]any{"type": "mouse_wheel", "deltaX": ev.A, "deltaY": ev.B})
			case 23:
				if code := keyCode(ev.A, ev.X != 0, int(ev.Y)); code != "" {
					if v := views[ev.Session]; v != nil {
						switch code {
						case "ControlLeft", "ControlRight":
							var bit uint8 = 1
							if code == "ControlRight" {
								bit = 2
							}
							if ev.B != 0 {
								v.clipControls |= bit
							} else {
								v.clipControls &^= bit
							}
						case "KeyV":
							if ev.B == 0 && v.clipV {
								v.clipV = false
								break
							}
							if ev.B != 0 && v.clipControls != 0 && v.clipAllowed.Load() && v.controller && v.active {
								if !v.clipV {
									pasteClipboard(ev.Session, "clipboard_batch_key", v)
								}
								v.clipV = true
								break
							}
							send(ev.Session, map[string]any{"type": "key", "code": code, "isDown": ev.B != 0})
						default:
							send(ev.Session, map[string]any{"type": "key", "code": code, "isDown": ev.B != 0})
						}
						if code != "ControlLeft" && code != "ControlRight" {
							break
						}
					}
					send(ev.Session, map[string]any{"type": "key", "code": code, "isDown": ev.B != 0})
				}
			case 24:
				if v := views[ev.Session]; v != nil {
					v.clipControls, v.clipV = 0, false
				}
				send(ev.Session, map[string]any{"type": "release_all_keys"})
			case 25:
				var command struct{ Type string }
				if json.Unmarshal([]byte(ev.Text), &command) == nil && command.Type == "auth_request" {
					if v := views[ev.Session]; v != nil {
						if v.authPending {
							native.Text(ev.Session, "正在等待授權結果，請稍候")
							break
						}
						if err := e.Command(ev.Session, []byte(ev.Text)); err != nil {
							native.Text(ev.Session, err.Error())
						} else {
							v.authPending = true
						}
					}
				} else {
					e.Command(ev.Session, []byte(ev.Text))
				}
			case 26:
				login(ev.Session, ev.Text)
			case 27:
				if err = e.SendFiles(ev.Session, strings.Split(ev.Text, "\n")); err != nil {
					native.Error(err.Error())
				}
			case 28:
				mcpUI.close(ev.Session)
				if ev.Session == pending.tab {
					e.CancelAttempt(pending.tab)
					pending.clear()
					native.Forget(ev.Session)
					break
				}
				e.Disconnect(ev.Session)
				delete(views, ev.Session)
				native.Forget(ev.Session)
				summary()
			case 29:
				if v := views[ev.Session]; v != nil {
					v.clip = ev.A != 0
					updateClipboard(ev.Session, v)
				}
			case 30:
				if v := views[ev.Session]; v != nil && v.clipAllowed.Load() && v.controller && v.active {
					pasteClipboard(ev.Session, "clipboard_batch_paste", v)
				}
			case 31:
				e.CancelFiles(ev.Session)
			case 32:
				if v := views[ev.Session]; v != nil {
					v.active = ev.A != 0
					updateClipboard(ev.Session, v)
				}
			case 41:
				if v := views[ev.Session]; v != nil && v.role == 0 {
					break
				}
				if err := e.SendChat(ev.Session, ev.Text); err != nil {
					native.ChatError(ev.Session, err.Error())
				} else {
					native.ChatText(ev.Session, ev.Text, true)
				}
			case 42:
				e.Disconnect(ev.Session)
			case 40:
				e.Approve(ev.Session, ev.Text, ev.A)
			}
		}
		// Bound work per UI tick so video cannot starve native messages.
		for i := 0; i < 16; i++ {
			select {
			case msg := <-e.Events:
				switch msg.Kind {
				case "clipboard_install":
					msg.Run()
				case "id":
					native.MainText(0, msg.Text)
				case "status":
					native.MainText(1, msg.Text)
					if pending.tab != "" && msg.Text != "線上" {
						failPending(msg.Text)
					}
				case "chat":
					updateInbound()
					native.ChatText(msg.Session, msg.Text, false)
				case "inbound":
					updateInbound()
					inbound, _ = strconv.Atoi(msg.Text)
					summary()
				case "security_alert":
					if pending.matches(msg.Attempt) {
						failPending(msg.Text)
						mcpUI.onConnectError("SECURITY_ALERT_KEY_MISMATCH", msg.Text)
					}
					refreshHistory()
					native.Error(msg.Text)
				case "signal_error", "connect_error":
					if pending.matches(msg.Attempt) {
						failPending(msg.Text)
						mcpUI.onConnectError("CONNECT_FAILED", msg.Text)
					} else if msg.Attempt == "" {
						native.Error(msg.Text)
					}
				case "error":
					native.Error(msg.Text)
				case "open":
					if !pending.matches(msg.Attempt) || pending.target != msg.Text {
						e.Disconnect(msg.Session)
						break
					}
					v := &viewState{deviceID: msg.Text, server: e.Settings().Server, numbers: map[string]int{}, clip: e.Settings().Clipboard, clipPublished: clipboard.GetSequenceNumber()}

					v.autoPassword, v.server = pending.password, pending.server
					tab := pending.tab
					pending.clear()
					if !native.BindSession(tab, msg.Session) {
						e.Disconnect(msg.Session)
						break
					}

					views[msg.Session] = v
					mcpUI.onSessionOpen(msg.Session, v.deviceID)
					summary()
				case "ready":
					native.Text(msg.Session, "通道已就緒")
					if v := views[msg.Session]; v != nil && v.autoPassword != "" {
						password := v.autoPassword
						v.autoPassword = ""
						login(msg.Session, password)
					}
				case "peer_status", "file_status":
					native.Text(msg.Session, msg.Text)
				case "closed":
					if msg.VideoSession != 0 {
						if generation := e.VideoSession(msg.Session); generation != 0 && generation != msg.VideoSession {
							break
						}
					}
					mcpUI.close(msg.Session)
					if v := views[msg.Session]; v != nil {
						v.setClipboardAllowed(false)
					}
					native.Close(msg.Session)
					delete(views, msg.Session)
					summary()
				case "approval":
					parts := strings.SplitN(msg.Text, "|", 3)
					if len(parts) == 3 {
						native.Approval(msg.Session, parts[0], parts[1]+" / "+parts[2])
					}
				case "approval_close":
					native.CloseApproval(msg.Session)

				case "control":
					v := views[msg.Session]
					if v == nil {
						break
					}
					var m struct {
						Type, ID, Name, Color, Message, Text, Data, Shape string
						clipboard.Snapshot
						Loss         uint32
						Role         int
						Monitors     []capture.Monitor
						Current      int
						Reused       bool   `json:"reused"`
						ControllerID string `json:"controller_id"`
						LocalActive  bool   `json:"local_active"`
						Members      []struct {
							Name         string
							RoleName     string `json:"role_name"`
							IsController bool   `json:"is_controller"`
						}
						X, Y float64
					}
					if json.Unmarshal(msg.Data, &m) != nil {
						break
					}
					switch m.Type {
					case "video_pong":
						if m.Text == strconv.FormatInt(v.pingAt.UnixNano(), 10) && v.videoStats != "" {
							native.Panel(msg.Session, fmt.Sprintf("%s\r\n往返 %d ms · 丟包 %.1f%%", v.videoStats, time.Since(v.pingAt).Milliseconds(), float64(m.Loss)*100/255), false)
						}
					case "source_frame_state":
						native.SourceState(msg.Session, m.Reused)
					case "cursor_shape":
						native.CursorShape(msg.Session, m.Shape)
					case "auth_success":
						v.authPending = false
						v.role = m.Role

						if err := e.RememberComputerWithKey(v.server, v.deviceID, v.attemptPassword, e.PeerPublicKey(msg.Session)); err != nil {
							native.Text(msg.Session, "無法儲存連線紀錄："+err.Error())
						}
						v.attemptPassword = nil
						refreshHistory()
						send(msg.Session, map[string]any{"type": "history_wallpaper_request"})
						send(msg.Session, map[string]any{"type": "clipboard_batch_hello", "clipboardProtocol": 2})
						native.Authenticated(msg.Session, m.Role)
						native.Clipboard(msg.Session, v.clip)
						native.Text(msg.Session, fmt.Sprintf("已授權：%d", m.Role))
						updateClipboard(msg.Session, v)
						mcpUI.onSessionAuthSuccess(msg.Session, v.deviceID)
					case "history_wallpaper":
						if v.role > 0 && len(m.Data) <= base64.StdEncoding.EncodedLen(identity.MaxWallpaperBytes) {
							data, err := base64.StdEncoding.DecodeString(m.Data)
							if err == nil && native.ValidWallpaper(data) {
								if err = e.RememberWallpaper(v.server, v.deviceID, data); err != nil {
									native.Text(msg.Session, "無法儲存桌布："+err.Error())
								}
								refreshHistory()
							}
						}
					case "session_chat":
						if v.role > 0 && engine.ValidChat(m.Text) {
							native.ChatText(msg.Session, m.Text, false)
						}
					case "init":
						valid := len(m.Monitors) > 0 && len(m.Monitors) <= 64
						for _, mon := range m.Monitors {
							if mon.Width <= 0 || mon.Height <= 0 || mon.Width > 16384 || mon.Height > 16384 {
								valid = false
							}
						}
						if !valid {
							native.Text(msg.Session, "對方傳來無效螢幕資訊")
							e.Disconnect(msg.Session)
							break
						}
						v.monitors = m.Monitors
						v.current = m.Current
						monitors(msg.Session, v)
					case "my_info":
						v.myID = m.ID
					case "control_state":
						v.controller = v.myID != "" && m.ControllerID == v.myID && !m.LocalActive
						native.Control(msg.Session, v.controller, m.LocalActive)
						v.setClipboardAllowed(v.clipBatch && v.clip && v.role >= int(auth.RoleStandard))
					case "auth_fail":
						v.authPending = false
						v.attemptPassword = nil
						native.Text(msg.Session, "通道已就緒")
						native.Text(msg.Session, m.Message)
						mcpUI.onSessionAuthFail(msg.Session, m.Message)
					case "operation_error", "control_denied":
						native.Text(msg.Session, m.Message)
					case "native_clipboard_batch_ready":
						v.clipSync.Configure(m.SyncMetadata)
						v.clipBatch = true
						updateClipboard(msg.Session, v)
					case "clipboard_ack", "clipboard_conflict":
						if seq, ok := v.clipSync.Observe(m.SyncMetadata, true); ok && clipboard.GetSequenceNumber() == seq {
							lastClipboard = seq
						}
					case "clipboard_retry":
						if seq, ok := v.clipSync.Observe(m.SyncMetadata, true); ok && v.clipPublished == seq {
							v.clipPublished = seq - 1
						}
					case "clipboard_batch":
						expected := lastClipboard
						if current := clipboard.GetSequenceNumber(); clipboard.IsRemoteSequence(current) {
							expected = current
						}
						if v.clipAllowed.Load() {
							if m.Files == nil {
								if seq, err := clipboard.WriteBatch(m.Batch, expected); err == nil {
									lastClipboard = seq
									v.clipSync.Observe(m.SyncMetadata, false)
								}
							} else if err := m.Files.Validate(e.Settings().UploadGiB << 30); err == nil {
								id := m.Files.ID
								grant := v.clipboardGrant()
								seq, err := native.PublishClipboardFiles(m.Files.Items, m.Batch, expected, func(item int, offset int64, data []byte) (int, error) {
									return e.ReadClipboardFile(msg.Session, id, item, offset, data, grant)
								})
								if err == nil {
									lastClipboard = seq
									v.clipSync.Observe(m.SyncMetadata, false)
								} else if clipboard.GetSequenceNumber() == expected {
									native.Text(msg.Session, "無法接收檔案／資料夾剪貼簿："+err.Error())
								}
							} else {
								native.Text(msg.Session, "檔案／資料夾剪貼簿超過上限或路徑格式不支援："+err.Error())
							}
						}
					case "members_update":
						var lines []string
						for _, member := range m.Members {
							s := member.Name + " — " + member.RoleName
							if member.IsController {
								s += "（主控者）"
							}
							lines = append(lines, s)
						}
						native.Panel(msg.Session, strings.Join(lines, "\r\n"), true)
					case "laser_pointer":
						native.Laser(msg.Session, m.ID, m.Name, m.Color, m.X, m.Y)
					}
				}
			default:
				i = 16
			}
		}

		if time.Since(clipTimer) > 100*time.Millisecond {
			clipTimer = time.Now()
			seq := clipboard.GetSequenceNumber()
			if !clipboard.IsRemoteSequence(seq) {
				for sid, v := range views {
					if v.clipAllowed.Load() && v.active && native.IsActive(sid) && seq != v.clipPublished {
						snapshot, observed, err := e.CaptureClipboard(sid, e.ClipboardLimit(sid), v.clipboardGrant())
						if err == nil && !snapshot.Empty() {
							err = sendClipboard(sid, "clipboard_batch", snapshot, observed)
						}
						if err != nil && (v.clipErrorSeq != seq || v.clipError != err.Error()) {
							v.clipErrorSeq, v.clipError = seq, err.Error()
							native.Text(sid, "無法同步本機剪貼簿："+err.Error())
						}
						if err == nil {
							v.clipPublished = observed
							if snapshot.Empty() {
								lastClipboard = observed
							}
						}
						break
					}
				}
			}
		}
		if result == 0 {
			time.Sleep(8 * time.Millisecond)
		}
	}
}
func keyCode(vk int, extended bool, scan int) string {
	return input.VKToCode(vk, extended, scan)
}
