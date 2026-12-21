## ⚠️ 重要聲明與免責條款 (Disclaimer)
*當您下載並使用本專案之任何編譯成品（包含但不限於 NanoDesk 相關執行檔）時，即代表您已閱讀並完全同意以下條款：*

1. **授權模式**：本專案採用 MIT License 開源授權。
2. **按現狀提供 (AS IS)**：本軟體由作者基於個人技術分享免費提供，*不提供任何形式的明示或暗示保證*。
3. **作者完全免責**：本軟體涉及遠端桌面與系統操控相關操作。在任何情況下，對於因使用或無法使用本軟體而產生的任何直接、間接、附帶、特別或衍生性損害（包括但不限於連線中斷、連線失敗、資訊安全漏洞、營業損失、資料遺失或業務中斷），*原作者均不承擔任何法律與損害賠償責任*。使用者須自行承擔所有操作、網路安全與資安風險。

## 💡 執行與安全提示
- **Windows SmartScreen 提示**：任何剛開源、尚未購買微軟數位憑證簽名的全新 `.exe`，其他使用者的 Windows SmartScreen 第一次執行時通常會跳出「Windows 已保護您的電腦」提示，使用者只需點擊 **「其他資訊」➔「仍要執行」** 即可正常使用。

## 更新內容

1. **APP 內建通用 MCP**：新增預設關閉的 Streamable HTTP 端點。人員先完成遠端連線，再從工具列「AI」啟用；每個遠端分頁各自提供 127.0.0.1 URL、可指定或自動選擇的 Port，以及隨機 Bearer token，工具不接受跨主機選擇參數。
2. **人員授權與 Esc 停止**：AI 接入後先申請，人員確認才取得控制。黃色漸層邊框提示 AI 操作中，人工點擊只會被阻擋；NanoDesk 在前景時按實體 Esc 停止目前分頁。停止後截圖、進度／輸出查詢及取消工具也會暫停，重新核准不會重播舊操作。
3. **24 個 MCP 工具與角色隔離**：提供遠端資訊、多螢幕選擇截圖、滑鼠／鍵盤／組合鍵、PowerShell 及檔案工作。僅觀看可讀畫面，一般控制增加鍵鼠，完全控制才開放 Shell 與 MCP 檔案傳輸。座標綁定截圖參考、螢幕配置與擷取來源版本，不切換既有影像串流的顯示器。
4. **持續 PowerShell 工作**：保留目前目錄、變數與模組，背景工作使用 job_id 與有界輸出查詢，分開回報腳本結果及外部程式退出碼。Shell 在一般 APP 的使用者／提升權限下執行，不在 SYSTEM broker 執行。斷線保留工作；撤銷完全控制會停止 Shell 與子程序，取消 Shell 會重設 runspace。
5. **手動與 MCP 共用檔案／資料夾續傳**：支援中文名稱、巢狀及空資料夾。暫停／斷線保留 checkpoint，重連後明確續傳並重新驗證來源、身分與已接收內容；取消清除未完成部分，保留已完成檔案。MCP 可指定來源與最終目的路徑，同名檔案預設衝突，需明確覆寫；同名資料夾需明確合併，合併不代表允許覆寫。
6. **MCP 心跳誤停修正**：MCP 元件版本為 0.1.1。心跳與一般工具名額分開，允許 3 秒回應、使用 5 秒 AI 租約，更新租約不等待 Windows 輸入呼叫。連線中斷與人員停止分別回報 CONTROL_INTERRUPTED／HUMAN_STOPPED；舊授權的遲到心跳／停止訊號不會撤銷新授權。
7. **工作清單與桌面恢復**：關閉 MCP 或遠端分頁前可逐項停止工作或保留執行；APP 真正退出時停止 Shell、暫停傳輸並保留紀錄。另包含上一版後的系統匣延遲就緒／恢復、擷取診斷與安全桌面 backend 備援調整。
8. **正式檔名與文件**：APP 恢復使用 NanoDesk-App.exe，與伺服器匯出範本一致。主 README、APP 手冊、MCP 操作說明、驗證紀錄及建置雜湊同步更新。

## 更新方式與相容性

- **控制端及被控端 APP 都更新至 v0.14.0**，才能使用完整 MCP 與共用續傳功能。舊端保留既有檔案傳輸相容路徑，沒有完整資料夾／續傳能力。
- 先從系統匣右鍵「離開」舊版，再開啟 **NanoDesk-App.exe**。不要繼續開啟之前的 MCP 測試檔名。原有身分、連線紀錄與設定沿用，不會自動啟用 MCP。
- 曾安裝鎖定畫面支援服務者，請在新版 APP 按「設定 → 一般 → 安裝／更新服務」，讓受保護的服務副本與 APP 雜湊一致；登入自啟動也請確認既有偏好。
- 每次重新啟用 MCP 使用新的 URL/token。AI 客戶端需支援 Streamable HTTP 及自訂 Authorization header；畫面的 mcpServers JSON 是設定範例，各客戶端欄位可能不同。
- 斷線後重新連線、完成遠端授權並再次核准 AI，才可查詢保留的 Shell 工作或續傳。APP 重開不會重播 Shell 或自動恢復 AI 許可。
- **本輪伺服器程式未修改、未重建或部署**；沿用 v0.13.0 Server，協調協定仍為版本 2，不需因本輪 MCP 更新伺服器。使用「匯出預設連線 APP」時，請替換 Server 旁的 NanoDesk-App.exe 範本再重新匯出。

## 下載

- **NanoDesk-App.exe** — Windows 原生遠端桌面，控制端與被控端共用，包含 MCP、持續 Shell、共用續傳及本輪全部 APP 更新，也是伺服器匯出的原始範本。
- **NanoDesk-Server.exe** — 自架固定 ID、連線協調及中繼服務；本輪沿用 v0.13.0 的既有執行檔。
- **NanoDesk-Web.exe** — 獨立 Web 版；同步重建共用核心，不提供原生 APP 的 MCP、系統匣與工作管理介面。
- **LICENSE** — MIT 授權條款。

## 驗證狀態與已知限制

- SDK HTTP initialize／tools list／call、Bearer／Host／Origin 防護、授權世代、遲到結果與去重、高優先輸入／停止、角色隔離、持續 Shell 及實際本機 WebRTC 回歸通過；相關 race 與 focused vet 通過。
- 雙機單螢幕實測已確認截圖、滑鼠、鍵盤全選／Delete／確認視窗、PowerShell 建立桌面 TXT，以及 MCP 下載回本機。153-byte 測試檔兩端 SHA-256 完全一致，人工點擊不再使 AI 誤停，最後釋放控制成功。這不代表所有網路與主機環境均已驗收。
- 慢回應與工具滿載測試通過；中文路徑、空資料夾、雙向資料夾、來源／未完成檔變更拒絕、checkpoint 重載及取消保留已完成檔案通過自動化回歸。檔案提交保留已驗證 handle，並修正 Win32 rename 路徑終止字元造成的偶發錯誤。
- **多螢幕、MCP 鎖定桌面、實體 Esc、不同硬體鍵與大檔／資料夾續傳的完整實機驗收仍待完成。** 鎖定服務不是登出後或所有 RDP 工作階段均可運作；Ctrl+Alt+Del 仍受 Windows 原則限制。
- 檔案目前支援一般本機磁碟絕對路徑，不支援 UNC、符號連結與 junction。來源需可穩定讀取；同名資料夾不提供整批原子回滾。項目數、大小、輸出、工作數及截圖限制見 MCP 操作說明。
- 系統匣／安全桌面修正仍保留既有實機限制。使用者在停止 Google 遠端並行連線後回報畫面與卡頓改善，不能據此保證各環境皆無黑塊或延遲；原有串流量測紀錄保留。
- 既有 GDI 擷取控制代碼測試失敗及部分 Win32 unsafe.Pointer vet 警告仍保留，沒有宣告全倉測試全綠。APP 約 15.33 MB，仍超過 8 MB 目標；Web 為 7,993,856 bytes，維持小於 8,000,000 bytes。

- [使用方式](https://github.com/joeboy0722/NanoDesk/blob/v0.14.0/README.md)
- [App 使用手冊](https://github.com/joeboy0722/NanoDesk/blob/v0.14.0/app/README.md)
- [MCP 操作說明與工具](https://github.com/joeboy0722/NanoDesk/blob/v0.14.0/MCP.md)
- [伺服器使用手冊](https://github.com/joeboy0722/NanoDesk/blob/v0.14.0/server/README.md)
- [驗證紀錄](https://github.com/joeboy0722/NanoDesk/blob/v0.14.0/TESTING.md)
- [遠端量測與限制](https://github.com/joeboy0722/NanoDesk/blob/v0.14.0/STREAM-FIX-REMOTE-RESULTS.md)
- [串流診斷指南](https://github.com/joeboy0722/NanoDesk/blob/v0.14.0/STREAM-TRACE.md)
- [建置體積與 SHA-256](https://github.com/joeboy0722/NanoDesk/blob/v0.14.0/BUILD-SIZES.txt)
- [MIT LICENSE](https://github.com/joeboy0722/NanoDesk/blob/v0.14.0/LICENSE)
