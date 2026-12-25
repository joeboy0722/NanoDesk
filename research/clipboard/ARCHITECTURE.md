# NanoDesk 統一剪貼簿架構設計（SyncCoordinator）

**狀態**：規劃審查補強中（未實作）  
**決策原則**：不保留舊版 APP 或舊剪貼簿協議之相容層、雙軌狀態機或轉接分支；以共用核心、單一監聽來源、明確狀態隔離與可維護性為唯一目標。

---

## 1. 整體架構與多 Session 隔離

```
               ┌───────────────────────────────────────┐
               │   PlatformManager (程序內單例)         │
               │  - 持有唯一 PlatformAdapter 與 Watch   │
               │  - 維護 remoteInstalledSeq 來源標記    │
               └──────────┬──────────────────┬─────────┘
                          │                  │
         ┌────────────────▼───┐          ┌───▼────────────────┐
         │ Session A          │          │ Session B          │
         │ SyncCoordinator(A) │          │ SyncCoordinator(B) │
         └────────────────────┘          └────────────────────┘
```

### 職責與多 Session 邊界
1. **程序內單例 `PlatformManager`**：全程序僅啟動**一套** `PlatformAdapter.Watch()`，將變更事件廣播給各活躍 Session 的 `SyncCoordinator`，消除雙輪詢與 `OpenClipboard` 競爭。
2. **多 Session 嚴格隔離**：每個連線（Host Client 或 Controller Session）持有獨立 `SyncCoordinator` 實例，各自維護 `protocolVersion`、`pendingPub`、`remoteConfirmedVer` 與去重快取。
3. **禁止跨 Session 非預期轉發**：Session A 將遠端資料寫入本機剪貼簿後，`PlatformManager` 標記該 `newSeq` 為遠端安裝序號（`remoteInstalledSeq`）。Session B 觀察到此 `seq` 時，因判定為遠端寫入而非本機使用者複製，**嚴禁**將 Session A 的內容自動轉發至 Session B；唯有本機使用者再次主動複製產生新 `seq`，才會同步給活躍 Session。

---

## 2. 共用平台介面與三態讀取語意

### 2.1 完整快照識別與讀取結果分類

```go
type Capabilities struct {
    Text      bool `json:"text"`
    ImagePNG  bool `json:"imagePng"`
    Files     bool `json:"files"`
    AutoWatch bool `json:"autoWatch"`
}

type Snapshot struct {
    ContentHash [32]byte           // 涵蓋 Batch 所有格式 (UnicodeText/ImagePNG) 與 Files 清單之規範化雜湊
    Batch       FormatBatch        // "UnicodeText" (UTF-16LE), "ImagePNG" (PNG bytes) 等
    Files       *ClipboardManifest // 既有安全驗證後之檔案清單
}

type ReadOutcome uint8
const (
    ReadOK ReadOutcome = iota
    ReadEmpty       // 本機剪貼簿確實無任何支援格式資料
    ReadRestricted  // 受平台隱私／焦點／權限限制無法讀取（嚴禁誤當空值覆蓋遠端）
)
```

- **錯誤分類**：區分 `ReadRestricted`（不可重試、不可覆蓋遠端）、`ErrTransient`（如 Win32 `ERROR_ACCESS_DENIED` 或讀取期間剪貼簿變更，由核心有限次退避重試）與 `ErrPermanent`（明確上報）。

### 2.2 `PlatformAdapter` 平台實作規範

```go
type PlatformAdapter interface {
    Capabilities() Capabilities
    Sequence() uint32
    Read(maxBytes int64) (Snapshot, ReadOutcome, uint32, error)
    Write(snap Snapshot, expectedSeq uint32) (newSeq uint32, err error)
    Watch(ctx context.Context, interval time.Duration, onChanged func(seq uint32))
}
```

- **Windows**：`Sequence()` 回傳 `GetClipboardSequenceNumber()`；`Read()`/`Write()` 使用 `clipboardMu` + `runtime.LockOSThread()` + `openClipboardWithRetry`，支援文字、PNG 圖片與 `CF_HDROP` 檔案。
- **Android（非 Windows）**：
  - **變更偵測以系統事件為主、雜湊為輔**：註冊 `ClipboardManager.OnPrimaryClipChangedListener`；事件觸發且非 `Write()` 期間時，**無條件遞增 `atomic.Uint32` 序號**，確保同內容重複複製必定同步。低頻輪詢僅作保底輔助；**明確宣告**：若裝置／系統未觸發變更事件而僅靠純輪詢雜湊，無法辨識同內容重複複製。
  - **Context 與 API 28 / 29+ 限制**：改用 `applicationContext` 取得 `ClipboardManager` 以避免 `Activity` 銷毀失效；**明確注意：`applicationContext` 並不代表取得背景讀取權限**。API 29+ 於背景或無焦點時回傳 `ReadRestricted`，不誤發空快照，改於前景 `onResume` 或手動 `clip_pull` 時同步。
- **Web Client**：瀏覽器 `navigator.clipboard.readText()` / `read()` 僅於 `document.hasFocus()` 且獲使用者授權時可讀取；失焦或拒絕授權時視為 `ReadRestricted`（不發送覆蓋、手動按鈕明確提示）。

---

## 3. `SyncCoordinator` 狀態機、衝突仲裁與 ACK 冪等性

### 3.1 四種獨立狀態變數

| 狀態變數 | 類型 | 擁有者 | 語意 |
| --- | --- | --- | --- |
| `localSeq` | `uint32` | `SyncCoordinator` | 最近一次已處理或確認之本機原生序號 |
| `protocolVersion` | `uint32` | `SyncCoordinator` | 遠端對等端已知最新協議版本號（Host 為單一權威） |
| `pendingPub` | `*PendingPub` | `SyncCoordinator` | 傳輸中之發布狀態（含字串 `changeID`、`localSeq`、`retries`、`deadline`） |
| `remoteConfirmedVer` | `uint32` | `SyncCoordinator` | 已收到 `clip_ack` 確認生效的最高協議版本號 |

### 3.2 Host 權威衝突仲裁（雙端同時複製收斂）
- **Host 為單一權威仲裁者**：由 Host 統一維護並分配遞增 `protocolVersion`（`uint32`），不依賴跨設備時鐘或雙方盲目重試。
- **雙端同時複製收斂規則**：
  1. Controller 送出 `clip_push(base=v1)`；若此時 Host 已完成本地複製並將權威版本推進至 `v2`（`base != v2`），Host 拒絕該過期寫入，回傳 `clip_nack(reason="conflict", version=v2)`，並確保 Host 最新 `v2` 快照推播至 Controller。
  2. Controller 收到 `clip_nack(conflict)` 後更新 `protocolVersion = v2` 且**停止自動重送舊快照**（避免盲目覆蓋 Host 新內容）；僅當 `clip_nack(reason="retry")`（暫態鎖定且 Host 未產生新版本）且本機尚無更新 `seq` 時，始重新 `Read()` 後有限次重試（最多 2 次）。

### 3.3 ACK 生命週期與冪等性
- **冪等性與重複貼上防護**：接收端對每個 Session 維護最近 32 筆已處理 `changeID` 滑動視窗；收到重複 `changeID` 時**直接回傳既有 `clip_ack`，絕不重複寫入剪貼簿，亦絕不重複執行 `paste: true`**。
- **ACK 逾時**：`pendingPub` 設定 `5s` 逾時；逾時清出 `pendingPub` 並通知狀態警告（不阻塞後續新複製）。
- **遲到 ACK**：`ObserveAck` 嚴格比對 `pendingPub != nil && pendingPub.changeID == msg.Change`，不符者直接忽略。
- **等待 ACK 期間發生新複製**：本機產生新 `seq` 時立即作廢舊 `pendingPub` 並發起新版 `clip_push`（新 `changeID`）；舊 `changeID` 後續回傳之 `ack`/`nack` 安全忽略。
- **斷線清理**：Session 結束時立即停止該 Session 計時器、清除 `pendingPub`、去重視窗與檔案 Relay 資源。

---

## 4. 新版統一剪貼簿協議（`clip_*`）

完全取代所有舊版 `clipboard_*` 訊息，無任何相容層。**為避免 JavaScript 雙精度浮點數對 `uint64` 失去精度，所有 `change` ID 統一採用十進位字串（如 `"1"`, `"2"`）**：

| 訊息類型 | 方向 | 關鍵欄位 | 語意 |
| --- | --- | --- | --- |
| `clip_hello` | Ctrl → Host | `protocol: 3`, `caps` | 授權後宣告能力 |
| `clip_ready` | Host → Ctrl | `protocol: 3`, `version: uint32`, `caps` | 回覆支援能力與初始 Host 權威版本 |
| `clip_auto` | Ctrl → Host | `enabled: bool` | 啟用／停用自動同步 |
| `clip_push` | 雙向 | `base: uint32`, `change: string`, `batch`, `files`, `paste: bool` | 推送快照（`paste: true` 代表寫入後執行遠端貼上） |
| `clip_ack` | 雙向 | `version: uint32`, `change: string` | 確認安裝成功並回傳權威版本 |
| `clip_nack` | 雙向 | `reason: "conflict"\|"retry"\|"error"`, `version: uint32`, `change: string`, `message` | 衝突／暫態重試／失敗原因 |
| `clip_pull` | Ctrl → Host | `change: string` | 主動請求 Host 立即抓取並回傳 `clip_push` |

---

## 5. 現有程式碼遷移對照與依賴確認

- **Web / Server 掃描確認**：已掃描 `web/` 與 `server/` 全部檔案；`server/` 正式碼無剪貼簿協議依賴（僅本機 GUI 呼叫 `WriteText` 與整合測試呼叫 `OfferClipboardFiles`），**不修改 `server/` 正式碼**；`web/assets/app.js` 已於 Phase C2 完成遷移至 `clip_*`。依最新維護策略，Web Client 降為選用功能，保留原始碼與獨立建置能力（`.\build.ps1 -WebOnly`），暫停主動開發與實機驗收。
- **Phase C4 最終清理完成**：已徹底刪除 `StartWatcher`、`watchNativeClipboard`、`broadcastClipboard`、`lastClipboard`、`v.clipPublished`、`v.clipSync`、`v.clipBatch`、`platformLastWritten`、`clipboardAllowedLocked`/`clipboardAllowed` 及所有舊 `clipboard_*` JSON 控制分支與廢棄測試，保留底層平台讀寫 API 與檔案二進位串流傳輸。
