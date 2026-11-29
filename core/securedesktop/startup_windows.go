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
	return append([]byte(xml.Header), b...), err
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
	return command.CombinedOutput()
}
func decodeTask(data []byte) (startupTask, error) {
	// schtasks can emit UTF-16 XML through its redirected standard output.
	if len(data) >= 2 && ((data[0] == 0xff && data[1] == 0xfe) || data[1] == 0) {
		if data[0] == 0xff && data[1] == 0xfe {
			data = data[2:]
		}
		if len(data)%2 != 0 {
			return startupTask{}, fmt.Errorf("invalid task XML encoding")
		}
		units := make([]uint16, len(data)/2)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(data[i*2:])
		}
		data = []byte(string(utf16.Decode(units)))
	}
	text := strings.ReplaceAll(string(data), `encoding="UTF-16"`, `encoding="UTF-8"`)
	text = strings.ReplaceAll(text, `encoding="utf-16"`, `encoding="utf-8"`)
	var task startupTask
	err := xml.Unmarshal([]byte(text), &task)
	return task, err
}
func ownTask(task startupTask, path, sid string) bool {
	return strings.EqualFold(task.Actions.Exec.Command, path) && task.Actions.Exec.Arguments == "--autostart" && task.Principal.User == sid
}
func queryStartupTask(name string) ([]byte, bool, error) {
	data, err := taskCommand("/Query", "/TN", name, "/XML")
	if err == nil {
		return data, true, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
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
		return err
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
