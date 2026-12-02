package native

import (
	"fmt"
	"os"
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"kvm/core/identity"
	"kvm/core/input"
)

func TestWorkspaceWindows(t *testing.T) {
	if os.Getenv("NANODESK_TEST_WORKSPACE_GUI") != "1" {
		t.Skip("requires a Windows desktop; set NANODESK_TEST_WORKSPACE_GUI=1")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	user := syscall.NewLazyDLL("user32.dll")
	call := func(name string, args ...uintptr) uintptr {
		value, _, _ := user.NewProc(name).Call(args...)
		return value
	}
	classWindow := func(parent uintptr, class string) uintptr {
		name, _ := syscall.UTF16PtrFromString(class)
		for after := uintptr(0); ; {
			window := call("FindWindowExW", parent, after, uintptr(unsafe.Pointer(name)), 0)
			if window == 0 {
				return 0
			}
			var process uint32
			call("GetWindowThreadProcessId", window, uintptr(unsafe.Pointer(&process)))
			if process == uint32(os.Getpid()) {
				return window
			}
			after = window
		}
	}
	message := func(window, msg, w, l uintptr) uintptr {
		return call("SendMessageW", window, msg, w, l)
	}
	checkCount := func(window, expected uintptr) {
		t.Helper()
		if got := message(window, 0x1304, 0, 0); got != expected {
			t.Fatalf("tab count = %d, want %d", got, expected)
		}
	}
	type rect struct{ left, top, right, bottom int32 }
	tabPoint := func(bar, index uintptr) (int32, int32) {
		t.Helper()
		var r rect
		if message(bar, 0x130a, index, uintptr(unsafe.Pointer(&r))) == 0 {
			t.Fatalf("tab %d has no rectangle", index)
		}
		return (r.left + r.right) / 2, (r.top + r.bottom) / 2
	}
	mousePoint := func(x, y int32) uintptr {
		return uintptr(uint16(x)) | uintptr(uint16(y))<<16
	}

	if !Init() {
		t.Fatal("could not start Win32 UI")
	}
	main := classWindow(0, "NDMain")
	testTray(1)
	pane := classWindow(main, "NDSettings")
	if pane == 0 {
		t.Fatal("missing settings pane")
	}
	DesktopService(false, false, false, false, "")
	for _, id := range []uintptr{1301, 1302, 1303} {
		button := call("GetDlgItem", pane, id)
		if button == 0 {
			t.Fatal("missing desktop service settings")
		}
		want := id == 1301
		if (call("IsWindowEnabled", button) != 0) != want {
			t.Fatal("incorrect uninstalled service controls")
		}
	}
	DesktopService(true, true, true, true, "")
	if message(call("GetDlgItem", pane, 1303), 0xF0, 0, 0) != 1 || call("IsWindowEnabled", call("GetDlgItem", pane, 1301)) != 0 {
		t.Fatal("service busy/startup state not reflected")
	}
	// A running desktop service must not imply an enabled APP logon task.
	DesktopService(true, true, false, false, "")
	if message(call("GetDlgItem", pane, 1303), 0xF0, 0, 0) != 0 || call("IsWindowEnabled", call("GetDlgItem", pane, 1303)) == 0 {
		t.Fatal("running service incorrectly checks or disables APP startup")
	}
	DesktopService(true, true, true, false, "")
	if message(call("GetDlgItem", pane, 1303), 0xF0, 0, 0) != 1 {
		t.Fatal("enabled APP logon task not checked")
	}
	DesktopService(false, false, false, false, "")
	for _, locked := range []bool{true, false} {
		Settings(identity.Settings{Server: "https://example.test", ServerLocked: locked, UploadGiB: 1})
		for _, id := range []uintptr{1201, 1202, 1210} {
			control := call("GetDlgItem", pane, id)
			if control == 0 || (call("IsWindowEnabled", control) != 0) == locked {
				t.Fatalf("connection control %d lock=%v", id, locked)
			}
		}
		if call("IsWindowEnabled", call("GetDlgItem", pane, 1209)) == 0 {
			t.Fatal("connection mode must remain editable")
		}
	}
	defer func() {
		for _, sid := range []string{"local", "first", "second", "third"} {
			Close(sid)
		}
		InboundBegin()
		InboundEnd()
		if call("IsWindow", main) != 0 {
			call("DestroyWindow", main)
		}
		testTray(0)
	}()
	if testTray(3)&5 != 5 || testTray(8) != 1 {
		t.Fatal("tray registration or Open/Exit menu missing")
	}
	message(main, 0x10, 0, 0)
	if call("IsWindowVisible", main) != 0 || testTray(3)&(2|8|16) != (2|8|16) {
		t.Fatal("main X did not hide a running APP")
	}
	message(main, 0x8000+91, 0, 0x203|1<<16) // version-4 double-click callback
	if call("IsWindowVisible", main) == 0 {
		t.Fatal("tray double-click did not restore the APP")
	}
	message(main, 0x10, 0, 0)
	adds := testTray(4)
	message(main, uintptr(testTray(7)), 0, 0) // Explorer recreation notification
	if testTray(4) != adds+1 || testTray(3)&3 != 3 {
		t.Fatal("tray icon did not recover while hidden")
	}
	message(main, 0x111, 0x5100, 0)
	if call("IsWindowVisible", main) == 0 {
		t.Fatal("tray Open command did not restore the APP")
	}
	MainText(1, "tray-regression-online")
	testTray(2)
	message(main, 0x10, 0, 0)
	if call("IsWindowVisible", main) == 0 || call("IsIconic", main) == 0 || testTray(3)&(64|128) != (64|128) {
		t.Fatal("failed tray registration did not minimize to a reachable taskbar button")
	}
	testTray(9) // Explorer becomes ready without resetting pending hide state.
	message(main, 0x113, 0x4e44, 0)
	if call("IsWindowVisible", main) != 0 || testTray(3)&(1|2|64|128) != (1|2) {
		t.Fatal("successful tray retry did not finish hiding")
	}
	statusLabel, _ := syscall.UTF16PtrFromString("tray-regression-online")
	if call("FindWindowExW", main, 0, 0, uintptr(unsafe.Pointer(statusLabel))) == 0 {
		t.Fatal("tray recovery left the unavailable notice visible")
	}
	message(main, 0x111, 0x5100, 0)
	testTray(2)
	MainText(5, "") // The startup path must use the same recoverable fallback.
	if call("IsIconic", main) == 0 {
		t.Fatal("autostart tray failure kept a full window open")
	}
	MainText(1, "tray-regression-new-status")
	call("ShowWindow", main, 9) // A user explicitly restores the taskbar window.
	if testTray(3)&(2|64|128) != 0 {
		t.Fatal("manual restore did not cancel pending automatic hide")
	}
	testTray(9)
	message(main, 0x113, 0x4e44, 0)
	if call("IsWindowVisible", main) == 0 || call("IsIconic", main) != 0 {
		t.Fatal("tray retry hid a manually restored window")
	}
	newStatus, _ := syscall.UTF16PtrFromString("tray-regression-new-status")
	if call("FindWindowExW", main, 0, 0, uintptr(unsafe.Pointer(newStatus))) == 0 {
		t.Fatal("tray recovery overwrote a newer connection status")
	}
	testTray(11)
	if testTray(3)&1 == 0 {
		t.Fatal("existing shell icon could not recover through modify")
	}
	message(main, 0x10, 0, 0)
	testTray(10)
	message(main, uintptr(testTray(7)), 0, 0)
	if call("IsWindowVisible", main) == 0 || call("IsIconic", main) == 0 {
		t.Fatal("Explorer restart stranded the hidden APP")
	}
	testTray(9)
	message(main, 0x113, 0x4e44, 0)
	if call("IsWindowVisible", main) != 0 {
		t.Fatal("Explorer restart retry did not restore hidden state")
	}
	message(main, 0x111, 0x5100, 0)
	testTray(1)
	bar := classWindow(main, "SysTabControl32")
	checkCount(bar, 1)
	History([]identity.SavedComputer{{ID: "1234567890", Name: "測試電腦", Wallpaper: sampleHistoryWallpaper()}})
	historyPane := classWindow(main, "NDHistory")
	if historyPane == 0 || call("IsWindowVisible", historyPane) == 0 {
		t.Fatal("missing history cards")
	}
	message(historyPane, 0x201, 1, mousePoint(20, 20))
	message(historyPane, 0x202, 0, mousePoint(20, 20))
	connected := false
	for i := 0; i < 32; i++ {
		event, result := Poll()
		if result <= 0 {
			break
		}
		if event.Kind == 44 && event.Text == "1234567890" {
			connected = true
			break
		}
	}
	if !connected {
		t.Fatal("history click did not emit saved quick-connect")
	}
	message(main, 0x111, 101, 0)
	if call("IsWindowVisible", historyPane) != 0 {
		t.Fatal("history leaked onto settings page")
	}
	message(main, 0x111, 102, 0)
	History(nil)
	Open("local", "1234567890")
	if !BindSession("local", "first") {
		t.Fatal("could not bind pending tab")
	}
	Open("second", "1234567891")
	Open("third", "1234567892")
	checkCount(bar, 4)

	x, y := tabPoint(bar, 1)
	message(bar, 0x201, 1, mousePoint(x, y))
	message(bar, 0x202, 0, mousePoint(x, y))
	Authenticated("first", 2)
	var original uintptr
	name, _ := syscall.UTF16PtrFromString("NDRemote")
	for after := uintptr(0); ; {
		child := call("FindWindowExW", main, after, uintptr(unsafe.Pointer(name)), 0)
		if child == 0 {
			break
		}
		if call("IsWindowVisible", child) != 0 {
			if original != 0 {
				t.Fatal("more than one docked canvas is visible")
			}
			original = child
		}
		after = child
	}
	if original == 0 {
		t.Fatal("selected workspace has no visible session view")
	}
	viewport := classWindow(original, "NDViewport")
	canvas := classWindow(viewport, "NDCanvas")
	if canvas == 0 {
		t.Fatal("missing remote input canvas")
	}
	// Windows can deny foreground activation for unattended tests. Substitute
	// only the foreground-window query; focus and all messages use real HWNDs.
	testInputForeground(main)
	defer testInputForeground(0)
	call("SetFocus", canvas)
	if !IsActive("first") {
		t.Fatalf("remote canvas did not acquire input focus: foreground=%x main=%x focus=%x canvas=%x visible=%d", call("GetForegroundWindow"), main, call("GetFocus"), canvas, call("IsWindowVisible", canvas))
	}
	drainInput := func() []Event {
		var got []Event
		for i := 0; i < 256; i++ {
			e, result := Poll()
			if result <= 0 {
				break
			}
			got = append(got, e)
		}
		return got
	}
	drainInput()
	MCP("first", "", "active", true, true, false)
	border := classWindow(original, "NDMCPBorder")
	if border == 0 || call("IsWindowVisible", border) == 0 {
		t.Fatal("AI control border missing")
	}
	if !testMCPBorderReady("first") {
		t.Fatal("Windows failed to compose the AI alpha overlay")
	}
	if call("GetWindowLongW", border, ^uintptr(19))&0x80000 == 0 {
		t.Fatal("AI control border must use per-pixel layered composition")
	}
	if call("GetWindow", original, 5) != border {
		t.Fatal("AI control border is behind the remote viewport")
	}
	testKeyboard(0x41, 0, 0, 0)
	message(canvas, 0x201, 1, mousePoint(10, 10))
	message(canvas, 0x202, 0, mousePoint(10, 10))
	message(main, 0x319, canvas, 44<<16)
	testKeyboard(0x1b, 0x10, 0, uintptr(input.InjectedInputTag))
	for _, event := range drainInput() {
		if event.Kind >= 20 && event.Kind <= 25 || event.Kind == 53 {
			t.Fatalf("human/injected input escaped AI guard: %+v", event)
		}
	}
	if testKeyboard(0x1b, 0, 0, 0) != 1 || testKeyboard(0x1b, 0x80, 0, 0) != 1 {
		t.Fatal("physical Esc not consumed")
	}
	stops := 0
	for _, event := range drainInput() {
		if event.Kind == 53 && event.Session == "first" {
			stops++
		}
		if event.Kind == 23 {
			t.Fatal("Esc stop leaked to remote")
		}
	}
	if stops != 1 {
		t.Fatalf("Esc stop events %d", stops)
	}
	MCP("first", "", "waiting", false, false, false)
	// Fullscreen must reclaim the toolbar area and reveal it at the top edge.
	var cursor struct{ x, y int32 }
	call("GetCursorPos", uintptr(unsafe.Pointer(&cursor)))
	defer call("SetCursorPos", uintptr(cursor.x), uintptr(cursor.y))
	testFullscreen("first")
	// Keep the synthetic window above other desktop apps for real hit testing.
	call("SetWindowPos", main, ^uintptr(0), 0, 0, 0, 0, 0x13)
	toolbar := classWindow(original, "NDToolbar")
	toolbarButton := call("GetDlgItem", toolbar, 210)
	var fullscreenCanvas rect
	call("GetWindowRect", canvas, uintptr(unsafe.Pointer(&fullscreenCanvas)))
	checkViewportTop := func(wantToolbar, fullscreen bool) {
		t.Helper()
		var viewRect, remoteRect rect
		call("GetWindowRect", viewport, uintptr(unsafe.Pointer(&viewRect)))
		call("GetWindowRect", original, uintptr(unsafe.Pointer(&remoteRect)))
		if (viewRect.top > remoteRect.top) == fullscreen || (call("IsWindowVisible", toolbarButton) != 0) != wantToolbar {
			t.Fatalf("fullscreen toolbar visibility=%v viewport=%+v remote=%+v", wantToolbar, viewRect, remoteRect)
		}
		if fullscreen {
			var canvasRect rect
			call("GetWindowRect", canvas, uintptr(unsafe.Pointer(&canvasRect)))
			if viewRect != remoteRect || canvasRect != fullscreenCanvas {
				t.Fatalf("toolbar changed fullscreen video geometry: viewport=%+v remote=%+v canvas=%+v initial=%+v", viewRect, remoteRect, canvasRect, fullscreenCanvas)
			}
		}
		if wantToolbar {
			found := false
			for child := call("GetTopWindow", original); child != 0; child = call("GetWindow", child, 2) {
				if child == toolbar {
					found = true
				}
				if child == viewport {
					if !found {
						t.Fatal("toolbar is behind viewport")
					}
					break
				}
			}
		}
	}
	checkViewportTop(false, true)
	var full rect
	call("GetWindowRect", original, uintptr(unsafe.Pointer(&full)))
	call("SetCursorPos", uintptr(full.left+20), uintptr(full.top+1))
	var actualCursor struct{ x, y int32 }
	call("GetCursorPos", uintptr(unsafe.Pointer(&actualCursor)))
	t.Logf("hover cursor=%+v target=(%d,%d) visible=%d iconic=%d", actualCursor, full.left+20, full.top+1, call("IsWindowVisible", main), call("IsIconic", main))
	message(original, 0x113, 2, 0)
	checkViewportTop(true, true)
	call("SetCursorPos", uintptr(full.left+200), uintptr(full.top+300))
	time.Sleep(700 * time.Millisecond)
	message(original, 0x113, 2, 0)
	checkViewportTop(false, true)
	testFullscreen("first")
	call("SetWindowPos", main, ^uintptr(1), 0, 0, 0, 0, 0x13)
	checkViewportTop(true, false)
	call("SetCursorPos", uintptr(cursor.x), uintptr(cursor.y))
	call("SetFocus", canvas)
	for _, vk := range []int{0x7c, 0x87, 0xa6, 0xad, 0xb3, 0xe2, 0xa1} {
		if testKeyboard(vk, 0, 0, 0) != 1 || testKeyboard(vk, 0x80, 0, 0) != 1 {
			t.Fatalf("supported key %x not captured", vk)
		}
	}
	// User macro events are forwarded; NanoDesk's own injection never echoes.
	testKeyboard(0xb0, 0x10, 0, 0)
	testKeyboard(0xb0, 0x90, 0, 0)
	testKeyboard(0xb0, 0x10, 0, uintptr(input.InjectedInputTag))
	testKeyboard(0xe5, 0, 0, 0) // IME process key has no forwardable physical identity.
	keys := 0
	for _, e := range drainInput() {
		if e.Kind == 23 {
			keys++
		}
	}
	if keys != 16 {
		t.Fatalf("capture filter or macro echo guard failed: %d events", keys)
	}
	Authenticated("first", 1)
	testKeyboard(0x87, 0, 0, 0)
	for _, e := range drainInput() {
		if e.Kind == 23 {
			t.Fatal("viewer captured keyboard input")
		}
	}
	Authenticated("first", 2)
	call("SetFocus", canvas)
	for _, combo := range [][]int{{0xa4, 9}, {0xa4, 0x73}, {0x5b, 0x52}, {0x5b, 0x44}, {0x5b, 0x45}, {0x5b, 9}, {0xa2, 0xa0, 0x1b}, {0xa0, 9}, {0xa2, 0x20}, {0xa4, 0xa0}} {
		for _, vk := range combo {
			testKeyboard(vk, 0, 0, 0)
		}
		for i := len(combo) - 1; i >= 0; i-- {
			testKeyboard(combo[i], 0x80, 0, 0)
		}
		var got []Event
		for _, e := range drainInput() {
			if e.Kind == 23 {
				got = append(got, e)
			}
		}
		if len(got) != 2*len(combo) {
			t.Fatalf("shortcut lost events: %x", combo)
		}
		for i, vk := range combo {
			if got[i].A != vk || got[i].B != 1 || got[len(got)-1-i].A != vk || got[len(got)-1-i].B != 0 {
				t.Fatalf("shortcut event order changed: %x", combo)
			}
		}
	}
	for _, side := range []uintptr{1, 2} {
		if message(canvas, 0x20b, side<<16, mousePoint(10, 10)) != 1 || message(canvas, 0x20c, side<<16, mousePoint(10, 10)) != 1 {
			t.Fatal("side button not handled")
		}
	}
	buttons := []int{}
	for _, e := range drainInput() {
		if e.Kind == 21 {
			buttons = append(buttons, e.A*2+e.B)
		}
	}
	if fmt.Sprint(buttons) != "[7 6 9 8]" {
		t.Fatalf("side button order/identity lost: %v", buttons)
	}
	if message(main, 0x319, canvas, 44<<16) != 1 {
		t.Fatal("HID application command not captured")
	}
	foundAppCommand := false
	for _, e := range drainInput() {
		if e.Kind == 25 && e.Session == "first" && e.Text == `{"type":"app_command","command":44}` {
			foundAppCommand = true
		}
	}
	if !foundAppCommand {
		t.Fatal("HID application command not forwarded")
	}
	message(canvas, 0x20b, 1<<16, mousePoint(10, 10))
	call("SetFocus", bar)
	testKeyboard(0x87, 0, 0, 0)
	released := false
	for _, e := range drainInput() {
		if e.Kind == 24 && e.Session == "first" {
			released = true
		}
		if e.Kind == 23 {
			t.Fatal("keyboard captured outside remote canvas")
		}
	}
	if !released {
		t.Fatal("lost-focus side button was not released")
	}
	testInputForeground(0)

	message(bar, 0x201, 1, mousePoint(x, y))
	call("PostMessageW", bar, 0x100, 0x1b, 0)
	Poll()
	message(bar, 0x202, 0, mousePoint(-100, y))
	checkCount(bar, 4)

	message(bar, 0x201, 1, mousePoint(x, y))
	message(bar, 0x202, 0, mousePoint(-100, y))
	floating := classWindow(0, "NDDetached")
	if floating == 0 || classWindow(floating, "NDRemote") != original {
		t.Fatal("drag did not move the existing session view into a window")
	}
	message(main, 0x10, 0, 0)
	if call("IsWindowVisible", main) != 0 || call("IsWindowVisible", floating) != 0 || classWindow(floating, "NDRemote") != original {
		t.Fatal("hiding to tray destroyed or left a detached remote visible")
	}
	message(main, 0x111, 0x5100, 0)
	if call("IsWindowVisible", main) == 0 || call("IsWindowVisible", floating) == 0 {
		t.Fatal("tray Open did not restore detached windows")
	}
	checkCount(bar, 3)
	message(floating, 0x112, 0x1ff0, 0)
	checkCount(bar, 4)
	if got := call("GetParent", original); got != main {
		t.Fatal("returning the tab did not preserve the session view")
	}

	InboundBegin()
	InboundAdd("in-a", "2000000001", "view", false)
	InboundAdd("in-b", "2000000002", "control", true)
	InboundEnd()
	inbound := classWindow(0, "NDInbound")
	if inbound == 0 || call("GetForegroundWindow") == inbound {
		t.Fatal("inbound window was missing or stole the foreground")
	}
	style := call("GetWindowLongPtrW", inbound, ^uintptr(15)) // GWL_STYLE = -16
	exStyle := func() uintptr { return call("GetWindowLongPtrW", inbound, ^uintptr(19)) }
	if style&0x20000 == 0 || exStyle()&0x80 != 0 || exStyle()&0x40000 == 0 {
		t.Fatal("inbound notification is not a normal minimizable taskbar window")
	}
	if exStyle()&0x8 == 0 {
		t.Fatal("new inbound connection did not receive its initial topmost notification")
	}
	noticeDeadline := time.Now().Add(3 * time.Second)
	for exStyle()&0x8 != 0 {
		if time.Now().After(noticeDeadline) {
			t.Fatal("inbound notification remained permanently topmost")
		}
		Poll()
		time.Sleep(10 * time.Millisecond)
	}
	message(inbound, 0x112, 0xf020, 0) // SC_MINIMIZE
	if call("IsIconic", inbound) == 0 {
		t.Fatal("inbound notification could not be minimized")
	}
	InboundBegin()
	InboundAdd("in-a", "2000000001", "admin", true)
	InboundAdd("in-b", "2000000002", "control", false)
	InboundEnd()
	ChatText("in-b", "while minimized", false)
	if call("IsIconic", inbound) == 0 || exStyle()&0x8 != 0 {
		t.Fatal("controller, role or chat update restored the minimized notification")
	}
	InboundBegin()
	InboundAdd("in-a", "2000000001", "admin", true)
	InboundAdd("in-b", "2000000002", "control", false)
	InboundAdd("in-c", "2000000003", "view", false)
	InboundEnd()
	if call("IsIconic", inbound) != 0 || exStyle()&0x8 == 0 {
		t.Fatal("a newly authorized session did not show its initial notification")
	}
	message(inbound, 0x6, 0, 0) // WA_INACTIVE dismisses the temporary topmost state.
	if exStyle()&0x8 != 0 {
		t.Fatal("notification stayed topmost after losing activation")
	}
	InboundBegin()
	InboundAdd("in-a", "2000000001", "admin", true)
	InboundAdd("in-b", "2000000002", "control", false)
	InboundEnd()
	inboundBar := classWindow(inbound, "SysTabControl32")
	checkCount(inboundBar, 2)
	ChatText("in-b", "only for B", false)
	history := call("GetDlgItem", inbound, 501)
	historyText := func() string {
		buf := make([]uint16, 128)
		call("GetWindowTextW", history, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		return syscall.UTF16ToString(buf)
	}
	before := historyText()
	x, y = tabPoint(inboundBar, 1)
	message(inboundBar, 0x201, 1, mousePoint(x, y))
	message(inboundBar, 0x202, 0, mousePoint(x, y))
	if after := historyText(); after == before {
		t.Fatal("selecting another incoming session did not switch chat history")
	}
	message(inbound, 0x111, 504, 0)
	for {
		event, result := Poll()
		if result <= 0 {
			t.Fatal("single-session disconnect did not emit an event")
		}
		if event.Kind == 42 {
			if event.Session != "in-b" {
				t.Fatalf("disconnect targeted %q", event.Session)
			}
			break
		}
	}
	InboundBegin()
	InboundEnd()
	if classWindow(0, "NDInbound") != 0 {
		t.Fatal("inbound window remained after the last session ended")
	}
	for _, sid := range []string{"first", "second", "third"} {
		Close(sid)
	}
	// Hiding preserves unsaved edits. Explicit Exit waits for a successful
	// backend save, and a failure leaves the APP running and allows another try.
	Settings(identity.Settings{Server: "https://example.test", UploadGiB: 1})
	message(main, 0x111, 101, 0)
	value, _ := syscall.UTF16PtrFromString("synthetic-unsaved-value")
	message(call("GetDlgItem", pane, 1204), 0xC, 0, uintptr(unsafe.Pointer(value)))
	message(main, 0x10, 0, 0)
	if call("IsWindowVisible", main) != 0 {
		t.Fatal("X prompted for unsaved settings instead of hiding")
	}
	message(main, 0x111, 0x5100, 0)
	answerExit := func(choice uintptr) {
		t.Helper()
		answered := make(chan error, 1)
		go func() {
			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				if dialog := classWindow(0, "#32770"); dialog != 0 {
					message(dialog, 0x111, choice, 0)
					answered <- nil
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
			answered <- fmt.Errorf("exit confirmation did not appear")
		}()
		message(main, 0x111, 0x5110, 0)
		if err := <-answered; err != nil {
			t.Fatal(err)
		}
	}
	answerExit(2) // Cancel preserves the running APP and unsaved settings.
	if call("IsWindow", main) == 0 || testTray(3)&32 != 0 {
		t.Fatal("cancelled Exit closed the APP")
	}
	answerExit(6) // Yes queues a save; only the backend success may close it.
	if call("IsWindow", main) == 0 || testTray(3)&32 == 0 {
		t.Fatal("Exit did not await the settings save")
	}
	MainText(7, "") // backend save failure
	MainText(6, "") // an unrelated save completion cannot exit after that failure
	if call("IsWindow", main) == 0 || testTray(3)&32 != 0 {
		t.Fatal("failed save still closed the APP")
	}
	answerExit(6)
	deletes := testTray(5)
	Settings(identity.Settings{Server: "https://example.test", UploadGiB: 1})
	MainText(6, "")
	if call("IsWindow", main) != 0 || testTray(3)&1 != 0 || testTray(5) != deletes+1 {
		t.Fatal("successful explicit Exit did not destroy the window and remove its tray icon")
	}
	event, result := Poll()
	if result <= 0 || event.Kind != 3 {
		t.Fatal("Exit did not prioritize process shutdown over queued UI commands")
	}
}
