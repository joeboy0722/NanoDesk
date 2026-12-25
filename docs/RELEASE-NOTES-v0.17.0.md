## ⚠️ 重要聲明與免責條款 (Disclaimer)
*當您下載並使用本專案之任何編譯成品（包含但不限於 NanoDesk 相關執行檔與 APK）時，即代表您已閱讀並完全同意以下條款：*

1. **授權模式**：本專案採用 MIT License 開源授權。
2. **按現狀提供 (AS IS)**：本軟體由作者基於個人技術分享免費提供，*不提供任何形式的明示或暗示保證*。
3. **作者完全免責**：本軟體涉及遠端桌面與系統操控相關操作。在任何情況下，對於因使用或無法使用本軟體而產生的任何直接、間接、附帶、特別或衍生性損害（包括但不限於連線中斷、連線失敗、資訊安全漏洞、營業損失、資料遺失或業務中斷），*原作者均不承擔任何法律與損害賠償責任*。使用者須自行承擔所有操作、網路安全與資安風險。

## 🚨 重大相容性與資安公告

- **⚠️ v0.17.0 APP 不相容以往版本（必須雙端同步更新）**：本版剪貼簿子系統全面遷移至統一 `clip_*` 協議，並徹底移除舊版 `clipboard_*` 相容層。**v0.17.0 的 Windows APP 與 Android APP 無法與 v0.16.x 及更早版本互通剪貼簿同步**，請務必將控制端與被控端一併更新至 v0.17.0。
- **Server 版本說明**：`server/` 正式程式碼與固定 ID／中繼信令協議未變更，**既有 v0.16.x `NanoDesk-Server` 可直接沿用，無需強制升級**；若須重新部署或與本版發行保持一致，亦提供同步建置之 `NanoDesk-Server.exe`。
- 維持 v0.16.1 起之雙向身分驗證與 v0.16.4 雙 MCP 預設關閉與裝置級授權隔離機制。

## 💡 執行與安全提示

- Windows 版為 x64 預發行版，首次執行若出現 SmartScreen 提示，可先核對 `BUILD-SIZES.txt` 中的 SHA-256。
- Android 版提供 `arm64-v8a` 與 `x86_64` Release APK（minSdk 26，已通過 16 KB ELF／APK 對齊與 v2 簽章驗證），使用 Debug 測試簽章建置，覆蓋安裝時請確認與前次測試簽章一致。

## 更新內容

1. **新增 Android 原生 APP（被控端與控制端）**。採用 Go Core（`c-shared`）＋精簡 JNI＋Kotlin 原生 View 架構，支援 `arm64-v8a`／`x86_64`（minSdk 26）：
   - **被控端**：`MediaProjection`＋`MediaCodec` 硬體 H.264 編碼、`AccessibilityService`（點擊、長按、`continueStroke` 連續拖曳、滾輪、系統導航）與原生 `InputMethodService`（支援中英文遠端輸入）、雙向檔案傳輸及 Android MCP 相容（`capture`、`frame_ref`、沙盒 `/system/bin/sh`）。
   - **控制端**：`MediaCodec` 硬體解碼與 `Surface` 渲染、直接觸控／觸控板（含游標顯示）、雙指縮放平移、多螢幕切換、`AudioTrack` 遠端音訊播放與文字對話。
2. **新增 QR Code／`.ndprofile` 快速連線設定與憑證匯入**。Windows APP 支援產生包含伺服器網址、公開 CA 憑證及 SHA-256 指紋的 QR Code 與 `.ndprofile` 設定檔（預設不含 Access Key，且嚴禁匯出私鑰與密碼）；Android APP 透過原生相機與 `zxing-core` 掃描匯入並於確認後套用。
3. **統一 `clip_*` 剪貼簿同步架構重構（Windows／Android）**。將雙向同步判定、去重、回授防護、Host 版本仲裁、ACK 冪等性與多 Session 隔離集中至 `core/clipboard` `SyncCoordinator` 與 `PlatformManager`，徹底移除舊 `clipboard_*` 協議分支與雙重輪詢，修正連續複製、背景切回同步、Windows `MasterOverride` 誤拒與中文輸入法下 `Ctrl+V` 等問題。
4. **建置與維護策略調整**。Windows APP、Android APP、Server 與 MCP 列為主要維護項目；Web Client 降為選用維護項目並自預設 `.\build.ps1` 分離（保留 `web/` 原始碼，可用 `.\build.ps1 -WebOnly` 或 `-WithWeb` 獨立建置），不再以 Web 8 MB 體積門檻阻擋主要產物發布。

## 更新方式與相容性

- **控制端與被控端（Windows／Android）須同步更新至 v0.17.0**；舊版 `NanoDesk-App.exe` 與 v0.17.0 之間不相容新版剪貼簿協議。
- **Server**：既有 v0.16.x `NanoDesk-Server` 無需強制更新即可配合 v0.17.0 APP 運作。
- Windows 請先從系統匣右鍵「離開」舊版，再開啟新版 **NanoDesk-App.exe**（沿用既有身分與設定）；曾安裝鎖定畫面支援服務者請於「設定 → 一般 → 安裝／更新服務」更新服務副本。

## 下載

- **NanoDesk-App.exe** — Windows 原生遠端桌面，控制端與被控端共用（9,179,136 bytes）。
- **NanoDesk-Server.exe** — 自架固定 ID、連線協調及中繼服務（8,315,392 bytes）。
- **app-arm64-v8a-release.apk** — Android 64 位元 ARM 安裝包（7,208,198 bytes）。
- **app-x86_64-release.apk** — Android x86_64 安裝包（7,714,144 bytes）。
- **BUILD-SIZES.txt** — Windows 執行檔體積與 SHA-256 校驗報告。
- **LICENSE** — MIT 授權條款（第三方聲明詳見 `app/native/THIRD_PARTY_NOTICES.txt`）。

## 驗證狀態與已知限制

- **自動化與競態測試（`go test -race`）**：`kvm/core/clipboard`、`kvm/core/desktop`、`kvm/app/engine`、`kvm/app/automcp`、`kvm/app/native` 全數通過。
- **Windows 與 Android 實機驗收（Samsung Galaxy A8+ / Android 9 / API 28）**：Windows ↔ Windows、Windows 控制 Android、Android 控制 Windows 雙向剪貼簿同步（單次複製、連續複製、相同內容、其他 App 複製及中英文 `Ctrl+V`）12/12 全數通過；Android 被控／主控畫面、觸控、中英文輸入、QR Code 掃描匯入與雙 MCP 工具已通過實機驗收。
- **未驗證項目（`UNVERIFIED`）**：Android 10+（API 29+）實機 `AudioPlaybackCapture` 系統音訊擷取與背景剪貼簿限制、Android 8.0（API 26）實機相容性、Android ↔ Android 雙機直連、斷線重連剪貼簿壓力測試，以及 Web Client 實機同步（已暫停主動驗收）。

- [使用方式](https://github.com/joeboy0722/NanoDesk/blob/v0.17.0/README.md)
- [App 使用手冊](https://github.com/joeboy0722/NanoDesk/blob/v0.17.0/app/README.md)
- [MCP 操作說明與工具](https://github.com/joeboy0722/NanoDesk/blob/v0.17.0/docs/MCP.md)
- [伺服器使用手冊](https://github.com/joeboy0722/NanoDesk/blob/v0.17.0/server/README.md)
- [驗證紀錄](https://github.com/joeboy0722/NanoDesk/blob/v0.17.0/docs/TESTING.md)
- [建置體積與 SHA-256](https://github.com/joeboy0722/NanoDesk/blob/v0.17.0/BUILD-SIZES.txt)
- [MIT LICENSE](https://github.com/joeboy0722/NanoDesk/blob/v0.17.0/LICENSE)
