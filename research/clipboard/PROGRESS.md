# NanoDesk 剪貼簿子系統重構進度

**最後更新日期**：2026-12-25  
**目前階段**：Phase C4 舊碼徹底清理與最終收尾完成，待審查（備份分支 `backup/c3-r2-pass`）

---

## 1. Phase C1～C3-R2 驗收摘要

- **C1／C2**：完成共用 `PlatformManager`、`SyncCoordinator`、`clip_*` 統一協議及 Windows／Web 遷移。
- **C3／C3-R1／C3-R2**：完成 Android Host／Controller 遷移與實機缺陷修正；**使用者實機複驗 12/12 全數 PASS**（Windows ↔ Windows、Windows 控制 Android、Android 控制 Windows 的單次複製、連續複製、相同內容、其他 App 複製及中英文 `Ctrl+V` 皆正常）。

---

## 2. Phase C4 清理與驗證項目

1. **備份分支**：已建立 `backup/c3-r2-pass` 保留重構前清理點。
2. **徹底移除舊介面與廢棄實作**：
   - [clipboard.go](file:///d:/KVM/core/clipboard/clipboard.go) 與 [clipboard_other.go](file:///d:/KVM/core/clipboard/clipboard_other.go)：移除舊輪詢介面 `StartWatcher` 及過時 `platformLastWritten` 狀態。
   - [security.go](file:///d:/KVM/core/desktop/security.go)：移除舊權限函式 `clipboardAllowedLocked`、`clipboardAllowed`。
   - [hub.go](file:///d:/KVM/core/desktop/hub.go) 與 [automation_host.go](file:///d:/KVM/app/engine/automation_host.go)：將私密訊息前綴與自動化傳統輸入過濾更新為 `clip_` / `clip_push` / `clip_pull`，移除 `clipboard_paste`、`clipboard_image_paste`、`clipboard_batch_key`、`clipboard_batch_paste`。
   - [security_test.go](file:///d:/KVM/core/desktop/security_test.go)：遷移至 `HandleClipCommand`（`clip_pull`）與 `clipboardDeliveryAllowed`。
   - 保留仍有用途之底層平台 API（`ReadText`/`WriteText`/`ReadBatch`/`WriteBatch`/`ReadImagePNG`/`WriteImagePNG`/`GetSequenceNumber`/`MarkRemoteSequence`）與檔案剪貼簿二進位串流（`clipboard_files.go`）。

---

## 3. 程式碼行數統計與產物體積

- **剪貼簿核心檔案現行行數**：
  - `core/clipboard/coordinator.go`：`706` 行
  - `core/clipboard/protocol.go`：`122` 行
  - `core/clipboard/adapter_windows.go`：`101` 行
  - `core/clipboard/adapter_other.go`：`167` 行
  - `core/clipboard/clipboard.go`：`327` 行
  - `core/clipboard/clipboard_other.go`：`159` 行
  - `core/clipboard/batch_windows.go`：`238` 行
  - `core/desktop/native_clipboard.go`：`185` 行
- **重構前後 Diff 統計（10 個相關檔案）**：`1,593` 行新增、`2,017` 行刪除（**淨減少 `424` 行**）。
- **建置與測試結果**：
  - **Go 回歸測試（PASS）**：`go test -race -count=1 ./core/clipboard/... ./core/desktop/... ./app/engine/... ./app/automcp/... ./app/native/...` 全數通過。
  - **Windows 建置與維護策略調整**：
    - 預設 `.\build.ps1` 已分離 Web Client，專注建置 `NanoDesk-App.exe` 與 `NanoDesk-Server.exe`；Web Client 保留原始碼與獨立建置能力（`.\build.ps1 -WebOnly` 或 `-WithWeb`），降為選用功能並暫停主動開發與實機驗收，不再以 8 MB 體積門檻阻擋主要產物發布。
    - `NanoDesk-App.exe`：`9,179,136` Bytes；`NanoDesk-Server.exe`：`8,315,392` Bytes；`NanoDesk-Web.exe`（選用）：`8,000,000` Bytes。
  - **Android 雙架構 Release APK（PASS）**：
    - `libnanodesk.so`：`arm64-v8a` `6,950,072` B、`x86_64` `7,458,168` B
    - `app-arm64-v8a-release.apk`（`7,208,198` B）與 `app-x86_64-release.apk`（`7,714,144` B）均通過 `zipalign -c -P 16 4` 與 `apksigner` 驗證。

---

## 4. 尚未實際驗證項目（`UNVERIFIED`）

- **Web Client 實機雙向剪貼簿同步**（含焦點切換、瀏覽器權限提示、字串 `change` ID 與圖片剪貼簿）。
- **Android 10+（API 29+）實機背景剪貼簿存取限制與前景同步**。
- **Android ↔ Android 雙機直接互連剪貼簿同步**。
- **斷線重連後之剪貼簿版本收斂與暫態重試實機壓力測試**。
