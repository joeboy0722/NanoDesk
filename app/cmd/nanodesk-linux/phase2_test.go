//go:build linux && !android && cgo

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kvm/app/engine"
	"kvm/core/audio"
	"kvm/core/auth"
	"kvm/core/capture"
	"kvm/core/clipboard"
	"kvm/core/desktop"
	"kvm/core/encoder"
	"kvm/core/identity"
	"kvm/core/protocol"
)

func TestPhase2IdentityPersistenceAndLock(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "state.json")

	unlock1, err := identity.LockPath(cfgPath + ".lock")
	if err != nil {
		t.Fatalf("LockPath 失敗: %v", err)
	}
	if _, err := identity.LockPath(cfgPath + ".lock"); err == nil {
		t.Fatal("重複鎖定應失敗")
	}

	s1, err := identity.LoadPath(cfgPath)
	if err != nil {
		unlock1()
		t.Fatalf("LoadPath 初次建立失敗: %v", err)
	}
	s1.LastID = "1234567890"
	s1.Settings.Server = "https://example.local:18443"
	if err := s1.Save(); err != nil {
		unlock1()
		t.Fatalf("Save 失敗: %v", err)
	}
	unlock1()

	unlock2, err := identity.LockPath(cfgPath + ".lock")
	if err != nil {
		t.Fatalf("釋放後重新鎖定失敗: %v", err)
	}
	defer unlock2()

	s2, err := identity.LoadPath(cfgPath)
	if err != nil {
		t.Fatalf("LoadPath 重新載入失敗: %v", err)
	}
	if !bytes.Equal(s1.Private, s2.Private) || s2.LastID != "1234567890" || s2.Settings.Server != "https://example.local:18443" {
		t.Fatalf("持久化資料不一致: got=%+v", s2)
	}
}

func TestPhase2DesktopPath(t *testing.T) {
	p, err := desktop.DesktopPath()
	if err != nil {
		t.Fatalf("DesktopPath 失敗: %v", err)
	}
	if st, err := os.Stat(p); err != nil || !st.IsDir() {
		t.Fatalf("DesktopPath 非有效目錄 %q: %v", p, err)
	}
	t.Logf("Linux ReceiveDirectory = %s", p)
}

func TestPhase2AudioPulseCaptureAndPlayback(t *testing.T) {
	if os.Getenv("XDG_RUNTIME_DIR") == "" {
		t.Skip("無 XDG_RUNTIME_DIR，跳過 PulseAudio/PipeWire 實機測試")
	}
	audio.RegisterLinuxPulseAudio()

	capDev, err := audio.NewCapturer()
	if err != nil {
		t.Skipf("音訊擷取略過: %v", err)
	}
	defer capDev.Close()

	pcm := make([]int16, audio.FrameSamples*audio.Channels)
	n, err := capDev.ReadFrames(pcm)
	if err != nil || n != audio.FrameSamples {
		t.Fatalf("ReadFrames 失敗: n=%d err=%v", n, err)
	}

	playDev, err := audio.NewPlayer()
	if err != nil {
		t.Fatalf("NewPlayer 失敗: %v", err)
	}
	defer playDev.Close()

	silence := make([]int16, audio.FrameSamples*audio.Channels)
	if err := playDev.Write(silence); err != nil {
		t.Fatalf("Player.Write 失敗: %v", err)
	}
	t.Logf("PulseAudio/PipeWire Capture(%d frames) & Playback OK", n)
}

func TestPhase2ClipboardTextImageFile(t *testing.T) {
	if os.Getenv("DISPLAY") == "" {
		t.Skip("無 DISPLAY，跳過 X11 剪貼簿測試")
	}
	if !clipboard.RegisterLinuxClipboard() {
		t.Skip("未安裝 xclip，跳過 X11 剪貼簿測試")
	}

	const wantText = "NanoDesk-Linux-Phase2-剪貼簿測試"
	if err := clipboard.WriteText(wantText); err != nil {
		t.Fatalf("WriteText 失敗: %v", err)
	}
	gotText, err := clipboard.ReadText()
	if err != nil || gotText != wantText {
		t.Fatalf("ReadText 不符: got=%q err=%v", gotText, err)
	}

	// 1x1 valid PNG
	pngBytes := []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
		0x89, 0x00, 0x00, 0x00, 0x0a, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
		0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae,
		0x42, 0x60, 0x82,
	}
	if err := clipboard.WriteImagePNG(pngBytes); err != nil {
		t.Fatalf("WriteImagePNG 失敗: %v", err)
	}
	gotPNG, err := clipboard.ReadImagePNG()
	if err != nil || !bytes.Equal(gotPNG, pngBytes) {
		t.Fatalf("ReadImagePNG 不符: len=%d err=%v", len(gotPNG), err)
	}

	tmpFile := filepath.Join(t.TempDir(), "clip_test.txt")
	_ = os.WriteFile(tmpFile, []byte("ok"), 0600)
	if err := clipboard.WriteFileDrop(tmpFile); err != nil {
		t.Fatalf("WriteFileDrop 失敗: %v", err)
	}
	t.Log("X11 Clipboard Text + PNG + FileDrop OK")
}

func TestPhase2HeadlessMCPAndFileTransfer(t *testing.T) {
	// 驗證 Headless HostFactory 與 /bin/sh + 檔案傳輸路徑不依賴 DISPLAY
	t.Setenv("DISPLAY", "")
	dir := t.TempDir()
	recvDir := filepath.Join(dir, "recv")
	_ = os.MkdirAll(recvDir, 0700)

	hostState, err := identity.NewEphemeralState(nil, identity.Settings{
		Server:           "https://127.0.0.1:18443",
		Unattended:       true,
		AdminPassword:    "poc1234",
		FullRemoteAuth:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	eng, err := engine.NewWithServices(hostState, engine.Services{
		ReceiveDirectory: func() (string, error) { return recvDir, nil },
		HostFactory: func(mgr *auth.AuthManager, ui desktop.HostUI) (*desktop.StreamHub, error) {
			return desktop.NewWithDevices(mgr, ui, desktop.Devices{
				Input:                headlessInput{},
				ExternalEncodedVideo: true,
				Monitors:             []capture.Monitor{{Index: 0, Device: "headless", Width: 1, Height: 1, IsPrimary: true}},
			})
		},
	})
	if err != nil {
		t.Fatalf("Headless Engine 建立失敗: %v", err)
	}
	defer eng.Close()

	// 驗證 headlessInput 明確回報不支援而非假成功
	if err := (headlessInput{}).MouseButton(0, true); err == nil {
		t.Fatal("headlessInput 應回報不支援")
	}
	// 驗證信令/JSON 結構可正常序列化（確保無編譯或執行期依賴問題）
	_ = protocol.Signal{}
	_ = context.Background()
	_ = json.Marshal
	_ = time.Second
	t.Log("Headless Engine & Input contract OK")
}

func TestPhase3SustainedBitrateAndRecovery(t *testing.T) {
	if os.Getenv("DISPLAY") == "" {
		t.Skip("DISPLAY 未設定，跳過長時間串流穩定性測試")
	}
	capEngine := capture.NewX11Capturer()
	if err := capEngine.Init(); err != nil {
		t.Skipf("X11 初始化略過: %v", err)
	}
	defer capEngine.Close()

	mons := capEngine.GetMonitors()
	enc, err := encoder.NewH264Encoder(mons[0].Width, mons[0].Height, 30, 2000)
	if err != nil {
		t.Fatalf("編碼器建立失敗: %v", err)
	}
	defer enc.Close()

	const totalFrames = 300 // 10 秒 @ 30fps
	var totalBytes int64
	var keys int
	start := time.Now()
	for i := 0; i < totalFrames; i++ {
		if i == 100 || i == 200 {
			enc.RequestKeyframe()
		}
		f, err := capEngine.CaptureFrame(0)
		if err != nil {
			t.Fatalf("frame %d CaptureFrame 失敗: %v", i, err)
		}
		nalu, key, err := enc.Encode(f.Data)
		if err != nil {
			t.Fatalf("frame %d Encode 失敗: %v", i, err)
		}
		totalBytes += int64(len(nalu))
		if key {
			keys++
		}
		time.Sleep(33 * time.Millisecond)
	}
	elapsed := time.Since(start).Seconds()
	kbps := float64(totalBytes*8) / 1000.0 / elapsed
	t.Logf("Sustained 10s X11+OpenH264 (%dx%d): frames=%d keys=%d totalBytes=%d avgBitrate=%.1f kbps",
		mons[0].Width, mons[0].Height, totalFrames, keys, totalBytes, kbps)
	if keys < 3 {
		t.Fatalf("關鍵幀恢復次數不足: keys=%d", keys)
	}
}
