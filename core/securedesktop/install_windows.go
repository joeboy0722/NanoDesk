package securedesktop

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"
)

func installedPath() (string, error) {
	root, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "NanoDesk", "NanoDesk-App.exe"), nil
}
func rejectReparse(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	attributes, err := windows.GetFileAttributes(p)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
		return nil
	}
	if err != nil {
		return err
	}
	if attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf("安裝路徑不可為連結或重新解析點")
	}
	return nil
}
func secureDirectory(path string) error {
	if err := rejectReparse(path); err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString("O:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1200a9;;;BU)")
	if err != nil {
		return err
	}
	sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	wide, _ := windows.UTF16PtrFromString(path)
	if err = windows.CreateDirectory(wide, &sa); err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, owner, nil, dacl, nil)
}

// The installer must not leave an elevated user's medium-integrity token as
// owner of the SYSTEM executable or task XML, even momentarily while writing.
func protectedTemp(dir, suffix string) (*os.File, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "nanodesk-"+hex.EncodeToString(nonce[:])+suffix)
	sd, err := windows.SecurityDescriptorFromString("O:BAD:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;0x1200a9;;;BU)")
	if err != nil {
		return nil, err
	}
	sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	wide, _ := windows.UTF16PtrFromString(path)
	h, err := windows.CreateFile(wide, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ, &sa, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), path), nil
}
func serviceMatches(s *mgr.Service, path string) error {
	cfg, err := s.Config()
	if err != nil {
		return err
	}
	expected := windows.EscapeArg(path) + " --desktop-service"
	if !strings.EqualFold(cfg.BinaryPathName, expected) || !strings.EqualFold(cfg.ServiceStartName, "LocalSystem") {
		return fmt.Errorf("同名服務不是 NanoDesk 桌面服務，拒絕覆寫")
	}
	return nil
}
func stopService(s *mgr.Service) error {
	state, err := s.Query()
	if err != nil {
		return err
	}
	if state.State == svc.Stopped {
		return nil
	}
	if state.State != svc.StopPending {
		if _, err = s.Control(svc.Stop); err != nil {
			return err
		}
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		state, err = s.Query()
		if err != nil {
			return err
		}
		if state.State == svc.Stopped {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("桌面服務尚未停止，未覆寫程式")
}
func copyInstalled(source, target string) error {
	if err := rejectReparse(target); err != nil {
		return err
	}
	if strings.EqualFold(filepath.Clean(source), filepath.Clean(target)) {
		return nil
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := protectedTemp(filepath.Dir(target), ".tmp")
	if err != nil {
		return err
	}
	name := out.Name()
	defer os.Remove(name)
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	closeErr := out.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	from, _ := windows.UTF16PtrFromString(name)
	to, _ := windows.UTF16PtrFromString(target)
	return windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}

func Install() (installErr error) {
	if isSystem() {
		return fmt.Errorf("請從已提升權限的使用者 APP 安裝服務")
	}
	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		return err
	}
	elevated := token.IsElevated()
	token.Close()
	if !elevated {
		return fmt.Errorf("需要系統管理員權限")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	target, err := installedPath()
	if err != nil {
		return err
	}
	manager, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer manager.Disconnect()
	service, err := manager.OpenService(ServiceName)
	if err == nil {
		defer service.Close()
		if err = serviceMatches(service, target); err != nil {
			return err
		}
		if err = stopService(service); err != nil {
			return err
		}
		defer func() {
			if installErr != nil {
				_ = service.Start()
			}
		}()
	} else if !errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return err
	}
	if err = secureDirectory(filepath.Dir(target)); err != nil {
		return fmt.Errorf("保護桌面服務安裝目錄失敗：%w", err)
	}
	if err = copyInstalled(exe, target); err != nil {
		return fmt.Errorf("更新桌面服務程式失敗：%w", err)
	}
	// CreateService supplies a default type, but UpdateConfig passes zero
	// directly to ChangeServiceConfig, where zero is invalid.
	config := mgr.Config{ServiceType: windows.SERVICE_WIN32_OWN_PROCESS, StartType: mgr.StartAutomatic, ErrorControl: mgr.ErrorNormal, DisplayName: "NanoDesk Desktop Support", Description: "NanoDesk 鎖定畫面與安全桌面的本機擷取及輸入輔助服務。", ServiceStartName: "LocalSystem"}
	if service == nil {
		service, err = manager.CreateService(ServiceName, target, config, "--desktop-service")
		if err != nil {
			return err
		}
		defer service.Close()
	} else {
		config.BinaryPathName = windows.EscapeArg(target) + " --desktop-service"
		if err = service.UpdateConfig(config); err != nil {
			return fmt.Errorf("更新桌面服務設定失敗：%w", err)
		}
	}
	if err = service.SetRecoveryActions([]mgr.RecoveryAction{{Type: mgr.ServiceRestart, Delay: 3 * time.Second}}, 86400); err != nil {
		return fmt.Errorf("設定服務故障復原失敗：%w", err)
	}
	sd, err := windows.SecurityDescriptorFromString("O:BAD:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;CCLCSWLO;;;AU)")
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return err
	}
	if err = windows.SetSecurityInfo(service.Handle, windows.SE_SERVICE, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, owner, nil, dacl, nil); err != nil {
		return fmt.Errorf("設定桌面服務存取權限失敗：%w", err)
	}
	if err = service.Start(); err != nil {
		return fmt.Errorf("啟動桌面服務失敗：%w", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, err = Probe(false); err == nil {
			return nil
		}
		time.Sleep(150 * time.Millisecond)
	}
	return fmt.Errorf("服務已安裝，但桌面輔助程序尚未就緒：%w", err)
}
func Uninstall() error {
	target, err := installedPath()
	if err != nil {
		return err
	}
	manager, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer manager.Disconnect()
	service, err := manager.OpenService(ServiceName)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return nil
	}
	if err != nil {
		return err
	}
	defer service.Close()
	if err = serviceMatches(service, target); err != nil {
		return err
	}
	if err = stopService(service); err != nil {
		return err
	}
	// Retain the installed APP and user state. Only remove our SCM registration.
	return service.Delete()
}
func ServiceStatus() (bool, bool, error) {
	manager, err := mgr.Connect()
	if err != nil {
		return false, false, err
	}
	defer manager.Disconnect()
	service, err := manager.OpenService(ServiceName)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	defer service.Close()
	state, err := service.Query()
	if err != nil {
		return true, false, err
	}
	return true, state.State == svc.Running, nil
}
