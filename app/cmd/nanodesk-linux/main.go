//go:build linux && !android && cgo

package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"kvm/app/engine"
	"kvm/core/audio"
	"kvm/core/auth"
	"kvm/core/capture"
	"kvm/core/clipboard"
	"kvm/core/desktop"
	"kvm/core/encoder"
	"kvm/core/identity"
	"kvm/core/input"
)

// headlessInput 在無圖形介面模式下實作 desktop.remoteInput，明確回報不支援鍵鼠注入。
type headlessInput struct{}

func (headlessInput) MoveMouseAbsolute(int, int, int, int, float64, float64) error {
	return errors.ErrUnsupported
}
func (headlessInput) MouseButton(int, bool) error          { return errors.ErrUnsupported }
func (headlessInput) MouseWheel(int, int) error            { return errors.ErrUnsupported }
func (headlessInput) SendKey(uint16, bool) error           { return errors.ErrUnsupported }
func (headlessInput) TypeText(string) error                { return errors.ErrUnsupported }
func (headlessInput) ReleaseAllKeys()                      {}
func (headlessInput) UpdateVirtualDesktopMetrics()         {}
func (headlessInput) BlockedStandardKey(uint16, bool) bool { return false }

func loadPersistentState(cfgPath, server, caFile, accessKey, password string, relayOnly, relayTLSOnly, requireServer bool) (*identity.State, func(), error) {
	var (
		state  *identity.State
		unlock func()
		err    error
	)
	if cfgPath != "" {
		unlock, err = identity.LockPath(cfgPath + ".lock")
		if err != nil {
			return nil, nil, err
		}
		state, err = identity.LoadPath(cfgPath)
	} else {
		unlock, err = identity.Lock()
		if err != nil {
			return nil, nil, err
		}
		state, err = identity.Load()
	}
	if err != nil {
		unlock()
		return nil, nil, err
	}

	changed := false
	if server != "" && state.Settings.Server != server {
		state.Settings.Server = server
		changed = true
	}
	if caFile != "" && state.Settings.CAFile != caFile {
		state.Settings.CAFile = caFile
		changed = true
	}
	if accessKey != "" && state.Settings.AccessKey != accessKey {
		state.Settings.AccessKey = accessKey
		changed = true
	}
	if password != "" {
		state.Settings.Unattended = true
		state.Settings.AdminPassword = password
		changed = true
	}
	if relayOnly && !state.Settings.RelayOnly {
		state.Settings.RelayOnly = true
		changed = true
	}
	if relayTLSOnly && !state.Settings.RelayTLSOnly {
		state.Settings.RelayTLSOnly = true
		changed = true
	}
	if requireServer && state.Settings.Server == "" {
		unlock()
		return nil, nil, fmt.Errorf("請透過 --server 指定 NanoDesk 伺服器網址（例如 https://host:8443）")
	}
	if changed {
		if err := state.Save(); err != nil {
			unlock()
			return nil, nil, fmt.Errorf("儲存設定失敗: %w", err)
		}
	}
	return state, unlock, nil
}

func linuxWallpaper() ([]byte, error) {
	if os.Getenv("DISPLAY") == "" {
		return nil, errors.ErrUnsupported
	}
	c := capture.NewX11Capturer()
	if err := c.Init(); err != nil {
		return nil, err
	}
	defer c.Close()
	f, err := c.CaptureFrame(0)
	if err != nil || f == nil || f.Width <= 0 || f.Height <= 0 {
		return nil, fmt.Errorf("wallpaper capture failed: %v", err)
	}
	const dstW, dstH = 160, 100
	img := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < dstH; y++ {
		sy := y * f.Height / dstH
		for x := 0; x < dstW; x++ {
			sx := x * f.Width / dstW
			idx := (sy*f.Width + sx) * 4
			if idx+2 < len(f.Data) {
				img.SetRGBA(x, y, color.RGBA{R: f.Data[idx+2], G: f.Data[idx+1], B: f.Data[idx+0], A: 255})
			}
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 60}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func main() {
	runtime.LockOSThread()

	var (
		server       = flag.String("server", "", "NanoDesk 伺服器網址 (https://...)")
		caFile       = flag.String("ca", "", "自簽 CA 憑證路徑 (PEM)")
		accessKey    = flag.String("access-key", "", "伺服器存取金鑰")
		password     = flag.String("password", "", "遠端控制密碼（設定後啟用密碼驗證）")
		autoApprove  = flag.Bool("auto-approve", false, "自動核准連入的控制端（僅供測試）")
		relayOnly    = flag.Bool("relay-only", false, "強制僅透過中繼連線")
		relayTLSOnly = flag.Bool("relay-tls-only", false, "強制中繼僅使用 TLS")
		headless     = flag.Bool("headless", false, "無頭模式（不載入 X11/SDL2/影音，僅提供 Shell、檔案傳輸與適用 MCP）")
		cliMode      = flag.Bool("cli", false, "純 CLI 被控端模式（不啟動 SDL2 GUI）")
		guiMode      = flag.Bool("gui", false, "強制啟動 SDL2 GUI（缺少函式庫時回報錯誤）")
		connectID    = flag.String("connect", "", "GUI 啟動後自動連線目標裝置 ID")
		connectPass  = flag.String("connect-password", "", "GUI 自動連線密碼")
		receiveDir   = flag.String("receive-dir", "", "指定檔案接收目錄（Headless 或覆寫作用中檔案管理器目錄）")
		cfgPath      = flag.String("config", "", "設定檔路徑（預設為 $XDG_CONFIG_HOME/nanodesk/state.json）")
	)
	flag.Parse()

	isHeadless := *headless || os.Getenv("DISPLAY") == ""
	if !*headless && isHeadless {
		fmt.Println("ℹ️ 未偵測到 DISPLAY，自動切換為 Headless 模式（僅 Shell／檔案傳輸／適用 MCP）")
	}
	if *guiMode && isHeadless {
		fmt.Fprintln(os.Stderr, "❌ 無法在無 DISPLAY 的環境啟動 --gui 模式")
		os.Exit(1)
	}

	wantGUI := !isHeadless && !*cliMode && (*guiMode || *connectID != "" || (*server == "" && *password == "" && !*autoApprove))

	state, unlock, err := loadPersistentState(*cfgPath, *server, *caFile, *accessKey, *password, *relayOnly, *relayTLSOnly, !wantGUI)
	if err != nil {
		fmt.Fprintf(os.Stderr, "❌ %v\n", err)
		os.Exit(1)
	}
	defer unlock()

	var (
		hostFactory func(*auth.AuthManager, desktop.HostUI) (*desktop.StreamHub, error)
		videoSink   engine.VideoSink
		clipMgr     *clipboard.PlatformManager
		guiActive   bool
	)

	if isHeadless {
		fmt.Println("✅ 執行模式: 【Headless（零 X11／Wayland／SDL2／影音依賴）】")
		hostFactory = func(mgr *auth.AuthManager, ui desktop.HostUI) (*desktop.StreamHub, error) {
			return desktop.NewWithDevices(mgr, ui, desktop.Devices{
				Input:                headlessInput{},
				ExternalEncodedVideo: true,
				Monitors: []capture.Monitor{{
					Index:     0,
					Device:    "headless",
					Width:     1,
					Height:    1,
					IsPrimary: true,
				}},
			})
		}
	} else {
		audio.RegisterLinuxPulseAudio()
		fmt.Println("✅ 音訊後端: 【PulseAudio/PipeWire (動態載入 libpulse-simple.so.0)】")
		if clipboard.RegisterLinuxClipboard() {
			fmt.Println("✅ 剪貼簿後端: 【X11 Selection Owner (文字/PNG圖片/檔案 URI)】")
		} else {
			fmt.Println("⚠️ 剪貼簿後端: X11 剪貼簿初始化失敗，剪貼簿同步將回報不支援")
		}

		if wantGUI {
			sink := &guiVideoSink{}
			if _, gErr := initGUIBackend(sink); gErr != nil {
				if *guiMode {
					fmt.Fprintf(os.Stderr, "❌ %v\n", gErr)
					os.Exit(1)
				}
				fmt.Fprintf(os.Stderr, "⚠️ %v，自動回退至 CLI 被控端模式\n", gErr)
			} else {
				guiActive = true
				videoSink = sink
				clipMgr = clipboard.NewPlatformManager(clipboard.NewPlatformAdapter())
				clipMgr.Start(200 * time.Millisecond)
				defer clipMgr.Stop()
			}
		}

		hostFactory = func(mgr *auth.AuthManager, ui desktop.HostUI) (*desktop.StreamHub, error) {
			capEngine := capture.NewX11Capturer()
			if err := capEngine.Init(); err != nil {
				return nil, err
			}
			monitors := capEngine.GetMonitors()
			if len(monitors) == 0 {
				_ = capEngine.Close()
				return nil, fmt.Errorf("未偵測到任何 X11 顯示器")
			}
			fmt.Printf("✅ 畫面擷取後端: 【%s】 (顯示器數量=%d, 主螢幕=%dx%d)\n",
				capEngine.BackendName(), len(monitors), monitors[0].Width, monitors[0].Height)

			inCtrl, err := input.NewX11InputController()
			if err != nil {
				_ = capEngine.Close()
				return nil, err
			}
			fmt.Println("✅ 輸入控制後端: 【X11 XTest】")

			primary := monitors[0]
			for _, m := range monitors {
				if m.IsPrimary {
					primary = m
					break
				}
			}
			enc, err := encoder.NewH264Encoder(primary.Width, primary.Height, 30, 2000)
			if err != nil {
				inCtrl.Close()
				_ = capEngine.Close()
				return nil, err
			}

			hub, err := desktop.NewWithDevices(mgr, ui, desktop.Devices{
				Capture: capEngine,
				Encoder: enc,
				Input:   inCtrl,
				CaptureFactory: func() (capture.Capturer, error) {
					next := capture.NewX11Capturer()
					if err := next.Init(); err != nil {
						_ = next.Close()
						return nil, err
					}
					return next, nil
				},
			})
			if err != nil {
				enc.Close()
				inCtrl.Close()
				_ = capEngine.Close()
				return nil, err
			}
			return hub, nil
		}
	}

	eng, err := engine.NewWithServices(state, engine.Services{
		VideoSink:        videoSink,
		Wallpaper:        linuxWallpaper,
		HostFactory:      hostFactory,
		ReceiveDirectory: func() (string, error) { return resolveLinuxReceiveDir(*receiveDir) },
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "❌ 建立引擎失敗: %v\n", err)
		os.Exit(1)
	}
	defer eng.Close()
	if !isHeadless {
		eng.SetClipboardPublisher(clipboard.PublishClipboardFiles)
	}

	if !guiActive {
		testHub, err := hostFactory(auth.NewAuthManager(nil), nil)
		if err != nil {
			fmt.Fprintf(os.Stderr, "❌ Linux 環境預檢失敗: %v\n", err)
			os.Exit(1)
		}
		testHub.Close()
	}

	eng.Start()
	recvDir, _ := desktop.DesktopPath()
	fmt.Printf("🚀 NanoDesk Linux 已啟動（伺服器=%s，檔案接收目錄=%s）\n", state.Settings.Server, recvDir)

	if guiActive {
		runGUILoop(eng, state, clipMgr, *autoApprove, *connectID, *connectPass)
		return
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	for {
		select {
		case <-sigCh:
			fmt.Println("\n🛑 收到中斷訊號，正在關閉 NanoDesk Linux...")
			return
		case ev, ok := <-eng.Events:
			if !ok {
				return
			}
			switch ev.Kind {
			case "id":
				if state.LastID != ev.Text {
					state.LastID = ev.Text
					_ = state.Save()
				}
				fmt.Printf("🆔 本機裝置 ID: %s\n", ev.Text)
			case "status":
				fmt.Printf("📡 狀態: %s\n", ev.Text)
			case "error":
				fmt.Fprintf(os.Stderr, "⚠️ 錯誤: %s\n", ev.Text)
			case "approval":
				parts := strings.SplitN(ev.Text, "|", 3)
				if len(parts) >= 1 {
					reqID := parts[0]
					if *autoApprove {
						fmt.Printf("🔓 自動核准連線請求: session=%s (%s)\n", ev.Session, ev.Text)
						eng.Approve(ev.Session, reqID, int(auth.RoleAdmin))
					} else {
						fmt.Printf("🔔 收到連線請求: session=%s info=%s\n", ev.Session, ev.Text)
					}
				}
			}
		}
	}
}
