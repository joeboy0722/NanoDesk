package input

import (
	"fmt"
	"testing"
	"unsafe"
)

func TestExtendedKeyRoundTrip(t *testing.T) {
	for _, pair := range []struct {
		vk   int
		code string
	}{
		{0x87, "F24"}, {0x7c, "F13"}, {0x03, "Cancel"}, {0x0c, "Clear"}, {0x15, "KanaMode"},
		{0x1c, "Convert"}, {0x1d, "NonConvert"}, {0x6c, "NumpadSeparator"}, {0xe2, "IntlBackslash"},
		{0xa6, "BrowserBack"}, {0xac, "BrowserHome"}, {0xad, "AudioVolumeMute"}, {0xaf, "AudioVolumeUp"},
		{0xb0, "MediaTrackNext"}, {0xb3, "MediaPlayPause"}, {0xb4, "LaunchMail"}, {0xb7, "LaunchApp2"},
		{0xf6, "Attn"}, {0xfe, "OEMClear"},
	} {
		code := VKToCode(pair.vk, false, 0)
		vk, ok := CodeToVK(code)
		if code != pair.code || !ok || int(vk) != pair.vk {
			t.Fatalf("key %x roundtrip: %q -> %x", pair.vk, code, vk)
		}
	}
	for code, vk := range codeMap {
		if VKToCode(int(vk), code == "NumpadEnter", 0) != code {
			t.Fatalf("unreachable key mapping %s", code)
		}
	}
	for _, vk := range []int{-1, 0, 1, 5, 7, 0xe5, 0xe7, 0xff, 256} {
		if VKToCode(vk, false, 0) != "" {
			t.Fatalf("non-key/reserved VK %x captured", vk)
		}
	}
	for _, key := range []uint16{0x0d, 0x10d, 0x6f, 0x14, 0xb3} {
		for _, down := range []bool{true, false} {
			event := keyboardInput(key, down)
			ki := (*KEYBDINPUT)(unsafe.Pointer(&event.Ki[0]))
			wantExtended := key == 0x10d || key == 0x6f || key == 0xb3
			wantVK := key & 0xff
			if key == 0x6f {
				wantVK = 0
				if ki.WScan != 0x35 || ki.DwFlags&KEYEVENTF_SCANCODE == 0 {
					t.Fatal("keypad divide scan lost")
				}
			}
			if ki.WVk != wantVK || (ki.DwFlags&KEYEVENTF_EXTENDEDKEY != 0) != wantExtended || (ki.DwFlags&KEYEVENTF_KEYUP != 0) == down || ki.DwExtraInfo != InjectedInputTag {
				t.Fatalf("key %x down=%v: %+v", key, down, ki)
			}
		}
	}
}

func TestKeypadNavigationIdentity(t *testing.T) {
	for _, key := range []struct {
		vk, scan int
		code     string
	}{{0x23, 0x4f, "Numpad1"}, {0x0c, 0x4c, "Numpad5"}, {0x2e, 0x53, "NumpadDecimal"}} {
		if VKToCode(key.vk, false, key.scan) != key.code || VKToCode(key.vk, true, key.scan) == key.code {
			t.Fatal("keypad navigation confused with extended navigation")
		}
		vk, _ := CodeToVK(key.code)
		event := keyboardInput(vk, true)
		ki := (*KEYBDINPUT)(unsafe.Pointer(&event.Ki[0]))
		if ki.WVk != 0 || int(ki.WScan) != key.scan || ki.DwFlags&KEYEVENTF_SCANCODE == 0 {
			t.Fatal("keypad not injected as physical key")
		}
	}
}

func TestFiveButtonInputAndRelease(t *testing.T) {
	for button := 0; button < 5; button++ {
		t.Run(fmt.Sprint(button), func(t *testing.T) {
			press, ok := mouseButtonInput(button, true)
			release, okRelease := mouseButtonInput(button, false)
			if !ok || !okRelease {
				t.Fatal("supported button rejected")
			}
			p := (*MOUSEINPUT)(unsafe.Pointer(&press.Ki[0]))
			r := (*MOUSEINPUT)(unsafe.Pointer(&release.Ki[0]))
			if press.Type != INPUT_MOUSE || release.Type != INPUT_MOUSE || p.DwFlags == r.DwFlags || p.DwExtraInfo != InjectedInputTag || r.DwExtraInfo != InjectedInputTag {
				t.Fatal("invalid mouse input/release")
			}
			if button >= 3 && (p.DwFlags != MOUSEEVENTF_XDOWN || r.DwFlags != MOUSEEVENTF_XUP || p.MouseData != uint32(button-2) || r.MouseData != p.MouseData) {
				t.Fatal("side button lost identity or release")
			}
		})
	}
	for _, button := range []int{-1, 5, 99} {
		if _, ok := mouseButtonInput(button, true); ok {
			t.Fatal("invalid button accepted")
		}
	}
}

func TestModifierScanCodes(t *testing.T) {
	for _, tt := range []struct {
		code     string
		scan     uint16
		extended bool
	}{
		{"ShiftLeft", 0x2A, false}, {"ShiftRight", 0x36, false},
		{"ControlLeft", 0x1D, false}, {"ControlRight", 0x1D, true},
		{"AltLeft", 0x38, false}, {"AltRight", 0x38, true},
	} {
		vk, ok := CodeToVK(tt.code)
		if !ok {
			t.Fatal(tt.code)
		}
		for _, down := range []bool{true, false} {
			event := keyboardInput(vk, down)
			ki := (*KEYBDINPUT)(unsafe.Pointer(&event.Ki[0]))
			flags := uint32(KEYEVENTF_SCANCODE)
			if tt.extended {
				flags |= KEYEVENTF_EXTENDEDKEY
			}
			if !down {
				flags |= KEYEVENTF_KEYUP
			}
			if event.Type != INPUT_KEYBOARD || ki.WVk != 0 || ki.WScan != tt.scan || ki.DwFlags != flags {
				t.Errorf("%s down=%v: %+v, want scan=%x flags=%x", tt.code, down, ki, tt.scan, flags)
			}
		}
	}
}

func TestStandardShortcutsAllOrderings(t *testing.T) {
	for _, keys := range [][]uint16{{0x5b, 0x4c}, {0x4c, 0x5c}} {
		c := NewInputState()
		if c.BlockedStandardKey(keys[0], true) {
			t.Fatal("partial Win+L blocked")
		}
		c.TrackKey(keys[0], true)
		if !c.BlockedStandardKey(keys[1], true) || c.BlockedStandardKey(keys[1], false) {
			t.Fatal("Win+L restriction ordering/release incorrect")
		}
	}
	for _, keys := range [][]uint16{{0x11, 0x10, 0x1b}, {0x1b, 0x10, 0x11}, {0xa3, 0xa1, 0x1b}, {0x11, 0x12, 0x2e}, {0x2e, 0xa4, 0xa2}} {
		c := &InputController{pressedKeys: make(map[uint16]bool)}
		for i, key := range keys {
			blocked := c.BlockedStandardKey(key, true)
			if blocked != (i == 2) {
				t.Fatalf("keys %x at %d blocked=%v", keys, i, blocked)
			}
			if !blocked {
				c.pressedKeys[key] = true
			}
		}
		if c.BlockedStandardKey(keys[2], false) {
			t.Fatal("release blocked")
		}
	}
	c := &InputController{pressedKeys: map[uint16]bool{0x11: true}}
	if c.BlockedStandardKey(0x43, true) {
		t.Fatal("Ctrl+C blocked")
	}
}
