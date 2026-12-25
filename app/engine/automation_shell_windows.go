package engine

import (
	"bufio"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"kvm/core/auth"
)

type shellLine struct {
	Cursor uint64 `json:"cursor"`
	Stream string `json:"stream"`
	Text   string `json:"text"`
}
type shellJob struct {
	ID         string      `json:"job_id"`
	State      string      `json:"state"`
	Success    *bool       `json:"script_success,omitempty"`
	NativeExit *int        `json:"native_exit_code,omitempty"`
	Error      string      `json:"error,omitempty"`
	Lines      []shellLine `json:"lines,omitempty"`
	Cursor     uint64      `json:"cursor"`
	Truncated  bool        `json:"truncated"`
	bytes      int
}
type shellWorker struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	job     windows.Handle
	current *shellJob
	secret  string
	jobs    map[string]*shellJob
	token   string
}
type shellManager struct {
	mu     sync.Mutex
	owners map[string]*shellWorker
	closed bool
}

func newShellManager() *shellManager { return &shellManager{owners: map[string]*shellWorker{}} }
func (e *Engine) shellManager() *shellManager {
	e.shellOnce.Do(func() {
		e.shell = newShellManager()
		go func() {
			tick := time.NewTicker(250 * time.Millisecond)
			defer tick.Stop()
			for {
				select {
				case <-e.ctx.Done():
					e.shell.close()
					return
				case <-tick.C:
					e.shell.mu.Lock()
					for _, w := range e.shell.owners {
						if w.cmd != nil {
							role, ok := e.mgr.ValidateToken(w.token)
							if !ok || role != auth.RoleAdmin {
								e.shell.stopLocked(w, "PERMISSION_REVOKED")
							}
						}
					}
					e.shell.mu.Unlock()
				}
			}
		}()
	})
	return e.shell
}
func (s *shellManager) stopLocked(w *shellWorker, reason string) {
	if w.job != 0 {
		windows.CloseHandle(w.job)
		w.job = 0
	}
	if w.stdin != nil {
		w.stdin.Close()
		w.stdin = nil
	}
	if w.cmd != nil && w.cmd.Process != nil {
		_ = w.cmd.Process.Kill()
	}
	w.cmd = nil
	if w.current != nil && w.current.State == "running" {
		w.current.State = "stopped"
		w.current.Error = reason
	}
	w.current = nil
}
func (s *shellManager) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	for _, w := range s.owners {
		s.stopLocked(w, "HOST_EXITED")
	}
}

// Binding is updated under the same lock as host Grant, so replacing a full
// authorization token cannot be mistaken for a temporary permission downgrade.
func (e *Engine) automationBind(p *Peer, grant func() bool) bool {
	s := e.shellManager()
	s.mu.Lock()
	defer s.mu.Unlock()
	if !grant() {
		return false
	}
	h := e.host.Load()
	token, role := h.AutomationCredential(p.client)
	if role < auth.RoleAdmin && e.transfers != nil {
		go e.transfers.pauseRole(p.automationOwner, int(role))
	}
	if w := s.owners[p.automationOwner]; w != nil {
		w.token = token
		if role != auth.RoleAdmin {
			s.stopLocked(w, "PERMISSION_REVOKED")
		}
	}
	if !p.caller && p.link != nil {
		// 授權成功後才經加密通道補送直連候選位址以升級 P2P
		go func() { _ = p.link.PublishDirectCandidates() }()
	}
	return true
}
func (s *shellManager) startLocked(w *shellWorker) error {
	secret := automationID()
	w.secret = secret
	// Dot-source in one persistent PowerShell scope; stream records rather than
	// collecting the entire pipeline. LASTEXITCODE is reset for every script.
	wrapper := `[Console]::InputEncoding=New-Object System.Text.UTF8Encoding($false)
[Console]::OutputEncoding=New-Object System.Text.UTF8Encoding($false)
$ProgressPreference='SilentlyContinue'
while($null -ne ($__ndline=[Console]::ReadLine())) {
 try {
  $__ndreq=ConvertFrom-Json $__ndline
  $__ndid=[string]$__ndreq.id
  $global:LASTEXITCODE=$null
  $__ndok=$true; $__nderr=$null
  try {
   . ([ScriptBlock]::Create([string]$__ndreq.script)) *>&1 | ForEach-Object {
    $__ndstream='stdout';if($_ -is [System.Management.Automation.ErrorRecord]){$__ndstream='stderr';$__ndok=$false;$__nderr=[string]$_}
    $__ndtext=[string]$_;if($__ndtext.Length -gt 4096){$__ndtext=$__ndtext.Substring(0,4096)+' [line truncated]'}
    [Console]::WriteLine('SECRET'+(ConvertTo-Json -Compress @{id=$__ndid;kind='line';stream=$__ndstream;text=$__ndtext}))
   }
  } catch { $__ndok=$false;$__nderr=[string]$_ }
  $__ndexit=$global:LASTEXITCODE
  if($__nderr -and $__nderr.Length -gt 4096){$__nderr=$__nderr.Substring(0,4096)}
  [Console]::WriteLine('SECRET'+(ConvertTo-Json -Compress @{id=$__ndid;kind='done';success=$__ndok;native_exit=$__ndexit;error=$__nderr}))
 } catch { [Console]::WriteLine('SECRET'+(ConvertTo-Json -Compress @{id=$__ndid;kind='done';success=$false;error=[string]$_})) }
}
`
	wrapper = strings.ReplaceAll(wrapper, "SECRET", secret)
	chars := utf16.Encode([]rune(wrapper))
	encoded := make([]byte, len(chars)*2)
	for i, v := range chars {
		binary.LittleEndian.PutUint16(encoded[i*2:], v)
	}
	cmd := exec.Command("powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-EncodedCommand", base64.StdEncoding.EncodeToString(encoded))
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return err
	}
	// PowerShell stream errors are framed inside the wrapper. Startup diagnostics
	// are discarded rather than leaking unbounded stderr or blocking the process.
	cmd.Stderr = io.Discard
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		in.Close()
		return err
	}
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		windows.CloseHandle(job)
		in.Close()
		return err
	}
	if err = cmd.Start(); err != nil {
		windows.CloseHandle(job)
		in.Close()
		return err
	}
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err == nil {
		err = windows.AssignProcessToJobObject(job, process)
		windows.CloseHandle(process)
	}
	if err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		windows.CloseHandle(job)
		in.Close()
		return err
	}
	w.cmd, w.stdin, w.job = cmd, in, job
	go s.read(w, cmd, out, secret)
	return nil
}
func (s *shellManager) read(w *shellWorker, cmd *exec.Cmd, out io.Reader, secret string) {
	scan := bufio.NewScanner(out)
	scan.Buffer(make([]byte, 8192), 64<<10)
	for scan.Scan() {
		line := scan.Text()
		if !strings.HasPrefix(line, secret) {
			continue
		}
		var msg struct {
			ID, Kind, Stream, Text, Error string
			Success                       bool
			NativeExit                    *int `json:"native_exit"`
		}
		if json.Unmarshal([]byte(strings.TrimPrefix(line, secret)), &msg) != nil {
			continue
		}
		s.mu.Lock()
		j := w.jobs[msg.ID]
		if w.cmd == cmd && j != nil && j == w.current && j.State == "running" {
			if msg.Kind == "line" {
				j.Cursor++
				j.Lines = append(j.Lines, shellLine{j.Cursor, msg.Stream, msg.Text})
				j.bytes += len(msg.Text)
				for len(j.Lines) > 2048 || j.bytes > 1<<20 {
					j.bytes -= len(j.Lines[0].Text)
					j.Lines = j.Lines[1:]
					j.Truncated = true
				}
			} else if msg.Kind == "done" {
				j.State = "finished"
				j.Success = &msg.Success
				j.NativeExit = msg.NativeExit
				j.Error = msg.Error
				w.current = nil
			}
		}
		s.mu.Unlock()
	}
	// A malformed/unbounded line or explicit 'exit' terminates this runspace.
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	s.mu.Lock()
	if w.cmd == cmd {
		s.stopLocked(w, "SHELL_EXITED: persistent state was lost")
	}
	s.mu.Unlock()
}
func (s *shellManager) execute(owner, token, script string, allowed func() bool) (any, error) {
	if owner == "" || len(script) == 0 || len(script) > 64<<10 {
		return nil, fmt.Errorf("INVALID_SCRIPT")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, fmt.Errorf("HOST_EXITED")
	}
	if !allowed() {
		return nil, fmt.Errorf("HUMAN_STOPPED")
	}
	w := s.owners[owner]
	if w == nil {
		if len(s.owners) >= 16 {
			return nil, fmt.Errorf("SHELL_LIMIT")
		}
		w = &shellWorker{jobs: map[string]*shellJob{}}
		s.owners[owner] = w
	}
	w.token = token
	if w.current != nil {
		return nil, fmt.Errorf("SHELL_BUSY")
	}
	if len(w.jobs) >= 32 {
		return nil, fmt.Errorf("SHELL_JOB_LIMIT: remove completed jobs from human work list")
	}
	if w.cmd == nil {
		if err := s.startLocked(w); err != nil {
			return nil, err
		}
	}
	if !allowed() {
		return nil, fmt.Errorf("HUMAN_STOPPED")
	}
	j := &shellJob{ID: automationID(), State: "running"}
	w.jobs[j.ID] = j
	w.current = j
	data, _ := json.Marshal(map[string]string{"id": j.ID, "script": script})
	data = append(data, '\n')
	// stdin payload is bounded; the worker is idle and reads before executing.
	if _, err := w.stdin.Write(data); err != nil {
		s.stopLocked(w, "SHELL_WRITE_FAILED")
		return nil, err
	}
	return map[string]any{"job_id": j.ID, "state": "running"}, nil
}
func (s *shellManager) output(owner, id string, cursor uint64) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.owners[owner]
	if w == nil || w.jobs[id] == nil {
		return nil, fmt.Errorf("JOB_NOT_FOUND")
	}
	j := w.jobs[id]
	copyJob := *j
	copyJob.Lines = nil
	bytes := 0
	for _, line := range j.Lines {
		if line.Cursor > cursor {
			if bytes+len(line.Text) > 48<<10 {
				break
			}
			copyJob.Lines = append(copyJob.Lines, line)
			bytes += len(line.Text)
		}
	}
	if len(copyJob.Lines) > 0 {
		copyJob.Cursor = copyJob.Lines[len(copyJob.Lines)-1].Cursor
	}
	return copyJob, nil
}
func (s *shellManager) cancel(owner, id string) (any, error) {
	return s.cancelGuard(owner, id, func() bool { return true })
}
func (s *shellManager) cancelGuard(owner, id string, allowed func() bool) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !allowed() {
		return nil, fmt.Errorf("HUMAN_STOPPED")
	}
	w := s.owners[owner]
	if w == nil || w.jobs[id] == nil {
		return nil, fmt.Errorf("JOB_NOT_FOUND")
	}
	if w.current == w.jobs[id] {
		s.stopLocked(w, "CANCELLED: persistent state was reset")
	}
	return map[string]any{"job_id": id, "state": w.jobs[id].State}, nil
}

func (s *shellManager) listJobs(owner string) []WorkItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []WorkItem
	if w := s.owners[owner]; w != nil {
		for _, j := range w.jobs {
			out = append(out, WorkItem{j.ID, "shell", j.State, "PowerShell " + j.Error})
		}
	}
	return out
}

func (s *shellManager) removeJob(owner, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.owners[owner]
	if w == nil || w.jobs[id] == nil {
		return fmt.Errorf("JOB_NOT_FOUND")
	}
	if w.current == w.jobs[id] {
		return fmt.Errorf("JOB_RUNNING")
	}
	delete(w.jobs, id)
	return nil
}
func (p *Peer) automationShell(r AutomationReply) (any, error) {
	if p.automationRole() != auth.RoleAdmin {
		return nil, fmt.Errorf("PERMISSION_DENIED")
	}
	s := p.engine.shellManager()
	h := p.engine.host.Load()
	p.mu.Lock()
	c := p.client
	p.mu.Unlock()
	token, role := h.AutomationCredential(c)
	if role != auth.RoleAdmin {
		return nil, fmt.Errorf("PERMISSION_DENIED")
	}
	var args struct {
		Script string `json:"script"`
		JobID  string `json:"job_id"`
		Cursor uint64 `json:"cursor"`
	}
	if json.Unmarshal(r.Args, &args) != nil {
		return nil, fmt.Errorf("INVALID_ARGUMENTS")
	}
	allowed := func() bool { return p.automationAllowed(r) && p.automationRole() == auth.RoleAdmin }
	if !allowed() {
		return nil, fmt.Errorf("HUMAN_STOPPED")
	}
	switch r.Action {
	case "shell_execute":
		return s.execute(p.automationOwner, token, args.Script, allowed)
	case "shell_output":
		return s.output(p.automationOwner, args.JobID, args.Cursor)
	case "shell_cancel":
		return s.cancelGuard(p.automationOwner, args.JobID, allowed)
	}
	return nil, fmt.Errorf("INVALID_ACTION")
}
