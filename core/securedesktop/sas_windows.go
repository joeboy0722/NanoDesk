package securedesktop

import (
	"fmt"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

func sasAllowed() bool {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	value, _, err := key.GetIntegerValue("SoftwareSASGeneration")
	return err == nil && (value == 1 || value == 3)
}
func requestSecureAttention() error {
	if !sasAllowed() {
		return fmt.Errorf("Windows 原有原則未允許服務傳送 Ctrl+Alt+Del；未修改系統原則")
	}
	manager, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer manager.Disconnect()
	service, err := manager.OpenService(ServiceName)
	if err != nil {
		return err
	}
	defer service.Close()
	_, err = service.Control(svc.Cmd(128))
	return err
}
func simulateSecureAttention() {
	if !sasAllowed() {
		return
	}
	proc := windows.NewLazySystemDLL("sas.dll").NewProc("SimulateSAS")
	if proc.Find() == nil {
		proc.Call(0)
	}
}
