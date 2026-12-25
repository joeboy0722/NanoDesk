//go:build linux && !android && cgo

package capture

/*
#cgo LDFLAGS: -ldl
#include "x11_linux.h"
*/
import "C"

import (
	"fmt"
	"sync"
	"time"
	"unsafe"
)

// X11Capturer 使用 X11 XShm（或 XGetImage 備援）擷取 Linux 桌面畫面。
type X11Capturer struct {
	mu       sync.Mutex
	ctx      unsafe.Pointer
	monitors []Monitor
	buf      []byte
	backend  string
}

func NewX11Capturer() *X11Capturer {
	return &X11Capturer{}
}

func (c *X11Capturer) Init() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx != nil {
		return nil
	}
	ctx := C.ND_X11CapCreate()
	if ctx == nil {
		return fmt.Errorf("無法開啟 X11 Display（請確認 DISPLAY 環境變數與 X11 權限）")
	}
	var raw [16]C.NDX11Monitor
	n := int(C.ND_X11CapGetMonitors(ctx, &raw[0], 16))
	if n <= 0 {
		C.ND_X11CapDestroy(ctx)
		return fmt.Errorf("未偵測到任何 X11 顯示器")
	}
	monitors := make([]Monitor, n)
	for i := 0; i < n; i++ {
		monitors[i] = Monitor{
			Index:     int(raw[i].index),
			Device:    C.GoString(&raw[i].device[0]),
			X:         int(raw[i].x),
			Y:         int(raw[i].y),
			Width:     int(raw[i].width),
			Height:    int(raw[i].height),
			Rotation:  int(raw[i].rotation),
			IsPrimary: raw[i].is_primary != 0,
		}
	}
	c.ctx = ctx
	c.monitors = monitors
	if C.ND_X11CapIsShm(ctx) != 0 {
		c.backend = "X11 XShm"
	} else {
		c.backend = "X11 XGetImage"
	}
	return nil
}

func (c *X11Capturer) BackendName() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.backend
}

func (c *X11Capturer) GetMonitors() []Monitor {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]Monitor, len(c.monitors))
	copy(out, c.monitors)
	return out
}

func (c *X11Capturer) CaptureFrame(monitorIdx int) (*Frame, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx == nil {
		return nil, fmt.Errorf("X11 擷取器未初始化")
	}
	if monitorIdx < 0 || monitorIdx >= len(c.monitors) {
		return nil, fmt.Errorf("無效的顯示器索引: %d", monitorIdx)
	}
	m := c.monitors[monitorIdx]
	need := m.Width * m.Height * 4
	if cap(c.buf) < need {
		c.buf = make([]byte, need)
	} else {
		c.buf = c.buf[:need]
	}
	var outW, outH C.int
	n := int(C.ND_X11CapCaptureFrame(c.ctx, C.int(monitorIdx), (*C.uint8_t)(unsafe.Pointer(&c.buf[0])), C.int(need), &outW, &outH))
	if n < 0 {
		return nil, fmt.Errorf("X11 畫面擷取失敗 (code=%d)", n)
	}
	data := make([]byte, n)
	copy(data, c.buf[:n])
	return &Frame{
		Width:     int(outW),
		Height:    int(outH),
		Data:      data,
		Pitch:     int(outW) * 4,
		Timestamp: time.Now().UnixMicro(),
	}, nil
}

func (c *X11Capturer) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx != nil {
		C.ND_X11CapDestroy(c.ctx)
		c.ctx = nil
	}
	c.buf = nil
	return nil
}
