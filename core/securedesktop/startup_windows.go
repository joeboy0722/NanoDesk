package securedesktop

import (
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"
)

type taskPrincipal struct {
	ID       string `xml:"id,attr"`
	User     string `xml:"UserId"`
	Logon    string `xml:"LogonType"`
	RunLevel string `xml:"RunLevel"`
}
type startupTask struct {
	XMLName   xml.Name `xml:"Task"`
	Namespace string   `xml:"xmlns,attr"`
	Version   string   `xml:"version,attr"`
	Trigger   struct {
		Enabled bool   `xml:"Enabled"`
		User    string `xml:"UserId"`
	} `xml:"Triggers>LogonTrigger"`
	Principal taskPrincipal `xml:"Principals>Principal"`
	Settings  struct {
		Instances       string `xml:"MultipleInstancesPolicy"`
		DisallowBattery bool   `xml:"DisallowStartIfOnBatteries"`
		StopBattery     bool   `xml:"StopIfGoingOnBatteries"`
		Available       bool   `xml:"StartWhenAvailable"`
		Enabled         bool   `xml:"Enabled"`
		Limit           string `xml:"ExecutionTimeLimit"`
	} `xml:"Settings"`
	Actions struct {
		Context string `xml:"Context,attr"`
		Exec    struct {
			Command   string `xml:"Command"`
			Arguments string `xml:"Arguments"`
			Directory string `xml:"WorkingDirectory"`
		} `xml:"Exec"`
	} `xml:"Actions"`
}

func startupSID() (string, error) {
	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		return "", err
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		return "", err
	}
	return user.User.Sid.String(), nil
}
func taskXML(path, sid string) ([]byte, error) {
	t := startupTask{Namespace: "http://schemas.microsoft.com/windows/2004/02/mit/task", Version: "1.2"}
	t.Trigger.Enabled, t.Trigger.User = true, sid
	t.Principal = taskPrincipal{ID: "NanoDeskUser", User: sid, Logon: "InteractiveToken", RunLevel: "HighestAvailable"}
	t.Settings.Instances, t.Settings.Available, t.Settings.Enabled, t.Settings.Limit = "IgnoreNew", true, true, "PT0S"
	t.Actions.Context = "NanoDeskUser"
	t.Actions.Exec.Command = path
	t.Actions.Exec.Arguments = "--autostart"
	t.Actions.Exec.Directory = filepath.Dir(path)
	b, err := xml.MarshalIndent(t, "", "  ")
	if err != nil {
		return nil, err
	}
	// Task Scheduler consumes XML as UTF-16. Keep the file BOM, its XML
	// declaration, and the BSTR used by Windows' parser in agreement.
	text := strings.Replace(string(xml.Header), "UTF-8", "UTF-16", 1) + string(b)
	units := utf16.Encode([]rune(text))
	data := make([]byte, 2+len(units)*2)
	data[0], data[1] = 0xff, 0xfe
	for i, u := range units {
		binary.LittleEndian.PutUint16(data[2+i*2:], u)
	}
	return data, nil
}
func taskCommand(args ...string) ([]byte, error) {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, filepath.Join(system, "schtasks.exe"), args...)
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	output, err := command.CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			return output, fmt.Errorf("Windows 排程器呼叫逾時：%w", ctx.Err())
		}
		return output, taskCommandError(args, output, err)
	}
	return output, nil
}
func taskCommandError(args []string, output []byte, err error) error {
	operation := "呼叫"
	if len(args) > 0 {
		switch strings.ToLower(args[0]) {
		case "/create":
			operation = "建立自啟動排程"
		case "/delete":
			operation = "移除自啟動排程"
		case "/query":
			operation = "查詢自啟動排程"
		}
	}
	detail := commandOutputText(output)
	if len([]rune(detail)) > 1200 {
		detail = string([]rune(detail)[:1200]) + "…"
	}
	if detail == "" {
		return fmt.Errorf("%s失敗：%w", operation, err)
	}
	return fmt.Errorf("%s失敗：%s（%w）", operation, detail, err)
}
func commandOutputText(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	if len(data) >= 2 && ((data[0] == 0xff && data[1] == 0xfe) || data[1] == 0) {
		if text, err := taskXMLText(data); err == nil {
			return strings.TrimSpace(text)
		}
	}
	if utf8.Valid(data) {
		return strings.TrimSpace(string(data))
	}
	// schtasks redirects localized output in the Windows OEM code page.
	proc := windows.NewLazySystemDLL("kernel32.dll").NewProc("MultiByteToWideChar")
	n, _, _ := proc.Call(1, 0, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), 0, 0)
	if n == 0 || n > 65536 {
		return strings.TrimSpace(strings.ToValidUTF8(string(data), "�"))
	}
	wide := make([]uint16, int(n))
	n, _, _ = proc.Call(1, 0, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), uintptr(unsafe.Pointer(&wide[0])), n)
	if n == 0 {
		return strings.TrimSpace(strings.ToValidUTF8(string(data), "�"))
	}
	return strings.TrimSpace(windows.UTF16ToString(wide))
}
func taskXMLText(data []byte) (string, error) {
	// schtasks can emit UTF-16 XML through its redirected standard output.
	if len(data) >= 2 && ((data[0] == 0xff && data[1] == 0xfe) || data[1] == 0) {
		if data[0] == 0xff && data[1] == 0xfe {
			data = data[2:]
		}
		if len(data)%2 != 0 {
			return "", fmt.Errorf("invalid task XML encoding")
		}
		units := make([]uint16, len(data)/2)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(data[i*2:])
		}
		data = []byte(string(utf16.Decode(units)))
	}
	return string(data), nil
}
func decodeTask(data []byte) (startupTask, error) {
	text, err := taskXMLText(data)
	if err != nil {
		return startupTask{}, err
	}
	text = strings.ReplaceAll(text, `encoding="UTF-16"`, `encoding="UTF-8"`)
	text = strings.ReplaceAll(text, `encoding="utf-16"`, `encoding="utf-8"`)
	var task startupTask
	// Task Scheduler omits default-valued elements when exporting XML.
	// Enabled defaults to true for both a task and its logon trigger.
	task.Settings.Enabled = true
	task.Trigger.Enabled = true
	err = xml.Unmarshal([]byte(text), &task)
	return task, err
}
func ownTask(task startupTask, path, sid string) bool {
	return strings.EqualFold(task.Actions.Exec.Command, path) && task.Actions.Exec.Arguments == "--autostart" && task.Principal.User == sid
}
func missingTaskOutput(data []byte) bool {
	text := strings.ToLower(commandOutputText(data))
	for _, code := range []syscall.Errno{windows.ERROR_FILE_NOT_FOUND, windows.ERROR_PATH_NOT_FOUND} {
		message := strings.TrimRight(strings.TrimSpace(code.Error()), ".。\r\n")
		if message != "" && strings.Contains(text, strings.ToLower(message)) {
			return true
		}
	}
	return false
}
func queryStartupTask(name string) ([]byte, bool, error) {
	data, err := taskCommand("/Query", "/TN", name, "/XML")
	if err == nil {
		return data, true, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		// An absent task is normal before the user enables startup. Checking
		// its backing System32\Tasks file can itself be denied, so recognize
		// Windows' localized file/path-not-found explanation first.
		if missingTaskOutput(data) {
			return nil, false, nil
		}
		system, pathErr := windows.GetSystemDirectory()
		if pathErr != nil {
			return nil, false, pathErr
		}
		if _, statErr := os.Stat(filepath.Join(system, "Tasks", name)); os.IsNotExist(statErr) {
			return nil, false, nil
		}
	}
	// Do not equate access-denied or a failed query with an absent task, and
	// never overwrite/delete a task whose ownership could not be verified.
	return nil, false, err
}
func StartupEnabled() (bool, error) {
	sid, err := startupSID()
	if err != nil {
		return false, err
	}
	path, err := installedPath()
	if err != nil {
		return false, err
	}
	data, present, err := queryStartupTask("NanoDesk.App." + sid)
	if err != nil || !present {
		return false, err
	}
	task, err := decodeTask(data)
	if err != nil {
		return false, err
	}
	if !ownTask(task, path, sid) {
		return false, fmt.Errorf("同名排程不是 NanoDesk 自動啟動設定")
	}
	return task.Settings.Enabled && task.Principal.RunLevel == "HighestAvailable" && task.Principal.Logon == "InteractiveToken", nil
}
func SetStartup(enabled bool) error {
	sid, err := startupSID()
	if err != nil {
		return err
	}
	path, err := installedPath()
	if err != nil {
		return err
	}
	name := "NanoDesk.App." + sid
	data, present, queryErr := queryStartupTask(name)
	if queryErr != nil {
		return queryErr
	}
	if present {
		task, err := decodeTask(data)
		if err != nil {
			return err
		}
		if !ownTask(task, path, sid) {
			return fmt.Errorf("同名排程不是 NanoDesk 自動啟動設定，拒絕覆寫")
		}
	}
	if !enabled {
		if !present {
			return nil
		}
		_, err = taskCommand("/Delete", "/TN", name, "/F")
		return err
	}
	if _, err = os.Stat(path); err != nil {
		return fmt.Errorf("請先安裝鎖定畫面支援服務")
	}
	if err = rejectReparse(filepath.Dir(path)); err != nil {
		return err
	}
	if err = rejectReparse(path); err != nil {
		return err
	}
	data, err = taskXML(path, sid)
	if err != nil {
		return err
	}
	file, err := protectedTemp(filepath.Dir(path), ".xml")
	if err != nil {
		return fmt.Errorf("建立自啟動排程設定檔失敗：%w", err)
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	_, err = taskCommand("/Create", "/TN", name, "/XML", file.Name(), "/F")
	return err
}
