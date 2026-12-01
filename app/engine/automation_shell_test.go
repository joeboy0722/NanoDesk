package engine

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPersistentPowerShellStateAndCancellation(t *testing.T) {
	s := newShellManager()
	defer s.close()
	run := func(script string) shellJob {
		t.Helper()
		v, err := s.execute("owner", "token", script, func() bool { return true })
		if err != nil {
			t.Fatal(err)
		}
		id := v.(map[string]any)["job_id"].(string)
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			v, err = s.output("owner", id, 0)
			if err != nil {
				t.Fatal(err)
			}
			j := v.(shellJob)
			if j.State != "running" {
				return j
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("shell timeout")
		return shellJob{}
	}
	dir := strings.ReplaceAll(filepath.ToSlash(t.TempDir()), "'", "''")
	j := run("$answer=41; Set-Location '" + dir + "'; Import-Module Microsoft.PowerShell.Management; $answer")
	if j.Success == nil || !*j.Success || len(j.Lines) == 0 {
		t.Fatalf("first script: %+v", j)
	}
	j = run("$answer+1; (Get-Location).Path; (Get-Module Microsoft.PowerShell.Management).Name")
	raw, _ := json.Marshal(j)
	if !strings.Contains(string(raw), "42") || !strings.Contains(string(raw), "Microsoft.PowerShell.Management") {
		t.Fatalf("state lost: %s", raw)
	}
	if j.NativeExit != nil {
		t.Fatal("stale native exit code")
	}
	j = run("cmd.exe /c exit 7")
	if j.NativeExit == nil || *j.NativeExit != 7 {
		t.Fatalf("native exit: %+v", j)
	}
	j = run("'next'")
	if j.NativeExit != nil {
		t.Fatal("LASTEXITCODE leaked between jobs")
	}
	j = run("throw 'expected test error'")
	if j.Success == nil || *j.Success || !strings.Contains(j.Error, "expected test error") {
		t.Fatalf("script error: %+v", j)
	}
	j = run("$ErrorActionPreference='Continue'; Write-Error 'nonterminating test error'; 'still running'")
	if j.Success == nil || *j.Success || !strings.Contains(j.Error, "nonterminating test error") {
		t.Fatalf("nonterminating error: %+v", j)
	}
	if _, err := s.output("different-owner", j.ID, 0); err == nil {
		t.Fatal("owner isolation bypassed")
	}
	v, err := s.execute("owner", "token", "Start-Sleep -Seconds 60", func() bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	id := v.(map[string]any)["job_id"].(string)
	if _, err = s.cancel("owner", id); err != nil {
		t.Fatal(err)
	}
	v, err = s.output("owner", id, 0)
	if err != nil || v.(shellJob).State != "stopped" {
		t.Fatalf("cancel: %v %v", v, err)
	}
}
