// Package winstation binds dedicated, windowless OS threads to the active input
// desktop. It never switches the user's visible desktop or authenticates a user.
package winstation

import (
	"fmt"
	"strings"
	"syscall"
	"unsafe"
)

var user32 = syscall.NewLazyDLL("user32.dll")
var openInput = user32.NewProc("OpenInputDesktop")
var closeDesktop = user32.NewProc("CloseDesktop")
var setThread = user32.NewProc("SetThreadDesktop")
var objectInfo = user32.NewProc("GetUserObjectInformationW")

type Desktop struct {
	handle uintptr
	Name   string
}

func OpenInput() (*Desktop, error) {
	// Read objects, create windows/menus, hook control, write objects, enumerate,
	// and switch access are needed by capture/input. This does not call SwitchDesktop.
	h, _, err := openInput.Call(0, 0, 0x01ff)
	if h == 0 {
		return nil, fmt.Errorf("OpenInputDesktop: %w", err)
	}
	d := &Desktop{handle: h}
	var name [256]uint16
	var needed uint32
	ok, _, err := objectInfo.Call(h, 2, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)*2), uintptr(unsafe.Pointer(&needed)))
	if ok == 0 {
		d.Close()
		return nil, fmt.Errorf("desktop name: %w", err)
	}
	d.Name = syscall.UTF16ToString(name[:])
	if d.Name == "" {
		d.Close()
		return nil, fmt.Errorf("empty input desktop")
	}
	return d, nil
}
func (d *Desktop) Bind() error {
	ok, _, err := setThread.Call(d.handle)
	if ok == 0 {
		return fmt.Errorf("SetThreadDesktop: %w", err)
	}
	return nil
}
func (d *Desktop) Close() {
	if d != nil && d.handle != 0 {
		closeDesktop.Call(d.handle)
		d.handle = 0
	}
}
func (d *Desktop) Secure() bool { return d != nil && !strings.EqualFold(d.Name, "Default") }
