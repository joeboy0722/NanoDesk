## ⚠️ 重要聲明與免責條款 (Disclaimer)
*當您下載並使用本專案之任何編譯成品（包含但不限於 NanoDesk 相關執行檔）時，即代表您已閱讀並完全同意以下條款：*

1. **授權模式**：本專案採用 MIT License 開源授權。
2. **按現狀提供 (AS IS)**：本軟體由作者基於個人技術分享免費提供，*不提供任何形式的明示或暗示保證*。
3. **作者完全免責**：本軟體涉及遠端桌面與系統操控相關操作。在任何情況下，對於因使用或無法使用本軟體而產生的任何直接、間接、附帶、特別或衍生性損害（包括但不限於連線中斷、連線失敗、資訊安全漏洞、營業損失、資料遺失或業務中斷），*原作者均不承擔任何法律與損害賠償責任*。使用者須自行承擔所有操作、網路安全與資安風險。

## 🚨 重大資安公告

- v0.16.0 及更早版本的使用者請一併更新控制端與被控端，沿用 v0.16.1 起的雙向身分驗證。
- 本版新增之「完全遠端授權」與「裝置級 AI 連線授權」預設皆為關閉，僅在控制端明確開啟且被控端已設定無人值守密碼時才會允許 AI 主動連線；被控端權限仍完全受被控端密碼角色（僅觀看／一般控制／完全控制）限制。

## 💡 執行與安全提示

- 本版為 Windows x64 預發行版。首次執行時若出現 SmartScreen 提示，可先核對 `BUILD-SIZES.txt` 中的 SHA-256。

## 更新內容

1. **新增雙 MCP 無人值守模式（Global MCP + Always-On Session MCP）**。在控制端「設定 → AI 與雙 MCP」啟用「完全遠端授權」後，常駐啟動 Global MCP（提供 `connect`、`disconnect`、`connection_status`）與 Session MCP（保留既有 24 個工具介面不變），未連線時 Session MCP 回傳 `REMOTE_OFFLINE`，連線與授權完成後即時綁定並自動授權，AI Client 無需重啟或重新連線即可恢復操作。
2. **固定連接埠與 DPAPI 持久化憑證**。雙 MCP 使用各自固定且相異的 Loopback 連接埠（預設 `27910` / `27911`，禁止使用 `0`），連接埠衝突時明確報錯，Bearer Token 以 Windows DPAPI 加密持久化儲存於裝置狀態檔，並保留 `127.0.0.1`、`Host`、`Origin` 與 Bearer Token 驗證。
3. **新增裝置級 AI 連線授權**。於歷史連線編輯視窗新增「允許 AI 主動連線（完全遠端授權）」（預設關閉）；Global MCP 的 `connect` 僅允許連線至已儲存密碼且明確允許 AI 連線的目標裝置。
4. **區分人工緊急停止與一般網路斷線／心跳逾時**。按下實體 `Esc` 或「停止控制」會進入人工緊急停止鎖定，AI 無法透過 `disconnect`、`connect` 或 `request_control` 自行恢復，須由人員在遠端分頁點擊「允許 AI 控制」或於「設定 → AI 與雙 MCP」點擊「解除 AI 緊急停止鎖定」；一般網路斷線與遠端重開機則允許 AI 重新連線恢復。另於「AI 與雙 MCP」分頁新增「**心跳逾時後自動恢復 AI 控制（不需重新人工許可）**」（且由 Global MCP 連線進入時自動視為人員許可），網路短暫波動導致心跳逾時後可自動恢復控制而無需人員重新核准。
5. **手動連線隔離與文件整理**。人員手動於 UI 點擊連線的遠端分頁不觸發雙 MCP 自動綁定或彈出單分頁 MCP 視窗；將既有文件統一整理至 `docs/` 目錄，並更新 [MCP 操作說明](docs/MCP.md) 附上五款主流 AI Client 設定範例。

## 更新方式與相容性

- **控制端更新至 v0.16.4** 即可使用雙 MCP 無人值守模式；被控端沿用既有 v0.14.0 以上之自動化協定與無人值守密碼機制，無需強制變更，但建議兩端 APP 同步更新至最新版本。
- 先從系統匣右鍵「離開」舊版，再開啟新版 **NanoDesk-App.exe**。原有身分、連線紀錄與設定沿用，「完全遠端授權」預設關閉。
- 曾安裝鎖定畫面支援服務者，請在新版 APP 按「設定 → 一般 → 安裝／更新服務」，讓受保護的服務副本與新版 APP 雜湊一致。

## 下載

- **NanoDesk-App.exe** — Windows 原生遠端桌面，控制端與被控端共用（9,052,672 bytes）。
- **NanoDesk-Server.exe** — 自架固定 ID、連線協調及中繼服務（8,304,640 bytes）。
- **NanoDesk-Web.exe** — 獨立 Web 版，預設啟用 HTTPS（7,964,672 bytes）。
- **LICENSE** — MIT 授權條款。

## 驗證狀態與已知限制

- **自動化與競態測試（`go test -race`）**：`kvm/app/automcp`、`kvm/core/identity`、`kvm/app/engine` 通過測試，涵蓋 Global MCP 3 工具與 Port 衝突檢查、Always-On Session MCP 斷線與 `DetachSession` 隔離、人工緊急停止鎖定、設定驗證、`AllowAI` 持久化、以及 PowerShell 斷線續查與跨裝置／重啟 `job_id` 隔離。
- **雙機實測（最小化於系統匣）**：已實測控制端透過 Global MCP `connect` 連線至已允許裝置、自動完成授權、以 Session MCP 執行 `get_remote_info`、`list_monitors` 與唯讀 `powershell_execute`／`powershell_output`，並以 `disconnect` 斷線後確認回傳 `REMOTE_OFFLINE` 且無單分頁 MCP 彈窗。
- **待實機驗證項目**：遠端測試機 BSOD／`Restart-Computer` 搭配 Windows AutoLogon 的重啟恢復實測，以及各目標 AI Client（Antigravity、Claude Code、Gemini CLI、OpenAI Codex、OpenCode）於單一長工作階段內的完整驗收仍待實機完成。

- [使用方式](https://github.com/joeboy0722/NanoDesk/blob/v0.16.4/README.md)
- [App 使用手冊](https://github.com/joeboy0722/NanoDesk/blob/v0.16.4/app/README.md)
- [MCP 操作說明與工具](https://github.com/joeboy0722/NanoDesk/blob/v0.16.4/docs/MCP.md)
- [雙 MCP 架構可行性研究](https://github.com/joeboy0722/NanoDesk/blob/v0.16.4/docs/NANODESK_DUAL_MCP_RESEARCH.md)
- [伺服器使用手冊](https://github.com/joeboy0722/NanoDesk/blob/v0.16.4/server/README.md)
- [驗證紀錄](https://github.com/joeboy0722/NanoDesk/blob/v0.16.4/docs/TESTING.md)
- [建置體積與 SHA-256](https://github.com/joeboy0722/NanoDesk/blob/v0.16.4/BUILD-SIZES.txt)
- [MIT LICENSE](https://github.com/joeboy0722/NanoDesk/blob/v0.16.4/LICENSE)
