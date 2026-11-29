package securedesktop

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestAutostartTaskUsesElevatedInteractiveUser(t *testing.T) {
	path := `C:\Program Files\NanoDesk & Test\NanoDesk-App.exe`
	sid := "S-1-5-21-111-222-333-1001"
	data, err := taskXML(path, sid)
	if err != nil {
		t.Fatal(err)
	}
	var task startupTask
	if err = xml.Unmarshal(data, &task); err != nil {
		t.Fatal(err)
	}
	if !ownTask(task, path, sid) || task.Principal.RunLevel != "HighestAvailable" || task.Principal.Logon != "InteractiveToken" || task.Trigger.User != sid || !task.Trigger.Enabled || task.Settings.Limit != "PT0S" || task.Settings.DisallowBattery || task.Settings.StopBattery {
		t.Fatal("incorrect elevated logon task")
	}
	if ownTask(task, path, "other-user") || ownTask(task, `C:\untrusted.exe`, sid) {
		t.Fatal("foreign task accepted")
	}
	encoded := strings.ReplaceAll(string(data), `encoding="UTF-8"`, `encoding="UTF-16"`)
	var out bytes.Buffer
	out.Write([]byte{0xff, 0xfe})
	for _, u := range utf16.Encode([]rune(encoded)) {
		if err = binary.Write(&out, binary.LittleEndian, u); err != nil {
			t.Fatal(err)
		}
	}
	decoded, err := decodeTask(out.Bytes())
	if err != nil || !ownTask(decoded, path, sid) {
		t.Fatal("UTF-16 scheduler response rejected", err)
	}
}
func TestAgentRequiresSystemAndValidSession(t *testing.T) {
	if isSystem() {
		t.Skip("this case checks rejection of a non-SYSTEM process")
	}
	if handled, err := HandleMode([]string{"--desktop-agent", "1", "Global\\fake"}); !handled || err == nil {
		t.Fatal("ordinary user could start SYSTEM agent")
	}
	if handled, _ := HandleMode([]string{"--autostart"}); handled {
		t.Fatal("normal APP startup consumed by service handler")
	}
}
func TestInstallRefusesReparsePaths(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "real")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("symbolic link privilege unavailable")
	}
	if rejectReparse(link) == nil {
		t.Fatal("reparse installation path accepted")
	}
}
