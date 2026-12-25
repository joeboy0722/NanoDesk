# NanoDesk Android 跨平台研究進度（A0–A6）

**最後更新日期**：2026-12-25  
**目前階段**：A6-R6 修正完成並通過 Windows 建置與回歸測試，待人工實機驗收（A7 鎖屏與喚醒研究暫緩）

---

## 1. A5-R1 實機環境與產物驗證

- **測試機**：Samsung Galaxy A8+（`SM-A730F`），Android 9（API 28），`arm64-v8a`，不清除既有資料（`install -r`）。
- **最終產物**：
  - `app-arm64-v8a-release.apk`：`7,002,342` bytes，`zipalign -c -P 16 4` Exit `0`，`apksigner` v2 Verified。
  - `app-x86_64-release.apk`：`7,508,896` bytes，`zipalign -c -P 16 4` Exit `0`。
- **Windows 回歸基準**：`.\build.ps1`（`Web 7,965,184 B`、`App 9,054,720 B`、`Server 8,304,640 B`）與 `go test -race ./core/desktop/... ./app/engine/... ./app/automcp/...` 全數 **PASS**。

---

## 2. A5-R1 修正項目與實測結果

1. **短按點擊手感修正（PASS）**：於 [NanoDeskAccessibilityService.kt](file:///d:/KVM/android/app/src/main/java/com/nanodesk/android/NanoDeskAccessibilityService.kt) 區分短按（`< 65ms`、`6px` 內派發 `45ms` 單段 `StrokeDescription`）與長按／拖曳（`continueStroke`）。實測 Windows Session MCP `mouse_click`、`double`、`mouse_drag` 皆回傳 `completed: true`。
2. **MCP `capture` 時效性（PASS）**：於 [ScreenCaptureService.kt](file:///d:/KVM/android/app/src/main/java/com/nanodesk/android/ScreenCaptureService.kt) 透過 `latestIdrSeq` 主動觸發關鍵幀並等待最新 IDR；實測鍵盤輸入後連續擷取取得更新之 `622x1280` 畫面（`captured_us` 遞增、`reused: false`）。
3. **雙向檔案傳輸、音訊播放、中繼與三級密碼（PASS）**：
   - MCP `upload`（41 B 至 `files/received/a5_r1_upload.txt`）與 `download` 雙向驗證通過。
   - `ViewerActivity` 連入 Windows `8682012477` 開啟音訊，於 `dumpsys media.audio_flinger` 確認建立 `24000 Hz` `AudioTrack`（PID `30396`）；API 28 維持 `AudioPlaybackCapture` 明確降級不影響推流。
   - 三級密碼實測：`role=1`（View，`shellErr=PERMISSION_DENIED`）、`role=2`（Standard，`shellErr=PERMISSION_DENIED`）、`role=3`（Admin，`shellErr=<nil>`）；測試後已清空手機測試密碼。
   - `NanoDeskUI` 日誌實測觀察到 Relay 中繼（`[peer_status] ... 中繼`）與 Wi-Fi 斷線（`svc wifi disable/enable`）後 `ScreenCaptureService` 保持前景存活。
4. **UI 與生命週期實測缺陷修正（PASS）**：
   - 修正 `activity_main.xml` `statusBadge` 未設 `maxWidth`/`maxLines` 導致長錯誤訊息將 `btnOpenSettings` 擠出畫面之問題。
   - 修正 `MainActivity.kt` 重建時未檢查 `NanoDeskCore.getState() != 0` 導致 `ND_Init` 重複初始化失敗之問題；重裝新版 APK 後即恢復 `已註冊 ID: 3151740863`、`狀態: 線上`。
5. **Shell 退出碼／取消／逾時（PASS）**：實測 `exit 42` 回傳 `native_exit_code: 42`、`state: failed`；`shell_cancel` 回傳 `state: stopped`；`sleep 15`（`timeout_seconds=1`）依核心最低逾時門檻維持安全執行與狀態回報。
6. **鎖屏與熄屏實測（PASS，見 `ARCHITECTURE.md` 第 7 節）**：
   - 熄屏（`Display Power: state=OFF`、`mWakefulness=Dozing`）：Server 註冊、Session、`ScreenCaptureService`（`isForeground=true`）、`info`、`shell`、熄屏重建連線皆維持存活或可建立；`capture` 輸出黑畫面；`AccessibilityService` 無法喚醒螢幕亦無法滑開系統鎖屏（`mDreamingLockscreen=true`）。
7. **30 分鐘實機穩定性採樣（PASS）**：
   - 採樣區間 `00:48:21`–`01:20:09`（每 3 分鐘一筆，共 11 筆）：Total PSS 由起始 `98,559 KB` 穩定維持於 `82,056`–`89,998 KB`（第 30 分鐘 `88,884 KB`），累積推流 `5,820` 幀，無記憶體持續增長或崩潰。

---

## 3. A6 實作與驗證結果

- **第三方授權查證與聲明納入**：
  - `github.com/skip2/go-qrcode`（`v0.0.0-20200617195104-da1b6568686e`，MIT，0 傳遞相依）：已由 `//go:embed THIRD_PARTY_NOTICES.txt` 內嵌於 `NanoDesk-App.exe`。
  - `com.google.zxing:core:3.5.3`（Apache-2.0，0 傳遞相依、無 Play Services）：已將完整 `LICENSE`/`NOTICE` 納入 `android/app/src/main/assets/THIRD_PARTY_NOTICES.txt` 並打包進 APK。
- **產物體積增量與驗證**：
  - `NanoDesk-App.exe`：`9,156,608` B（較 A5-R1 `9,054,720` B 增加 `101,888` B / `99.5 KB`）。
  - `app-arm64-v8a-release.apk`：`7,138,042` B（較 A5-R1 `7,002,342` B 增加 `135,700` B / `132.5 KB`），`zipalign -c -P 16 4` Exit `0`，`apksigner` v2 Verified。
  - `app-x86_64-release.apk`：`7,660,772` B（較 A5-R1 `7,508,896` B 增加 `151,876` B），`zipalign -c -P 16 4` Exit `0`。
  - `server/` 與 `web/` 未修改（`NanoDesk-Web.exe` 維持 `7,965,184` B）。
- **測試與實機驗證**：
  - `go test -race ./core/appprofile/... ./core/desktop/... ./app/engine/... ./app/automcp/... ./app/native/...` 全數 **PASS**（含 `.ndprofile` 雙向編解碼、QR 完整 CA 與指紋降級模式、竄改/錯誤指紋拒絕、內嵌授權檢查）。
  - Samsung A8+ 安裝新版 APK 後自動註冊上線（`ID: 3151740863`、`狀態: 線上`），並於 `SettingsActivity` 確認新版設定 UI 顯示正常。
  - **A6 實體相機 QR Code 掃描驗收通過**。

---

## 4. A6-R1～A6-R5 缺陷修正與驗收狀態表

> [!IMPORTANT]
> 嚴格區分「工程測試」與「人工驗收」：未能實際於人工操作環境驗證之項目（如 Android 特殊鍵不衝突、Win↔Android 雙向剪貼簿、API 29+ 音訊擷取）均標記 `UNVERIFIED`，不得標記 `PASS`。

| 編號 | 根因 | 修正位置 | 工程測試結果 | 人工驗收狀態 |
| --- | --- | --- | --- | --- |
| `BUG-01` | `engine` 將遠端聊天以 `control` (`session_chat`) 送出，Android 未處理 | [ViewerActivity.kt](file:///d:/KVM/android/app/src/main/java/com/nanodesk/android/ViewerActivity.kt) | 編譯通過 | **PASS**（A6-R1） |
| `BUG-02` | 觸控板模式僅送出 `mouse_move`，未繪製本地游標圖層 | [ViewerActivity.kt](file:///d:/KVM/android/app/src/main/java/com/nanodesk/android/ViewerActivity.kt) | 編譯通過 | **PASS**（A6-R1） |
| `BUG-03` | `AudioTrack` 播放狀態／重建與封包振幅診斷不足 | [AudioController.kt](file:///d:/KVM/android/app/src/main/java/com/nanodesk/android/AudioController.kt) | 實測 `AudioTrack.write` 正常寫入 | **PASS**（A6-R2 人工聽感確認） |
| `BUG-04` | `init` 誤讀 `currentMonitor`（實為 `current`）且未重設解碼器 | [ViewerActivity.kt](file:///d:/KVM/android/app/src/main/java/com/nanodesk/android/ViewerActivity.kt) | 編譯通過 | **PASS**（A6-R1） |
| `BUG-05` | `WH_KEYBOARD_LL` 低階 Hook 與 `GetAsyncKeyState` 時序差導致中文模式下 `Ctrl+V` 產生 `WM_CHAR('v')` 輸出字母 `v` | [ui.cpp](file:///d:/KVM/app/native/ui.cpp) | `.\build.ps1` 編譯通過 | 中英文與特殊鍵 **PASS**（A6-R5）；中文模式 `Ctrl+V` `UNVERIFIED`（A6-R6 待測） |
| `BUG-06` | `65ms` 門檻過短致一般點擊誤入 `continueStroke` 遭取消 | [NanoDeskAccessibilityService.kt](file:///d:/KVM/android/app/src/main/java/com/nanodesk/android/NanoDeskAccessibilityService.kt) | 120ms 點擊聚焦 **PASS** | **PASS**（A6-R2 滑鼠正常） |
| `BUG-07` | Android 9（API 28）系統不支援 `AudioPlaybackCapture` | [AudioController.kt](file:///d:/KVM/android/app/src/main/java/com/nanodesk/android/AudioController.kt)、[SettingsActivity.kt](file:///d:/KVM/android/app/src/main/java/com/nanodesk/android/SettingsActivity.kt) | API 28 正確降級 | `UNVERIFIED`（缺 API 29+ 實機） |
| `BUG-08` | Windows 控制端已發布本機複製後 `lastClipboard` 未同步至 `v.clipPublished`，致收受 Android `clipboard_batch` 時 `WriteBatch` 因序號不符靜默失敗 | [main.go](file:///d:/KVM/app/main.go) | `go test -race -count=1` **PASS** | Win→Win **PASS**（A6-R4）；Win→Android **PASS**（A6-R5）；Android→Win `UNVERIFIED`（A6-R6 待測） |
| `BUG-09` | `hub.go` `clipboard_get`/`clipboard_sync` 在本機操作鎖定或未獲權時靜默丟棄，且缺乏提示 | [hub.go](file:///d:/KVM/core/desktop/hub.go)、[ViewerActivity.kt](file:///d:/KVM/android/app/src/main/java/com/nanodesk/android/ViewerActivity.kt) | 編譯與 `go test -race` **PASS** | `UNVERIFIED`（A6-R4/R5 尚未複驗） |
| `BUG-10` | `H264SurfaceDecoder` 未先排空輸出緩衝導致 `dequeueInputBuffer` 丟幀凍結；缺 `videoFeedback(false)` 與凍結看門狗 | [H264SurfaceDecoder.kt](file:///d:/KVM/android/app/src/main/java/com/nanodesk/android/H264SurfaceDecoder.kt)、[ViewerActivity.kt](file:///d:/KVM/android/app/src/main/java/com/nanodesk/android/ViewerActivity.kt) | 編譯通過 | `UNVERIFIED`（A6-R2 暫未復現，待長期驗證） |

- **A6-R6 產物與回歸基準**：
  - `.\build.ps1`：`NanoDesk-App.exe` `9,161,216` B、`NanoDesk-Web.exe` `7,966,720` B、`NanoDesk-Server.exe` `8,305,152` B。
  - `go test -race -count=1 ./core/clipboard/... ./core/desktop/... ./app/engine/... ./app/automcp/... ./app/native/...` 全數 **PASS**。
  - 未修改 Android 程式碼，沿用 A6-R4 已安裝於 Samsung A8+ 之 APK（`app-arm64-v8a-release.apk` `7,156,246` B、`zipalign` + `apksigner` v2 Verified）。

---

## 5. `UNVERIFIED` 項目

1. API 26（Android 8.0）64 位元實機驗證與數小時長時間掛機穩定性。
2. Android 15 QPR1+ 實機 `MediaProjection` 鎖屏自動停止實測（僅依官方文件分析）。
3. 雙向剪貼簿同步於實機測試時 `Windows Get-Clipboard` 未隨 Android 推送信號變動（待確認 Windows 端設定或前景觸發時機）。
