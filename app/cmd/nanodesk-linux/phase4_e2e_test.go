//go:build linux && !android && cgo

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"kvm/app/automcp"
	"kvm/app/engine"
	"kvm/core/clipboard"
	"kvm/core/identity"
)

func TestNautilusMultiWindowAndTabResolution(t *testing.T) {
	dirA := t.TempDir()
	dirB := filepath.Join(dirA, "中文 目錄")
	dirC := filepath.Join(dirA, "tab two")
	_ = os.MkdirAll(dirB, 0755)
	_ = os.MkdirAll(dirC, 0755)

	dbusOut := "({'/org/gnome/Nautilus/window/1': ['file://" + dirA + "'], " +
		"'/org/gnome/Nautilus/window/2': ['file://" + dirB + "', 'file://" + dirC + "']},)"

	if got := matchNautilusWindowDir(dbusOut, "/org/gnome/Nautilus/window/2", "tab two"); got != dirC {
		t.Fatalf("多視窗多分頁匹配失敗: got=%q want=%q", got, dirC)
	}
	if got := matchNautilusWindowDir(dbusOut, "/org/gnome/Nautilus/window/2", "中文 目錄"); got != dirB {
		t.Fatalf("中文目錄分頁匹配失敗: got=%q want=%q", got, dirB)
	}
	if got := matchNautilusWindowDir(dbusOut, "/org/gnome/Nautilus/window/1", ""); got != dirA {
		t.Fatalf("單分頁視窗匹配失敗: got=%q want=%q", got, dirA)
	}
}

func TestPhase4GlobalAndSessionMCPAuthAndLifecycle(t *testing.T) {
	dir := t.TempDir()
	state, err := identity.LoadPath(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	state.Settings.Server = "https://127.0.0.1:18443"
	state.Settings.FullRemoteAuth = true
	state.Settings.GlobalMCPPort = 37910
	state.Settings.GlobalMCPToken = "tok-global-test"
	state.Settings.SessionMCPPort = 37911
	state.Settings.SessionMCPToken = "tok-session-test"

	eng, err := engine.NewWithServices(state, engine.Services{})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()

	m := newMCPUI(eng)
	defer m.closeAll()
	m.syncFullRemoteAuth(state.Settings)

	if m.global == nil || m.alwaysOn == nil {
		t.Fatal("Global 或 Session MCP 端點未啟動")
	}

	// 1. Verify Token isolation (401 without Bearer token)
	reqBody := bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	resp, err := http.Post("http://127.0.0.1:37910/mcp", "application/json", reqBody)
	if err != nil {
		t.Fatalf("HTTP 請求失敗: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("未帶 Token 應回傳 401，實際 %d", resp.StatusCode)
	}

	// 2. Verify Global MCP tools/call -> status with valid token
	callPayload := map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "status",
			"arguments": map[string]any{},
		},
	}
	raw, _ := json.Marshal(callPayload)
	req, _ := http.NewRequest(http.MethodPost, "http://127.0.0.1:37910/mcp", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer tok-global-test")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Global MCP status 呼叫失敗: %v", err)
	}
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("Global MCP status 應回傳 200，實際 %d", resp2.StatusCode)
	}

	// 3. Verify Human Emergency Stop lock & clear
	m.stop("sess-1")
	if !m.humanStoppedLock {
		t.Fatal("緊急停止應設定 humanStoppedLock")
	}
	m.clearHumanLock()
	if m.humanStoppedLock {
		t.Fatal("解除鎖定應清除 humanStoppedLock")
	}

	// 4. Verify Session endpoint states (pending/approve/reject/stop) & Token isolation
	ep, err := automcp.Open(automcp.Config{
		Session:  "sess-local",
		RemoteID: "1234567890",
		Remote:   &testFakeRemote{},
	})
	if err != nil {
		t.Fatalf("automcp.Open 失敗: %v", err)
	}
	defer ep.Close()
	// 未授權時請求應失敗或為 idle；發出 Request() 後應為 pending，核准後應轉為 active
	if st := ep.Request(); st.Status != "pending" {
		t.Fatalf("Request() 後預期 pending，實際 %+v", st)
	}
	if err := ep.Approve(true); err != nil {
		t.Fatalf("授權失敗: %v", err)
	}
	if st := ep.State(); st.Status != "active" {
		t.Fatalf("預期 active，實際 %+v", st)
	}
	// Session MCP Token 隔離驗證：錯誤 Token 應回 401，正確 Token 應回 200
	sReqBad, _ := http.NewRequest(http.MethodPost, ep.URL, bytes.NewReader(raw))
	sReqBad.Header.Set("Authorization", "Bearer wrong-session-token")
	sReqBad.Header.Set("Content-Type", "application/json")
	sRespBad, err := http.DefaultClient.Do(sReqBad)
	if err != nil {
		t.Fatalf("Session MCP 請求失敗: %v", err)
	}
	_ = sRespBad.Body.Close()
	if sRespBad.StatusCode != http.StatusUnauthorized {
		t.Fatalf("Session MCP 錯誤 Token 應回 401，實際 %d", sRespBad.StatusCode)
	}

	sReqOK, _ := http.NewRequest(http.MethodPost, ep.URL, bytes.NewReader(raw))
	sReqOK.Header.Set("Authorization", "Bearer "+ep.Token)
	sReqOK.Header.Set("Content-Type", "application/json")
	sReqOK.Header.Set("Accept", "application/json, text/event-stream")
	sRespOK, err := http.DefaultClient.Do(sReqOK)
	if err != nil {
		t.Fatalf("Session MCP 正確 Token 請求失敗: %v", err)
	}
	_ = sRespOK.Body.Close()
	if sRespOK.StatusCode != http.StatusOK {
		t.Fatalf("Session MCP 正確 Token 應回 200，實際 %d", sRespOK.StatusCode)
	}

	// 拒絕 / 停止驗證
	ep.Stop("manual stop")
	if st := ep.State(); st.Status != "stopped" {
		t.Fatalf("Stop 後預期 stopped，實際 %+v", st)
	}
	if st := ep.Request(); st.Status != "pending" {
		t.Fatalf("再次 Request() 後預期 pending，實際 %+v", st)
	}
	if err := ep.Approve(false); err != nil {
		t.Fatalf("拒絕授權失敗: %v", err)
	}
	if st := ep.State(); st.Status != "denied" {
		t.Fatalf("拒絕後預期 denied，實際 %+v", st)
	}
	ep.SetHumanLock(true)
	if !ep.HumanLocked() {
		t.Fatal("應設定 HumanLocked")
	}
}

type testFakeRemote struct{}

func (f *testFakeRemote) AutomationCall(_ context.Context, _, _ string, _ uint64, action string, _ any) (json.RawMessage, error) {
	if action == "hello" {
		return json.RawMessage(`{"version":1,"role":3}`), nil
	}
	return json.RawMessage(`{"ok":true}`), nil
}

func (f *testFakeRemote) AutomationGrant(context.Context, string, string) (uint64, error) {
	return 1, nil
}

func (f *testFakeRemote) AutomationStop(context.Context, string, string) error {
	return nil
}

func (f *testFakeRemote) AutomationStartTransfer(context.Context, string, string, uint64, engine.TransferArgs, bool) (any, error) {
	return nil, nil
}

func (f *testFakeRemote) AutomationTransfer(context.Context, string, string, string) (any, error) {
	return nil, nil
}

func TestLinuxFileOfferAndX11ClipboardRoundTrip(t *testing.T) {
	if os.Getenv("DISPLAY") == "" || !clipboard.RegisterLinuxClipboard() {
		t.Skip("DISPLAY 或 X11 不可用")
	}

	srcDir := t.TempDir()
	subDir := filepath.Join(srcDir, "中文 資料夾")
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatal(err)
	}
	f1 := filepath.Join(srcDir, "single space.bin")
	f2 := filepath.Join(subDir, "測試 檔案.bin")
	b1 := make([]byte, 32*1024)
	b2 := make([]byte, 16*1024)
	_, _ = rand.Read(b1)
	_, _ = rand.Read(b2)
	_ = os.WriteFile(f1, b1, 0600)
	_ = os.WriteFile(f2, b2, 0600)

	offer, err := clipboard.NewFileOffer([]string{f1, subDir}, 10<<20)
	if err != nil {
		t.Fatalf("NewFileOffer 失敗: %v", err)
	}
	items := offer.Items()
	if len(items) < 3 {
		t.Fatalf("預期至少 3 項，實際 %d", len(items))
	}

	if _, err := clipboard.NewFileOffer([]string{f1}, 1024); err == nil {
		t.Fatal("超過大小上限應拒絕")
	}

	sym := filepath.Join(srcDir, "bad_link")
	if err := os.Symlink(f1, sym); err == nil {
		if _, err := clipboard.NewFileOffer([]string{sym}, 10<<20); err == nil {
			t.Fatal("符號連結應被拒絕")
		}
	}

	seq, err := clipboard.PublishClipboardFiles(items, clipboard.FormatBatch{"PreferredDropEffect": {1, 0, 0, 0}}, 0, func(idx int, offset int64, dst []byte) (int, error) {
		f, err := offer.Open(idx)
		if err != nil {
			return 0, err
		}
		defer f.Close()
		return f.ReadAt(dst, offset)
	})
	if err != nil {
		t.Fatalf("PublishClipboardFiles 失敗: %v", err)
	}
	if !clipboard.IsRemoteSequence(seq) {
		t.Fatalf("遠端發布後應標記 IsRemoteSequence(%d) 以防循環同步", seq)
	}

	gotPaths, err := clipboard.ReadFileDrop()
	if err != nil || len(gotPaths) != 2 {
		t.Fatalf("ReadFileDrop 失敗: paths=%v err=%v", gotPaths, err)
	}
	got1, err := os.ReadFile(gotPaths[0])
	if err != nil || sha256.Sum256(got1) != sha256.Sum256(b1) {
		t.Fatalf("單檔 SHA256 不符")
	}
	got2, err := os.ReadFile(filepath.Join(gotPaths[1], "測試 檔案.bin"))
	if err != nil || !bytes.Equal(got2, b2) {
		t.Fatalf("中文資料夾內檔案內容不符")
	}

	if err := clipboard.WriteText("文字保留測試"); err != nil {
		t.Fatalf("WriteText 失敗: %v", err)
	}
	if txt, err := clipboard.ReadText(); err != nil || txt != "文字保留測試" {
		t.Fatalf("ReadText 不符: %q err=%v", txt, err)
	}
}
