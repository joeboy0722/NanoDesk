# NanoDesk Android 跨平台開發計畫（A0）

> [!NOTE]
> 本計畫為 A0 研究階段產出之分階段路線圖，後續各階段須待使用者確認後依序執行。

---

## 1. 分階段開發路線圖

### 階段 A1a：最小工具鏈與跨平台編譯驗證（已完成）
- **目標**：建立獨立於正式程式碼的最小 `c-shared` 驗證程式，確認 Go 1.25.6 + NDK r29（API 26、`arm64-v8a` / `x86_64`）工具鏈、16 KB 對齊與純 Go 核心模組（`protocol`、`auth`、`relay`、`ndlink`）可編譯性，並盤點 `core/desktop` / `app/engine` 實際阻礙。
- **驗收條件**：雙架構 `.so` 產出且 `LOAD` 對齊 `2**14`（16 KB），不修改正式程式碼。

### 階段 A1b：依實際需求進行最小平台解耦與 Android C ABI 介面（已完成）
- **目標**：僅針對 Android 實際需要共用的連線與控制核心進行最小平台隔離，讓核心層可在 `GOOS=android` 編譯為 `.so`，且不影響現有 Windows 建置與測試。
- **已完成項目**：
  1. 補上 `//go:build windows` 與對應 `!windows`（明確回報 `errors.ErrUnsupported`）實作：`core/capture`、`core/encoder`、`core/input`、`core/clipboard`、`core/audio`、`core/config`、`core/identity`、`app/filework`、`app/engine/automation_shell_other.go`、`core/desktop`（`hub_windows.go` / `hub_other.go` / `storage_other.go`）。
  2. 新增 `StreamHub.PushEncodedFrame` 與 `Devices.ExternalEncodedVideo` / `OnKeyframeRequest`，讓 Android 硬體編碼之 H.264 Annex-B NAL 直接進入視訊廣播管線，避免原始像素 CPU 拷貝。
  3. 建立 `app/androidabi/abi.go`（`//go:build android`）精簡 C ABI，涵蓋生命週期、連線管理、影像注入、控制事件與明確的 Buffer 所有權／執行緒安全約定。
- **驗收條件**：
  - 現有 `.\build.ps1` 與 `go test -race` 在 Windows 維持通過。
  - `GOOS=android` 雙架構 `.so` 通過 16 KB 對齊檢查且實際連結核心函式。

### 階段 A2：Android 最小原型（連線 + 被控端畫面串流）（已完成，含 A2-R1 驗收補強）
- **目標**：在 Android Emulator（API 36.1）建立可運行的 Android 專案原型，完成安全儲存、信令註冊、P2P/Relay 連線與單向畫面傳輸。
- **已完成項目**：
  1. 建立 `android/` 專案（純原生 Android View + Kotlin + 精簡 JNI，無 AndroidX/Jetpack UI 額外相依性），並透過 `android/build_go.ps1` 產出帶 `SONAME` 之雙架構 `libnanodesk_core.so`。
  2. 實作 `SecureStore`（`AndroidKeyStore` AES-256-GCM 加密儲存 Ed25519 私鑰與設定）與完整 JNI 生命週期（`ND_Init`/`ND_Start`/`ND_Stop`/`ND_Shutdown`）。
  3. 實作 `ScreenCaptureService`（`ForegroundService` `mediaProjection` 類型 + `VirtualDisplay` + `MediaCodec` H.264 硬體編碼、SPS/PPS 快取置於每個 IDR 前、`VirtualDisplay.resize()`/`setSurface()` 旋轉處理、`PARAMETER_KEY_REQUEST_SYNC_FRAME`）。
  4. 於 API 36.1 模擬器完成 A2-R1 驗收：10 位數 ID 註冊與持久化、P2P 直連、拒絕連線（0 幀洩漏）、`request_keyframe` 恢復、直立（`576x1280`）與橫向（`1280x576`）H.264 串流經 Windows Media Foundation MFT（`app/native/decoder.cpp`）成功解碼。
- **驗收條件**：
  - `app-arm64-v8a-release.apk`（`6,762,930` bytes）通過 `zipalign -c -P 16 4`、16 KB ELF 對齊及 `apksigner` v2 簽章驗證。

### 階段 A3：Android 被控端完整控制（觸控手勢、輸入與權限管理）（已完成）
- **目標**：實現 Android 被控端遠端操作、基本輸入與安全權限提示。
- **已完成項目**：
  1. 實作 [NanoDeskAccessibilityService.kt](file:///d:/KVM/android/app/src/main/java/com/nanodesk/android/NanoDeskAccessibilityService.kt) 與 JNI `c_on_input` 回呼，將既有滑鼠/鍵盤協議映射為點擊、右鍵長按（550ms）、API 26 `continueStroke` 連續拖曳、滾輪捲動、`ACTION_SET_TEXT` 文字輸入及系統導航（Back/Home/Recents）。
  2. 實作依螢幕方向與 `getRealMetrics` 動態映射正規化座標 `[0.0, 1.0]` 至實體螢幕像素。
  3. 於 `MainActivity.kt` 加入無障礙服務即時狀態檢查與 Android 13+「受限設定」引導對話框。
  4. 嚴格維持 `RoleView` 零輸入注入；於 `release_control`、斷線及解綁時立即觸發 `cleanupActiveInput` 結束進行中之 `StrokeDescription`。
- **驗收條件**：
  - API 36.1 模擬器實測 `RoleView` 隔離、`RoleStandard` 拖曳／導航／清理均通過。
  - `app-arm64-v8a-release.apk`（`6,781,418` bytes）通過 16 KB 對齊與 `apksigner` v2 簽章驗證；Windows `.\build.ps1` 與 `go test -race` 維持通過。

### 階段 A4a：Android 控制端（主控端連線、硬體解碼與雙操作模式）（已完成）
- **目標**：實現 Android 作為控制端（連線並操作遠端 Windows/Android 主機），且不干擾既有被控端功能。
- **已完成項目**：
  1. 擴充 `app/androidabi/abi.go`（`androidVideoSink` 支援 `SourceEpoch` 重置通知與 `ND_VideoFeedback`）、`nanodesk_jni.c` 與 `NanoDeskCore.kt`（`connect`、`sendControl`、`videoFeedback`）。
  2. 實作解耦式 [H264SurfaceDecoder.kt](file:///d:/KVM/android/app/src/main/java/com/nanodesk/android/H264SurfaceDecoder.kt)（僅依賴 `android.view.Surface`，可擴充至 VR OS 渲染表面），處理 `SPS`/`PPS`/`IDR`、`OUTPUT_FORMAT_CHANGED` 與關鍵幀恢復。
  3. 實作 [ViewerActivity.kt](file:///d:/KVM/android/app/src/main/java/com/nanodesk/android/ViewerActivity.kt)：支援 `直接觸控`、`觸控板`、雙指縮放／平移、全螢幕、虛擬鍵盤與修飾鍵、多螢幕切換及 `RoleView` 唯讀隔離。
- **驗收條件**：
  - API 36.1 模擬器實測連線 Windows 雙螢幕主機：直立 `1280x720`（`1080x607`）、切換螢幕 2 `800x600`（`1080x820`）、直接觸控點擊／拖曳、觸控板移動、旋轉與斷線 `ReleaseAllKeys` 清理皆 **PASS**。
  - `app-arm64-v8a-release.apk`（`6,799,174` B）與 `app-x86_64-release.apk`（`7,289,872` B）皆通過 16 KB 對齊與 v2 簽章驗證；Windows `.\build.ps1` 與 `go test -race` 維持通過。

### 階段 A4b：音訊、剪貼簿與檔案傳輸（已完成）
- **目標**：補齊控制端 `AudioTrack`、被控端 `AudioPlaybackCapture`（API 29+）、前景剪貼簿同步與 SAF／App 私有目錄雙向檔案傳輸。
- **已完成項目**：
  1. 實作 [AudioController.kt](file:///d:/KVM/android/app/src/main/java/com/nanodesk/android/AudioController.kt) 與 `core/audio/audio_other.go` 平台回呼：控制端以 `AudioTrack`（24kHz 立體聲 16-bit PCM + IMA ADPCM）播放；被控端於 API 29+ 使用 `AudioPlaybackCapture`，API 26–28 明確顯示不支援並回報 `errors.ErrUnsupported`。
  2. 實作前景剪貼簿同步（`ViewerActivity.kt` 手動送出／取得 `clipboard_set` / `clipboard_get` 與寫入 `clipboard_sync`），嚴格遵循 Android 10+ 背景剪貼簿限制。
  3. 實作雙向檔案傳輸：沿用 `app/filework`（於 `paths_other.go` 實作安全目錄檢查，相容 Android `/data/user/0` 系統符號連結並正規化 Windows 來源檔名），配合 `ViewerActivity` SAF 選檔暫存傳送、`CancelFiles` 取消及 `filesDir/received` 安全接收。
- **驗收條件**：
  - API 36.1 模擬器實測 `AudioPlaybackCapture`、`filework` 檔案接收（55 B `completed`）、`RoleStandard` 權限檢查皆 **PASS**；`app-arm64-v8a-release.apk`（`6,867,498` B）與 `app-x86_64-release.apk`（`7,374,308` B）均通過 16 KB 對齊與 v2 簽章驗證；Windows `.\build.ps1` 與 `go test -race` 維持通過。

### 階段 A4c：Android 正式 UI 設計與使用體驗改善（已完成）
- **目標**：對齊 NanoDesk Windows 版品牌視覺與操作體驗，維持純原生 Android View + XML 資源架構。
- **已完成項目**：
  1. 建立品牌配色與深淺色主題資源（`colors.xml` / `values-night/colors.xml` / `themes.xml`）、向量圖示與形狀資源（`ic_nanodesk.xml`、`ic_launcher.xml`、`bg_*.xml`），以及繁體中文／英文雙語資源（`values/strings.xml`、`values-en/strings.xml`）。
  2. 重構 `MainActivity`（`activity_main.xml`）為 3 分頁結構（首頁、設定頁、診斷頁），支援主題切換（跟隨系統／淺色／深色）、預設操作模式設定、ID 複製、日誌複製／清除與 `Edge-to-Edge` WindowInsets。
  3. 重構 `ViewerActivity`（`activity_viewer.xml`）為最大化遠端畫布與可收合頂部浮動工具列，支援直立、橫向、虛擬鍵盤與既有操作功能。
- **驗收條件**：
  - 於 API 36.1 模擬器實測並截圖確認首頁、設定頁、診斷頁、遠端控制頁（展開與收合工具列）、淺色／深色主題及橫向模式顯示正常。
  - `app-arm64-v8a-release.apk`（`6,892,322` B，較 A4b 增加 `24,824` B）與 `app-x86_64-release.apk`（`7,399,132` B）通過 16 KB 對齊與 v2 簽章驗證。

### 階段 A4-R1：Android 與 Windows APP 功能一致性修正（已完成）
- **目標**：以既有 Windows APP 為正式產品基準，移除工程測試介面，補齊核心產品功能與操作流程一致性。
- **已完成項目**：
  1. C ABI / JNI 擴充：`ND_SetHostPasswords`（View/Standard/Admin 三級密碼）、`ND_SendChat`、`ND_GetInboundSessionsJSON`、`ND_GetVideoDiagnosticsJSON`。
  2. 首頁與設定頁重構：移除底部三分頁與首頁 `Connect Server` / `Disconnect All`，改為啟動自動註冊與背景重連、單一首頁（遠端連線、本機 ID、連入/連出統計、精簡螢幕分享、`SavedComputer` 最近連線編輯/刪除/直連）＋右上角設定入口（含 TLS 憑證匯入/檢視/清除、三級密碼、無障礙、音訊/檔案、主題/預設模式、MCP 預設關閉說明與診斷日誌）。
  3. 人工授權補齊 4 選項（僅觀看／一般控制／完全控制／拒絕）；`ViewerActivity` 改為 `TextureView`、通道就緒授權面板（請求授權或密碼登入），並補齊主控權接管/釋放、文字對話、成員/連線資訊與協同指示筆。
- **驗收條件**：
  - Windows `.\build.ps1` 與 `go test -race ./core/identity/... ./app/engine/...` **PASS**。
  - `app-arm64-v8a-release.apk`（`6,935,506` B）與 `app-x86_64-release.apk`（`7,442,108` B）皆通過 `zipalign -c -P 16 4` 與 `apksigner` v2 驗證。
  - API 36.1 模擬器完成自動啟動上線、最近連線、設定頁、淺／深色主題、授權面板與橫向配置截圖驗證。

### 階段 A4-R2：Android MCP 相容性補全（已完成）
- **目標**：讓既有 Windows Global MCP / Session MCP 可完整遠端調用 Android 被控端，並保留原有角色與人工授權安全機制。
- **已完成項目**：
  1. 按需單幀 `capture`：`ScreenCaptureService` 快取最新含 CSD 的 IDR，僅於 MCP 呼叫 `capture` 時以 `MediaCodec` + `ImageReader`（`OnImageAvailableListener`）單幀解碼輸出 BGRA，透過 `ND_RegisterCaptureCallback` 接通 `androidCapturer` 與 `frame_ref` 定位鏈（不重建 `VirtualDisplay`、未使用時零解碼負擔）。
  2. POSIX `/system/bin/sh`：於 `app/engine/automation_shell_other.go` 實作 `shell_execute` / `shell_output` / `shell_cancel`（`Setpgid` + `-pgid` `SIGKILL` 清理進程組、30s 逾時、256 KB 緩衝上限與 `RoleAdmin` / `HUMAN_STOPPED` 檢查）。
  3. 能力宣告：於 `app/engine/automation_host.go` `info` 動作回傳 `os`、`shell`（`/system/bin/sh`）與 `capabilities`（`sandbox: true`）。
- **驗收條件**：
  - API 36.1 模擬器實測 Windows MCP 連線 Android Host：`RoleAdmin` 密碼登入、未授權拒絕、`info`、`capture`（`576x1280` `frame_ref`）、`input`、`shell_execute`/`output`/`cancel` 與 `AutomationStop` 拒絕皆 **PASS**；Windows `.\build.ps1` 與 `go test -race` 維持 **PASS**；`app-arm64-v8a-release.apk`（`7,084,218` B）與 `app-x86_64-release.apk`（`7,590,772` B）通過 16 KB 對齊。

### 階段 A5：Samsung Galaxy A8+（Android 9 / API 28）實機驗收（已完成首輪實機驗證）
- **實機環境**：`SM-A730F`、Android 9（API 28）、`arm64-v8a`、正式 DDNS Server `https://joeboy0723.ddns.net:8443`、正式 Windows `NanoDesk-App.exe`（`8682012477` + Dual MCP）。
- **實測解決之相容性問題**：
  1. Go 1.25 `os/exec.Start()` 呼叫 `pidfd_open(434)` 遭 Android 9 seccomp 觸發 `SIGSYS`：於 `automation_shell_other.go` 改採 `syscall.ForkExec` + `syscall.Wait4` 避開。
  2. Exynos API 28 `ImageReader` 單幀渲染超時：於 `ScreenCaptureService.kt` 改採 `MediaCodec` ByteBuffer 模式直接將 YUV420 轉 BGRA。

### 階段 A5-R1：實機修正與完整驗收補強（已完成）
- **已完成項目**：
  1. 修正 [NanoDeskAccessibilityService.kt](file:///d:/KVM/android/app/src/main/java/com/nanodesk/android/NanoDeskAccessibilityService.kt) 短按判斷（`65ms` / `6px` 門檻內以單筆 `45ms` `StrokeDescription` 送出，長按與拖曳維持 `continueStroke`），並修正 [ScreenCaptureService.kt](file:///d:/KVM/android/app/src/main/java/com/nanodesk/android/ScreenCaptureService.kt) MCP `capture` 主動請求關鍵幀等待最新 IDR。
  2. 修正實測發現之 UI 與生命週期缺陷：`activity_main.xml` `statusBadge` 限制 `maxWidth="180dp"`/`maxLines="1"` 避免長錯誤推擠設定按鈕；`MainActivity.kt` 補齊 `NanoDeskCore.getState() != 0` 檢查。
  3. 完成實機驗收：MCP 雙向傳檔、Relay 中繼、Wi-Fi 斷線重連、`View`/`Standard`/`Admin` 三級密碼隔離、`Shell` 退出碼 `42`／取消／`timeout`、30 分鐘穩定性採樣（`88.8 MB` PSS、5,820 幀），以及熄屏／無密碼滑動鎖屏行為實測與 API 26+／Android 15 QPR1+ 限制分析。
- **驗收條件**：Windows `.\build.ps1`、`go test -race ./core/desktop/... ./app/engine/... ./app/automcp/...`、`app-arm64-v8a-release.apk`（`7,002,342` B）與 `app-x86_64-release.apk`（`7,508,896` B）16 KB 對齊與 v2 簽章皆 **PASS**。

### 階段 A6：快速連線設定與憑證分發（已完成實作與驗證）
- **已完成項目**：
  1. 沿用 `appprofile.Profile` v1 與 `.ndprofile` JSON 格式，於 [ndprofile.go](file:///d:/KVM/core/appprofile/ndprofile.go) 實作 `.ndprofile` 編解碼、CA SHA-256 指紋摘要、QR Code 雙模式編解碼（優先完整 DER/Base64 CA + SHA-256，超過 `1,850` bytes 自動切換指紋驗證模式）及一次性 TLS 公開憑證抓取與 `x509.Verify` 驗證。
  2. 引入並固定第三方 QR 函式庫版本與授權聲明：Windows 採 `github.com/skip2/go-qrcode`（`v0.0.0-20200617195104-da1b6568686e`，MIT，0 傳遞相依，內嵌 [THIRD_PARTY_NOTICES.txt](file:///d:/KVM/app/native/THIRD_PARTY_NOTICES.txt)）；Android 採 `com.google.zxing:core:3.5.3`（Apache-2.0，0 傳遞相依，無 Play Services，內嵌 [THIRD_PARTY_NOTICES.txt](file:///d:/KVM/android/app/src/main/assets/THIRD_PARTY_NOTICES.txt)）。
  3. Windows APP（[profile_qr.go](file:///d:/KVM/app/native/profile_qr.go)、[ui.cpp](file:///d:/KVM/app/native/ui.cpp)、[main.go](file:///d:/KVM/app/main.go)）新增 `.ndprofile` 匯出／匯入與原生 GDI QR Code 分享視窗，預設不包含 Access Key，匯入前彈窗確認。
  4. Android APP（[abi.go](file:///d:/KVM/app/androidabi/abi.go)、[QrScannerActivity.kt](file:///d:/KVM/android/app/src/main/java/com/nanodesk/android/QrScannerActivity.kt)、[SettingsActivity.kt](file:///d:/KVM/android/app/src/main/java/com/nanodesk/android/SettingsActivity.kt)）新增原生 `Camera2` QR 掃描器、`.ndprofile` 匯入／匯出、憑證 SHA-256 顯示與匯入確認對話框。
- **驗收條件**：
  - `go test -race ./core/appprofile/... ./core/desktop/... ./app/engine/... ./app/automcp/... ./app/native/...` 全數 **PASS**。
  - `NanoDesk-App.exe`（`9,156,608` B，較前版 `+101,888` B）、`app-arm64-v8a-release.apk`（`7,138,042` B，`+135,700` B）與 `app-x86_64-release.apk`（`7,660,772` B，`+151,876` B）通過 16 KB 對齊與 v2 簽章驗證；`server/` 與 `web/` 維持零修改。
  - A6 實體相機 QR Code 掃描驗收通過。

### 階段 A6-R1：人工實機操作缺陷修正階段（已完成；`BUG-01`/`02`/`04`/`06` 驗收通過）
- `BUG-01`、`BUG-02`、`BUG-04` 人工驗收 **PASS**；`BUG-06` 滑鼠點擊明顯改善，保留現有修正；`BUG-03`、`BUG-05`、`BUG-08` 人工驗收 **FAIL**，並新增 `BUG-09`、`BUG-10`，轉入 A6-R2 處理。

### 階段 A6-R2：跨 App 輸入、雙向剪貼簿、音訊與畫面恢復修正（已完成；部分項目轉入 A6-R3）
- **修正項目**：
  1. `BUG-05`：於 [NanoDeskAccessibilityService.kt](file:///d:/KVM/android/app/src/main/java/com/nanodesk/android/NanoDeskAccessibilityService.kt) 擴充跨視窗 `windows` 焦點搜尋與 `ACTION_PASTE` 備援，並新增輕量 [NanoDeskInputMethodService.kt](file:///d:/KVM/android/app/src/main/java/com/nanodesk/android/NanoDeskInputMethodService.kt)（原生 `InputMethodService` + `InputConnection`，可於系統輸入法設定啟用）。
  2. `BUG-08` / `BUG-09`：於 [clipboard_other.go](file:///d:/KVM/core/clipboard/clipboard_other.go) 實作 `WriteBatch`/`ReadBatch`（UTF-16LE `UnicodeText` 雙向編解碼）解決 Windows `clipboard_batch_*` 失敗；[ViewerActivity.kt](file:///d:/KVM/android/app/src/main/java/com/nanodesk/android/ViewerActivity.kt) 補齊 `clipboard_auto:true`、`"clipboard_data"` 接收與 `"clipboard_sync"`+`"clipboard_set"` 雙發送。
  3. `BUG-03`：於 [AudioController.kt](file:///d:/KVM/android/app/src/main/java/com/nanodesk/android/AudioController.kt) 加入播放狀態恢復與 PCM 封包/振幅日誌。
  4. `BUG-10`：於 [H264SurfaceDecoder.kt](file:///d:/KVM/android/app/src/main/java/com/nanodesk/android/H264SurfaceDecoder.kt) 先排空輸出佇列再取輸入緩衝避免阻塞丟幀；[ViewerActivity.kt](file:///d:/KVM/android/app/src/main/java/com/nanodesk/android/ViewerActivity.kt) 補齊 `onDecoderError` `videoFeedback(..., false)`、2.8s 畫面凍結看門狗及斷線隱藏游標。
- **A6-R2 人工驗收結果**：
  - `BUG-03`（Android 控制 Windows 音訊）：**PASS**（人工確認實際聽感正常）；手機鍵盤輸入中文正常。
  - `BUG-05`（Windows 控制 Android）：滑鼠正常、英數字輸入正常，但啟用 NanoDesk 遠端輸入法後仍無法輸入中文。
  - `BUG-08`（Windows 控制 Android 剪貼簿）：Windows 複製 → Android 貼上正常，但 Android 複製 → Windows 無同步。
  - `BUG-09`（Android 控制 Windows 剪貼簿）：失敗；`BUG-10`（畫面凍結）：暫未再遇，維持待長期驗證。

### 階段 A6-R3：中文鍵盤與雙向剪貼簿修正（已引入退化，轉入 A6-R4 修復）
- **A6-R3 人工驗收結果**：
  - Windows → Android 中文輸入正常，但 `Backspace` 與特殊鍵失效、Windows 複製至 Android 貼上退化、Android 複製至 Windows 仍失敗。
  - Android → Windows 主控端剪貼簿仍失敗。
  - Windows → Windows 回歸出現主控端 IME 搶字與 `Shift` 切換被控端輸入法不一致，且剪貼簿／快捷鍵退化。

### 階段 A6-R4：P0 鍵盤回歸修復與 P1 剪貼簿獨立診斷修復（Windows → Windows 回歸 **PASS**；餘項轉入 A6-R5）
- **A6-R4 人工驗收結果**：
  - Windows → Windows 鍵盤及雙向剪貼簿已恢復正常（**PASS**）。
  - Windows → Android 中英文輸入正常，但部分特殊鍵仍被 Windows 注音輸入法攔截；Windows APP 顯示 `「無法同步本機剪貼簿：open clipboard: Access is denied.」`。

### 階段 A6-R5：IME 特殊鍵衝突與 Windows `OpenClipboard` Access Denied 修復（部分驗收通過；餘項轉入 A6-R6）
- **A6-R5 人工驗收結果**：
  - Windows → Android 中英文輸入、特殊鍵及 Windows 剪貼簿同步至 Android 貼上已正常（**PASS**）。
  - 剩餘兩項：中文輸入模式下 `Ctrl+V` 直接輸出字母 `v`；Android 主動複製仍無法同步回 Windows；Android 主控端剪貼簿尚未複驗。

### 階段 A6-R6：中文模式 `Ctrl+V` 修飾鍵時序與 Android → Windows 剪貼簿序號對齊（已完成工程驗證，待人工驗收）
- **修正項目**：
  1. **P0（中文模式 `Ctrl+V` 輸出字母 `v`）**：`WH_KEYBOARD_LL` 吞掉 `VK_LCONTROL` 後本機 `TranslateMessage` 不知 `Ctrl` 按下，若 `GetAsyncKeyState` 在低階 Hook 瞬間未即時更新而放行 `V`，即會翻譯出 `WM_CHAR('v')` 並於中文模式送出 `type_text`。於 [ui.cpp](file:///d:/KVM/app/native/ui.cpp) 依 Hook 事件維護 `hookLCtrl..hookRWin` 實體修飾鍵狀態，並於 `isImeCompositionVK` 與 `WM_CHAR` 檢查 `anyModifierDown()`，確保快捷鍵一律直通遠端、絕不誤轉為文字。
  2. **P1（Android → Windows 剪貼簿同步）**：查明 Windows 控制端 [main.go](file:///d:/KVM/app/main.go) 在 `v.clipSync.Versioned == true`（`clipboardProtocol: 2`）且已將本機最新複製發布至遠端（`v.clipPublished`）時，未同步更新 `lastClipboard`，導致接收 Android 推播之 `clipboard_batch` 時 `expected` 仍為舊序號而於 `WriteBatch` 因 `clipboard changed before update` 靜默失敗。已於 [main.go](file:///d:/KVM/app/main.go#L887-L890) 允許 `current == v.clipPublished` 作為合法 `expected`。
- **驗收條件**：僅重建受影響之 Windows 產物（`NanoDesk-App.exe` `9,161,216` B），`go test -race -count=1` 全數 **PASS**；未修改 Android 程式碼故沿用 A6-R4 APK。A7 鎖屏與喚醒研究維持暫緩。

---

## 2. 風險與緩解措施

| 風險項目 | 影響 | 緩解策略 |
| --- | --- | --- |
| **Android 14+ `MediaProjection` 每次須重新授權** | 無法實現完全無互動的後台重新連線擷取 | 設計清晰的系統授權狀態機與 UI 提示；若被系統中止（`onStop`），主動通知控制端並引導本地使用者重新授權 |
| **Android 13+ 側載 APK 封鎖無障礙服務** | 使用者初次安裝難以啟用被控操作 | 內建分步圖文引導（開啟 App Info → 允許受限設定 → 開啟無障礙），並偵測權限狀態 |
| **`pion/webrtc` / `net.Interfaces()` 在 Android 11+ 受限** | P2P 直連候選位址收集可能失敗 | A1/A2 優先於 API 36.1 實測；若受限，透過 Android `ConnectivityManager` 取得本機 IP 注入或回退 Relay 通道 |
| **硬體 `MediaCodec` 裝置相容性差異** | 部分 SoC 不支援特定 profile 或忽略 IDR 請求 | 強制使用 Baseline/Constrained Baseline H.264、設定合理 `KEY_I_FRAME_INTERVAL`（如 2 秒）作為備援 |
| **APK 體積膨脹** | 雙 ABI（`arm64-v8a` + `x86_64`）可能超過預期體積 | 發行時採用 ABI Split APK 或 App Bundle（AAB），Go 編譯使用 `-ldflags="-s -w" -trimpath` |
| **Android 10+ 背景剪貼簿限制** | 無法背景自動同步本機複製內容 | 明確界定為「前景觸發同步」或手動按鈕同步，不違反系統隱私規範 |
