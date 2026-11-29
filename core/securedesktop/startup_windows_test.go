package securedesktop

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"golang.org/x/sys/windows"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf16"
)

func TestAutostartDefinitionAcceptedByWindows(t *testing.T) {
	path, err := installedPath()
	if err != nil {
		t.Fatal(err)
	}
	sid, err := startupSID()
	if err != nil {
		t.Fatal(err)
	}
	data, err := taskXML(path, sid)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "task.xml")
	if err = os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	// Only parse a new in-memory definition. Never register a task or modify
	// the user's actual startup settings in this schema regression.
	script := `$ErrorActionPreference='Stop'; [Console]::OutputEncoding=[Text.UTF8Encoding]::new($false); $service=New-Object -ComObject 'Schedule.Service'; $service.Connect(); $definition=$service.NewTask(0); $definition.XmlText=[IO.File]::ReadAllText($env:NANODESK_TEST_TASK_XML); Write-Output 'Task XML parsed by Windows without registration.'`
	command := exec.CommandContext(ctx, filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoProfile", "-NonInteractive", "-Command", script)
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	command.Env = append(os.Environ(), "NANODESK_TEST_TASK_XML="+file)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("Windows rejected generated task XML: %v\n%s", err, output)
	}
}

func TestAbsentStartupTaskIsNotAConfigurationError(t *testing.T) {
	var nonce [12]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	_, present, err := queryStartupTask("NanoDesk.ValidationOnly." + hex.EncodeToString(nonce[:]))
	if err != nil || present {
		t.Fatal("nonexistent startup task should be disabled without an error", err)
	}
	if missingTaskOutput([]byte("ERROR: Access is denied.")) {
		t.Fatal("permission failure misclassified as an absent task")
	}
}

func TestAutostartTaskUsesElevatedInteractiveUser(t *testing.T) {
	path := `C:\Program Files\NanoDesk & Test\NanoDesk-App.exe`
	sid := "S-1-5-21-111-222-333-1001"
	data, err := taskXML(path, sid)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 2 || data[0] != 0xff || data[1] != 0xfe {
		t.Fatal("scheduled task XML must have a UTF-16LE BOM")
	}
	task, err := decodeTask(data)
	if err != nil {
		t.Fatal(err)
	}
	if !ownTask(task, path, sid) || task.Principal.RunLevel != "HighestAvailable" || task.Principal.Logon != "InteractiveToken" || task.Trigger.User != sid || !task.Trigger.Enabled || task.Settings.Limit != "PT0S" || task.Settings.DisallowBattery || task.Settings.StopBattery {
		t.Fatal("incorrect elevated logon task")
	}
	if ownTask(task, path, "other-user") || ownTask(task, `C:\untrusted.exe`, sid) {
		t.Fatal("foreign task accepted")
	}
	encoded, err := taskXMLText(data)
	if err != nil {
		t.Fatal(err)
	}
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
	legacy := strings.ReplaceAll(encoded, `encoding="UTF-16"`, `encoding="UTF-8"`)
	decoded, err = decodeTask([]byte(legacy))
	if err != nil || !ownTask(decoded, path, sid) {
		t.Fatal("UTF-8 scheduler response rejected", err)
	}
}

func TestTaskCommandErrorIncludesWindowsReason(t *testing.T) {
	underlying := &exec.ExitError{}
	err := taskCommandError([]string{"/Create"}, []byte("ERROR: The task XML is malformed.\r\n"), underlying)
	var exit *exec.ExitError
	if !strings.Contains(err.Error(), "建立自啟動排程") || !strings.Contains(err.Error(), "XML is malformed") || !errors.As(err, &exit) {
		t.Fatal("scheduler error lost the cause or Windows explanation")
	}
	text := "錯誤：存取被拒。"
	var output bytes.Buffer
	output.Write([]byte{0xff, 0xfe})
	for _, u := range utf16.Encode([]rune(text)) {
		_ = binary.Write(&output, binary.LittleEndian, u)
	}
	if commandOutputText(output.Bytes()) != text {
		t.Fatal("UTF-16 error explanation was corrupted")
	}
}

func TestSchedulerExportEnabledDefaults(t *testing.T) {
	// Windows' /Query /XML omits Enabled when it has its default true value.
	for _, test := range []struct {
		name, settings, trigger string
		wantTask, wantTrigger   bool
	}{
		{"omitted", "", "", true, true},
		{"task disabled", "<Enabled>false</Enabled>", "", false, true},
		{"trigger disabled", "", "<Enabled>false</Enabled>", true, false},
		{"explicit enabled", "<Enabled>true</Enabled>", "<Enabled>true</Enabled>", true, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			data := []byte(`<Task xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task"><Settings>` + test.settings + `</Settings><Triggers><LogonTrigger>` + test.trigger + `</LogonTrigger></Triggers></Task>`)
			task, err := decodeTask(data)
			if err != nil || task.Settings.Enabled != test.wantTask || task.Trigger.Enabled != test.wantTrigger {
				t.Fatalf("scheduler exported defaults decoded incorrectly: task=%v trigger=%v err=%v", task.Settings.Enabled, task.Trigger.Enabled, err)
			}
		})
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
