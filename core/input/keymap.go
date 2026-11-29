package input

import "fmt"

// CodeToVK 將 Web KeyboardEvent.code 映射至 Windows 虛擬鍵碼 (VK Code)
func CodeToVK(code string) (uint16, bool) {
	vk, exists := codeMap[code]
	return vk, exists
}

var codeMap = map[string]uint16{
	// 字母鍵 (A-Z)
	"KeyA": 0x41, "KeyB": 0x42, "KeyC": 0x43, "KeyD": 0x44,
	"KeyE": 0x45, "KeyF": 0x46, "KeyG": 0x47, "KeyH": 0x48,
	"KeyI": 0x49, "KeyJ": 0x4A, "KeyK": 0x4B, "KeyL": 0x4C,
	"KeyM": 0x4D, "KeyN": 0x4E, "KeyO": 0x4F, "KeyP": 0x50,
	"KeyQ": 0x51, "KeyR": 0x52, "KeyS": 0x53, "KeyT": 0x54,
	"KeyU": 0x55, "KeyV": 0x56, "KeyW": 0x57, "KeyX": 0x58,
	"KeyY": 0x59, "KeyZ": 0x5A,

	// 數字鍵 (0-9)
	"Digit0": 0x30, "Digit1": 0x31, "Digit2": 0x32, "Digit3": 0x33,
	"Digit4": 0x34, "Digit5": 0x35, "Digit6": 0x36, "Digit7": 0x37,
	"Digit8": 0x38, "Digit9": 0x39,

	// 功能鍵 (F1-F12)
	"F1": 0x70, "F2": 0x71, "F3": 0x72, "F4": 0x73,
	"F5": 0x74, "F6": 0x75, "F7": 0x76, "F8": 0x77,
	"F9": 0x78, "F10": 0x79, "F11": 0x7A, "F12": 0x7B,

	// 控制鍵
	"Enter":       0x0D, // VK_RETURN
	"Escape":      0x1B, // VK_ESCAPE
	"Backspace":   0x08, // VK_BACK
	"Tab":         0x09, // VK_TAB
	"Space":       0x20, // VK_SPACE
	"CapsLock":    0x14, // VK_CAPITAL
	"NumLock":     0x90, // VK_NUMLOCK
	"ScrollLock":  0x91, // VK_SCROLL
	"PrintScreen": 0x2C, // VK_SNAPSHOT
	"Pause":       0x13, // VK_PAUSE

	// 修飾鍵
	"ShiftLeft":    0xA0, // VK_LSHIFT
	"ShiftRight":   0xA1, // VK_RSHIFT
	"ControlLeft":  0xA2, // VK_LCONTROL
	"ControlRight": 0xA3, // VK_RCONTROL
	"AltLeft":      0xA4, // VK_LMENU
	"AltRight":     0xA5, // VK_RMENU
	"MetaLeft":     0x5B, // VK_LWIN
	"MetaRight":    0x5C, // VK_RWIN
	"ContextMenu":  0x5D, // VK_APPS

	// 導航與編輯鍵
	"Insert":     0x2D, // VK_INSERT
	"Delete":     0x2E, // VK_DELETE
	"Home":       0x24, // VK_HOME
	"End":        0x23, // VK_END
	"PageUp":     0x21, // VK_PRIOR
	"PageDown":   0x22, // VK_NEXT
	"ArrowLeft":  0x25, // VK_LEFT
	"ArrowUp":    0x26, // VK_UP
	"ArrowRight": 0x27, // VK_RIGHT
	"ArrowDown":  0x28, // VK_DOWN

	// 符號鍵
	"Minus":        0xBD, // VK_OEM_MINUS (-)
	"Equal":        0xBB, // VK_OEM_PLUS (=)
	"BracketLeft":  0xDB, // VK_OEM_4 ([)
	"BracketRight": 0xDD, // VK_OEM_6 (])
	"Backslash":    0xDC, // VK_OEM_5 (\)
	"Semicolon":    0xBA, // VK_OEM_1 (;)
	"Quote":        0xDE, // VK_OEM_7 (')
	"Backquote":    0xC0, // VK_OEM_3 (`)
	"Comma":        0xBC, // VK_OEM_COMMA (,)
	"Period":       0xBE, // VK_OEM_PERIOD (.)
	"Slash":        0xBF, // VK_OEM_2 (/)

	// 數字小鍵盤 (Numpad)
	"Numpad0": 0x60, "Numpad1": 0x61, "Numpad2": 0x62,
	"Numpad3": 0x63, "Numpad4": 0x64, "Numpad5": 0x65,
	"Numpad6": 0x66, "Numpad7": 0x67, "Numpad8": 0x68,
	"Numpad9":        0x69,
	"NumpadMultiply": 0x6A, // *
	"NumpadAdd":      0x6B, // +
	"NumpadSubtract": 0x6D, // -
	"NumpadDecimal":  0x6E, // .
	"NumpadDivide":   0x6F, // /
	"NumpadEnter":    0x0D, // Enter
}

func init() {
	for i := 13; i <= 24; i++ {
		codeMap[fmt.Sprintf("F%d", i)] = uint16(0x6f + i)
	}
	for code, vk := range map[string]uint16{
		"Cancel": 0x03, "Clear": 0x0c, "KanaMode": 0x15,
		"IMEOn": 0x16, "JunjaMode": 0x17, "FinalMode": 0x18, "Lang2": 0x19,
		"IMEOff": 0x1a, "Convert": 0x1c, "NonConvert": 0x1d, "Accept": 0x1e, "ModeChange": 0x1f,
		"Select": 0x29, "Print": 0x2a, "Execute": 0x2b, "Help": 0x2f, "Sleep": 0x5f,
		"NumpadSeparator": 0x6c,
		"OEMNumpadEqual":  0x92, "OEMFJMasshou": 0x93, "OEMFJTouroku": 0x94, "OEMFJLoya": 0x95, "OEMFJRoya": 0x96,
		"BrowserBack": 0xa6, "BrowserForward": 0xa7, "BrowserRefresh": 0xa8,
		"BrowserStop": 0xa9, "BrowserSearch": 0xaa, "BrowserFavorites": 0xab, "BrowserHome": 0xac,
		"AudioVolumeMute": 0xad, "AudioVolumeDown": 0xae, "AudioVolumeUp": 0xaf,
		"MediaTrackNext": 0xb0, "MediaTrackPrevious": 0xb1, "MediaStop": 0xb2, "MediaPlayPause": 0xb3,
		"LaunchMail": 0xb4, "MediaSelect": 0xb5, "LaunchApp1": 0xb6, "LaunchApp2": 0xb7,
		"OEMABNTC1": 0xc1, "OEMABNTC2": 0xc2, "OEM8": 0xdf, "OEMAX": 0xe1, "IntlBackslash": 0xe2,
		"ICOHelp": 0xe3, "ICO00": 0xe4, "ICOClear": 0xe6,
		"OEMReset": 0xe9, "OEMJump": 0xea, "OEMPA1": 0xeb, "OEMPA2": 0xec, "OEMPA3": 0xed,
		"OEMWSCtrl": 0xee, "OEMCUSel": 0xef, "OEMAttn": 0xf0, "OEMFinish": 0xf1,
		"OEMCopy": 0xf2, "OEMAuto": 0xf3, "OEMEnlw": 0xf4, "OEMBackTab": 0xf5,
		"Attn": 0xf6, "CrSel": 0xf7, "ExSel": 0xf8, "EraseEof": 0xf9,
		"Play": 0xfa, "ZoomToggle": 0xfb, "PA1": 0xfd, "OEMClear": 0xfe,
	} {
		codeMap[code] = vk
	}
	for code, vk := range codeMap {
		if code != "NumpadEnter" {
			vkCodes[vk] = code
		}
	}
}

var vkCodes = map[uint16]string{}

// VKToCode is shared by APP conversion and the native hook's capture filter.
// Unknown, reserved, packet and IME-process keys stay local instead of being swallowed.
func VKToCode(vk int, extended bool, scan int) string {
	// NumLock-off keypad events use navigation VKs but retain keypad scans.
	if !extended {
		for _, key := range []struct {
			vk, scan int
			code     string
		}{
			{0x2d, 0x52, "Numpad0"}, {0x23, 0x4f, "Numpad1"}, {0x28, 0x50, "Numpad2"},
			{0x22, 0x51, "Numpad3"}, {0x25, 0x4b, "Numpad4"}, {0x0c, 0x4c, "Numpad5"},
			{0x27, 0x4d, "Numpad6"}, {0x24, 0x47, "Numpad7"}, {0x26, 0x48, "Numpad8"},
			{0x21, 0x49, "Numpad9"}, {0x2e, 0x53, "NumpadDecimal"},
		} {
			if vk == key.vk && scan == key.scan {
				return key.code
			}
		}
	}
	switch vk {
	case 0x10:
		if scan == 0x36 {
			return "ShiftRight"
		}
		return "ShiftLeft"
	case 0x11:
		if extended {
			return "ControlRight"
		}
		return "ControlLeft"
	case 0x12:
		if extended {
			return "AltRight"
		}
		return "AltLeft"
	case 0x0d:
		if extended {
			return "NumpadEnter"
		}
		return "Enter"
	}
	if vk < 1 || vk > 254 {
		return ""
	}
	return vkCodes[uint16(vk)]
}
