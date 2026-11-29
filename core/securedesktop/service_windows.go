package securedesktop

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"os"
	"path/filepath"
	"strconv"
	"time"
	"unsafe"
)

const ServiceName = "NanoDeskDesktop"

type desktopService struct{}
type child struct {
	process, job, stop windows.Handle
	session            uint32
}

func (c *child) close() {
	if c.stop != 0 {
		windows.SetEvent(c.stop)
		if c.process != 0 {
			windows.WaitForSingleObject(c.process, 2000)
		}
		windows.CloseHandle(c.stop)
		c.stop = 0
	}
	if c.job != 0 {
		windows.CloseHandle(c.job)
		c.job = 0
	}
	if c.process != 0 {
		windows.WaitForSingleObject(c.process, 3000)
		windows.CloseHandle(c.process)
		c.process = 0
	}
}
func enablePrivilege(name string) error {
	var adjustable windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &adjustable); err != nil {
		return err
	}
	defer adjustable.Close()
	return enableTokenPrivilege(adjustable, name)
}
func enableTokenPrivilege(token windows.Token, name string) error {
	var luid windows.LUID
	p, _ := windows.UTF16PtrFromString(name)
	if err := windows.LookupPrivilegeValue(nil, p, &luid); err != nil {
		return err
	}
	privileges := windows.Tokenprivileges{PrivilegeCount: 1}
	privileges.Privileges[0] = windows.LUIDAndAttributes{Luid: luid, Attributes: windows.SE_PRIVILEGE_ENABLED}
	// AdjustTokenPrivileges can return TRUE with ERROR_NOT_ALL_ASSIGNED.
	proc := windows.NewLazySystemDLL("advapi32.dll").NewProc("AdjustTokenPrivileges")
	ok, _, err := proc.Call(uintptr(token), 0, uintptr(unsafe.Pointer(&privileges)), 0, 0, 0)
	if ok == 0 {
		return err
	}
	if err == windows.ERROR_NOT_ALL_ASSIGNED {
		return windows.ERROR_PRIVILEGE_NOT_HELD
	}
	return nil
}
func startAgent(exe string, session uint32) (*child, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, err
	}
	stopName := `Global\NanoDesk.Desktop.Stop.` + hex.EncodeToString(nonce[:])
	stopWide, _ := windows.UTF16PtrFromString(stopName)
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;SY)")
	if err != nil {
		return nil, err
	}
	sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	stop, err := windows.CreateEvent(&sa, 1, 0, stopWide)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			windows.CloseHandle(stop)
		}
	}()
	var source windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_DUPLICATE|windows.TOKEN_QUERY, &source); err != nil {
		return nil, err
	}
	defer source.Close()
	var token windows.Token
	if err := windows.DuplicateTokenEx(source, windows.MAXIMUM_ALLOWED, nil, windows.SecurityImpersonation, windows.TokenPrimary, &token); err != nil {
		return nil, err
	}
	defer token.Close()
	if err := windows.SetTokenInformation(token, windows.TokenSessionId, (*byte)(unsafe.Pointer(&session)), 4); err != nil {
		return nil, err
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		windows.CloseHandle(job)
		return nil, err
	}
	app, _ := windows.UTF16PtrFromString(exe)
	command, _ := windows.UTF16PtrFromString(windows.EscapeArg(exe) + " --desktop-agent " + strconv.FormatUint(uint64(session), 10) + " " + windows.EscapeArg(stopName))
	desktop, _ := windows.UTF16PtrFromString(`winsta0\default`)
	dir, _ := windows.UTF16PtrFromString(filepath.Dir(exe))
	startup := windows.StartupInfo{Cb: uint32(unsafe.Sizeof(windows.StartupInfo{})), Desktop: desktop, Flags: windows.STARTF_USESHOWWINDOW, ShowWindow: windows.SW_HIDE}
	var process windows.ProcessInformation
	if err = windows.CreateProcessAsUser(token, app, command, nil, nil, false, windows.CREATE_SUSPENDED|windows.CREATE_NO_WINDOW, nil, dir, &startup, &process); err != nil {
		windows.CloseHandle(job)
		return nil, err
	}
	defer windows.CloseHandle(process.Thread)
	if err = windows.AssignProcessToJobObject(job, process.Process); err != nil {
		windows.TerminateProcess(process.Process, 1)
		windows.CloseHandle(process.Process)
		windows.CloseHandle(job)
		return nil, err
	}
	if _, err = windows.ResumeThread(process.Thread); err != nil {
		windows.CloseHandle(job)
		windows.CloseHandle(process.Process)
		return nil, err
	}
	ok = true
	return &child{process: process.Process, job: job, stop: stop, session: session}, nil
}
func (desktopService) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending}
	if !isSystem() {
		return false, 5
	}
	for _, name := range []string{"SeTcbPrivilege", "SeAssignPrimaryTokenPrivilege", "SeIncreaseQuotaPrivilege", "SeDebugPrivilege"} {
		if enablePrivilege(name) != nil {
			return false, 1314
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return false, 2
	}
	var agent *child
	defer func() {
		if agent != nil {
			agent.close()
		}
	}()
	current := svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown | svc.AcceptSessionChange}
	status <- current
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	syncAgent := func() {
		session := windows.WTSGetActiveConsoleSessionId()
		if agent != nil {
			state, _ := windows.WaitForSingleObject(agent.process, 0)
			if agent.session != session || state == windows.WAIT_OBJECT_0 {
				agent.close()
				agent = nil
			}
		}
		if agent == nil && session != 0 && session != 0xffffffff {
			agent, _ = startAgent(exe, session)
		}
	}
	syncAgent()
	for {
		select {
		case r := <-requests:
			switch r.Cmd {
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending}
				return false, 0
			case svc.Interrogate:
				status <- current
			case svc.SessionChange:
				syncAgent()
			case svc.Cmd(128):
				simulateSecureAttention()
			}
		case <-ticker.C:
			syncAgent()
		}
	}
}
func RunService() error { return svc.Run(ServiceName, desktopService{}) }

// HandleMode executes before APP identity/UI initialization. Service/agent modes
// never load a user's DPAPI state under SYSTEM or expose a remote listener.
func HandleMode(args []string) (bool, error) {
	if len(args) == 0 {
		return false, nil
	}
	switch args[0] {
	case "--desktop-service":
		return true, RunService()
	case "--desktop-agent":
		if len(args) != 3 || !isSystem() {
			return true, fmt.Errorf("missing desktop session")
		}
		n, err := strconv.ParseUint(args[1], 10, 32)
		if err != nil {
			return true, err
		}
		stopName, err := windows.UTF16PtrFromString(args[2])
		if err != nil {
			return true, err
		}
		stop, err := windows.OpenEvent(windows.SYNCHRONIZE, false, stopName)
		if err != nil {
			return true, err
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			for {
				state, err := windows.WaitForSingleObject(stop, 100)
				if err != nil || state == windows.WAIT_OBJECT_0 {
					cancel()
					return
				}
				select {
				case <-ctx.Done():
					return
				default:
				}
			}
		}()
		err = RunAgent(ctx, uint32(n))
		cancel()
		<-done
		windows.CloseHandle(stop)
		return true, err
	case "--install-desktop-service":
		return true, Install()
	case "--remove-desktop-service":
		return true, Uninstall()
	case "--desktop-probe":
		reply, err := Probe(true)
		if err != nil {
			return true, err
		}
		return true, json.NewEncoder(os.Stdout).Encode(reply)
	}
	return false, nil
}
