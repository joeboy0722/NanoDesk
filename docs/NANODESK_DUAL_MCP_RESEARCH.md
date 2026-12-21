# NanoDesk 雙 MCP 架構可行性研究報告

> **研究範圍與限制聲明**：本文件僅針對 NanoDesk 現有原始碼、官方文件及公開技術資料進行架構分析與規劃，**未修改任何現有程式碼**。文中所有事實均嚴格區分為「**【原始碼確認】**」、「**【官方文件／公開資料確認】**」、「**【技術推測】**」與「**【待實機驗證】**」。

---

## 1. 現有 MCP 架構及生命週期分析

### 1.1 實際實作與文件差異
- **【原始碼確認】** 儘管 [MCP.md](file:///d:/KVM/MCP.md#L13) 與 [go.mod](file:///d:/KVM/go.mod#L22) 提及官方 Go MCP SDK（`github.com/modelcontextprotocol/go-sdk v1.7.0 // indirect`），但目前實際運行的 [app/automcp/protocol.go](file:///d:/KVM/app/automcp/protocol.go#L50-L288) 採用的是**自研輕量無狀態 JSON-RPC 2.0 `mcpServer`**，而非 Go MCP SDK。
- **【原始碼確認】** `mcpServer.ServeHTTP` 僅接受 `HTTP POST /mcp`（[app/automcp/protocol.go](file:///d:/KVM/app/automcp/protocol.go#L187-L205)），不支援 `GET /mcp` SSE 串流、`Mcp-Session-Id` 或伺服器主動推送 `notifications/tools/list_changed`。通知類請求（`notifications/*` 或無 `id`）直接回傳 `202 Accepted`。

### 1.2 MCP Server 啟動、停止與銷毀流程
- **【原始碼確認】** MCP 生命週期由 GUI 執行緒上的 `mcpUI`（[app/mcp.go](file:///d:/KVM/app/mcp.go#L13-L174)）管理，並透過 `events chan func()` 接收背景網路執行緒的狀態更新，於 [app/main.go](file:///d:/KVM/app/main.go#L308) 的主迴圈 `mcpUI.drain()` 執行。
- **啟動流程**：
  1. 遠端分頁完成授權（`v.role > 0`）後，使用者在遠端工具列點擊「AI」並按「啟用 MCP」，觸發原生 UI 事件 `ev.Kind == 50`（[app/main.go](file:///d:/KVM/app/main.go#L337-L340)）。
  2. `mcpUI.enable(sid, id, port)`（[app/mcp.go](file:///d:/KVM/app/mcp.go#L43-L77)）在背景 Goroutine 呼叫 `automcp.Open(cfg)`（[app/automcp/endpoint.go](file:///d:/KVM/app/automcp/endpoint.go#L70-L100)）。
  3. `automcp.Open` 先透過 `cfg.Remote.AutomationCall(ctx, cfg.Session, "", 0, "hello", nil)` 向被控端確認 `version == 1` 與 `role >= 1`。
  4. 綁定 `127.0.0.1:<Port>`（`Port == 0` 時由 OS 指派空閒埠），並呼叫 `randomID()` 產生隨機 64 字元 hex Bearer Token。
  5. 建立 `mcpServer`、註冊 24 個工具（`ep.tools(srv)`）、啟動 `http.Server`（包覆 `ep.protect` 中介層驗證 `127.0.0.1`、`Host`、`Origin` 與 `Bearer Token`，限制並發 16 個 HTTP 請求與 1 MiB body）及 500 ms 間隔的 `ep.heartbeat()`。
- **停止與銷毀流程**：
  - **暫停控制（`Stop`）**：實體 `Esc` 或 UI 停止按鈕（`ev.Kind == 53`）呼叫 `Endpoint.Stop`（[app/automcp/endpoint.go](file:///d:/KVM/app/automcp/endpoint.go#L213-L242)），同步遞增 `e.revision`、取消 `e.active` context、將狀態改為 `stopped`，並於背景透過 `automation-stop` 優先通道發送 `AutomationStop` 給被控端釋放控制權。**HTTP Listener 保持開啟**，僅保留 `get_control_state` 與 `request_control` 可用。
  - **關閉銷毀（`Close`）**：使用者關閉 MCP（`ev.Kind == 57`）、關閉遠端分頁（`ev.Kind == 59`）或遠端連線中斷（`Engine` 發出 `"closed"` 事件，[app/main.go](file:///d:/KVM/app/main.go#L610-L622)）時，呼叫 `mcpUI.close(sid)`，進而呼叫 `ep.Stop` 與 `ep.Close()`（[app/automcp/endpoint.go](file:///d:/KVM/app/automcp/endpoint.go#L243-L255)），關閉 `e.done` 停止心跳並 `e.server.Shutdown(ctx)` 釋放監聽埠。程式退出時 `defer mcpUI.closeAll()` 關閉所有端點。

### 1.3 PowerShell Runspace 與遠端斷線清理行為
- **【原始碼確認】** 被控端 PowerShell 由 `shellManager`（[app/engine/automation_shell_windows.go](file:///d:/KVM/app/engine/automation_shell_windows.go#L47-L111)）管理，依 `p.automationOwner`（被控端與控制端連線時，控制端 Ed25519 公鑰的 SHA-256 hex，見 [app/engine/engine.go](file:///d:/KVM/app/engine/engine.go#L610-L611)）隔離 `shellWorker`。
- **【原始碼確認】** `shellWorker` 啟動單一常駐 `powershell.exe -NoLogo -NoProfile -NonInteractive -ExecutionPolicy Bypass -EncodedCommand ...`，並綁定 Windows Job Object（`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`），透過 stdin/stdout JSON 行協定保留工作目錄、變數與模組。
- **【原始碼確認】** `shellManager` 每 250 ms 輪詢 `e.mgr.ValidateToken(w.token)`：若權限被撤銷或降級為非 `RoleAdmin`，立即呼叫 `stopLocked` 終止程序；若僅是**網路斷線**（`Peer.Close()`，[app/engine/engine.go](file:///d:/KVM/app/engine/engine.go#L1079-L1142)），`Peer.closeAutomation()` 會取消未完成 RPC 並暫停檔案傳輸，但**保留 `shellManager` 中的 `shellWorker` 繼續執行**；只有當被控端 APP 真正關閉（`e.ctx.Done()` -> `e.shell.close()`）時才會殺掉所有 PowerShell 程序。

---

## 2. 現有連線及授權流程分析

### 2.1 控制端連線與自動登入流程
- **【原始碼確認】** 連線建立與發起位於 [app/main.go](file:///d:/KVM/app/main.go#L181-L203) 的 `connect(id string, saved bool)` 閉包：
  1. 檢查全域單例 `pendingConnection`（[app/pending.go](file:///d:/KVM/app/pending.go#L5-L24)），若已有待確認連線則拒絕。
  2. 產生 `tab := fmt.Sprintf("pending-%d", pendingNumber)`，呼叫 `e.ConnectAttempt(target, tab)`（[app/engine/engine.go](file:///d:/KVM/app/engine/engine.go#L465-L476)）透過信令 WebSocket 發送 `{"type":"connect","target":id,"attempt":tab}`。
  3. 若 `saved == true`，從 `e.History()` 尋找匹配的 `SavedComputer.Password` 暫存於 `pending.password`。
  4. 信令成功建立對等端後，`Engine.newPeer`（[app/engine/engine.go](file:///d:/KVM/app/engine.go#L541-L650)）會先進行 **TOFU 公鑰釘選檢查**（比對 `History` 中已存的 `PublicKey`），建立 `ndlink.Session` 並發出 `Event{Kind: "open", Attempt: m.Attempt, Session: m.Session, Text: m.Target}`。
  5. `app/main.go` 收到 `"open"` 後建立 `viewState` 並呼叫 `native.BindSession`；當 `control` DataChannel 就緒發出 `"ready"` 時（[app/main.go](file:///d:/KVM/app/main.go#L601-L607)），若 `v.autoPassword != ""` 則自動呼叫 `login(msg.Session, password)` 發送 `auth_login`。
  6. 收到 `auth_success` 後（[app/main.go](file:///d:/KVM/app/main.go#L665-L680)），設定 `v.role = m.Role`，並呼叫 `e.RememberComputerWithKey` 將密碼與公鑰存入 DPAPI 加密的 `%LOCALAPPDATA%\NanoDesk\state.bin`（[core/identity/state_windows.go](file:///d:/KVM/core/identity/state_windows.go#L91-L160)）。

### 2.2 被控端授權機制（持久化、無人值守與 MCP 權限）
- **【原始碼確認】** 被控端授權由 `auth.AuthManager`（[core/auth/auth.go](file:///d:/KVM/core/auth/auth.go#L67-L88)）與 `desktop.StreamHub`（[core/desktop/automation.go](file:///d:/KVM/core/desktop/automation.go#L24-L74)）負責：
  - **已支援持久化無人值守授權**：`identity.Settings`（[core/identity/state_windows.go](file:///d:/KVM/core/identity/state_windows.go#L17-L31)）已內建 `Unattended bool`、`ViewPassword`、`StandardPassword`、`AdminPassword`，並透過 Windows DPAPI（`CryptProtectData`）加密儲存於本機 `state.bin`。
  - **啟動套用**：`Engine.NewWithServices` -> `e.apply(s.Settings)`（[app/engine/engine.go](file:///d:/KVM/app/engine/engine.go#L166-L178)）會在啟動時自動載入無人值守密碼至 `e.mgr`；未啟用 `Unattended` 時密碼為空，僅能透過人工 `auth_request` 彈窗核准。
  - **MCP 操作權限綁定**：當控制端透過 `auth_login` 驗證成功，被控端呼叫 `e.automationBind(p, func() bool { return e.host.Load().Grant(c, token) })`（[app/engine/engine.go](file:///d:/KVM/app/engine/engine.go#L964)），將該連線綁定至對應 `auth.Role`（1=僅觀看、2=一般控制、3=完全控制）。所有 MCP 工具呼叫在被控端 `executeAutomation`（[app/engine/automation_host.go](file:///d:/KVM/app/engine/automation_host.go#L88-L162)）皆會即時驗證 `p.automationRole()`，**控制端無法自行偽造或擴大權限**。

### 2.3 本機 MCP 人工授權觸發位置
- **【原始碼確認】** 即使遠端已通過 `auth_login` 獲得 `RoleAdmin`，控制端本機 MCP 仍預設處於 `waiting` 狀態，必須：
  1. AI 呼叫 `request_control` -> `Endpoint.Request()`（[app/automcp/endpoint.go](file:///d:/KVM/app/automcp/endpoint.go#L140-L156)）將狀態設為 `pending`。
  2. 人員在 GUI 點擊「允許 AI 控制」（`ev.Kind == 52`）-> `mcpUI.approve(sid, true)` -> `Endpoint.Approve(true)`（[app/automcp/endpoint.go](file:///d:/KVM/app/automcp/endpoint.go#L159-L210)）。
  3. `Approve(true)` 產生隨機 32 字元 `grant`，呼叫 `AutomationGrant` 取得單調遞增 `generation`，並將狀態轉為 `active`。

---

## 3. 雙 MCP 架構可行性結論

### 3.1 NanoDesk 內部技術可行性：【原始碼確認】可行
- **Port／Transport／Session 衝突**：無衝突。`automcp.mcpServer` 為獨立 HTTP Handler，綁定不同 `127.0.0.1:<port>` 即可同時運行兩個以上獨立 MCP Server。
- **共用連線管理模組**：可共用 `engine.Engine`，但因 `Engine.Events` 目前僅由 `app/main.go` 單一消費，且 `pendingConnection` 為 GUI 執行緒單例，Global MCP 須透過「連線協調器（Connection Coordinator）」或投遞至 `mcpUI.events` 與 GUI 迴圈協作，不可直接搶讀 `e.Events`。
- **保留 Session MCP 實作**：可完整保留現有 24 個工具定義、RPC 通道、Shell 與檔案傳輸邏輯。
- **獨立運作與錯誤隔離**：Global MCP 綁定 APP 生命週期，無遠端連線時可正常回應 `connection_status` 與接受 `connect`；Session MCP 啟動失敗或遠端斷線時不影響 Global MCP 繼續運作及接受新的 `connect`。

### 3.2 關鍵技術限制與最小替代方案

儘管 NanoDesk 內部可同時運行兩個獨立 MCP Server，但「**僅在 `connect` 成功後才啟動 Session MCP Listener**」的純動態模式在現有 AI Client 生態中存在 **三項技術限制**：

1. **【原始碼確認】隨機 Port 與 Token 無法預先寫入 AI Client 設定**：目前 `automcp.Open` 預設使用隨機 Port（`0`）與每次重開隨機產生的 `Token`，AI Client 啟動時無法預知未來 Session MCP 的 URL 與 `Authorization` header。
2. **【官方文件／公開資料確認】AI Client 冷啟動失敗快取**：多數主流 AI Client（Claude Code、Codex、Gemini CLI 等）在工作階段啟動時一次性初始化設定檔中的所有 MCP Server。若 Session MCP 當時尚未啟動而回傳 `ECONNREFUSED`，Client 會將該 Server 標記為失敗／離線，**不會在背景自動輪詢重連**，必須人工執行 `/mcp reconnect` 或重啟 Client，這將破壞「無人值守」目標。
3. **【原始碼確認】無 Server-Push 通知通道**：`app/automcp/protocol.go` 為無狀態 POST-only HTTP，無法在連線後主動發送 `notifications/tools/list_changed`。

#### 最小替代方案（維持雙 MCP 設計方向）：Always-On Session MCP Listener + 動態 Session 綁定
不改變雙 MCP 職責分離（Global MCP 3 個工具、Session MCP 24 個工具），僅做最小調整：
- 當控制端啟用「完全遠端授權」時，於 `identity.Settings` 持久化 **Global MCP 與 Session MCP 各自固定且相異的 Loopback Port（不得為 `0` 或自動改用隨機 Port）與 Bearer Token**（由 DPAPI 保護）；若發生 Port 衝突則明確回報錯誤。
- **NanoDesk 啟動時同時啟動 Global MCP 與 Session MCP 兩個 HTTP Listener**（確保 AI Client 啟動時兩者皆能完成 `initialize` 與 `tools/list` 握手，完全不依賴 AI Client 的動態發現或重連機制）。
- 未連線或斷線期間，Session MCP Listener 保持存活，其 24 個工具統一回傳 `REMOTE_OFFLINE`（或 `NO_ACTIVE_SESSION`）；當 Global MCP `connect` 成功並完成遠端授權後，協調器將新建立的 `sid` 綁定至 Session MCP 並自動執行本機授權，24 個工具即刻恢復可用，**AI Client 全程無需重連或重啟**。
- **裝置級 AI 連線授權**：於 `SavedComputer` 新增 `AllowAI bool`（預設 `false`），僅允許 AI 主動連線至使用者明確勾選允許的歷史裝置。
- **人工緊急停止鎖定**：區分實體 `Esc`／人工停止與一般網路斷線；人工緊急停止後鎖定自動化恢復，AI 不得透過 `disconnect`、`connect` 或 `request_control` 自行恢復，須由使用者在 UI 解除。

---

## 4. AI Client 相容性研究結果及來源

| AI Client | 同時設定雙 MCP | 冷啟動未運行之行為 | 斷線後同工作階段重連 | `notifications/tools/list_changed` | Transport 要求與差異 | 結論與來源依據 |
| --- | --- | --- | --- | --- | --- | --- |
| **Claude Code** | **【官方文件確認】** 支援（`.mcp.json` / `~/.claude.json`） | **【公開資料確認】** 啟動時初始化失敗會快取為斷線，需手動 `/mcp` 重連或重啟 | **【公開資料確認】** 瞬斷有指數退避重連；Server 重啟或 Session 失效常需 `/mcp reconnect` | **【官方文件確認】** 協定支援，但遠端/快取環境曾有凍結啟動快照問題 | 支援 `type: "http"` 與別名 `streamable-http` | 依賴動態啟動有高風險，建議採用 Always-On Listener 方案。來源：[Claude Docs / GitHub Issues](https://github.com/anthropics/claude-code/issues) |
| **Gemini CLI** | **【官方文件確認】** 支援（`settings.json`） | **【技術推測】** 啟動連線失敗需透過 `/mcp refresh` 或 `/mcp reload` 手動重試 | **【官方文件確認】** 支援 `/mcp refresh` / `/mcp reload` 手動重連；自動背景重連未有明文保證 | **【官方文件確認】** 實作監聽 `notifications/tools/list_changed` 並重抓 `tools/list` | **必須使用 `httpUrl`**（`url` 會誤走舊式 SSE 導致 404） | 設定欄位須區分 `httpUrl`；不保證無人工介入之冷啟動自動重連。來源：[Gemini CLI Docs / GitHub](https://github.com/google-gemini/gemini-cli) |
| **Google Antigravity** | **【官方文件確認】** 支援（`mcp_config.json`） | **【待實機驗證】** 未見明文保證冷啟動失敗後會自動背景重連 | **【官方文件確認】** 具備連線生命週期管理，但有狀態端點依賴 `Mcp-Session-Id` 恢復 | **【待實機驗證】** 官方文件未明確說明無狀態 HTTP 下對動態新增工具之行為 | **必須使用 `serverUrl`**（`url` 為別名，`httpUrl` 不支援） | 設定欄位須用 `serverUrl`；冷啟動與無狀態重連需實機驗證。來源：[Antigravity Docs](https://antigravity.google) |
| **OpenAI Codex** | **【官方文件確認】** 支援（`~/.codex/config.toml` `[mcp_servers.*]`） | **【公開資料確認】** `RmcpClient` 初始化為一次性流程，啟動失敗不會自動背景發現 | **【公開資料確認】** 網路中斷或 Server 重啟常需手動 Reconnect 或重開工作階段 | **【官方文件確認】** Core 支援 `list_changed`，但曾有快取未失效與延遲載入 edge case | 支援 Streamable HTTP（`url` + `http_headers` / `bearer_token_env_var`） | 不支援無人值守自動冷啟動發現，Always-On Listener 最穩妥。來源：[OpenAI Codex Docs / GitHub](https://github.com/openai/codex) |
| **OpenCode** | **【官方文件確認】** 支援（`opencode.json` `mcp.servers`） | **【待實機驗證】** 文件著重已連線後之斷線恢復，冷啟動離線行為未明文保證 | **【官方文件確認】** 具備斷線存活機制，後續工具呼叫可觸發重連 | **【官方文件確認】** 原生支援 `notifications/tools/list_changed` 自動重列工具 | 支援 `type: "remote"` + `url` + `headers` | 對斷線重連支援度較佳，但冷啟動未開啟仍待實機測試。來源：[OpenCode Docs / GitHub](https://github.com/sst/opencode) |

### 4.1 最小化獨立測試方案（驗證 AI Client 動態行為）
在動手修改 NanoDesk 前，可用一段 50 行的本地測試 HTTP Server（模擬 `127.0.0.1:<port>/mcp` 回應 `initialize`、`tools/list`、`tools/call`）對上述 Client 進行兩項 5 分鐘測試：
1. **冷啟動測試**：先啟動 AI Client（設定檔已填入該測試 Port），確認握手失敗後，再啟動測試 Server，觀察 AI Client 是否能在不重啟、不執行 `/mcp` 指令的情況下自主發現並呼叫工具。
2. **斷線重啟測試**：測試 Server 與 AI Client 連線後，關閉測試 Server 3 秒再重啟（模擬遠端重開機或 Session MCP 重建），觀察同一個 AI 對話是否能直接繼續呼叫 `tools/call`。

---

## 5. 建議的最小修改架構

```
┌──────────────────────────────────────────────────────────────────────┐
│                         AI Client (無人值守)                          │
└──────────────┬───────────────────────────────────────┬───────────────┘
               │ HTTP POST /mcp (Port A, Token A)      │ HTTP POST /mcp (Port B, Token B)
               ▼                                       ▼
┌──────────────────────────────┐        ┌──────────────────────────────┐
│     Global MCP Server        │        │    Session MCP Endpoint      │
│  (app/automcp/global.go)     │        │  (app/automcp/endpoint.go)   │
│  生命週期：綁定 NanoDesk APP  │        │  生命週期：Always-On Listener│
│  工具：connect / disconnect /│        │  動態綁定/解綁當前 active sid │
│        connection_status     │        │  工具：保留現有 24 個工具     │
└──────────────┬───────────────┘        └──────────────┬───────────────┘
               │                                       │
               └───────────────┬───────────────────────┘
                               ▼
                ┌──────────────────────────────┐
                │  Connection Coordinator /    │
                │  mcpUI (app/mcp.go + main.go)│
                │  • 序列化 connect/disconnect │
                │  • 管理 pendingConnection     │
                │  • 監聽 open/ready/auth_success│
                │  • 自動觸發本機 MCP Approve   │
                └──────────────┬───────────────┘
                               ▼
                ┌──────────────────────────────┐
                │    engine.Engine & Peer      │
                │   (app/engine/engine.go)     │
                └──────────────────────────────┘
```

**核心設計原則**：
- **完全保留 Session MCP 工具層**：[app/automcp/tools.go](file:///d:/KVM/app/automcp/tools.go) 的 24 個工具名稱、參數 Schema、回傳格式與 `Endpoint.call`/`invoke` 邏輯零變動。
- **將連線生命週期與 HTTP 監聽解耦**：在「完全遠端授權」模式下，`automcp.Endpoint` 支援 `AttachSession(sid, remoteID, autoApprove)` 與 `DetachSession(reason)`，使 HTTP Listener 在斷線期間持續存活，僅切換內部綁定的目標 `sid` 與 `generation`/`grant`。
- **GUI 迴圈統一協調**：所有 `connect`、`disconnect`、狀態變更透過 `mcpUI.post(...)` 排程至 [app/main.go](file:///d:/KVM/app/main.go) 主迴圈，徹底避免與手動 UI 連線競爭 `pendingConnection` 與 `views` map。

---

## 6. 需要修改的檔案、類別及函式

| 檔案路徑 | 修改對象（Struct / Function） | 修改說明 |
| --- | --- | --- |
| [core/identity/state_windows.go](file:///d:/KVM/core/identity/state_windows.go) | `Settings` struct | 新增 `FullRemoteAuth bool`（預設 `false`）、`GlobalMCPPort int`（預設 `27910`）、`GlobalMCPToken string`、`SessionMCPPort int`（預設 `27911`）、`SessionMCPToken string`（均序列化至 DPAPI `state.bin`）。 |
| [core/identity/history.go](file:///d:/KVM/core/identity/history.go) | `SavedComputer` struct | 新增 `AllowAI bool`（預設 `false`，裝置級 AI 連線授權開關）。 |
| [app/engine/engine.go](file:///d:/KVM/app/engine/engine.go) | `Engine.SaveSettings`, `RememberComputerWithKey` | 驗證 `GlobalMCPPort` 與 `SessionMCPPort` 必須為 `1024..65535` 且不可相同（禁止 `0` 或自動改用隨機 Port）；啟用 `FullRemoteAuth` 且 Token 為空時自動產生隨機 64 字元 Token；保留既有 `AllowAI` 欄位。 |
| [app/automcp/global.go](file:///d:/KVM/app/automcp/global.go) *(新增)* | `GlobalEndpoint`, `OpenGlobal`, `tools` | 實作獨立的 Global MCP Server，註冊 `connect`、`disconnect`、`connection_status` 三個工具，複用 `protocol.go` 與 `protect` 防護。 |
| [app/automcp/endpoint.go](file:///d:/KVM/app/automcp/endpoint.go) | `Endpoint`, `Open`, `OpenAlwaysOn`, `AttachSession`, `DetachSession` | 支援固定 Token/Port 與無連線狀態啟動；連線成功後自動執行 `Request()` + `Approve(true)` 完成本機授權；斷線時僅 `DetachSession` 而不關閉 `http.Server`。 |
| [app/mcp.go](file:///d:/KVM/app/mcp.go) | `mcpUI`, `syncFullRemoteAuth`, `onSessionAuthSuccess`, `onSessionClosed` | 管理 Global MCP 與 Always-On Session MCP 生命週期；處理自動啟用、自動授權與狀態查詢。 |
| [app/main.go](file:///d:/KVM/app/main.go) | `main`, `connect`, `"auth_success"`, `"auth_fail"`, `"closed"`, `case 10` | 啟動時依 `FullRemoteAuth` 啟動雙 MCP；將 `connect` 抽取為可回報結果給協調器的函式；在 `auth_success` / `auth_fail` / `closed` 通知 `mcpUI`；設定變更時動態啟停雙 MCP。 |
| [app/native/ui.cpp](file:///d:/KVM/app/native/ui.cpp) & [app/native/bridge.go](file:///d:/KVM/app/native/bridge.go) | 設定視窗與 `ND_Settings` | 新增「完全遠端授權」核取方塊（預設關閉），並顯示 Global MCP 與 Session MCP 的固定連線設定 JSON（含複製按鈕）。 |

---

## 7. Global MCP 三個工具的介面規格

### 7.1 `connect`
- **用途**：指定遠端裝置 ID 並等待連線、密碼自動登入與 Session MCP 就緒。
- **輸入參數（JSON Schema）**：
  ```json
  {
    "type": "object",
    "properties": {
      "remote_id": { "type": "string", "description": "10-digit NanoDesk device ID (spaces/hyphens allowed)" },
      "timeout_seconds": { "type": "integer", "description": "Optional connect/auth timeout (default 25, max 60)" }
    },
    "required": ["remote_id"]
  }
  ```
- **執行語意**：
  - 必須同時確認四項條件：
    1. 控制方 `FullRemoteAuth` 已啟用。
    2. 目標裝置於 `e.History()` 中已儲存有效連線密碼（`Password != ""`），否則回傳 `NO_SAVED_CREDENTIALS`。
    3. 目標裝置已被使用者明確允許 AI 連線（`AllowAI == true`），否則回傳 `DEVICE_AI_NOT_ALLOWED`。
    4. 目前未處於「人工緊急停止鎖定」狀態，否則回傳 `HUMAN_STOPPED_LOCKED`。
  - 檢查是否已有遠端連線或進行中的連線：若已連線至**同一 `remote_id`** 且 Session MCP 已就緒，冪等回傳當前狀態；若已連線至**其他 `remote_id`**，回傳 `ALREADY_CONNECTED`（要求先 `disconnect`）。
  - 觸發 `connect(remote_id, true)` -> 等待 `"open"` -> `"ready"` -> 自動 `auth_login` -> `"auth_success"` -> `Session MCP Attach & Auto-Approve`。
- **回傳結構**：
  ```json
  {
    "connected": true,
    "remote_id": "1234567890",
    "session_id": "...",
    "role": 3,
    "role_name": "完全控制(管理員)",
    "session_mcp_status": "active",
    "message": "已連線並完成授權，可使用 Session MCP 工具"
  }
  ```
- **錯誤碼**：`FULL_REMOTE_AUTH_DISABLED`、`INVALID_REMOTE_ID`、`NO_SAVED_CREDENTIALS`、`DEVICE_AI_NOT_ALLOWED`、`HUMAN_STOPPED_LOCKED`、`ALREADY_CONNECTED`、`SERVER_OFFLINE`、`AUTH_FAILED`、`SECURITY_ALERT_KEY_MISMATCH`、`TIMEOUT`。

### 7.2 `disconnect`
- **用途**：主動中斷目前的遠端連線，並將 Session MCP 狀態重設為未連線（保留 Global MCP 運作）。
- **輸入參數**：`{}`（無參數）。
- **回傳結構**：
  ```json
  {
    "disconnected": true,
    "previous_remote_id": "1234567890",
    "session_mcp_status": "offline"
  }
  ```
- **冪等性**：若目前無任何連線，直接回傳 `{"disconnected": true, "previous_remote_id": "", "session_mcp_status": "offline"}`。

### 7.3 `connection_status`
- **用途**：查詢目前遠端連線對象、信令狀態、遠端授權等級及 Session MCP 狀態。
- **輸入參數**：`{}`（無參數）。
- **回傳結構**：
  ```json
  {
    "full_remote_auth": true,
    "signaling_online": true,
    "connected": true,
    "remote_id": "1234567890",
    "auth_state": "authenticated",
    "role": 3,
    "session_mcp": {
      "running": true,
      "status": "active",
      "url": "http://127.0.0.1:51002/mcp"
    }
  }
  ```

---

## 8. 設定及持久化授權設計

- **控制方「完全遠端授權」設定（`FullRemoteAuth`，預設 `false`）**：
  - **關閉時**：不啟動 Global MCP，不啟動 Always-On Session MCP，完全維持現有手動點擊「AI -> 啟用 MCP」與人工「允許 AI 控制」行為。
  - **開啟時**：NanoDesk 啟動（或儲存設定）時自動啟動 Global MCP 與 Session MCP Listener；連線至已存有密碼的電腦並通過遠端驗證後，自動完成本機 MCP `Approve(true)`。
- **持久化憑證**：`GlobalMCPPort`、`GlobalMCPToken`、`SessionMCPPort`、`SessionMCPToken` 隨 `identity.State` 以 Windows DPAPI 加密儲存於 `%LOCALAPPDATA%\NanoDesk\state.bin`，跨控制端重啟不變，確保 AI Client 設定檔無需每次修改。
- **安全邊界（權限不擴張原則）**：
  - 控制方的 `FullRemoteAuth` **僅免除控制方本機的人工點擊確認**。
  - 被控端仍嚴格要求：必須在被控端手動開啟 `Unattended` 並設定對應等級密碼（如 `AdminPassword` 才會給予 `RoleAdmin = 3`）；若控制端儲存的是 `ViewPassword`，即使開啟 `FullRemoteAuth`，被控端 `p.automationRole()` 仍只允許 `RoleView`，呼叫 PowerShell 或輸入工具仍會被被控端拒絕（`PERMISSION_DENIED`）。

---

## 9. 遠端斷線及重新啟動處理流程

### 9.1 網路瞬斷／異常斷線／BSOD
1. WebRTC / `ndlink` 心跳或資料通道中斷 -> 被控端或控制端觸發 `Peer.Close()`（[app/engine/engine.go](file:///d:/KVM/app/engine/engine.go#L1079)）。
2. 控制端 `Engine` 發出 `"closed"` 事件 -> `app/main.go` 關閉分頁並通知 `mcpUI` 執行 `SessionEndpoint.DetachSession("連線已中斷")`（注意：**不關閉 HTTP Listener**）。
3. AI 呼叫任何 Session MCP 工具時收到 `REMOTE_OFFLINE`（或先呼叫 `connection_status` 確認 `connected: false`）。
4. AI 透過 Global MCP 迴圈呼叫 `connect(remote_id)`（配合適當退避等待被控端重啟上線）。
5. 連線恢復並完成 `auth_login` 後，`SessionEndpoint.AttachSession` 綁定新 `sid` 並自動取得新 `grant` 與 `generation`，Session MCP 工具立即恢復。

### 9.2 被控端 Windows 重新啟動關鍵限制分析（【原始碼確認】）
- **開機自動運行與未登入狀態（重大限制）**：
  - 依 [core/securedesktop/README.md](file:///d:/KVM/core/securedesktop/README.md#L64-L78) 與 [core/securedesktop/startup_windows.go](file:///d:/KVM/core/securedesktop/startup_windows.go#L94-L105)：`NanoDeskDesktop` 服務（`LocalSystem`）**僅負責鎖定畫面／安全桌面下的影像擷取與輸入代理**，不負責信令連線與 PowerShell。
  - 真正擁有裝置身分與信令的 `NanoDesk-App.exe` 是透過工作排程器的 `<LogonTrigger>`（`InteractiveToken` / `HighestAvailable`）啟動。
  - **結論**：若測試機重啟後停留在 Windows 登入畫面（**未登入任何使用者**），`NanoDesk-App.exe` **不會運行**，遠端機器將持續離線，無法接受連線。
  - **最小解決方案（無需重構為 Windows Service）**：測試機（受測的 Kernel/Hypervisor 測試機）須設定 **Windows 自動登入（AutoLogon）**，使重啟後自動進入使用者桌面並觸發 `<LogonTrigger>` 自動啟動 `NanoDesk-App.exe --autostart`；同時可搭配開啟鎖定畫面服務與無人值守密碼。
- **PowerShell 管理員權限**：
  - **【原始碼確認】** `startup_windows.go` 設定排程任務 `RunLevel` 為 `HighestAvailable`。若自動登入的帳戶屬於 `Administrators` 群組，`NanoDesk-App.exe` 將以**管理員提升權限**啟動，其產生的常駐 `powershell.exe` 亦繼承完整管理員權限（可執行 `bcdedit`、載入測試簽章驅動、操作服務等）。
- **跨重啟狀態與舊工作 ID 隔離**：
  - **【原始碼確認】** 被控端重啟後，`shellManager` 為全新空狀態；控制端 `SessionEndpoint` 每次 `AttachSession` 皆會綁定新的 `sid`、`grant` 與遞增 `generation`，且 `automcp.Endpoint` 的 `frame_ref` 會在 `grant` 時清空（[app/engine/automation_host.go](file:///d:/KVM/app/engine/automation_host.go#L118)）。舊工作階段的 `job_id` 在新重啟後的機器上會正確回傳 `JOB_NOT_FOUND`，不會誤操作。若控制端切換連線至**另一台電腦**，因 `sid` 與 `automationOwner`（對端公鑰雜湊）皆不同，任務與傳輸紀錄完全隔離。

---

## 10. 潛在問題及必要的安全措施

1. **併發 `connect` 與 GUI 手動連線競爭**：
   - `app/main.go` 僅有一個 `pendingConnection`。必須在 GUI 執行緒協調器中以狀態機鎖定：若人工正在連線或 Global MCP 正在連線，第二個請求立即拒絕（`CONNECT_IN_PROGRESS`）。
2. **Always-On Session MCP 殘留狀態清理**：
   - `DetachSession` 時必須同步遞增 `revision`、取消 `active` context、清空 `grant` 與 `generation`，確保在斷線瞬間飛行中的工具呼叫不會錯送到下一次連線的 `sid`。
3. **TOFU 公鑰驗證失敗（`security_alert`）**：
   - 若被控端重灌或身分金鑰變更，`Engine.newPeer` 會觸發 `security_alert` 並刪除歷史密碼。Global MCP `connect` 必須攔截此事件並明確回傳 `SECURITY_ALERT_KEY_MISMATCH`，**絕不可自動繞過公鑰驗證**。
4. **Loopback Token 外洩防護**：
   - 雖然固定 Token 方便 AI Client 設定，仍須嚴格保留 `protect` 中介層的 `127.0.0.1`、`Host` 與 `Origin` 檢查，並於 UI 提供「重新產生 Token」按鈕以便在憑證疑慮時輪替。
5. **人工緊急介入優先權（Esc）**：
   - 即使啟用「完全遠端授權」，當操作人員在 NanoDesk 前景按下實體 `Esc` 時，仍應立即觸發 `Endpoint.Stop("人員手動停止控制")` 並暫停自動化控制，直到人員重新允許或斷線重連，確保人工接管權永遠高於 AI。

---

## 11. 分階段實作計畫

- **階段一：設定持久化與控制端 UI**
  - 在 `core/identity/state_windows.go` 加入 `FullRemoteAuth` 與雙 MCP 固定 Port/Token 欄位。
  - 更新 `app/engine/engine.go` 驗證邏輯與 `app/native/ui.cpp` 設定介面。
- **階段二：Global MCP Server 實作**
  - 新增 `app/automcp/global.go`，實作 `connect`、`disconnect`、`connection_status` 及對應單元測試。
- **階段三：Always-On Session MCP 與連線協調器整合**
  - 擴充 `app/automcp/endpoint.go` 支援 `OpenAlwaysOn`、`AttachSession`、`DetachSession` 與自動授權。
  - 修改 `app/mcp.go` 與 `app/main.go`，打通 Global MCP -> `connect` -> `auth_success` -> Session MCP 就緒的閉環與斷線清理。
- **階段四：故障恢復測試與 AI Client 實機驗收**
  - 撰寫自動化整合測試（模擬連線、斷線、重連、並發鎖定、權限隔離）。
  - 進行實際雙機重啟（含 AutoLogon）與各目標 AI Client 端到端測試。

---

## 12. 各階段驗收條件

| 階段 | 驗收條件 |
| --- | --- |
| **階段一** | `FullRemoteAuth` 預設為 `false`；開啟並儲存設定後重啟 NanoDesk，固定 Port 與 Token 正確從 DPAPI `state.bin` 還原；關閉時不啟動任何 MCP。 |
| **階段二** | 無遠端連線時可透過 HTTP POST 呼叫 Global MCP 的 `connection_status` 與 `connect`；錯誤 Bearer Token、非 `127.0.0.1` 或無效 `Origin` 均被拒絕（401/403）。 |
| **階段三** | 呼叫 `connect` 成功後自動完成遠端密碼登入與本機 MCP 授權，不需人工點擊即可呼叫 `get_remote_info` 與 `powershell_execute`；呼叫 `disconnect` 或被控端斷線後，Session MCP 立即回傳 `REMOTE_OFFLINE` 而 Global MCP 持續可用；再次 `connect` 可恢復操作；被控端僅設 `ViewPassword` 時，AI 呼叫 `powershell_execute` 仍被拒絕。 |
| **階段四** | 被控端執行 `Restart-Computer`（配置 AutoLogon）後，AI 透過 Global MCP `connect` 成功重連並執行新一輪 `powershell_execute`，舊 `job_id` 回傳 `JOB_NOT_FOUND`；至少一家以上目標 AI Client 在同一工作階段無需重啟完成重連測試。 |

---

## 13. 尚未確認、需要實機驗證的項目

1. **【待實機驗證】** 各 AI Client（Gemini CLI、Google Antigravity、OpenAI Codex、Claude Code、OpenCode）在「Always-On Session MCP 先回傳 `REMOTE_OFFLINE`，連線後正常回傳結果」模式下，是否能於單一長工作階段穩定運作而無 tool cache 異常。
2. **【待實機驗證】** 若仍欲測試「連線後才開啟 Session MCP Port」的純動態模式，需以 4.1 節獨立測試腳本實測 Antigravity 與 OpenCode 對冷啟動離線 Server 的實際重試行為。
3. **【待實機驗證】** 測試機發生 BSOD 或 `Restart-Computer` 後，搭配 Windows AutoLogon 與 `NanoDeskDesktop` 服務時，`NanoDesk-App.exe --autostart` 上線所需的實際秒數及信令重連穩定性。
4. **【待實機驗證】** `NanoDesk-App.exe` 在開啟 UAC 且透過 `<LogonTrigger>` (`HighestAvailable`) 啟動時，遠端 PowerShell 執行驅動簽章測試與 `bcdedit` 等系統管理員指令的實際權限表現。
