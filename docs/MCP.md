# NanoDesk v0.14.0 MCP 操作說明

開發前備份：`013aa4b98f56328044ff6cb913db7c0254bac3cd`，標籤 `backup/pre-mcp-plan-20261201`。實作分支：`codex/embedded-mcp`。

## 開始使用

1. 兩端先從系統匣離開舊 APP，再啟動 v0.14.0 的 `NanoDesk-App.exe`。新版沿用原本的裝置身分與設定，不能與同身分的舊 APP 同時開啟。重新啟用 MCP 後，使用新的 URL/token 連線。曾安裝鎖定畫面服務者，請再按「安裝／更新服務」使執行檔雜湊一致。
2. 由人員連線至被控端並完成授權。在遠端分頁工具列按 **AI**，設定 Port。`0` 表示由 Windows 找空閒 Port。
3. 按「啟用 MCP」，複製畫面上的 URL 與 Bearer token 到 AI 客戶端。每個遠端分頁有自己的 URL/token；工具沒有遠端選擇參數。
4. AI 必須先呼叫 `request_control`。人員在 APP 按「允許 AI 控制」後才生效；AI 可用 `get_control_state` 檢查狀態。
5. 黃色漸層邊框表示該遠端畫面由 AI 控制，人工鍵鼠不會送到該遠端。NanoDesk 在前景時按實體 **Esc**，停止目前分頁；AI 傳送的 Escape 只會送往遠端。

MCP 預設關閉，僅綁定 IPv4 `127.0.0.1`，每次手動啟用重新產生 token。傳輸實作為內建輕量無狀態 Streamable HTTP（僅 `POST /mcp` JSON-RPC 2.0，不提供舊式 `/sse`、SSE server-push 或 stdio 轉接器），Host/Origin/Bearer 防護參照 [MCP Streamable HTTP 規格](https://modelcontextprotocol.io/specification/2025-11-25/basic/transports)。用戶端須支援 HTTP POST MCP 與自訂 Authorization header；APP 顯示的 `mcpServers` JSON 是連線設定範例，各客戶端的設定欄位可能不同。

## 權限與工具

所有操作均需人員授予當次 AI 控制許可，只有 `get_control_state`、`request_control` 可在停止後呼叫。Esc 後其他工具回報 `HUMAN_STOPPED` 與「人員手動停止控制」，包含截圖、輸出／進度查詢及取消。重新申請不會重播舊操作。

人工點擊只會被阻擋，不會當成 Esc。若心跳確認失敗，狀態為 `interrupted`、工具回報 `CONTROL_INTERRUPTED`，與人員停止區分；仍需重新申請，不會因網路恢復自動重獲許可。心跳與一般工具的執行名額分開，允許最長 3 秒回應；被控端 AI 租約為 5 秒，等待輸入裝置時仍能更新。一般人工控制租約不受這項調整影響。

| 被控端授權 | 可用工具 |
| --- | --- |
| 僅觀看 | `get_remote_info`、`list_monitors`、`capture_screen`、控制許可管理 |
| 一般控制 | 上述工具，以及滑鼠、鍵盤與釋放輸入 |
| 完全控制 | 上述工具，以及 PowerShell 與 MCP 檔案／資料夾傳輸 |

24 個工具：

- 許可：`get_control_state`、`request_control`、`release_control`。
- 遠端與畫面：`get_remote_info`、`list_monitors`、`capture_screen`。
- 滑鼠：`mouse_move`、`mouse_click`、`mouse_button`、`mouse_drag`、`mouse_scroll`。
- 鍵盤：`keyboard_type`、`keyboard_press`、`keyboard_key`、`release_inputs`。
- Shell：`powershell_execute`、`powershell_output`、`powershell_cancel`。
- 檔案：`upload`、`download`、`transfer_status`、`transfer_pause`、`transfer_resume`、`transfer_cancel`。

截圖選擇 `monitor_id`，不切換既有串流顯示器。滑鼠座標是回傳 PNG 的像素，須附對應 `frame_ref`；參考會綁定螢幕位置、擷取來源版本與實際尺寸，過期／配置變更需重新截圖。按鍵使用 DOM 實體鍵碼，例如 `ControlLeft`、`KeyC`。Ctrl+Alt+Del 與 Win+L 組合走被控端既有特權介面；Ctrl+Alt+Del 仍需要鎖定畫面服務，且須完全控制。

## PowerShell 與工作生命週期

PowerShell 在被控端一般 APP 程序的使用者／提升權限下執行，不在 SYSTEM 桌面 broker 執行。工作目錄、變數、模組保留在同一 runspace。執行回傳 `job_id`，輸出用 cursor 查詢；腳本成功與外部程式退出碼分開，不沿用前一份腳本的 `$LASTEXITCODE`。

- Esc 或關閉 MCP 並選擇保留時，已執行的 Shell／傳輸繼續；AI 查詢與管理仍會被停止。
- 遠端網路中斷保留 Shell；同一簽章身分重連、完成遠端授權並重新核准 AI 後，才能查詢原 `job_id`。ID 本身不構成授權。
- 完全控制被撤銷／降級會停止 Shell 與其子程序；取消 Shell 也會重設 runspace。
- 被控端 APP 真正退出時停止 Shell，暫停傳輸並保留 checkpoint。X 隱藏不算退出；重新開啟不重播 Shell 或恢復 AI 許可。
- 關閉 MCP／其遠端分頁前，有未完成工作時顯示清單。可逐項停止，再按「保留其餘工作並關閉 MCP」。工具列「檔案傳輸 → 傳輸工作」可由人員管理保留的工作，也能查看 Shell 輸出、清除已結束工作。

## 檔案與續傳

`source_path`、`destination_path` 是兩側各自的絕對路徑；目的地是**最終項目路徑**，不自動再加來源名稱。例如將 `D:\Build` 上傳至 `C:\Work\Build`。目的地的上層目錄須存在。支援中文檔名、多層及空資料夾。

- 預設檔案衝突回報錯誤，明確 `overwrite=true` 才覆寫。
- 同名資料夾先整個回報衝突，明確 `merge=true` 才合併；合併不代表允許覆寫既有檔案。
- 可預先發現的巢狀衝突會在寫入前檢查；開始後的磁碟錯誤／路徑競爭可能留下已完成項目，沒有宣稱整個資料夾能原子回滾。
- 來源全檔 SHA-256、檔案身分與大小會驗證；續傳重新驗證來源與 `.part` 已提交前綴。傳送期間鎖定開啟的來源，避免混入不同版本。
- 暫停／網路中斷保留進度；重連後從工作清單或 MCP 明確續傳。取消清除未完成檔與紀錄，保留已完成檔。APP 重開後需再次連線與授權，不自動開始傳輸。
- 手動傳輸共用續傳引擎，仍允許一般控制。手動目的地使用原本接收目錄加來源名稱；可另選「傳送資料夾」。舊端不支援時，檔案退回既有傳輸，其資料夾與續傳功能須更新兩端 APP。

目前支援一般本機磁碟路徑，拒絕 UNC、符號連結與 junction。這些路徑不會被展開或默默改成其他位置。checkpoint 位於裝置狀態檔旁的 `transfers` 目錄。

## 第一版邊界

| 項目 | 限制 |
| --- | --- |
| 檔案資料 | 每次 256 KiB，每份 manifest 最多 4096 項，總大小遵守 APP 既有設定 |
| 傳輸工作 | 每側最多 64 份紀錄、控制端同時最多 4 份執行；完成後可由工作清單清除 |
| Shell | 每身分同時 1 份腳本、最多 32 份工作、每份保留最多 1 MiB／2048 行；腳本最多 64 KiB，單次輸出查詢約 48 KiB |
| 截圖 | 單次 1 份擷取、PNG 最多 4 MiB；過大會縮圖並回報實際尺寸；frame_ref 最多 16 份、保留 2 分鐘 |
| MCP 請求 | HTTP body 最多 1 MiB、最多 16 個 HTTP 請求／4 個執行中工具，忙碌時明確拒絕 |
| 傳輸通道 | 大圖／檔案限量分段，保留既有影像與控制優先；一般輸入、heartbeat、停止使用獨立優先通道 |

已做 HTTP、Win32 邊框／輸入／Esc、實際本機 WebRTC、持續 Shell、雙向資料夾、checkpoint 重載及雙 MCP 生命週期／權限隔離的自動化測試與 race 檢查。MCP 元件版本為 0.1.1，包含心跳誤停修正。雙機實測已確認單螢幕、人工點擊不誤停、鍵鼠、PowerShell 建立 TXT、下載與 SHA-256 比對；多螢幕、鎖定畫面、大檔／資料夾續傳、AutoLogon 重啟恢復及所選 AI 客戶端的實機端到端驗收仍待完成。完整發布內容見 [v0.14.0 發行說明](RELEASE-NOTES-v0.14.0.md)。

## 雙 MCP 無人值守模式（完全遠端授權）

當需要由 AI 主動建立連線並於遠端電腦重啟後恢復工作時，可在控制端 **設定 → AI 與雙 MCP** 勾選「**啟用完全遠端授權**」（預設關閉）：

1. **固定連接埠與持久化憑證**：須為 Global MCP 與 Session MCP 指定相異的固定連接埠（預設 `27910` / `27911`，禁止使用 `0`，連接埠衝突時明確報錯），Token 以 DPAPI 加密持久化儲存於裝置狀態檔。
2. **裝置級 AI 連線授權**：即使啟用完全遠端授權，仍須在首頁「最近連線」右鍵編輯目標電腦，儲存密碼並勾選「**允許 AI 主動連線（完全遠端授權）**」（預設關閉）。
3. **雙 MCP 分工**：
   - **Global MCP**（綁定 NanoDesk APP 生命週期）：僅提供 `connect`、`disconnect`、`connection_status` 三個工具。
   - **Session MCP**（常駐 HTTP Listener 並動態綁定工作階段）：保留既有 24 個工具不變；未連線時回傳 `REMOTE_OFFLINE`，`connect` 成功並通過遠端密碼驗證後自動完成本機控制授權。
4. **人工緊急停止優先權**：按下實體 `Esc` 或「停止控制」會進入「人工緊急停止鎖定」，AI 無法透過 `disconnect`、`connect` 或 `request_control` 自行恢復，須由人員在遠端分頁點擊「允許 AI 控制」或於設定點擊「解除 AI 緊急停止鎖定」。一般網路斷線或遠端重開機則允許 AI 透過 `connect` 重新連線並恢復操作。

### AI Client 雙 MCP 設定範例

#### Google Antigravity（`mcp_config.json`）
```json
{
  "mcpServers": {
    "nanodesk-global": {
      "serverUrl": "http://127.0.0.1:27910/mcp",
      "headers": { "Authorization": "Bearer <GLOBAL_TOKEN>" }
    },
    "nanodesk-session": {
      "serverUrl": "http://127.0.0.1:27911/mcp",
      "headers": { "Authorization": "Bearer <SESSION_TOKEN>" }
    }
  }
}
```

#### Claude Code（`.mcp.json`）
```json
{
  "mcpServers": {
    "nanodesk-global": {
      "type": "http",
      "url": "http://127.0.0.1:27910/mcp",
      "headers": { "Authorization": "Bearer <GLOBAL_TOKEN>" }
    },
    "nanodesk-session": {
      "type": "http",
      "url": "http://127.0.0.1:27911/mcp",
      "headers": { "Authorization": "Bearer <SESSION_TOKEN>" }
    }
  }
}
```

#### Gemini CLI（`settings.json`，使用 `httpUrl`）
```json
{
  "mcpServers": {
    "nanodesk-global": {
      "httpUrl": "http://127.0.0.1:27910/mcp",
      "headers": { "Authorization": "Bearer <GLOBAL_TOKEN>" }
    },
    "nanodesk-session": {
      "httpUrl": "http://127.0.0.1:27911/mcp",
      "headers": { "Authorization": "Bearer <SESSION_TOKEN>" }
    }
  }
}
```

#### OpenAI Codex（`~/.codex/config.toml`）
```toml
[mcp_servers.nanodesk_global]
url = "http://127.0.0.1:27910/mcp"
http_headers = { Authorization = "Bearer <GLOBAL_TOKEN>" }

[mcp_servers.nanodesk_session]
url = "http://127.0.0.1:27911/mcp"
http_headers = { Authorization = "Bearer <SESSION_TOKEN>" }
```

#### OpenCode（`opencode.json`）
```json
{
  "mcp": {
    "servers": {
      "nanodesk-global": {
        "type": "remote",
        "url": "http://127.0.0.1:27910/mcp",
        "headers": { "Authorization": "Bearer <GLOBAL_TOKEN>" }
      },
      "nanodesk-session": {
        "type": "remote",
        "url": "http://127.0.0.1:27911/mcp",
        "headers": { "Authorization": "Bearer <SESSION_TOKEN>" }
      }
    }
  }
}
```
