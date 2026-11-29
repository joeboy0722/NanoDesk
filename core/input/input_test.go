package input

import (
	"testing"
	"unsafe"
)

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
