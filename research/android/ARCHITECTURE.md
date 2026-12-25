# NanoDesk Android 跨平台架構研究（A0）

> [!NOTE]
> 本文件為 A0 階段架構研究產出，嚴格遵守不修改正式程式碼、不進行重構、不建立正式 APP 之原則。所有未經實機或實編驗證之項目均標記為 `UNVERIFIED`。

---

## 1. 研究目標與約束條件

- **目標平台**：Android 同時支援控制端（Controller）與被控端（Host），優先聚焦 **Android 被控端**。
- **核心原則**：維持 MIT 授權、小體積、低資源占用、低外部相依性及私有化部署能力；不要求 Root、ADB 常駐或解鎖 Bootloader；不得透過規避 Android 安全機制達成功能。
- **版本與 ABI**：暫定 `minSdk = 26`（Android 8.0），主要開發測試目標 `API 36.1`（Android 16），支援 `arm64-v8a` 與 `x86_64`。
- **未來擴充性**：平台抽象層須保留未來支援 Linux / VR OS 之擴充空間，且不得為跨平台而大規模重寫現有 Windows 程式碼。
- **既有元件邊界（A2-R1 確認）**：`server/` 維持零修改；`NanoDesk-App.exe` 同源之 `app/native/decoder.cpp`（Media Foundation H.264 MFT）已驗證可解碼 Android `MediaCodec` 串流；`NanoDesk-Web.exe` 為獨立 Windows 主機端，不連往 `NanoDesk-Server.exe`。
- **音訊與檔案整合（A4b 已實作）**：`core/audio/audio_other.go` 透過 `SetPlatformPlayer` / `SetPlatformCapturer` 對接 `AudioController.kt`（控制端 `AudioTrack`；被控端 API 29+ `AudioPlaybackCapture`，API 26–28 明確回報 `ErrUnsupported`）。`app/filework/paths_other.go` 與 `core/desktop/storage_other.go` 實作防覆寫提交與安全檢查，相容 Android `/data/user/0` 系統符號連結並於 `ViewerActivity` 透過 SAF 暫存傳送。

---

## 2. 現有架構掃描與模組分類

經掃描 `app/`、`core/`、`server/`、`web/` 與 `go.mod`（Go 1.25.6），現有程式碼依跨平台可行性分為四類。

### 2.1 可直接共用（Pure Go，無 OS 專屬相依）

| 模組路徑 | 功能說明 | 備註 |
| --- | --- | --- |
| `core/protocol/` | 信令封包定義（Version 2）、HMAC `AccessProof` | 純 Go |
| `core/auth/` | 權限角色（`RoleView`/`RoleStandard`/`RoleAdmin`）、Token 生命週期與人工核准 | 純 Go |
| `core/relay/` | 中繼端點池、UDP Pacing、SwitchConn、WebSocket 中繼 | 純 Go（依賴 `golang.org/x/time`） |
| `core/traffic/` | 流量優先權排程 | 純 Go |
| `core/detail/` | 遠端細節狀態回報 | 純 Go |
| `core/appprofile/` | 內嵌連線設定與公開 CA PEM 驗證 | 純 Go（Android 端需由 APK assets/設定載入，而非執行檔尾端讀取） |
| `core/audio/adpcm.go` | IMA ADPCM 音訊編解碼 | 純 Go，可直接共用 |
| `app/ndlink/` | X25519+AES-GCM 加密會話、5 條可靠 DataChannel、影音/NACK/Feedback 封包 | 純 Go（`net.Interfaces` 於 Android 11+ 的行為待驗證：`UNVERIFIED`） |
| `app/engine/`（核心部分） | `Engine`、`Peer`、連線管理、影音封包調度、速率控制（`video_rate.go`、`video_recovery.go`） | 需將 `automation_shell_windows.go` 等平台檔案隔離 |
| `app/filework/manifest.go`、`receiver.go` | 檔案傳輸 Manifest 與接收邏輯 | 可共用，但底層路徑安全鎖定需抽象 |
| `app/automcp/`、`app/mcp.go` | Dual MCP（Global MCP / Session MCP） | 邏輯可共用，但在 Android 非前景或無殼層環境下受限 |

### 2.2 需要平台抽象（抽離介面，保留 Windows / Android / 未來 Linux 實作）

> [!IMPORTANT]
> 目前部分含 Windows `syscall` 或 `CGO` 的檔案**未使用 `_windows.go` 檔名後綴或 `//go:build windows` 標籤**，未來進入實作階段（A1+）時須先加上 build tag 並定義介面，否則無法直接以 `GOOS=android` 編譯。

| 模組 / 檔案 | 現況問題（Windows 綁定處） | 建議抽象方式（兼顧未來 Linux） |
| --- | --- | --- |
| `core/capture/`（`dxgi.go` CGO、`gdi.go` `syscall`） | `capture.go` 已有 `Capturer` 介面，但僅輸出 CPU `[]byte` 像素 | 保留 `Capturer` 供軟體擷取/Linux 擴充；新增 `VideoSource` / `EncodedStream` 抽象，允許 Android `MediaCodec` 走 `Surface` 零拷貝輸出 Annex-B H.264 |
| `core/encoder/encoder.go`（CGO + `syscall`） | `CheckMediaFoundationAvailable` 與 `H264Encoder` 直接綁定 Windows Media Foundation；`core/desktop/native.go` 的 `Devices.Encoder` 使用具體型別 `*encoder.H264Encoder` | 將 `Devices.Encoder` 改為介面（對應 `hub.go` 已有的 `videoEncoder`），並抽象 `EncoderFactory` |
| `core/desktop/hub.go`、`native.go` | `newStreamHub()` 直接呼叫 `capture.NewDXGICapturer()`、`input.NewInputController()`、`encoder.NewH264Encoder()` | 透過 `Devices` 注入平台實作，並將 `StreamHub` 內建的編碼迴圈改為可插拔的影像管線 |
| `core/input/`（`input.go`、`override.go` 含 `syscall`，無 build tag） | 直接呼叫 `user32.dll` `SendInput`、`LockWorkStation` | 保留 `desktop.remoteInput` 介面並擴充觸控/手勢方法（如 `Touch` / `Gesture`），Android 以 `AccessibilityService` 實作，Linux 未來可接 uinput/X11/Wayland |
| `core/clipboard/`（`clipboard.go` 含 `syscall`，無 build tag） | 直接呼叫 `user32.dll` / `kernel32.dll` 剪貼簿 API | 抽象 `ClipboardProvider`（讀寫文字/圖片與變更通知），Android 實作須配合前景焦點限制 |
| `core/config/protect_windows.go`、`core/identity/state_windows.go` | 使用 Windows DPAPI (`crypt32.dll`) 與 `%LOCALAPPDATA%` | 抽象 `SecretStore` / `StateStore`，Android 改用 `AndroidKeyStore` + App 私有目錄 |
| `core/desktop/storage.go`（含 `syscall`）、`app/filework/paths_windows.go` | 使用 `kernel32.dll` `MoveFileW`、`SHGetFolderPathW`、`CreateFile` | 抽象 `FileStorage` 介面，Android 改用 App 私有目錄 / SAF / `MediaStore` |
| `core/audio/audio_windows.go` | 使用 WASAPI Loopback / 播放（CGO） | 抽象音訊擷取與播放介面；Android 擷取端限 API 29+ `AudioPlaybackCapture`，播放端用 `AudioTrack` |
| `core/streamtrace/native.go` | 含 `import "C"`（供 C++ 端呼叫），`cpu_other.go` 已有 build tag | 確認 Android CGO / 無 C++ 端時之編譯隔離 |

### 2.3 需要 Android 專屬實作

- **螢幕擷取與編碼**：`MediaProjection` + `VirtualDisplay` + `MediaCodec`（H.264 硬體編碼，`Surface` 輸入）。
- **控制端畫面解碼與渲染**：`MediaCodec` 硬體解碼 + `SurfaceView` / `TextureView`。
- **遠端輸入注入**：`AccessibilityService`（`dispatchGesture`、`StrokeDescription`、`continueStroke`、全域導航鍵 `GLOBAL_ACTION_BACK`/`HOME`/`RECENTS`）。
- **背景保活與權限生命週期**：`ForegroundService`（`mediaProjection` 等類型）、通知渠道、權限引導（包含 Android 13+ 受限設定引導）。
- **Android UI**：Kotlin + Jetpack Compose（或 View），負責主控台、授權確認、連線狀態指示與緊急斷線。

### 2.4 暫時無法支援（或受限）

| 功能 | 原因 |
| --- | --- |
| Windows 安全桌面 / 鎖定畫面切換（`core/securedesktop/`、`core/winstation/`） | Windows Service + Session 0 架構專屬；Android 無 Root 下無法繞過安全鎖屏輸入密碼或擷取受保護鎖屏 |
| 遠端互動式 Shell（`app/engine/automation_shell_windows.go`） | Android App 沙盒無完整桌面 Shell 與 Job Object 管理能力，初期不建議開放 |
| API 26–28 系統內部音訊擷取 | `AudioPlaybackCapture` 自 API 29（Android 10）才提供 |
| Windows Native UI（`app/native/`、`web/hostgui/`） | 僅適用於 Windows 桌面 |

---

## 3. 第三方相依性與授權檢查

檢查 `go.mod` 現有相依套件，皆為寬鬆開源授權，與 NanoDesk MIT 授權相容：

| 套件 | 授權 | Android 相容性評估 |
| --- | --- | --- |
| `github.com/gorilla/websocket` v1.5.3 | BSD-2-Clause | 純 Go，相容 |
| `github.com/pion/webrtc/v4` 及子套件 | MIT | 純 Go，但 `ice`/`mdns` 在 Android 11+ 列舉網路介面（`netlink` 權限收緊）可能受限（`UNVERIFIED`） |
| `golang.org/x/time`、`crypto`、`net`、`sync`、`sys` | BSD-3-Clause | 純 Go，相容 |
| `go.etcd.io/bbolt` v1.4.3 | MIT | 純 Go，主要用於 `server/`，Android APP 若不使用可不編入 |
| `github.com/modelcontextprotocol/go-sdk` v1.7.0 | MIT | 純 Go，相容 |

---

## 4. Android 關鍵技術與官方規範研究

依據 Android 官方文件整理以下關鍵實作規範與版本差異：

### 4.1 `MediaProjection` 螢幕擷取（API 21+）與工作階段分離
- **Foreground Service 強制要求**：目標 API 34+（Android 14+）時，必須宣告 `FOREGROUND_SERVICE` 與 `FOREGROUND_SERVICE_MEDIA_PROJECTION` 權限，且 `<service>` 須標註 `android:foregroundServiceType="mediaProjection"`，並於呼叫 `getMediaProjection()` 前啟動前景服務，否則會拋出 `SecurityException` 或 `MissingForegroundServiceTypeException`。
- **每次工作階段重新授權**：Android 14+ 禁止快取或重複使用 `createScreenCaptureIntent()` 回傳的 `Intent` token，亦禁止對同一 `MediaProjection` 實例多次呼叫 `createVirtualDisplay()`。每次建立擷取工作階段皆須由使用者手動確認授權，並監聽 `MediaProjection.Callback.onStop()` 處理系統端主動中止。
- **Capture Session 與 Remote Session 分離**：架構上將 `MediaProjection Capture Session` 與 `NanoDesk Remote Session` 解耦。當網路短暫斷線重連（`ndlink` / Relay 切換）時，只要本機 `MediaProjection` 仍處於有效運作狀態且使用者未撤銷，即可維持既有 `VirtualDisplay` 與編碼器繼續運作，避免網路重連必然觸發重新擷取授權。

### 4.2 `MediaCodec` 硬體影像編解碼（API 21+ / `createInputSurface` API 18+）
- **被控端編碼**：使用 `MediaCodec.createEncoderByType("video/avc")`，搭配 `createInputSurface()` 直接接收 `VirtualDisplay` 畫面，避免 CPU 像素拷貝與色彩空間轉換。
- **IDR 關鍵幀請求**：使用 Surface 輸入時無法透過 `queueInputBuffer` 帶入 sync flag，必須透過 `encoder.setParameters(Bundle().apply { putInt(MediaCodec.PARAMETER_KEY_REQUEST_SYNC_FRAME, 0) })` 請求盡快輸出 IDR 幀（搭配 `KEY_I_FRAME_INTERVAL`）。硬體編碼器對 `PARAMETER_KEY_REQUEST_SYNC_FRAME` 的即時性因裝置 SoC 而異（`UNVERIFIED` 待實機測試）。
- **控制端解碼（A4a 已實作）**：`H264SurfaceDecoder.kt` 僅依賴 `android.view.Surface`（與 `SurfaceView` / `ViewerActivity` 解耦，保留未來 VR OS 渲染表面擴充性），自動解析 `SPS`/`PPS`/`IDR`、`OUTPUT_FORMAT_CHANGED` 動態尺寸，並透過 `androidVideoSink` 與 `ND_VideoFeedback` 處理 `SourceEpoch` 重置與關鍵幀恢復。

### 4.3 `AccessibilityService` 觸控、手勢與 `continueStroke`（API 26+）
- **單點點擊與連續拖曳（A3 已實作）**：API 24+ 提供 `dispatchGesture()`；API 26+ 新增 `GestureDescription.StrokeDescription(..., willContinue = true)` 與 `continueStroke(path, startTime, duration, willContinue)`，本專案於 `NanoDeskAccessibilityService.kt` 以狀態機合併 `mouse_move` 並鏈結分段筆畫，實現連續拖曳並於放開／撤權時以 `willContinue = false` 安全收尾。
- **座標映射**：透過 `WindowManager.defaultDisplay.getRealMetrics` 即時取得當前直立／橫向實體螢幕寬高，將遠端正規化座標 `[0.0, 1.0]` 直接映射為實體像素，獨立於串流縮放解析度（如 `576x1280` / `1280x576`）。
- **多點觸控**：單一 `GestureDescription` 可透過 `Builder.addStroke()` 加入多條同步 `StrokeDescription`（如雙指縮放、雙指捲動）。現有 NanoDesk 協議僅有 `mouse_move`/`mouse_button`/`mouse_wheel`，初期可先將滑鼠映射為單指點擊/拖曳/長按，並於協議預留可選 `touch` / `gesture` 擴充欄位。
- **Android 13+ 受限設定（Restricted Settings）**：非經由支援 Session-based 安裝來源側載的 APK，系統預設封鎖「無障礙服務」開關。必須引導使用者依官方路徑：**設定 → 應用程式 → NanoDesk → 右上角選單「允許受限設定」** 後，方可於無障礙設定中啟用。此機制不可亦不應規避。
- **系統保護限制**：`FLAG_SECURE` 畫面（如銀行 App、系統密碼輸入）於 `MediaProjection` 會顯示黑畫面；鎖定畫面亦受系統保護，無法透過無障礙注入 PIN。

### 4.4 `AudioPlaybackCapture` 音訊擷取（API 29+）
- `AudioPlaybackCaptureConfiguration` 自 **API 29（Android 10）** 起提供，需搭配運行中的 `MediaProjection` 與 `RECORD_AUDIO` 權限。
- 若 APP `minSdk = 26`，在 API 26–28 裝置上必須以版本判斷（`Build.VERSION.SDK_INT >= 29`）停用系統內部音訊擷取並提示不支援。
- 目標 App 若顯式設定 `android:allowAudioPlaybackCapture="false"`，則無法擷取其音訊（DRM 內容亦同）。控制端播放遠端音訊使用 `AudioTrack`（API 21+）即可全版本相容。

### 4.5 剪貼簿與檔案傳輸
- **剪貼簿**：自 **Android 10（API 29）** 起，除非 App 為預設輸入法（IME）或當前持有畫面焦點，否則**禁止於背景讀取系統剪貼簿**。因此 Android 被控端無法像 Windows 版一樣以背景輪詢 `ClipboardWatcher` 自動同步本機複製內容，需改為「前景焦點時同步」或透過使用者主動觸發（如懸浮操作/通知按鈕/切換回 App 時讀取）。寫入剪貼簿（遠端貼上至本機）仍可於前景或服務觸發時評估測試（`UNVERIFIED` 背景寫入在不同 OEM 系統之行為）。
- **檔案傳輸**：Android 10+ 採用 Scoped Storage，無法任意讀寫外部路徑。接收檔案建議寫入 App 專屬下載目錄或透過 `MediaStore` / SAF（Storage Access Framework）匯出至使用者指定資料夾，並沿用 `app/filework` 的安全檔名檢查與防路徑穿越邏輯。

### 4.6 螢幕旋轉、解析度變化與座標轉換
- 被控端須註冊 `DisplayManager.DisplayListener`（或監聽 `Configuration` 變化）。
- **Android 14+ 旋轉處理規範**：禁止在螢幕旋轉時重複使用同一 `MediaProjection` 授權建立新的 `VirtualDisplay`。應優先使用既有 `VirtualDisplay.resize(newWidth, newHeight, densityDpi)` 搭配 `VirtualDisplay.setSurface(newSurface)` 更新輸出（於重建 `MediaCodec` InputSurface 後替換 Surface），並遞增 `SourceEpoch` 通知遠端重建解碼管線與重新計算正規化座標 `[0.0, 1.0]` 至實體像素 `(x, y)` 的映射。

### 4.7 Foreground Service、休眠與權限提示
- Android 8.0+ 背景服務限制嚴格，連線期間須維持高優先順序前景通知（API 33+ 須請求 `POST_NOTIFICATIONS`）。
- 針對 Doze 模式與長期無人值守（僅限使用者已授權且螢幕未鎖定場景），可引導使用者選擇性開啟「忽略電池最佳化」（`REQUEST_IGNORE_BATTERY_OPTIMIZATIONS`），但仍須清楚告知螢幕關閉/鎖定後之系統限制。
- UI 須明確顯示目前連線者名稱、權限等級（僅觀看 / 一般控制 / 完全控制）與一鍵中斷/撤權按鈕。

---

## 5. 跨平台架構選型比較

| 評估項目 | 方案 A：Go Core + Kotlin + `gomobile` (`gobind`) | 方案 B：Go Core (`c-shared` `.so`) + 精簡 JNI / NDK + Kotlin（推薦） | 方案 C：Android 原生（Kotlin/C++）重寫協議 |
| --- | --- | --- | --- |
| **既有程式碼重用率** | 高（`ndlink`、`relay`、`auth`、`engine`） | **極高**（同左，且不受 `gobind` 匯出型別限制） | 低（須重寫加密、中繼、協定與狀態機） |
| **效能與記憶體** | 中（`gobind` 跨界資料拷貝開銷較高） | **高**（JNI 可直接傳遞 `ByteBuffer` / DirectBuffer，影像不經 Go 拷貝直接由 Kotlin `MediaCodec` 送出/接收） | 高 |
| **APK 體積** | 中大（Go runtime + `gobind` 膠水層，單 ABI 約 8–15 MB `UNVERIFIED`） | **可控**（Go runtime + 精簡 C ABI，`-s -w` 裁切後單 ABI 預估 6–12 MB `UNVERIFIED`） | 最小（無 Go runtime） |
| **工具鏈與 16KB 對齊** | 需依賴 `gomobile` 工具對新 NDK（r27/r29）與 Go 1.25 的相容性，社群維護較慢 | **穩定**（直接使用標準 `go build -buildmode=c-shared` 搭配 NDK r29，原生支援 16KB page size 或 `-Wl,-z,max-page-size=16384`） | 原生支援 |
| **跨平台擴充性（含 Linux）** | 普通（`gobind` 僅針對行動端） | **極佳**（Go Core 提供統一 C ABI / 平台抽象層，未來 Linux 桌面版可直接共用同一套抽象層） | 差（兩套獨立實作，協議易分歧） |
| **維護成本與授權** | 中（須除錯 `gobind` 生成碼） | **低至中**（邊界清晰、MIT 授權完全自主） | 高（雙份協議維護成本極高） |

### 建議選型結論

### 建議選型結論（A1b / A2 已實作並驗證 C ABI 與 JNI 邊界）

**已採用「方案 B：Go Core (`-buildmode=c-shared`) + 精簡 JNI 橋接 + Kotlin Android 層」**，並於 `app/androidabi/abi.go`、`android/app/src/main/cpp/nanodesk_jni.c` 與 `android/app/src/main/java/com/nanodesk/android/` 完成實作與 API 36.1 模擬器端對端驗證：
1. **Go Core 負責網路、加密與協同核心**：複用 `core/protocol`、`core/auth`、`core/relay`、`app/ndlink`、`core/desktop`（`StreamHub`）及 `app/engine`（連線與控制邏輯）。建置時須注入 `-Wl,-soname,libnanodesk_core.so`，避免 `libnanodesk_jni.so` 記錄開發主機絕對路徑。
2. **避免原始像素 CPU 拷貝的影像管線**：Android 端由 Kotlin 驅動 `MediaProjection -> VirtualDisplay -> MediaCodec (Surface)` 直接硬體編碼產生 H.264 Annex-B NAL 單元（於每個 IDR 幀前補齊快取之 SPS/PPS），透過 `ND_PushEncodedH264Frame` 傳入 `StreamHub.PushEncodedFrame` 送往 `ndlink` 加密與封包化（不宣稱 JNI 至網路傳輸全程零拷貝）。控制端則由 `Engine.Frames` 透過 `nd_video_cb` 回呼 Kotlin `MediaCodec` 解碼渲染至 `SurfaceView`。
3. **跨 JNI/C ABI 記憶體與執行緒安全約定**：
   - 傳入 Buffer（如 `ND_PushEncodedH264Frame`）由呼叫端擁有，Go 端於返回前同步複製（`C.GoBytes`），呼叫端可立即回收/重用。
   - 傳出回呼指標（`nd_event_cb`、`nd_video_cb`、`nd_control_cb`）僅在 callback 執行期間有效，JNI/Kotlin 若需跨執行緒保留須自行複製；Go 背景執行緒透過 `AttachCurrentThread`/`DetachCurrentThread` 安全呼叫 JVM。
   - 錯誤字串透過 `ND_LastErrorCopy(buf, cap)` 寫入呼叫端緩衝區，避免 C 堆積洩漏；所有匯出函式皆受 `sync.Mutex` / `atomic` 保護。
   - 不支援功能（如 `ND_StartAudioCapture`、`ND_SetClipboardWatcher` 或未註冊輸入回呼）明確回傳 `ND_ERR_UNSUPPORTED (-95)` / `errors.ErrUnsupported`，不使用假成功 Stub。
4. **以實際需求為基礎的平台抽象（兼顧未來 Linux / VR OS）**：透過 `//go:build windows` / `!windows` 隔離 Windows 專屬檔案並保留 `Devices`、`Capturer`、`remoteInput` 介面，未來新增 `*_linux.go` 或 VR OS 平台實作時無需更動核心邏輯。
6. **Android Host MCP 相容性（A4-R2 / A5 實機修正）**：透過按需單幀解碼橋接（`ScreenCaptureService` `MediaCodec` ByteBuffer 模式輸出 `YUV_420_888` 轉 BGRA，避開 Exynos API 28 `ImageReader` 驅動超時 → `c_on_capture` → `androidCapturer`）與 POSIX `/system/bin/sh`（[automation_shell_other.go](file:///d:/KVM/app/engine/automation_shell_other.go) 採 `syscall.ForkExec` + `Setpgid`/`SIGKILL` 避開 Android 9 seccomp 封鎖 `pidfd_open(434)` `SIGSYS`），支援 Windows Global / Session MCP 遠端調用 Android 被控端的 `info`、`capture`、`frame_ref`、`input` 與 `shell_*`；Android 自身不開啟 `app/automcp` 本機端點。

---

## 7. 鎖屏與熄屏行為與 Android API 限制分析（A5-R1）

### 7.1 Samsung Galaxy A8+（Android 9 / API 28）無密碼滑動鎖屏實測結論
- **熄屏存活（`Display Power: state=OFF` / `mWakefulness=Dozing`）**：Server 註冊、既有遠端 Session、`ScreenCaptureService`（`MediaProjection` 前景通知）皆維持存活；MCP `info` 與 `shell_execute` 正常運作；`capture` 回傳 `622x1280` 黑畫面（無 UI 渲染）；熄屏下發起新連線（`e2.Connect`）可完成信令與 P2P/Relay `ready` 通道建立（若採密碼登入可驗證，人工授權仍需解鎖互動）。
- **鎖屏亮屏（`mDreamingLockscreen=true`）**：`capture` 可取得鎖屏畫面（`reused: false`），但 `AccessibilityService.dispatchGesture`（點擊／上滑手勢）雖回傳 `completed: true`，**無法喚醒熄滅之螢幕，亦無法滑開系統 Keyguard 鎖屏**（`mDreamingLockscreen` 維持 `true`）。

### 7.2 Android API 26+ 喚醒與鎖屏 API 限制
- **`Activity.setShowWhenLocked(true)` / `setTurnScreenOn(true)`（API 27+，或 manifest `showWhenLocked`/`turnScreenOn`；API 26 對應舊旗標 `FLAG_SHOW_WHEN_LOCKED` / `FLAG_TURN_SCREEN_ON`）**：僅影響「該 Activity 自身視窗」顯示於鎖屏上方並於 resume 時點亮螢幕，**不會解鎖系統 Keyguard，也無法將 `AccessibilityService` 權限延伸至系統鎖屏滑動解鎖**。
- **`KeyguardManager.requestDismissKeyguard(activity, callback)`（API 26+）**：僅能由前景可見 Activity 發起；在「無安全鎖（僅滑動）」裝置上可觸發系統解除 Keyguard，但在設有 PIN／圖形／密碼／生物辨識之裝置上，系統會強制彈出驗證畫面要求本機使用者輸入，**絕不可亦無法用於繞過安全鎖屏**。
- **Android 15 QPR1+ `MediaProjection` 鎖屏限制**：依 Android 官方文件，自 **Android 15 QPR1** 起，裝置鎖定螢幕時系統會**自動終止作用中之 `MediaProjection` 螢幕擷取工作階段**並觸發 `MediaProjection.Callback.onStop()`，無法於鎖屏狀態背景持續推流或擷取畫面（本機僅具備 API 28 實機，API 35 QPR1+ 實機行為目前為 `UNVERIFIED`）。

---

## 8. 快速連線設定與憑證分發架構分析（A6，僅分析）

### 8.1 現況盤點
- **Server（[certificates.go](file:///d:/KVM/server/certificates.go)、[app_export_windows.go](file:///d:/KVM/server/app_export_windows.go)）**：自建 ECDSA P-256 `NanoDesk Local CA`（3 年）與葉憑證（1 年），並以 `exportPublicCA` 僅匯出公開 PEM 憑證；`exportConfiguredApp` 將 `appprofile.Profile{Version:1, Server, CAPEM, AccessKey}`（[profile.go](file:///d:/KVM/core/appprofile/profile.go)）以 PE 資源 ID `30002` 寫入 `NanoDesk-App-Configured.exe`。實測 DDNS Server 憑證鏈中，`NanoDesk Local CA` 單張 PEM 約 `648` bytes（DER `434` bytes），雙憑證鏈 PEM 約 `1,225` bytes。
- **Windows APP（[ui.cpp](file:///d:/KVM/app/native/ui.cpp)、[state_windows.go](file:///d:/KVM/core/identity/state_windows.go)）**：僅支援讀取 PE 內嵌 `appprofile`（`ServerLocked = true`）或手動輸入 `server`、`ca_file` 與 `access_key`，尚無獨立設定檔／QR Code 匯出功能。
- **Android APP（[SettingsActivity.kt](file:///d:/KVM/android/app/src/main/java/com/nanodesk/android/SettingsActivity.kt)）**：透過 `SecureStore` 儲存 `serverUrl`、`caPem`、`accessKey`，支援手動貼上或 `ACTION_OPEN_DOCUMENT` 匯入 `.pem`。

### 8.2 四方案比較

| 比較維度 | 方案 1：Windows APP 產生 QR Code | 方案 2：Server 產生 QR Code | 方案 3：跨平台設定檔（`.ndprofile` JSON）匯出／匯入 | 方案 4：QR 傳遞 URL + SHA-256 指紋（TOFU 抓取驗證） |
| --- | --- | --- | --- | --- |
| **首次設定流暢度** | 高（對現有桌機掃碼即可） | **極高**（管理員部署 Server 後直接掃碼） | 中（需透過檔案／通訊軟體傳遞檔案） | **極高**（QR 僅 ~140 bytes，極易掃描） |
| **Server 修改需求** | **無需修改** | 需修改 `server/gui_windows.go` 等 | **無需修改**（若由 Windows APP 匯出） | **無需修改**（可由 Windows APP 產生，或 Server 擇一） |
| **離線／內網無直連匯入** | 可（QR 內含完整公開 CA） | 可（QR 內含完整公開 CA） | 可（完整離線匯入） | 需能連上 Server 取得公開憑證鏈後比對指紋 |
| **憑證更新／輪換** | 需重新掃碼或更新 | 需重新掃碼 | 需重新匯入 | 可比對 Leaf 或 Root CA 指紋；若釘選 Root CA，Leaf 輪換仍可繼續驗證 |

### 8.3 容量、格式與憑證鏈評估
- **QR Code 容量**：Version 40（Error Correction L）上限為 `2,953` bytes binary；實測 ECDSA P-256 單張公開 CA PEM 為 `648` bytes（DER `434` bytes）、雙憑證鏈 PEM 為 `1,225` bytes，直接放入單張 QR（Base64/DER+zlib 或純 JSON）在容量上完全可行（約 QR Version 14–22，ECC M），但若使用 RSA-4096 或 3+ 層中繼憑證鏈則 QR 密度過高、低階相機不易對焦。
- **格式與指紋方案優勢**：若採 **「URL + CA SHA-256 指紋 + 選填 AccessKey」**（例如 `nanodesk://setup?v=1&s=https%3A%2F%2F...&fp=<sha256_hex>`），酬載固定僅 ~`120–180` bytes（極低密度 QR Version 6–9，掃描成功率最高），Android 連線前先以非系統信任之臨時 TLS 探測取得伺服器公開憑證鏈，嚴格比對憑證鏈內 Root CA（或 Leaf）的 SHA-256 指紋與使用者確認（TOFU），相符後將公開 PEM 存入 `SecureStore`；絕不透過停用 TLS 驗證（`InsecureSkipVerify`）簡化流程。

### 8.4 安全邊界與依賴評估（API 26+）
- **敏感資料保護**：`AccessKey` 預設**不勾選**分享，僅在使用者明確勾選後才加入設定載荷；**嚴禁**傳輸 TLS 私鑰、裝置 Ed25519 私鑰或 View/Standard/Admin 遠端控制密碼。保留現有手動輸入與 `.pem` 匯入功能。
- **依賴與 APK 體積**：
  - 生成端（Windows APP）：可透過純 C++/Win32 或極小 MIT/BSD 單檔 C QR 編碼庫（如 `nayuki/QR-Code-generator`，MIT，無額外執行期相依）繪製至 GDI，對體積影響 < 30 KB。
  - 掃描端（Android APP，API 26+）：若引入 Google ML Kit Barcode Scanning（Apache-2.0，依賴 Play Services / 較大 AAR）會增加數百 KB–數 MB 且與無 Play Services 裝置相容性受限；若改採純 Java/Kotlin 輕量 `zxing-core`（Apache-2.0，僅核心解碼器，約 `~550 KB`，相容 API 26+ 且無 Play Services 相依）配合原生 `Camera2` API，即可維持低相依性與小體積（亦相容 MIT 專案分發）。
- **建議路線（待審查）**：優先採用 **「不修改 Server 的混合方案」**：Windows APP（及離線檔案 `.ndprofile` JSON，沿用 `appprofile.Profile` v1 格式）可匯出設定檔或顯示 **QR Code（優先採 `URL + Root CA SHA-256 指紋` 精簡格式，並可選附完整公開 CA 離線 QR）**；Android 端同時支援掃描 QR 與匯入 `.ndprofile` / `.pem`。若未來希望 Server 管理員直接掃碼免開 Windows APP，再評估於 `server/gui_windows.go` 新增同格式匯出按鈕（最小修改僅限 UI 與公開 CA 讀取，不改協定與資料庫）。
