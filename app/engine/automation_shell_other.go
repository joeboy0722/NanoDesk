//go:build !windows

package engine

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"syscall"
	"time"

	"kvm/core/auth"
)

const (
	posixShellTimeout  = 30 * time.Second
	posixShellMaxBytes = 256 << 10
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
	cancel  context.CancelFunc
	pgid    int
	current *shellJob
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
	e.shellOnce.Do(func() { e.shell = newShellManager() })
	return e.shell
}

func resolvePosixShell() string {
	if _, err := os.Stat("/system/bin/sh"); err == nil {
		return "/system/bin/sh"
	}
	return "/bin/sh"
}

func (s *shellManager) stopLocked(w *shellWorker, reason string) {
	if w.cancel != nil {
		w.cancel()
		w.cancel = nil
	}
	if w.pgid > 0 {
		_ = syscall.Kill(-w.pgid, syscall.SIGKILL)
		w.pgid = 0
	}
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

func (e *Engine) automationBind(p *Peer, grant func() bool) bool {
	s := e.shellManager()
	s.mu.Lock()
	defer s.mu.Unlock()
	if grant == nil || !grant() {
		return false
	}
	h := e.host.Load()
	if h != nil && p.client != nil {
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
	}
	if !p.caller && p.link != nil {
		// 授權成功後才經加密通道補送直連候選位址以升級 P2P
		go func() { _ = p.link.PublishDirectCandidates() }()
	}
	return true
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

	shPath := resolvePosixShell()
	devNull, err := os.OpenFile(os.DevNull, os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		devNull.Close()
		return nil, err
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		devNull.Close()
		outR.Close()
		outW.Close()
		return nil, err
	}

	// 使用 syscall.ForkExec 避開 Go 1.25 os/exec.Start() 呼叫 pidfd_open(434)，
	// 防止 Android 9 (API 28) seccomp-bpf 觸發 SIGSYS 終止進程。
	pid, err := syscall.ForkExec(
		shPath,
		[]string{shPath, "-c", script},
		&syscall.ProcAttr{
			Env:   os.Environ(),
			Files: []uintptr{devNull.Fd(), outW.Fd(), errW.Fd()},
			Sys:   &syscall.SysProcAttr{Setpgid: true},
		},
	)
	devNull.Close()
	outW.Close()
	errW.Close()
	if err != nil {
		outR.Close()
		errR.Close()
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), posixShellTimeout)
	j := &shellJob{ID: automationID(), State: "running"}
	w.jobs[j.ID] = j
	w.current = j
	w.cancel = cancel
	w.pgid = pid

	go s.runPosixJob(ctx, cancel, w, j, pid, outR, errR)
	return map[string]any{"job_id": j.ID, "state": "running"}, nil
}

func (s *shellManager) runPosixJob(
	ctx context.Context,
	cancel context.CancelFunc,
	w *shellWorker,
	j *shellJob,
	pid int,
	stdout, stderr *os.File,
) {
	defer cancel()
	defer stdout.Close()
	defer stderr.Close()

	var wg sync.WaitGroup
	var nextCursor uint64
	readStream := func(streamName string, r io.Reader) {
		defer wg.Done()
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 4096), 64<<10)
		for sc.Scan() {
			text := sc.Text()
			if len(text) > 4096 {
				text = text[:4096] + " [line truncated]"
			}
			s.mu.Lock()
			if j.bytes+len(text) <= posixShellMaxBytes {
				nextCursor++
				j.Lines = append(j.Lines, shellLine{
					Cursor: nextCursor,
					Stream: streamName,
					Text:   text,
				})
				j.bytes += len(text)
			} else {
				j.Truncated = true
			}
			s.mu.Unlock()
		}
	}

	wg.Add(2)
	go readStream("stdout", stdout)
	go readStream("stderr", stderr)

	type waitRes struct {
		ws  syscall.WaitStatus
		err error
	}
	doneWait := make(chan waitRes, 1)
	go func() {
		wg.Wait()
		var ws syscall.WaitStatus
		_, err := syscall.Wait4(pid, &ws, 0, nil)
		doneWait <- waitRes{ws: ws, err: err}
	}()

	var res waitRes
	timedOut := false
	select {
	case res = <-doneWait:
	case <-ctx.Done():
		timedOut = errors.Is(ctx.Err(), context.DeadlineExceeded)
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		res = <-doneWait
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	w.pgid = 0
	w.cancel = nil
	if w.current == j {
		w.current = nil
	}
	if j.State != "running" {
		return
	}
	if timedOut {
		ok := false
		j.State = "failed"
		j.Success = &ok
		j.Error = "TIMEOUT"
		return
	}
	exitCode := 0
	ok := true
	if res.err != nil {
		ok = false
		exitCode = -1
		j.Error = res.err.Error()
	} else if res.ws.Exited() {
		exitCode = res.ws.ExitStatus()
		ok = (exitCode == 0)
	} else if res.ws.Signaled() {
		ok = false
		exitCode = 128 + int(res.ws.Signal())
	}
	j.Success = &ok
	j.NativeExit = &exitCode
	if ok {
		j.State = "completed"
	} else {
		j.State = "failed"
	}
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
		s.stopLocked(w, "CANCELLED: process group terminated")
	}
	return map[string]any{"job_id": id, "state": w.jobs[id].State}, nil
}

func (s *shellManager) listJobs(owner string) []WorkItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []WorkItem
	if w := s.owners[owner]; w != nil {
		for _, j := range w.jobs {
			out = append(out, WorkItem{j.ID, "shell", j.State, "POSIX sh " + j.Error})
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
