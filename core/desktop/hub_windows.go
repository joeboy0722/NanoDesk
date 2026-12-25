//go:build windows

package desktop

import (
	"fmt"
	"kvm/core/capture"
	"kvm/core/input"
)

func newStreamHub() (*StreamHub, error) {
	// 優先採用 DXGI GPU 高速擷取引擎，失敗則回退 GDI
	var capEngine capture.Capturer = capture.NewDXGICapturer()
	engineName := "DXGI (GPU 顯存直取)"
	if err := capEngine.Init(); err != nil {
		fmt.Printf("⚠️ DXGI 不可用 (%v)，切換為 GDI 備援引擎...\n", err)
		capEngine = capture.NewGDICapturer()
		engineName = "GDI (桌面合成備援)"
		if err := capEngine.Init(); err != nil {
			return nil, fmt.Errorf("所有擷取引擎皆初始化失敗: %v", err)
		}
	}

	monitors := capEngine.GetMonitors()
	if len(monitors) == 0 {
		capEngine.Close()
		return nil, fmt.Errorf("未偵測到任何活動顯示器")
	}

	fmt.Printf("✅ 畫面擷取引擎就緒: 【%s】\n", engineName)

	inputCtrl := input.NewInputController()

	hub := &StreamHub{
		done:    make(chan struct{}),
		clients: make(map[*Client]bool),

		capEngine:      capEngine,
		monitors:       monitors,
		currentMonitor: primaryMonitor(monitors),
		requestKeyNext: true,
		inputCtrl:      inputCtrl,
	}

	// Initialize at the primary monitor's resolution and available video budget.
	if err := hub.initEncoderForCurrentMonitor(); err != nil {
		capEngine.Close()
		return nil, fmt.Errorf("初始化 H.264 編碼器失敗: %v", err)
	}

	return hub, nil
}

func newDefaultCapturer() (capture.Capturer, error) {
	var next capture.Capturer = capture.NewDXGICapturer()
	if err := next.Init(); err != nil {
		next.Close()
		next = capture.NewGDICapturer()
		if err = next.Init(); err != nil {
			next.Close()
			return nil, err
		}
	}
	return next, nil
}
