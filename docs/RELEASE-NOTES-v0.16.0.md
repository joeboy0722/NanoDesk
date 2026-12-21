## ⚠️ 重要聲明與免責條款 (Disclaimer)
*當您下載並使用本專案之任何編譯成品（包含但不限於 NanoDesk 相關執行檔）時，即代表您已閱讀並完全同意以下條款：*

1. **授權模式**：本專案採用 MIT License 開源授權。
2. **按現狀提供 (AS IS)**：本軟體由作者基於個人技術分享免費提供，*不提供任何形式的明示或暗示保證*。
3. **作者完全免責**：本軟體涉及遠端桌面與系統操控相關操作。在任何情況下，對於因使用或無法使用本軟體而產生的任何直接、間接、附帶、特別或衍生性損害（包括但不限於連線中斷、連線失敗、資訊安全漏洞、營業損失、資料遺失或業務中斷），*原作者均不承擔任何法律與損害賠償責任*。使用者須自行承擔所有操作、網路安全與資安風險。

## 💡 執行與安全提示
- **Windows SmartScreen 提示**：任何剛開源、尚未購買微軟數位憑證簽名的全新 `.exe`，其他使用者的 Windows SmartScreen 第一次執行時通常會跳出「Windows 已保護您的電腦」提示，使用者只需點擊 **「其他資訊」➔「仍要執行」** 即可正常使用。

## 更新內容

1. **被控端系統音訊即時串流與工具列音量開關**：新增 Windows WASAPI Loopback 音訊擷取與獨立 `audio` 傳輸通道，於控制端即時播放被控端系統聲音，並在遠端工具列提供放大後的音量／靜音切換鍵。
2. **遠端滑鼠游標型態即時同步**：
   - 被控端以 25ms（40Hz）即時偵測系統標準游標型態（箭頭、手指、文字輸入、等待、十字、各方向縮放、禁止、說明等）並僅於變更時同步至各已授權觀看端；當系統回傳隱藏游標時安全回退為標準箭頭，避免游標消失。
   - 控制端前景畫布支援不需先點擊即可即時 hover 同步遠端滑鼠位置，並透過 `WM_SETCURSOR` 即時刷新游標外觀。
3. **對話視窗新訊息非鎖定頂置通知**：收到對端新對話訊息時，自動將對話視窗短暫跳至最上層提醒，但不搶焦點、不鎖定置頂，不干擾目前操作。
4. **信令反向連線穩定度修正**：修正伺服器信令 `ReadJSON` 結構重用導致反向連線殘留前次呼叫端資訊的問題。

## 更新方式與相容性

- **控制端及被控端 APP 建議同步更新至 v0.16.0**：本版新增音訊串流通道與遠端游標型態同步（仍基於 `ndlink` 協定），兩端皆更新至 v0.16.0 即可完整使用音訊與游標型態同步功能。
- **協調與中繼協定維持相容，但建議一併更新伺服器至 v0.16.0**：協定版本與共用中繼封包格式未變更，但本版 `NanoDesk-Server.exe`（8,302,592 bytes）包含 `server/hub.go` 的信令 `ReadJSON` 結構重用修正，用以解決反向連線時殘留前次呼叫端資訊的問題；建議連同 `NanoDesk-Server.exe` 一併更新至 v0.16.0（`NanoDesk-Web.exe` 亦同步重建為 7,960,064 bytes）。
- 先從系統匣右鍵「離開」舊版，再開啟新版 **NanoDesk-App.exe**。原有身分、連線紀錄與設定沿用，MCP 仍為預設關閉。
- 曾安裝鎖定畫面支援服務者，請在新版 APP 按「設定 → 一般 → 安裝／更新服務」，讓受保護的服務副本與新版 APP 雜湊一致。

## 下載

- **NanoDesk-App.exe** — Windows 原生遠端桌面（v0.16.0，8,918,016 bytes），控制端與被控端共用，包含音訊串流、游標同步、MCP、持續 Shell 與共用續傳，也是伺服器匯出的原始範本。
- **NanoDesk-Server.exe** — 自架固定 ID、連線協調及中繼服務（8,302,592 bytes）。
- **NanoDesk-Web.exe** — 獨立 Web 版（7,960,064 bytes，維持小於 8,000,000 bytes）。
- **LICENSE** — MIT 授權條款。

## 驗證狀態與已知限制

- **自動化測試（`-race`）**：`core/audio`、`core/input`、`core/desktop`、`app/ndlink`、`app/engine` 與 `app/native` 全數通過。
- **實機測試**：已確認遠端音訊播放、滑鼠 hover 即時游標型態跟隨與對話視窗新訊息頂置通知正常。
- **體積狀態**：`NanoDesk-App.exe` 為 **8,918,016 bytes**（約 8.50 MiB），仍略高於 8,000,000 bytes 目標；`NanoDesk-Web.exe` 為 **7,960,064 bytes**，維持小於 8,000,000 bytes。
- 既有需要互動桌面／管理員權限之測試限制（如 `core/capture` `TestGDIRepeatedInitReleasesHandles` 與 `APP` manifest 提升權限）及多螢幕／鎖定畫面實體 Esc 等手動驗收項目沿用先前紀錄。

- [使用方式](https://github.com/joeboy0722/NanoDesk/blob/v0.16.0/README.md)
- [App 使用手冊](https://github.com/joeboy0722/NanoDesk/blob/v0.16.0/app/README.md)
- [MCP 操作說明與工具](https://github.com/joeboy0722/NanoDesk/blob/v0.16.0/MCP.md)
- [伺服器使用手冊](https://github.com/joeboy0722/NanoDesk/blob/v0.16.0/server/README.md)
- [驗證紀錄](https://github.com/joeboy0722/NanoDesk/blob/v0.16.0/TESTING.md)
- [建置體積與 SHA-256](https://github.com/joeboy0722/NanoDesk/blob/v0.16.0/BUILD-SIZES.txt)
- [MIT LICENSE](https://github.com/joeboy0722/NanoDesk/blob/v0.16.0/LICENSE)
