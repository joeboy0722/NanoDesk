# NanoDesk 剪貼簿子系統重構實作計畫

**前置條件**：需先審查通過 [ARCHITECTURE.md](file:///d:/KVM/research/clipboard/ARCHITECTURE.md) 後始得動工。  
**範圍限制**：不修改鍵盤、音訊、視訊或 Server 正式程式碼；不新增第三方套件；不保留舊剪貼簿協議相容層。

---

## 1. 分階段實作計畫（確保各階段可獨立編譯，C4 徹底清舊碼）

### Phase C1：共用核心與平台適配器（保留既有介面供 C2/C3 過渡編譯）
1. **建立 `PlatformManager`、`PlatformAdapter` 與 `SyncCoordinator`**（`core/clipboard`）：
   - 實作四種獨立狀態、Host 權威版本仲裁、`change` 字串 ID（JS 安全）、`changeID` 冪等滑動視窗（重複 ID 不重複 `paste`）、ACK `5s` 逾時／遲到忽略／等待中新複製覆蓋、三態 `ReadOutcome`（`ReadOK`/`ReadEmpty`/`ReadRestricted`）及非明文診斷日誌。
2. **Windows 適配器**：整合 `clipboardMu`、`LockOSThread`、`openClipboardWithRetry`，支援文字、PNG 與檔案快照雜湊。
3. **Android 適配器**：實作 `atomic.Uint32` 序號、以 `OnPrimaryClipChangedListener` 事件為主之無條件序號遞增（輔以保底輪詢並宣告純輪詢限制）及 `ReadRestricted` 回報。
4. **此階段暫保留舊 `StartWatcher` / `ReadBatch` / `WriteBatch` 簽章**，確保現有 `core/desktop`、`app/` 與 `androidabi/` 在 C1 完成時仍可編譯測試。

### Phase C2：Host / Controller 核心、Windows 與 Web 遷移
1. **Host 核心（`core/desktop`）**：接入單一 `PlatformManager` 與各 Client 獨立 `SyncCoordinator`（多 Session 隔離），全面改用 `clip_*` 協議，保留 `RoleStandard`、`MasterOverride` 與 `ClipboardManifest` 檔案安全驗證。
2. **Windows 控制端（`app/main.go`、`app/engine`）**：每個 Session 改掛 `SyncCoordinator`，移除分散狀態，對 `ReadRestricted`／拒絕操作提供明確提示。
3. **Web Client（`web/assets/app.js`）**：全面遷移至 `clip_hello` / `clip_auto` / `clip_push` / `clip_pull`（字串 `change` ID），明確檢查 `document.hasFocus()` 與剪貼簿授權狀態。

### Phase C3：Android 端整合（`app/androidabi`、`android/`）
1. **Kotlin Host（`MainActivity.kt`）**：改用 `applicationContext` 存取 `ClipboardManager`，註冊 `OnPrimaryClipChangedListener` 回報變更至 JNI；依 `Build.VERSION.SDK_INT` 區分 API 28 與 API 29+ 能力（明確區分 Context 存活與背景讀取權限限制）。
2. **JNI 與控制端（`abi.go`、`ViewerActivity.kt`）**：改用統一 `SyncCoordinator` 與 `clip_*` 協議，處理前景 `onResume`、`clip_pull` 與 `clip_ack`/`clip_nack` 狀態回饋。

### Phase C4：舊碼徹底清理與全平台驗收
1. 全面刪除 Phase C1 暫留的舊函式、舊狀態變數（`lastClipboard`、`v.clipPublished`、`v.clipSync`、`v.clipBatch`、`platformLastWritten`、`lastClipboardText` 等）、所有舊 `clipboard_*` 協議分支及過時測試，確認無任何舊協議殘留。
2. 執行 Windows 建置、`go test -race`、Web 驗證、Android 雙架構 Release APK 建置、16 KB 對齊、簽章及實機雙向驗收。

---

## 2. 回歸測試與驗收標準

| 驗收類別 | 測試項目 | 通過標準 |
| --- | --- | --- |
| **單元與併發 (`go test -race`)** | `SyncCoordinator` 狀態轉換、Host 權威衝突仲裁、ACK 逾時／遲到 ACK／等待中新複製、重複 `changeID` 冪等不重複 `paste`、暫態失敗有限退避重試 | 0 data race；重複 `changeID` 僅回 `ack` 不觸發 `paste`；日誌無明文 |
| **多 Session 隔離** | 控制端 A、B 同時連線同一 Host；A 推送文字至 Host，觀察 B 與 Host 狀態 | A 寫入後不非預期轉發給 B；斷線後 Session 計時器／資源完全清理 |
| **雙端同時複製收斂** | Host 與 Controller 幾乎同時複製不同內容觸發 `clip_nack(conflict)` | 依 Host 權威版本收斂，Controller 停止重送舊快照，雙端最終內容一致 |
| **Windows ↔ Windows** | 單次 `Ctrl+C`（文字／圖片／檔案）、同內容重複複製、`Ctrl+V` 貼上 | **首次複製即同步**；同內容連按複製仍能觸發；檔案剪貼簿完整傳輸 |
| **Windows ↔ Android（被控與主控）** | 單次複製雙向同步、切換第三方 App 複製（API 28）、同字串重複複製、手動 `clip_pull` | 雙向單次複製即同步；API 29+ 背景受限時不誤傳空剪貼簿覆蓋遠端 |
| **Android → Android** | Android 控制端與 Android 被控端雙向文字複製、貼上與斷線重連 | 斷線重連後重新完成 `clip_hello`/`clip_ready` 握手並恢復正常同步 |
| **Web Client** | 瀏覽器焦點內／失焦狀態同步、字串 `change` ID、圖片／文字貼上 | 失焦不覆蓋遠端；`clip_*` 正常收發，舊協議完全移除 |
| **權限隔離** | `RoleView` 嘗試 `clip_push` / `clip_pull`；本機操作鎖定時請求 | `RoleView` 嚴格攔截；本機鎖定明確回傳 `clip_nack(error)` |
