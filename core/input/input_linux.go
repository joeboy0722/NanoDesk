//go:build linux && !android && cgo

package input

/*
#cgo LDFLAGS: -ldl
#include "xtest_linux.h"
*/
import "C"

import (
	"fmt"
	"math"
	"sync"
	"unsafe"
)

// X11InputController 使用 XTest 擴充功能實作 Linux X11 遠端鍵鼠輸入。
type X11InputController struct {
	mu      sync.Mutex
	ctx     unsafe.Pointer
	pressed map[uint16]bool
}

func NewX11InputController() (*X11InputController, error) {
	ctx := C.ND_XTestCreate()
	if ctx == nil {
		return nil, fmt.Errorf("無法初始化 X11 XTest 輸入控制器（請確認 DISPLAY 與 libXtst）")
	}
	return &X11InputController{
		ctx:     ctx,
		pressed: make(map[uint16]bool),
	}, nil
}

func (c *X11InputController) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx != nil {
		C.ND_XTestDestroy(c.ctx)
		c.ctx = nil
	}
}

func (c *X11InputController) MoveMouseAbsolute(vx, vy, vw, vh int, rx, ry float64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx == nil {
		return fmt.Errorf("XTest 未初始化")
	}
	if rx < 0 {
		rx = 0
	} else if rx > 1 {
		rx = 1
	}
	if ry < 0 {
		ry = 0
	} else if ry > 1 {
		ry = 1
	}
	x := vx + int(math.Round(rx*float64(max(1, vw)-1)))
	y := vy + int(math.Round(ry*float64(max(1, vh)-1)))
	if rc := int(C.ND_XTestMoveAbsolute(c.ctx, C.int(x), C.int(y))); rc != 0 {
		return fmt.Errorf("XTest 移動滑鼠失敗: %d", rc)
	}
	return nil
}

func (c *X11InputController) MouseButton(button int, down bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx == nil {
		return fmt.Errorf("XTest 未初始化")
	}
	var xbtn int
	switch button {
	case 0:
		xbtn = 1 // Left
	case 1:
		xbtn = 2 // Middle
	case 2:
		xbtn = 3 // Right
	case 3:
		xbtn = 8 // Back
	case 4:
		xbtn = 9 // Forward
	default:
		return fmt.Errorf("不支援的滑鼠按鍵: %d", button)
	}
	d := 0
	if down {
		d = 1
	}
	if rc := int(C.ND_XTestMouseButton(c.ctx, C.int(xbtn), C.int(d))); rc != 0 {
		return fmt.Errorf("XTest 滑鼠按鍵失敗: %d", rc)
	}
	return nil
}

func (c *X11InputController) MouseWheel(dx, dy int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx == nil {
		return fmt.Errorf("XTest 未初始化")
	}
	click := func(btn, count int) {
		for i := 0; i < count; i++ {
			C.ND_XTestMouseButton(c.ctx, C.int(btn), 1)
			C.ND_XTestMouseButton(c.ctx, C.int(btn), 0)
		}
	}
	if dy != 0 {
		steps := max(1, int(math.Round(math.Abs(float64(dy))/120.0)))
		if dy > 0 {
			click(5, steps) // Scroll Down (DOM deltaY > 0)
		} else {
			click(4, steps) // Scroll Up (DOM deltaY < 0)
		}
	}
	if dx != 0 {
		steps := max(1, int(math.Round(math.Abs(float64(dx))/120.0)))
		if dx > 0 {
			click(7, steps) // Scroll Right
		} else {
			click(6, steps) // Scroll Left
		}
	}
	return nil
}

func (c *X11InputController) SendKey(vk uint16, down bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx == nil {
		return fmt.Errorf("XTest 未初始化")
	}
	ks := vkToX11KeySym(vk)
	if ks == 0 {
		return nil
	}
	d := 0
	if down {
		d = 1
		c.pressed[vk] = true
	} else {
		delete(c.pressed, vk)
	}
	C.ND_XTestKeySym(c.ctx, C.ulong(ks), C.int(d))
	return nil
}

func (c *X11InputController) TypeText(text string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx == nil {
		return fmt.Errorf("XTest 未初始化")
	}
	for _, r := range text {
		if r >= 0x20 && r <= 0x7e || r == '\n' || r == '\r' || r == '\t' {
			C.ND_XTestTypeASCII(c.ctx, C.uchar(byte(r)))
		}
	}
	return nil
}

func (c *X11InputController) ReleaseAllKeys() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx == nil {
		return
	}
	for vk := range c.pressed {
		if ks := vkToX11KeySym(vk); ks != 0 {
			C.ND_XTestKeySym(c.ctx, C.ulong(ks), 0)
		}
	}
	clear(c.pressed)
}

func (c *X11InputController) UpdateVirtualDesktopMetrics() {}

func (c *X11InputController) BlockedStandardKey(vk uint16, down bool) bool {
	return false
}

// vkToX11KeySym 將 Windows 虛擬鍵碼映射至 X11 KeySym。
func vkToX11KeySym(vk uint16) uint32 {
	if vk >= 0x41 && vk <= 0x5A {
		return uint32(0x0061 + (vk - 0x41)) // 'a'..'z'
	}
	if vk >= 0x30 && vk <= 0x39 {
		return uint32(0x0030 + (vk - 0x30)) // '0'..'9'
	}
	if vk >= 0x70 && vk <= 0x87 {
		return uint32(0xFFBE + (vk - 0x70)) // F1..F24
	}
	if vk >= 0x60 && vk <= 0x69 {
		return uint32(0xFFB0 + (vk - 0x60)) // KP_0..KP_9
	}
	if sym, ok := vkX11Map[vk]; ok {
		return sym
	}
	return 0
}

var vkX11Map = map[uint16]uint32{
	0x08: 0xFF08, // BackSpace
	0x09: 0xFF09, // Tab
	0x0D: 0xFF0D, // Return
	0x13: 0xFF13, // Pause
	0x14: 0xFFE5, // Caps_Lock
	0x1B: 0xFF1B, // Escape
	0x20: 0x0020, // space
	0x21: 0xFF55, // Prior (Page_Up)
	0x22: 0xFF56, // Next (Page_Down)
	0x23: 0xFF57, // End
	0x24: 0xFF50, // Home
	0x25: 0xFF51, // Left
	0x26: 0xFF52, // Up
	0x27: 0xFF53, // Right
	0x28: 0xFF54, // Down
	0x2C: 0xFF61, // Print
	0x2D: 0xFF63, // Insert
	0x2E: 0xFFFF, // Delete
	0x5B: 0xFFEB, // Super_L
	0x5C: 0xFFEC, // Super_R
	0x5D: 0xFF67, // Menu
	0x6A: 0xFFAA, // KP_Multiply
	0x6B: 0xFFAB, // KP_Add
	0x6D: 0xFFAD, // KP_Subtract
	0x6E: 0xFFAE, // KP_Decimal
	0x6F: 0xFFAF, // KP_Divide
	0x90: 0xFF7F, // Num_Lock
	0x91: 0xFF14, // Scroll_Lock
	0xA0: 0xFFE1, // Shift_L
	0xA1: 0xFFE2, // Shift_R
	0xA2: 0xFFE3, // Control_L
	0xA3: 0xFFE4, // Control_R
	0xA4: 0xFFE9, // Alt_L
	0xA5: 0xFFEA, // Alt_R
	0xBA: 0x003B, // semicolon
	0xBB: 0x003D, // equal
	0xBC: 0x002C, // comma
	0xBD: 0x002D, // minus
	0xBE: 0x002E, // period
	0xBF: 0x002F, // slash
	0xC0: 0x0060, // grave
	0xDB: 0x005B, // bracketleft
	0xDC: 0x005C, // backslash
	0xDD: 0x005D, // bracketright
	0xDE: 0x0027, // apostrophe
}
