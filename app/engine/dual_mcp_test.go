package engine

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kvm/core/identity"
)

func TestFullRemoteAuthSettingsValidationAndPersistence(t *testing.T) {
	dir := t.TempDir()
	state, err := identity.LoadPath(filepath.Join(dir, "state.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if state.Settings.FullRemoteAuth {
		t.Fatal("FullRemoteAuth must default to false")
	}
	e, err := New(state)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()

	// 啟用完全遠端授權時禁止 port 0 或相同 port
	bad := e.Settings()
	bad.FullRemoteAuth = true
	bad.GlobalMCPPort = 0
	bad.SessionMCPPort = 27911
	if err := e.SaveSettings(bad); err == nil {
		t.Fatal("expected error for port 0 under FullRemoteAuth")
	}
	bad.GlobalMCPPort = 28000
	bad.SessionMCPPort = 28000
	if err := e.SaveSettings(bad); err == nil {
		t.Fatal("expected error for identical Global/Session MCP ports")
	}

	// 正確設定時自動產生持久化 Token
	good := e.Settings()
	good.Server = "https://signal.example.com:443"
	good.FullRemoteAuth = true
	good.GlobalMCPPort = 28100
	good.SessionMCPPort = 28101
	if err := e.SaveSettings(good); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}
	saved := e.Settings()
	if len(saved.GlobalMCPToken) != 64 || len(saved.SessionMCPToken) != 64 || saved.GlobalMCPToken == saved.SessionMCPToken {
		t.Fatalf("expected distinct 64-char tokens, got %q / %q", saved.GlobalMCPToken, saved.SessionMCPToken)
	}

	// 驗證 SavedComputer.AllowAI 預設關閉且於重連更新時保留
	pwd := "Secret123!"
	if err := e.RememberComputerWithKey(saved.Server, "1234567890", &pwd, make([]byte, 32)); err != nil {
		t.Fatal(err)
	}
	hist := e.History()
	if len(hist) != 1 || hist[0].AllowAI {
		t.Fatalf("expected AllowAI=false by default, got %+v", hist)
	}
	hist[0].AllowAI = true
	if err := e.UpdateComputer(hist[0]); err != nil {
		t.Fatal(err)
	}
	if err := e.RememberComputerWithKey(saved.Server, "1234567890", nil, make([]byte, 32)); err != nil {
		t.Fatal(err)
	}
	if !e.History()[0].AllowAI {
		t.Fatal("expected AllowAI=true to persist across RememberComputerWithKey")
	}
}

func TestShellPersistenceAcrossDisconnectAndIsolation(t *testing.T) {
	sm := newShellManager()
	defer sm.close()

	ownerA := "owner-device-a"
	ownerB := "owner-device-b"

	// 裝置 A 啟動一個背景指令，模擬執行期間斷線後重連查詢同一 job_id
	val, err := sm.execute(ownerA, "tok-a", "Start-Sleep -Milliseconds 300; Write-Output 'AFTER_RECONNECT'", func() bool { return true })
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	jobID := val.(map[string]any)["job_id"].(string)

	// 等待執行完成（模擬斷線期間背景持續跑完）
	deadline := time.Now().Add(8 * time.Second)
	var out shellJob
	for time.Now().Before(deadline) {
		res, err := sm.output(ownerA, jobID, 0)
		if err != nil {
			t.Fatal(err)
		}
		out = res.(shellJob)
		if out.State != "running" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if out.State == "running" {
		t.Fatalf("expected job to finish, got %+v", out)
	}
	found := false
	for _, l := range out.Lines {
		if strings.Contains(l.Text, "AFTER_RECONNECT") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected AFTER_RECONNECT output, got %+v", out.Lines)
	}

	// 切換至裝置 B 不得查詢裝置 A 的 job_id
	if _, err := sm.output(ownerB, jobID, 0); err == nil || !strings.Contains(err.Error(), "JOB_NOT_FOUND") {
		t.Fatalf("expected JOB_NOT_FOUND for ownerB, got %v", err)
	}

	// 模擬遠端電腦重啟（新建 shellManager），舊 job_id 應失效
	rebooted := newShellManager()
	defer rebooted.close()
	if _, err := rebooted.output(ownerA, jobID, 0); err == nil || !strings.Contains(err.Error(), "JOB_NOT_FOUND") {
		t.Fatalf("expected JOB_NOT_FOUND after reboot, got %v", err)
	}
}
