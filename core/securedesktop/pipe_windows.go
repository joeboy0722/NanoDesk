package securedesktop

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"io"
	"os"
	"runtime"
	"sync"
	"unsafe"
)

const pipeSecurity = "D:P(A;;GA;;;SY)(A;;GA;;;BA)"

type pipe struct {
	handle windows.Handle
	once   sync.Once
}

func (p *pipe) Close() error {
	var err error
	p.once.Do(func() { err = windows.CloseHandle(p.handle) })
	return err
}
func (p *pipe) io(b []byte, write bool) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(event)
	o := windows.Overlapped{HEvent: event}
	var n uint32
	if write {
		err = windows.WriteFile(p.handle, b, &n, &o)
	} else {
		err = windows.ReadFile(p.handle, b, &n, &o)
	}
	if errors.Is(err, windows.ERROR_IO_PENDING) {
		status, waitErr := windows.WaitForSingleObject(event, 5000)
		if waitErr != nil || status != windows.WAIT_OBJECT_0 {
			_ = windows.CancelIoEx(p.handle, &o)
			// Do not release the overlapped struct/buffer before cancellation completes.
			_ = windows.GetOverlappedResult(p.handle, &o, &n, true)
			runtime.KeepAlive(b)
			return 0, fmt.Errorf("desktop broker I/O timeout")
		}
		err = windows.GetOverlappedResult(p.handle, &o, &n, false)
	}
	runtime.KeepAlive(b)
	if err != nil {
		return int(n), err
	}
	if n == 0 {
		return 0, io.EOF
	}
	return int(n), nil
}
func (p *pipe) Read(b []byte) (int, error)  { return p.io(b, false) }
func (p *pipe) Write(b []byte) (int, error) { return p.io(b, true) }
func sessionID() (uint32, error) {
	var id uint32
	err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &id)
	return id, err
}
func pipeName(session uint32, channel string) string {
	return fmt.Sprintf(`\\.\pipe\NanoDesk.Desktop.v1.%d.%s`, session, channel)
}
func imageDigest(path string) ([32]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return [32]byte{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return [32]byte{}, err
	}
	if info.Size() > 128*1024*1024 {
		return [32]byte{}, fmt.Errorf("broker executable is too large")
	}
	h := sha256.New()
	if _, err = io.Copy(h, io.LimitReader(f, 128*1024*1024+1)); err != nil {
		return [32]byte{}, err
	}
	var sum [32]byte
	copy(sum[:], h.Sum(nil))
	return sum, nil
}
func verifyPeer(handle windows.Handle, server bool, session uint32, expected [32]byte) error {
	err := verifyPeerIdentity(handle, server, session, expected)
	if server && errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return inspectSystemPeer(func() error { return verifyPeerIdentity(handle, server, session, expected) })
	}
	return err
}
func verifyPeerIdentity(handle windows.Handle, server bool, session uint32, expected [32]byte) error {
	var pid uint32
	var err error
	if server {
		err = windows.GetNamedPipeServerProcessId(handle, &pid)
	} else {
		err = windows.GetNamedPipeClientProcessId(handle, &pid)
	}
	if err != nil {
		return err
	}
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(process)
	var token windows.Token
	if err = windows.OpenProcessToken(process, windows.TOKEN_QUERY, &token); err != nil {
		return err
	}
	defer token.Close()
	var peerSession uint32
	var size uint32
	if err = windows.GetTokenInformation(token, windows.TokenSessionId, (*byte)(unsafe.Pointer(&peerSession)), 4, &size); err != nil {
		return err
	}
	if peerSession != session {
		return fmt.Errorf("broker session mismatch")
	}
	user, err := token.GetTokenUser()
	if err != nil {
		return err
	}
	if server {
		if !user.User.Sid.IsWellKnown(windows.WinLocalSystemSid) {
			return fmt.Errorf("broker is not SYSTEM")
		}
	} else if !token.IsElevated() {
		return fmt.Errorf("broker client must be elevated")
	}
	var path [32768]uint16
	length := uint32(len(path))
	if err = windows.QueryFullProcessImageName(process, 0, &path[0], &length); err != nil {
		return err
	}
	digest, err := imageDigest(windows.UTF16ToString(path[:length]))
	if err != nil {
		return err
	}
	if digest != expected {
		return fmt.Errorf("broker executable does not match APP; update the desktop service")
	}
	return nil
}

// Cross-account token inspection can require the caller's existing debug
// privilege. Enable it on a duplicate of our own elevated token for this OS
// thread only, restoring the original token before returning it to Go.
func inspectSystemPeer(inspect func() error) error {
	runtime.LockOSThread()
	var previous windows.Token
	err := windows.OpenThreadToken(windows.CurrentThread(), windows.TOKEN_QUERY|windows.TOKEN_IMPERSONATE, true, &previous)
	if err != nil && !errors.Is(err, windows.ERROR_NO_TOKEN) {
		runtime.UnlockOSThread()
		return err
	}
	if previous != 0 {
		defer previous.Close()
	}
	var own windows.Token
	if err = windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_DUPLICATE|windows.TOKEN_QUERY, &own); err != nil {
		runtime.UnlockOSThread()
		return err
	}
	defer own.Close()
	if !own.IsElevated() {
		runtime.UnlockOSThread()
		return windows.ERROR_PRIVILEGE_NOT_HELD
	}
	var copy windows.Token
	if err = windows.DuplicateTokenEx(own, windows.TOKEN_QUERY|windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_IMPERSONATE, nil, windows.SecurityImpersonation, windows.TokenImpersonation, &copy); err != nil {
		runtime.UnlockOSThread()
		return err
	}
	defer copy.Close()
	if err = enableTokenPrivilege(copy, "SeDebugPrivilege"); err != nil {
		runtime.UnlockOSThread()
		return err
	}
	if err = windows.SetThreadToken(nil, copy); err != nil {
		runtime.UnlockOSThread()
		return err
	}
	defer func() {
		var restore error
		if previous != 0 {
			restore = windows.SetThreadToken(nil, previous)
		} else {
			restore = windows.RevertToSelf()
		}
		if restore != nil {
			panic("could not restore desktop broker inspection token")
		}
		runtime.UnlockOSThread()
	}()
	return inspect()
}
func dialPipe(session uint32, channel string, expected [32]byte) (*pipe, error) {
	name, _ := windows.UTF16PtrFromString(pipeName(session, channel))
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED|windows.SECURITY_SQOS_PRESENT|windows.SECURITY_IDENTIFICATION, 0)
	if err != nil {
		return nil, err
	}
	p := &pipe{handle: h}
	if err = verifyPeer(h, true, session, expected); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}
func newPipe(session uint32, channel string) (*pipe, error) {
	return pipeWithSecurity(session, channel, pipeSecurity)
}
func pipeWithSecurity(session uint32, channel, sddl string) (*pipe, error) {
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return nil, err
	}
	sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	name, _ := windows.UTF16PtrFromString(pipeName(session, channel))
	h, err := windows.CreateNamedPipe(name, windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_OVERLAPPED|windows.FILE_FLAG_FIRST_PIPE_INSTANCE, windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT|windows.PIPE_REJECT_REMOTE_CLIENTS, 1, 256*1024, maxMessage, 5000, &sa)
	runtime.KeepAlive(sd)
	if err != nil {
		return nil, err
	}
	return &pipe{handle: h}, nil
}
func (p *pipe) accept(stop <-chan struct{}) error {
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(event)
	o := windows.Overlapped{HEvent: event}
	err = windows.ConnectNamedPipe(p.handle, &o)
	if errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
		return nil
	}
	if !errors.Is(err, windows.ERROR_IO_PENDING) {
		return err
	}
	for {
		status, err := windows.WaitForSingleObject(event, 100)
		if err != nil || status == windows.WAIT_OBJECT_0 {
			var n uint32
			if err != nil {
				return err
			}
			return windows.GetOverlappedResult(p.handle, &o, &n, false)
		}
		select {
		case <-stop:
			_ = windows.CancelIoEx(p.handle, &o)
			var n uint32
			_ = windows.GetOverlappedResult(p.handle, &o, &n, true)
			return fmt.Errorf("broker stopped")
		default:
		}
	}
}

// A periodic idle reconnect releases the input state on lost APPs. Calls never
// retry a failed input operation, since delivery may already have happened.
type rpcClient struct {
	mu      sync.Mutex
	p       *pipe
	session uint32
	digest  [32]byte
	channel string
	frame   []byte
}

func (c *rpcClient) closeLocked() {
	if c.p != nil {
		c.p.Close()
		c.p = nil
	}
	c.frame = nil
}
func (c *rpcClient) Close() { c.mu.Lock(); defer c.mu.Unlock(); c.closeLocked() }
func (c *rpcClient) call(r request) (response, []byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r.Version = protocolVersion
	if c.p == nil {
		p, err := dialPipe(c.session, c.channel, c.digest)
		if err != nil {
			return response{}, nil, err
		}
		c.p = p
	}
	if err := writeJSON(c.p, r); err != nil {
		c.closeLocked()
		return response{}, nil, err
	}
	var reply response
	if err := readJSON(c.p, &reply); err != nil {
		c.closeLocked()
		return reply, nil, err
	}
	if reply.Version != protocolVersion || reply.Error != "" {
		if reply.Error == "" {
			reply.Error = "broker protocol mismatch"
		}
		return reply, nil, fmt.Errorf("%s", reply.Error)
	}
	if r.Op != "frame" {
		if reply.Bytes != 0 {
			c.closeLocked()
			return reply, nil, fmt.Errorf("unexpected broker pixels")
		}
		return reply, nil, nil
	}
	if err := validateFrame(reply); err != nil {
		c.closeLocked()
		return reply, nil, err
	}
	if cap(c.frame) < reply.Bytes {
		c.frame = make([]byte, reply.Bytes)
	}
	pixels := c.frame[:reply.Bytes]
	if _, err := io.ReadFull(c.p, pixels); err != nil {
		c.closeLocked()
		return reply, nil, err
	}
	return reply, pixels, nil
}
