//go:build windows

package input

import (
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	modUser32               = syscall.NewLazyDLL("user32.dll")
	procSendInput           = modUser32.NewProc("SendInput")
	procGetSystemMetrics    = modUser32.NewProc("GetSystemMetrics")
	procForegroundWindow    = modUser32.NewProc("GetForegroundWindow")
	procSendMessageTimeout  = modUser32.NewProc("SendMessageTimeoutW")
	procWindowThreadProcess = modUser32.NewProc("GetWindowThreadProcessId")
	procGetClassName        = modUser32.NewProc("GetClassNameW")
	procLockWorkStation     = modUser32.NewProc("LockWorkStation")
)

const (
	// Distinguish our own injected events from user macros in the APP hook.
	InjectedInputTag = 0x4e444b59
	// 系統指標 (用於取得多螢幕虛擬桌面範圍)
	SM_XVIRTUALSCREEN  = 76
	SM_YVIRTUALSCREEN  = 77
	SM_CXVIRTUALSCREEN = 78
	SM_CYVIRTUALSCREEN = 79

	// SendInput 類型
	INPUT_MOUSE    = 0
	INPUT_KEYBOARD = 1

	// 滑鼠標記
	MOUSEEVENTF_MOVE        = 0x0001
	MOUSEEVENTF_LEFTDOWN    = 0x0002
	MOUSEEVENTF_LEFTUP      = 0x0004
	MOUSEEVENTF_RIGHTDOWN   = 0x0008
	MOUSEEVENTF_RIGHTUP     = 0x0010
	MOUSEEVENTF_MIDDLEDOWN  = 0x0020
	MOUSEEVENTF_MIDDLEUP    = 0x0040
	MOUSEEVENTF_XDOWN       = 0x0080
	MOUSEEVENTF_XUP         = 0x0100
	MOUSEEVENTF_WHEEL       = 0x0800
	MOUSEEVENTF_HWHEEL      = 0x1000
	MOUSEEVENTF_VIRTUALDESK = 0x4000
	MOUSEEVENTF_ABSOLUTE    = 0x8000

	// 鍵盤標記
	KEYEVENTF_EXTENDEDKEY = 0x0001
	KEYEVENTF_KEYUP       = 0x0002
	KEYEVENTF_UNICODE     = 0x0004
	KEYEVENTF_SCANCODE    = 0x0008
)

func ValidAppCommand(command int) bool { return command >= 1 && command <= 54 }

func (c *InputController) LockDesktop() error {
	if globalOverride.IsOverridden() {
		return nil
	}
	ok, _, err := procLockWorkStation.Call()
	if ok == 0 {
		return fmt.Errorf("遠端鎖定失敗：%v", err)
	}
	return nil
}

// Preserve HID commands with no virtual-key equivalent on the bound desktop.
func (c *InputController) SendAppCommand(command int) error {
	if !ValidAppCommand(command) {
		return fmt.Errorf("unsupported application command")
	}
	if globalOverride.IsOverridden() {
		return nil
	}
	window, _, _ := procForegroundWindow.Call()
	if window == 0 {
		return fmt.Errorf("遠端目前沒有可接收功能鍵的前景視窗")
	}
	var process uint32
	procWindowThreadProcess.Call(window, uintptr(unsafe.Pointer(&process)))
	var class [128]uint16
	procGetClassName.Call(window, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)))
	className := syscall.UTF16ToString(class[:])
	// The broker is a different process from the APP, so PID alone cannot
	// prevent an application command from echoing through another viewer.
	if process == uint32(os.Getpid()) || className == "NDMain" || className == "NDDetached" {
		return fmt.Errorf("請先將遠端焦點切換至要操作的應用程式")
	}
	var result uintptr
	ok, _, err := procSendMessageTimeout.Call(window, 0x0319, window, uintptr(command)<<16, 0x22, 1000, uintptr(unsafe.Pointer(&result)))
	if ok == 0 {
		return fmt.Errorf("遠端功能鍵傳送失敗：%v", err)
	}
	return nil
}

// Win32 MOUSEINPUT 結構
type MOUSEINPUT struct {
	Dx          int32
	Dy          int32
	MouseData   uint32
	DwFlags     uint32
	Time        uint32
	DwExtraInfo uintptr
}

// Win32 KEYBDINPUT 結構
type KEYBDINPUT struct {
	WVk         uint16
	WScan       uint16
	DwFlags     uint32
	Time        uint32
	DwExtraInfo uintptr
}

// Win32 INPUT 聯合結構 (x64 佔 40 位元組)
type INPUT struct {
	Type uint32
	_    [4]byte // x64 對齊填充
	Ki   [32]byte
}

// InputController 提供跨螢幕絕對座標映射與 Win32 輸入注入
type InputController struct {
	mu             sync.Mutex
	vLeft          int
	vTop           int
	vWidth         int
	vHeight        int
	pressedKeys    map[uint16]bool
	pressedButtons map[int]bool
}

// NewInputController 建立輸入控制器
func NewInputController() *InputController {
	c := NewBoundInputController()
	go func() {
		ticker := time.NewTicker(25 * time.Millisecond)
		defer ticker.Stop()
		var last int64
		for range ticker.C {
			now := atomic.LoadInt64(&globalOverride.lastPhysicalNano)
			if now != last {
				last = now
				c.ReleaseAllKeys()
			}
		}
	}()
	return c
}

// NewBoundInputController leaves release scheduling to its dedicated desktop
// thread, so secure-desktop key releases never run on an unrelated Go thread.
func NewBoundInputController() *InputController {
	c := NewInputState()
	c.UpdateVirtualDesktopMetrics()
	globalOverride.StartMonitoring()
	return c
}
func NewInputState() *InputController {
	return &InputController{pressedKeys: make(map[uint16]bool), pressedButtons: make(map[int]bool)}
}
func (c *InputController) TrackKey(vk uint16, down bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if down {
		c.pressedKeys[vk] = true
	} else {
		delete(c.pressedKeys, vk)
	}
}
func (c *InputController) ForgetKeys() {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.pressedKeys)
	clear(c.pressedButtons)
}

// UpdateVirtualDesktopMetrics 取得整個 Windows 虛擬桌面 (跨所有多螢幕) 的絕對邊界
func (c *InputController) UpdateVirtualDesktopMetrics() {
	c.mu.Lock()
	defer c.mu.Unlock()

	ret, _, _ := procGetSystemMetrics.Call(uintptr(SM_XVIRTUALSCREEN))
	c.vLeft = int(int32(ret))
	ret, _, _ = procGetSystemMetrics.Call(uintptr(SM_YVIRTUALSCREEN))
	c.vTop = int(int32(ret))
	ret, _, _ = procGetSystemMetrics.Call(uintptr(SM_CXVIRTUALSCREEN))
	c.vWidth = int(int32(ret))
	ret, _, _ = procGetSystemMetrics.Call(uintptr(SM_CYVIRTUALSCREEN))
	c.vHeight = int(int32(ret))

	// 若無法取得多螢幕指標，回退至單螢幕 0 (SM_CXSCREEN = 0, SM_CYSCREEN = 1)
	if c.vWidth <= 0 || c.vHeight <= 0 {
		rW, _, _ := procGetSystemMetrics.Call(0)
		rH, _, _ := procGetSystemMetrics.Call(1)
		c.vLeft = 0
		c.vTop = 0
		c.vWidth = int(int32(rW))
		c.vHeight = int(int32(rH))
	}
}

// sendInputs 底層 Win32 SendInput 呼叫
func (c *InputController) sendInputs(inputs []INPUT) error {
	if len(inputs) == 0 {
		return nil
	}
	n := uint32(len(inputs))
	cbSize := int32(unsafe.Sizeof(inputs[0]))
	ret, _, err := procSendInput.Call(
		uintptr(n),
		uintptr(unsafe.Pointer(&inputs[0])),
		uintptr(cbSize),
	)
	if ret != uintptr(n) {
		return fmt.Errorf("SendInput 失敗 (成功: %d/%d, err: %v)", ret, n, err)
	}
	return nil
}

// MoveMouseAbsolute 依據特定螢幕的範圍，將前端 0.0~1.0 相對座標精準映射至虛擬桌面全域絕對座標
func (c *InputController) MoveMouseAbsolute(monX, monY, monW, monH int, normX, normY float64) error {
	if globalOverride.IsOverridden() {
		return nil // 被控端實體人類操作中，立即壓制遠端指令！
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	// 1. 計算該螢幕上的像素實體座標
	normX = max(0, min(1, normX))
	normY = max(0, min(1, normY))
	targetPixelX := float64(monX) + (normX * float64(monW-1))
	targetPixelY := float64(monY) + (normY * float64(monH-1))

	// 2. 映射至 Windows 虛擬桌面標準絕對空間 (0 ~ 65535)
	// 公式: (Pixel - VirtualLeft) * 65536 / VirtualWidth
	if c.vWidth <= 0 || c.vHeight <= 0 {
		c.vWidth = 1920
		c.vHeight = 1080
	}
	normX65535 := int32(((targetPixelX - float64(c.vLeft)) * 65536.0) / float64(c.vWidth))
	normY65535 := int32(((targetPixelY - float64(c.vTop)) * 65536.0) / float64(c.vHeight))

	var input INPUT
	input.Type = INPUT_MOUSE
	mi := (*MOUSEINPUT)(unsafe.Pointer(&input.Ki[0]))
	mi.DwExtraInfo = InjectedInputTag
	mi.Dx = normX65535
	mi.Dy = normY65535
	mi.DwFlags = MOUSEEVENTF_MOVE | MOUSEEVENTF_ABSOLUTE | MOUSEEVENTF_VIRTUALDESK

	return c.sendInputs([]INPUT{input})
}

func mouseButtonInput(button int, down bool) (INPUT, bool) {
	var event INPUT
	event.Type = INPUT_MOUSE
	mi := (*MOUSEINPUT)(unsafe.Pointer(&event.Ki[0]))
	mi.DwExtraInfo = InjectedInputTag
	switch button {
	case 0:
		mi.DwFlags = MOUSEEVENTF_LEFTUP
		if down {
			mi.DwFlags = MOUSEEVENTF_LEFTDOWN
		}
	case 1:
		mi.DwFlags = MOUSEEVENTF_MIDDLEUP
		if down {
			mi.DwFlags = MOUSEEVENTF_MIDDLEDOWN
		}
	case 2:
		mi.DwFlags = MOUSEEVENTF_RIGHTUP
		if down {
			mi.DwFlags = MOUSEEVENTF_RIGHTDOWN
		}
	case 3, 4:
		mi.DwFlags = MOUSEEVENTF_XUP
		if down {
			mi.DwFlags = MOUSEEVENTF_XDOWN
		}
		mi.MouseData = uint32(button - 2)
	default:
		return INPUT{}, false
	}
	return event, true
}

// MouseButton: 0=left, 1=middle, 2=right, 3=X1/back, 4=X2/forward.
func (c *InputController) MouseButton(button int, isDown bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if isDown && globalOverride.IsOverridden() {
		return nil
	}

	event, ok := mouseButtonInput(button, isDown)
	if !ok {
		return nil
	}

	if err := c.sendInputs([]INPUT{event}); err != nil {
		return err
	}
	if isDown {
		c.pressedButtons[button] = true
	} else {
		delete(c.pressedButtons, button)
	}
	return nil
}

// MouseWheel 觸發滑鼠垂直與水平滾輪
func (c *InputController) MouseWheel(deltaX, deltaY int) error {
	if globalOverride.IsOverridden() {
		return nil
	}

	var inputs []INPUT

	// 垂直滾輪
	if deltaY != 0 {
		var input INPUT
		input.Type = INPUT_MOUSE
		mi := (*MOUSEINPUT)(unsafe.Pointer(&input.Ki[0]))
		mi.DwFlags = MOUSEEVENTF_WHEEL
		mi.DwExtraInfo = InjectedInputTag
		// 瀏覽器 deltaY > 0 為向下滾動，Windows 中負值為向下
		mi.MouseData = uint32(int32(-deltaY))
		inputs = append(inputs, input)
	}

	// 水平滾輪
	if deltaX != 0 {
		var input INPUT
		input.Type = INPUT_MOUSE
		mi := (*MOUSEINPUT)(unsafe.Pointer(&input.Ki[0]))
		mi.DwFlags = MOUSEEVENTF_HWHEEL
		mi.DwExtraInfo = InjectedInputTag
		mi.MouseData = uint32(int32(deltaX))
		inputs = append(inputs, input)
	}

	return c.sendInputs(inputs)
}

// SendKey 注入鍵盤虛擬鍵 (VK Code)
func (c *InputController) SendKey(vk uint16, isDown bool) error {
	return c.SendKeyExtended(vk, isDown, false)
}

func (c *InputController) SendKeyCode(code string, down bool) error {
	vk, ok := CodeToVK(code)
	if !ok {
		return fmt.Errorf("unsupported key code %q", code)
	}
	return c.SendKeyExtended(vk, down, code == "NumpadEnter")
}

// Extended is needed to distinguish the keypad Enter from the main Enter.
func (c *InputController) SendKeyExtended(vk uint16, isDown, extended bool) error {
	if isDown && globalOverride.IsOverridden() {
		return nil
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if vk == 0x0d && extended {
		vk |= 0x100
	}
	event := keyboardInput(vk, isDown)
	if err := c.sendInputs([]INPUT{event}); err != nil {
		return err
	}
	if isDown {
		c.pressedKeys[vk] = true
	} else {
		delete(c.pressedKeys, vk)
	}
	return nil
}

// IMEs need the physical modifier identity, including left/right scan codes.
// Use the same representation on release and disconnect to avoid stuck modifiers.
func keyboardInput(vk uint16, down bool) INPUT {
	var event INPUT
	event.Type = INPUT_KEYBOARD
	ki := (*KEYBDINPUT)(unsafe.Pointer(&event.Ki[0]))
	ki.DwExtraInfo = InjectedInputTag
	if vk == 0x10d {
		vk = 0x0d
		ki.DwFlags |= KEYEVENTF_EXTENDEDKEY
	}
	ki.WVk = vk
	switch vk {
	case 0x60, 0x61, 0x62, 0x63, 0x64, 0x65, 0x66, 0x67, 0x68, 0x69:
		ki.WScan = [...]uint16{0x52, 0x4f, 0x50, 0x51, 0x4b, 0x4c, 0x4d, 0x47, 0x48, 0x49}[vk-0x60]
	case 0x6a:
		ki.WScan = 0x37
	case 0x6b:
		ki.WScan = 0x4e
	case 0x6d:
		ki.WScan = 0x4a
	case 0x6e:
		ki.WScan = 0x53
	case 0x6f:
		ki.WScan = 0x35
	case 0x10, 0xA0:
		ki.WScan = 0x2A
	case 0xA1:
		ki.WScan = 0x36
	case 0x11, 0xA2, 0xA3:
		ki.WScan = 0x1D
	case 0x12, 0xA4, 0xA5:
		ki.WScan = 0x38
	}
	if ki.WScan != 0 {
		ki.WVk = 0
		ki.DwFlags |= KEYEVENTF_SCANCODE
	}
	if isExtendedKey(vk) {
		ki.DwFlags |= KEYEVENTF_EXTENDEDKEY
	}
	if !down {
		ki.DwFlags |= KEYEVENTF_KEYUP
	}
	return event
}

// TypeText 直接以 Win32 Unicode 事件注入文字 (支援中文字、特殊符號，不受遠端輸入法狀態干擾)
func (c *InputController) TypeText(text string) error {
	if globalOverride.IsOverridden() {
		return nil
	}
	utf16, err := syscall.UTF16FromString(text)
	if err != nil {
		return err
	}

	var inputs []INPUT
	for _, ch := range utf16 {
		if ch == 0 {
			continue
		}
		// 按鍵按下
		var inDown INPUT
		inDown.Type = INPUT_KEYBOARD
		kiDown := (*KEYBDINPUT)(unsafe.Pointer(&inDown.Ki[0]))
		kiDown.DwExtraInfo = InjectedInputTag
		kiDown.WScan = ch
		kiDown.DwFlags = KEYEVENTF_UNICODE
		inputs = append(inputs, inDown)

		// 按鍵釋放
		var inUp INPUT
		inUp.Type = INPUT_KEYBOARD
		kiUp := (*KEYBDINPUT)(unsafe.Pointer(&inUp.Ki[0]))
		kiUp.DwExtraInfo = InjectedInputTag
		kiUp.WScan = ch
		kiUp.DwFlags = KEYEVENTF_UNICODE | KEYEVENTF_KEYUP
		inputs = append(inputs, inUp)
	}

	return c.sendInputs(inputs)
}

// ReleaseAllKeys 釋放所有目前處於按下狀態的按鍵 (防止失焦時 Alt/Ctrl 粘滯卡鍵)
func (c *InputController) ReleaseAllKeys() {
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(c.pressedKeys) == 0 && len(c.pressedButtons) == 0 {
		return
	}

	var inputs []INPUT
	for vk := range c.pressedKeys {
		inputs = append(inputs, keyboardInput(vk, false))
	}

	for button := range c.pressedButtons {
		if event, ok := mouseButtonInput(button, false); ok {
			inputs = append(inputs, event)
		}
	}
	c.pressedButtons = make(map[int]bool)
	c.pressedKeys = make(map[uint16]bool)
	if len(inputs) > 0 {
		n := uint32(len(inputs))
		cbSize := int32(unsafe.Sizeof(inputs[0]))
		procSendInput.Call(uintptr(n), uintptr(unsafe.Pointer(&inputs[0])), uintptr(cbSize))
	}
}

// 判斷是否為 Windows 擴展鍵 (Extended Key)
func isExtendedKey(vk uint16) bool {
	switch vk {
	case 0xA3, 0xA5, // right Ctrl/Alt
		0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x2D, 0x2E,
		0x5B, 0x5C, 0x5D, 0x2c, 0x6f, 0x90, 0x03,
		0xa6, 0xa7, 0xa8, 0xa9, 0xaa, 0xab, 0xac,
		0xad, 0xae, 0xaf, 0xb0, 0xb1, 0xb2, 0xb3, 0xb4, 0xb5, 0xb6, 0xb7:
		return true
	default:
		return false
	}
}

// Check every ordering of the restricted combinations, including modifier-last input.
func (c *InputController) BlockedStandardKey(vk uint16, down bool) bool {
	if !down {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	pressed := func(keys ...uint16) bool {
		for _, k := range keys {
			if k == vk || c.pressedKeys[k] {
				return true
			}
		}
		return false
	}
	ctrl := pressed(0x11, 0xa2, 0xa3)
	shift := pressed(0x10, 0xa0, 0xa1)
	alt := pressed(0x12, 0xa4, 0xa5)
	win := pressed(0x5b, 0x5c)
	return (ctrl && shift && pressed(0x1b)) || (ctrl && alt && pressed(0x2e)) || (win && pressed(0x4c))
}
