package securedesktop

import (
	"context"
	"encoding/binary"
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
	ID       string
	User     string
	Logon    string
	RunLevel string
}
type startupTask struct {
	Namespace string
	Version   string
	Trigger   struct {
		Enabled bool
		User    string
	}
	Principal taskPrincipal
	Settings  struct {
		Instances       string
		DisallowBattery bool
		StopBattery     bool
		Available       bool
		Enabled         bool
		Limit           string
	}
	Actions struct {
		Context string
		Exec    struct {
			Command   string
			Arguments string
			Directory string
		}
	}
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
func escapeXML(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&apos;",
	)
	return r.Replace(s)
}

func unescapeXML(s string) string {
	r := strings.NewReplacer(
		"&quot;", `"`,
		"&apos;", "'",
		"&lt;", "<",
		"&gt;", ">",
		"&amp;", "&",
	)
	return r.Replace(s)
}

func taskXML(path, sid string) ([]byte, error) {
	dir := escapeXML(filepath.Dir(path))
	cmd := escapeXML(path)
	user := escapeXML(sid)
	// Task Scheduler consumes XML as UTF-16. Keep the file BOM, its XML
	// declaration, and the BSTR used by Windows' parser in agreement.
	text := `<?xml version="1.0" encoding="UTF-16"?>` + "\n" +
		`<Task xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task" version="1.2">` + "\n" +
		`  <Triggers>` + "\n" +
		`    <LogonTrigger>` + "\n" +
		`      <Enabled>true</Enabled>` + "\n" +
		`      <UserId>` + user + `</UserId>` + "\n" +
		`    </LogonTrigger>` + "\n" +
		`  </Triggers>` + "\n" +
		`  <Principals>` + "\n" +
		`    <Principal id="NanoDeskUser">` + "\n" +
		`      <UserId>` + user + `</UserId>` + "\n" +
		`      <LogonType>InteractiveToken</LogonType>` + "\n" +
		`      <RunLevel>HighestAvailable</RunLevel>` + "\n" +
		`    </Principal>` + "\n" +
		`  </Principals>` + "\n" +
		`  <Settings>` + "\n" +
		`    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>` + "\n" +
		`    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>` + "\n" +
		`    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>` + "\n" +
		`    <StartWhenAvailable>true</StartWhenAvailable>` + "\n" +
		`    <Enabled>true</Enabled>` + "\n" +
		`    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>` + "\n" +
		`  </Settings>` + "\n" +
		`  <Actions Context="NanoDeskUser">` + "\n" +
		`    <Exec>` + "\n" +
		`      <Command>` + cmd + `</Command>` + "\n" +
		`      <Arguments>--autostart</Arguments>` + "\n" +
		`      <WorkingDirectory>` + dir + `</WorkingDirectory>` + "\n" +
		`    </Exec>` + "\n" +
		`  </Actions>` + "\n" +
		`</Task>`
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
func xmlSection(doc, tag string) (string, bool) {
	openPrefix := "<" + tag
	start := strings.Index(doc, openPrefix)
	if start < 0 {
		return "", false
	}
	rest := doc[start+len(openPrefix):]
	if rest == "" || (rest[0] != '>' && rest[0] != ' ' && rest[0] != '\t' && rest[0] != '\r' && rest[0] != '\n') {
		return "", false
	}
	gt := strings.IndexByte(rest, '>')
	if gt < 0 {
		return "", false
	}
	if gt > 0 && rest[gt-1] == '/' {
		return "", true
	}
	body := rest[gt+1:]
	closeTag := "</" + tag + ">"
	end := strings.Index(body, closeTag)
	if end < 0 {
		return "", false
	}
	return body[:end], true
}

func xmlTagText(doc, tag string) (string, bool) {
	s, ok := xmlSection(doc, tag)
	if !ok {
		return "", false
	}
	return unescapeXML(strings.TrimSpace(s)), true
}

func xmlBool(doc, tag string, def bool) bool {
	v, ok := xmlTagText(doc, tag)
	if !ok {
		return def
	}
	return strings.EqualFold(v, "true") || v == "1"
}

func decodeTask(data []byte) (startupTask, error) {
	text, err := taskXMLText(data)
	if err != nil {
		return startupTask{}, err
	}
	if !strings.Contains(text, "<Task") {
		return startupTask{}, fmt.Errorf("invalid task XML")
	}
	var task startupTask
	// Task Scheduler omits default-valued elements when exporting XML.
	// Enabled defaults to true for both a task and its logon trigger.
	task.Settings.Enabled = true
	task.Trigger.Enabled = true
	if triggers, ok := xmlSection(text, "Triggers"); ok {
		if logon, ok := xmlSection(triggers, "LogonTrigger"); ok {
			task.Trigger.Enabled = xmlBool(logon, "Enabled", true)
			task.Trigger.User, _ = xmlTagText(logon, "UserId")
		}
	}
	if principals, ok := xmlSection(text, "Principals"); ok {
		if principal, ok := xmlSection(principals, "Principal"); ok {
			task.Principal.User, _ = xmlTagText(principal, "UserId")
			task.Principal.Logon, _ = xmlTagText(principal, "LogonType")
			task.Principal.RunLevel, _ = xmlTagText(principal, "RunLevel")
		}
	}
	if settings, ok := xmlSection(text, "Settings"); ok {
		task.Settings.Instances, _ = xmlTagText(settings, "MultipleInstancesPolicy")
		task.Settings.DisallowBattery = xmlBool(settings, "DisallowStartIfOnBatteries", false)
		task.Settings.StopBattery = xmlBool(settings, "StopIfGoingOnBatteries", false)
		task.Settings.Available = xmlBool(settings, "StartWhenAvailable", false)
		task.Settings.Enabled = xmlBool(settings, "Enabled", true)
		task.Settings.Limit, _ = xmlTagText(settings, "ExecutionTimeLimit")
	}
	if actions, ok := xmlSection(text, "Actions"); ok {
		if execSec, ok := xmlSection(actions, "Exec"); ok {
			task.Actions.Exec.Command, _ = xmlTagText(execSec, "Command")
			task.Actions.Exec.Arguments, _ = xmlTagText(execSec, "Arguments")
			task.Actions.Exec.Directory, _ = xmlTagText(execSec, "WorkingDirectory")
		}
	}
	return task, nil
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
