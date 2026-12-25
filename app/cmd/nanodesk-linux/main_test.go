//go:build linux && !android && cgo

package main

import (
	"os"
	"testing"

	"kvm/core/capture"
	"kvm/core/encoder"
	"kvm/core/input"
)

func TestX11CaptureEncodeAndInputSmoke(t *testing.T) {
	if os.Getenv("DISPLAY") == "" {
		t.Skip("DISPLAY 未設定，跳過 X11 實機測試")
	}
	capEngine := capture.NewX11Capturer()
	if err := capEngine.Init(); err != nil {
		t.Fatalf("X11 擷取初始化失敗: %v", err)
	}
	defer capEngine.Close()

	mons := capEngine.GetMonitors()
	if len(mons) == 0 {
		t.Fatal("未偵測到 X11 顯示器")
	}
	frame, err := capEngine.CaptureFrame(0)
	if err != nil {
		t.Fatalf("X11 擷取影格失敗: %v", err)
	}
	if frame.Width <= 0 || frame.Height <= 0 || len(frame.Data) != frame.Width*frame.Height*4 {
		t.Fatalf("無效影格大小: %dx%d len=%d", frame.Width, frame.Height, len(frame.Data))
	}

	enc, err := encoder.NewH264Encoder(frame.Width, frame.Height, 30, 2000)
	if err != nil {
		t.Fatalf("H.264 編碼器建立失敗: %v", err)
	}
	defer enc.Close()

	nalu, key, err := enc.Encode(frame.Data)
	if err != nil {
		t.Fatalf("H.264 編碼失敗: %v", err)
	}
	if len(nalu) == 0 || !key {
		t.Fatalf("首幀應產出 IDR 關鍵幀: len=%d key=%v", len(nalu), key)
	}

	inCtrl, err := input.NewX11InputController()
	if err != nil {
		t.Fatalf("XTest 輸入控制器建立失敗: %v", err)
	}
	defer inCtrl.Close()

	if err := inCtrl.MoveMouseAbsolute(mons[0].X, mons[0].Y, mons[0].Width, mons[0].Height, 0.5, 0.5); err != nil {
		t.Fatalf("XTest 移動滑鼠失敗: %v", err)
	}

	t.Logf("X11=%s %dx%d -> H264=%s IDR=%d bytes, XTest=OK", capEngine.BackendName(), frame.Width, frame.Height, enc.BackendName(), len(nalu))
}
