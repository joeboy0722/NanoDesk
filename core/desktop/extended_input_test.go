package desktop

import (
	"kvm/core/auth"
	"testing"
)

type extendedTestInput struct {
	fakeInput
	codes    []string
	buttons  []int
	commands []int
}

func (d *extendedTestInput) SendKeyCode(code string, down bool) error {
	d.codes = append(d.codes, code)
	return nil
}
func (d *extendedTestInput) MouseButton(button int, down bool) error {
	d.buttons = append(d.buttons, button)
	return nil
}
func (d *extendedTestInput) SendAppCommand(command int) error {
	d.commands = append(d.commands, command)
	return nil
}

func TestExtendedInputAuthorizationAndControl(t *testing.T) {
	for _, role := range []auth.Role{auth.RoleView, auth.RoleStandard, auth.RoleAdmin} {
		h := testHub(t)
		d := &extendedTestInput{}
		h.inputCtrl = d
		c := testClient(t, h, role)
		for _, message := range []string{
			`{"type":"key","code":"F24","isDown":true}`,
			`{"type":"key","code":"NumpadEnter","isDown":true}`,
			`{"type":"mouse_button","button":3,"isDown":true}`,
			`{"type":"mouse_button","button":4,"isDown":false}`,
			`{"type":"app_command","command":44}`,
			`{"type":"app_command","command":0}`,
			`{"type":"app_command","command":55}`,
			`{"type":"app_command","command":1.5}`,
		} {
			h.handleClientCommand(c, []byte(message))
		}
		if role == auth.RoleView {
			if len(d.codes)+len(d.buttons)+len(d.commands) != 0 {
				t.Fatal("viewer injected extended input")
			}
			continue
		}
		if len(d.codes) != 2 || d.codes[1] != "NumpadEnter" || len(d.buttons) != 2 || d.buttons[0] != 3 || d.buttons[1] != 4 || len(d.commands) != 1 || d.commands[0] != 44 {
			t.Fatalf("extended input lost or invalid command accepted: %+v", d)
		}
		other := testClient(t, h, auth.RoleStandard)
		h.handleClientCommand(other, []byte(`{"type":"app_command","command":44}`))
		if len(d.commands) != 1 {
			t.Fatal("non-controller injected HID command")
		}
		d.blocked = true
		if role == auth.RoleStandard {
			h.handleClientCommand(c, []byte(`{"type":"key","code":"Escape","isDown":true}`))
			if len(d.codes) != 2 {
				t.Fatal("extended key API bypassed standard-role restrictions")
			}
		}
	}
}
