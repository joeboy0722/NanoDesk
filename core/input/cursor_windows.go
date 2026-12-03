package input

import (
	"syscall"
	"unsafe"
)

var (
	cursorUser32      = syscall.NewLazyDLL("user32.dll")
	procGetCursorInfo = cursorUser32.NewProc("GetCursorInfo")
	procLoadCursorW   = cursorUser32.NewProc("LoadCursorW")
)

type cursorInfo struct {
	cbSize      uint32
	flags       uint32
	hCursor     uintptr
	ptScreenPos struct{ x, y int32 }
}

type standardCursor struct {
	id    uintptr
	shape string
}

var standardCursors = []standardCursor{
	{32512, "arrow"},
	{32513, "ibeam"},
	{32514, "wait"},
	{32515, "cross"},
	{32642, "sizenwse"},
	{32643, "sizenesw"},
	{32644, "sizewe"},
	{32645, "sizens"},
	{32646, "sizeall"},
	{32648, "no"},
	{32649, "hand"},
	{32650, "appstarting"},
	{32651, "help"},
}

var cursorHandles = func() map[uintptr]string {
	m := make(map[uintptr]string, len(standardCursors))
	for _, sc := range standardCursors {
		h, _, _ := procLoadCursorW.Call(0, sc.id)
		if h != 0 {
			m[h] = sc.shape
		}
	}
	return m
}()

// CurrentCursorShape 取得目前系統全域滑鼠游標的標準型態名稱。
func CurrentCursorShape() string {
	var ci cursorInfo
	ci.cbSize = uint32(unsafe.Sizeof(ci))
	ret, _, _ := procGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci)))
	if ret == 0 || ci.flags == 0 {
		return "arrow"
	}
	if shape, ok := cursorHandles[ci.hCursor]; ok {
		return shape
	}
	return "arrow"
}
