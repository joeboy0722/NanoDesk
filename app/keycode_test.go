package main

import "testing"

func TestHookModifierCodes(t *testing.T) {
	for _, tt := range []struct {
		vk, scan int
		extended bool
		want     string
	}{
		{0xA0, 0x2A, false, "ShiftLeft"},
		{0xA1, 0x36, false, "ShiftRight"},
		{0xA2, 0x1D, false, "ControlLeft"},
		{0xA3, 0x1D, true, "ControlRight"},
		{0xA4, 0x38, false, "AltLeft"},
		{0xA5, 0x38, true, "AltRight"},
		{16, 0x2A, false, "ShiftLeft"},
		{16, 0x36, false, "ShiftRight"},
		{17, 0x1D, true, "ControlRight"},
		{18, 0x38, true, "AltRight"},
	} {
		if got := keyCode(tt.vk, tt.extended, tt.scan); got != tt.want {
			t.Errorf("vk=%x scan=%x extended=%v: %q, want %q", tt.vk, tt.scan, tt.extended, got, tt.want)
		}
	}
}
