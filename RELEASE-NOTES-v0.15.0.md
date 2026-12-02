## ⚠️ 重要聲明與免責條款 (Disclaimer)
*當您下載並使用本專案之任何編譯成品（包含但不限於 NanoDesk 相關執行檔）時，即代表您已閱讀並完全同意以下條款：*

1. **授權模式**：本專案採用 MIT License 開源授權。
2. **按現狀提供 (AS IS)**：本軟體由作者基於個人技術分享免費提供，*不提供任何形式的明示或暗示保證*。
3. **作者完全免責**：本軟體涉及遠端桌面與系統操控相關操作。在任何情況下，對於因使用或無法使用本軟體而產生的任何直接、間接、附帶、特別或衍生性損害（包括但不限於連線中斷、連線失敗、資訊安全漏洞、營業損失、資料遺失或業務中斷），*原作者均不承擔任何法律與損害賠償責任*。使用者須自行承擔所有操作、網路安全與資安風險。

## 💡 執行與安全提示
- **Windows SmartScreen 提示**：任何剛開源、尚未購買微軟數位憑證簽名的全新 `.exe`，其他使用者的 Windows SmartScreen 第一次執行時通常會跳出「Windows 已保護您的電腦」提示，使用者只需點擊 **「其他資訊」➔「仍要執行」** 即可正常使用。

## 更新內容

1. **輕量端對端加密傳輸 `ndlink`（移除 `pion/webrtc/v4` 生態系）**：以純 Go 標準庫實作 X25519 金鑰交換 + AES-256-GCM 端對端加密通道、5 條可靠有序資料通道（`control`、`files`、`filemeta`、`automation`、`automation-stop`）與 Annex-B H.264 影像軌道，徹底移除 `NanoDesk-App.exe` 正式編譯中所有 `pion` 依賴。`NanoDesk-App.exe` 由原本 15,332,864 bytes 大幅縮減至 **8,871,424 bytes（約 8.46 MiB，-42.1%）**。
2. **直連與中繼串流穩定度與防破圖優化**：
   - 收端集齊完整 Annex-B 影格分片後才交付解碼器，絕不輸出不完整或破損影格；支援 `(frameID, fragIdx)` 精準 NACK 補包與 2048-bit 防重放視窗。
   - 直連 UDP socket 配置 4 MB 收發緩衝與獨立非同步影格派送；中繼模式針對 `relay.ClientConn` pacer 加入停滯偵測（25ms 停滯才觸發補包，避免假 NACK 風暴）與大關鍵幀保護，並移除外層 `sendMu` 阻塞與補回 `retryVideo` 關鍵幀恢復輪詢。
3. **純標準庫 MCP 實作與全專案二進位瘦身**：
   - `app/automcp` 改用純 Go 標準庫實作無狀態 Streamable HTTP JSON-RPC 2.0 伺服器（保留官方 `go-sdk` 作為自動化測試客戶端驗證 24 個工具相容），從 APP 正式依賴中移除 `go-sdk`、`jsonschema-go`、`segmentio`、`oauth2` 等。
   - 移除 `core/securedesktop` 對 `encoding/xml` 與 `core/relay` 對 `pion/stun` 的生產依賴；重構 `clipboard_files.cpp` 移除 `<thread>`/`<future>`/`try-catch`，全專案 C++ 啟用 `-Os -fno-rtti -fno-exceptions` 搭配 `-trimpath` 與 `-Wl,--gc-sections`。
4. **UI 與操作體驗修正（承接 v0.14.0 後）**：包含全螢幕工具列覆蓋層修正與分層 AI 控制黃色邊框顯示修正。

## 更新方式與相容性

- **控制端及被控端 APP 必須同步更新至 v0.15.0**：本版已將 APP 端對端傳輸層由 WebRTC 切換為輕量 `ndlink` 協定，與 v0.14.0 舊版 APP 無法直接互通；原本的 WebRTC 版本已完整保留於 `backup/webrtc-main` 分支。
- **協調與中繼協定維持相容**：`NanoDesk-Server.exe` 協調協定版本與共用中繼封包格式未變更，既有 v0.13.0／v0.14.0 伺服器可直接沿用；本輪亦隨 `build.ps1` 一併重建 `NanoDesk-Server.exe`（8,302,592 bytes）與 `NanoDesk-Web.exe`（7,952,896 bytes）。
- 先從系統匣右鍵「離開」舊版，再開啟新版 **NanoDesk-App.exe**。原有身分、連線紀錄與設定沿用，MCP 仍為預設關閉。
- 曾安裝鎖定畫面支援服務者，請在新版 APP 按「設定 → 一般 → 安裝／更新服務」，讓受保護的服務副本與新版 APP 雜湊一致。

## 下載

- **NanoDesk-App.exe** — Windows 原生遠端桌面（v0.15.0 輕量化 `ndlink` 版，8,871,424 bytes），控制端與被控端共用，包含 MCP、持續 Shell 與共用續傳，也是伺服器匯出的原始範本。
- **NanoDesk-Server.exe** — 自架固定 ID、連線協調及中繼服務（8,302,592 bytes）。
- **NanoDesk-Web.exe** — 獨立 Web 版（7,952,896 bytes，維持小於 8,000,000 bytes）。
- **LICENSE** — MIT 授權條款。

## 驗證狀態與已知限制

- **自動化測試（`-race`）**：`kvm/app/ndlink` 5 輪連續壓力測試（含 8% 丟包＋亂序下 512 KB SHA-256 驗證與 5% 丟包下 H.264 幀無損恢復）、`kvm/app/automcp`（含官方 `go-sdk` 客戶端連線與 24 工具驗證）、`kvm/app/engine`（20 項測試含 MCP RPC、PowerShell、雙向剪貼簿資料夾與續傳檢查點）、`kvm/app/native`（OLE 虛擬檔案／資料夾剪貼簿與 H.264 編解碼）、`kvm/core/securedesktop`（含 Windows `Schedule.Service` COM XML 驗證）與 `kvm/core/relay` 全數通過。
- **實機測試**：已確認直連大變化畫面無破圖、強制中繼連線（`6652401542`）只讀收流 7.82 秒穩定接收 74 幀無斷線、實機 MCP 端點（24 工具）回應正常。
- **體積狀態**：`NanoDesk-App.exe` 已從 15.33 MB 縮減至 **8.87 MB（8,871,424 bytes）**，仍略高於 8,000,000 bytes 目標；`NanoDesk-Web.exe` 為 **7,952,896 bytes**，維持小於 8,000,000 bytes。
- 既有需要互動桌面／管理員權限之測試限制（如 `core/capture` `TestGDIRepeatedInitReleasesHandles` 與 `kvm/app` manifest 提升權限）及多螢幕／鎖定畫面實體 Esc 等手動驗收項目沿用先前紀錄。

- [使用方式](https://github.com/joeboy0722/NanoDesk/blob/v0.15.0/README.md)
- [App 使用手冊](https://github.com/joeboy0722/NanoDesk/blob/v0.15.0/app/README.md)
- [MCP 操作說明與工具](https://github.com/joeboy0722/NanoDesk/blob/v0.15.0/MCP.md)
- [伺服器使用手冊](https://github.com/joeboy0722/NanoDesk/blob/v0.15.0/server/README.md)
- [驗證紀錄](https://github.com/joeboy0722/NanoDesk/blob/v0.15.0/TESTING.md)
- [建置體積與 SHA-256](https://github.com/joeboy0722/NanoDesk/blob/v0.15.0/BUILD-SIZES.txt)
- [MIT LICENSE](https://github.com/joeboy0722/NanoDesk/blob/v0.15.0/LICENSE)
