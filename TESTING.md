# NanoDesk 驗證記錄

## 2026-12-02 全螢幕浮動工具列修正

- 工具列改放入獨立 `NDToolbar` 容器，顯示在 viewport 上方；全螢幕的 viewport 始終填滿遠端視窗，工具列展開或收起都不改變畫面大小、比例或位置。一般視窗維持工具列占用上方空間。按鈕通知由容器轉送至原工作階段處理，AI 邊框仍位於工具列與畫面上方。
- `go test -buildvcs=false ./app/native`、`go vet -buildvcs=false ./app/native` 通過。互動桌面執行 `./tools/test-native-ui.ps1` 通過（3.43 秒），新增比對工具列顯示／隱藏時 viewport 與 canvas 的完整螢幕座標及尺寸相同，並確認工具列排序在 viewport 上方、還原一般視窗後恢復預留工具列空間。
- 建置輸出為 `NanoDesk-App-UI-Overlay.exe`。測試使用合成工作階段，雙機串流目視驗收仍待確認。

## 2026-12-02 全螢幕工具列與 AI 邊框

- 全螢幕預設收起遠端工具列；頂端 3 個縮放像素為展開感應區，離開工具列 650 ms 後收起，選單操作期間保持展開。主視窗與獨立視窗共用此邏輯。
- AI 邊框改為遠端工作階段最上層的 layered sibling，透過 `UpdateLayeredWindow` 使用預乘 alpha，由外往內以 14 個縮放像素漸透明。相容性 manifest 宣告 Windows 8／10，讓 Windows 支援透明子視窗。相同尺寸會重用圖層內容。
- `go test -buildvcs=false ./app/native` 通過。互動桌面執行 `./tools/test-native-ui.ps1` 通過 `TestWorkspaceWindows`（3.46 秒），驗證 Windows 成功合成 alpha 圖層、邊框位於 viewport 上方、全螢幕完整使用視窗高度、實際游標頂端展開／移開收合／還原，以及既有人工輸入阻擋和實體 Esc 停止。
- 測試腳本為 Go 測試執行檔帶入 APP 相同的相容性 manifest，僅將提升權限改為 asInvoker；需可讀取游標的互動桌面，限制沙箱內的 GetCursorPos 無法完成滑鼠感應測試。本次使用合成工作階段，未進行雙機串流目視驗收。
- 新版建置輸出為 `NanoDesk-App-UI.exe`。

## 2026-12-01 v0.14.0 發布建置

- 上一版 GitHub release 為 v0.13.0（Beta Preview），本次遞增為 v0.14.0，沿用說明章節與 LICENSE／App／Server／Web 四個附件格式。主 README、APP 手冊與 MCP 操作說明同步更新，正式 APP 名稱恢復 `NanoDesk-App.exe`。
- 正式命名重建 APP／Web 成功；APP 為 15,332,864 bytes，SHA-256 與已完成雙機實測的 HeartbeatFix EXE 完全相同。Web 為 7,993,856 bytes，仍通過小於 8,000,000 bytes 限制。Server 沿用 v0.13.0 原檔，SHA-256 不變，沒有重新部署服務。
- 最後一次程式變更的 automcp／desktop／engine／native race 與 focused vet 已通過，此次僅更新文件／發行資訊；沒有以重跑測試掩蓋既有 GDI 限制。完整雜湊見 `BUILD-SIZES.txt`。

## 2026-12-01 MCP 0.1.1 實機重測通過

- 使用者更新後的端點 initialize 確認為 MCP 0.1.1，24 tools 可探索；由人員在 APP 核准後進行測試。使用者實際點擊遠端顯示區，回報仍維持 AI 控制；API 同時確認 active，這輪操作未再出現心跳逾時誤停。
- 實際擷取 1920×1080 畫面、移動滑鼠並由唯讀 PowerShell 確認游標位置；AI 右鍵在指定桌面座標開啟選單，截圖確認成功。遠端 Escape 不會觸發本機人員停止。
- 依使用者明確指示，以滑鼠開啟資源回收筒，確認標題及筒內清單後，Ctrl+A 選取 15 項（163 MB）、Delete 開啟確認視窗、Enter 確認；最後截圖顯示資料夾為空、0 項目。沒有用 Shell 代替這段鍵鼠操作。
- 透過 powershell_execute 在遠端桌面建立唯一命名的 UTF-8 TXT；powershell_output 回報 153 bytes 與來源 SHA-256。以 MCP download／transfer_status 傳回本機指定驗證目錄，狀態 completed、153/153 bytes；本機讀取內容及 SHA-256 與來源完全一致。沒有使用剪貼簿或 Shell base64 搬運檔案。
- 最後 release_control 與 get_control_state 均回報 stopped／AI 已釋放控制，已交還人工操作。token、遠端截圖與測試 TXT 均未加入 Git。
- 本輪完成單螢幕、鍵鼠、Shell 與小檔案下載實機驗證；多螢幕、鎖定桌面、資料夾／大檔續傳，以及人員實體 Esc 的其餘實機情境仍待測試。

## 2026-12-01 MCP 實機測試與心跳誤停修正

- 在使用者提供的 localhost MCP 端點，經 APP 內的人員核准後，成功探索 24 tools、讀取 1920×1080 螢幕截圖、移動滑鼠、以遠端 Escape 關閉檔案總管右鍵選單，並執行唯讀 PowerShell 查詢。Escape 後仍為 active；沒有點擊、修改遠端檔案或變更設定。token 與截圖未加入 Git。
- 後續使用者回報點擊時停止，實際 MCP 狀態與截圖均顯示 `UNKNOWN: context deadline exceeded`，不是人員 Esc 原因。程式心跳只等 1 秒、共用四個工具執行名額，被控端更新租約也等待 inputMu；這些都會造成不必要的心跳失敗，不能把這次停止直接歸因於點擊事件。
- MCP 0.1.1 將心跳改為獨立執行名額、3 秒等待，AI 專用租約 5 秒；更新租約只鎖擁有權資料，不等待 Windows／broker 輸入呼叫。一般人工租約仍維持原邏輯；Esc 仍立即失效並送優先 stop。舊 grant 的遲到心跳失敗不會撤銷新 grant。
- 斷線／心跳失敗改為 interrupted／CONTROL_INTERRUPTED，Esc 仍是 stopped／HUMAN_STOPPED；兩者均取消排隊操作並要求人員重新授權，不會自動重獲控制。
- 新增故障測試：四個截圖工具同時占滿執行名額時，1.2 秒心跳回應仍保持 active；輸入裝置卡住時租約照常更新；Esc 後重新核准不受舊心跳結果影響；真正連線失敗仍會中斷且須重新申請。
- `go test -race -buildvcs=false ./app/automcp ./core/desktop ./app/engine ./app/native -count=1 -timeout 180s` 及這四個套件的 vet 通過。APP 修正版與 Web 驗證建置成功，Web 仍為 7,993,856 bytes；雜湊見 `BUILD-SIZES.txt`。
- 修正版另建 `NanoDesk-App-MCP-HeartbeatFix.exe`，供兩端離開舊 APP 後測試；未覆寫使用者執行中的檔案、替換服務或部署 Server。修正後的實機慢連線驗收尚待更新兩端及重新核准。

## 2026-12-01 MCP 第一版

- 開發前確認乾淨 baseline `013aa4b` 與 annotated tag `backup/pre-mcp-plan-20261201`，在 `codex/embedded-mcp` 開發。工具、操作方式與限制見 `MCP.md`。
- APP 內嵌官方 Go SDK 的 Streamable HTTP，預設關閉、每遠端分頁各自提供 127.0.0.1 listener 與 token。24 tools 無遠端選擇參數。SDK 實際 HTTP initialize/list/call 測試覆蓋 Bearer、Host/Origin 防護、未核准／Esc／遲到截圖及重新申請。
- Win32 workspace 測試驗證黃色漸層邊框、人工鍵盤／滑鼠／HID 命令阻擋、實體 Esc 停止且不送往遠端、自己的注入事件不會解除 AI 控制。MCP 與遠端分頁關閉前提供工作清單，由人員逐項停止或保留。
- 使用假擷取／輸入裝置的實際本機兩端 WebRTC 測試驗證 grant/stop、選取另一顯示器截圖、重複操作不重注入、鎖住大資料 sender 時輸入與停止仍能完成、停止後舊 grant 拒絕。特權組合鍵以假裝置驗證 broker 路由，未鎖定實際使用者桌面。
- 實際 PowerShell 程序測試涵蓋變數／目錄／模組保留、外部退出碼不殘留、terminating/nonterminating error 區分、取消與身分隔離。WebRTC 中斷後工作仍完成；撤銷 token 後 watcher 停止工作／子程序。Shell 不進 SYSTEM broker。
- 手動／MCP 共用 receiver checkpoint；WebRTC 覆蓋一般控制手動資料夾、MCP 雙向資料夾、中文與空目錄、Esc 後已啟動傳輸持續、暫停與控制端 checkpoint 重載續傳。receiver 覆蓋先回報資料夾衝突、部分資料經重開繼續、來源相同大小但內容變更、未完成檔前綴被修改、取消不刪已完成檔。
- 最後重複測試曾抓到偶發 Windows `ERROR_INVALID_NAME`：隔離測試以受控的相鄰 UTF-16 字元重現 Win32 rename 讀取未終止路徑的行為。提交保留檔案 handle、補上明確 NUL 與正確長度，修正後 300 次不同長度中文檔名／覆寫，以及三輪完整 engine race 測試通過；另確認舊端點遲到 stop 不會撤銷新端點授權。
- `go test -race -buildvcs=false ./app/engine ./app/automcp ./app/filework ./app/native ./core/desktop -count=1 -timeout 180s` 與 focused vet 通過。原生檔案 handle 測試在沙箱內會 Access denied，已於沙箱外的同一使用者環境實際通過；沒有略過測試或放寬檔案檢查。
- APP 主套件受既有 requireAdministrator manifest 影響，普通測試程序無法直接啟動；已 compile-only 驗證主套件，並建置獨立 `NanoDesk-App-MCP.exe`。既有 capture 套件的 GDI handle Access denied 問題未在本次修改，沒有宣稱全倉測試全綠。
- Web 驗證建置仍小於 8,000,000 bytes；APP 大於原先 8 MB 目標。保留正式 APP/Web/Server EXE，未重建或部署 Server、未替換服務、未重啟使用者 APP。兩台實機／多螢幕／鎖定桌面／指定 AI 客戶端完整驗收待做；沒有自動使用使用者既有遠端連線或密碼測試。

## 2026-12-01 安全桌面擷取相容路徑

- 使用者確認只有鎖定／登入畫面異常，一般桌面正常；前次解碼恢復修正後仍出現 NanoDesk 黑底。安全桌面改為 GDI 優先、初始化失敗後試 DXGI；GDI 擷取失敗則在目前桌面記住並優先改試 DXGI，切換桌面後清除。一般桌面保留 DXGI 優先，不依黑色比例臆測或遮蔽合法的黑畫面。
- GDI 的 BitBlt 與 GdiFlush 綁在同一 OS thread，完成後才提供 DIB 像素給編碼／pipe。新增真實離屏 DIB 回歸，256 張交替圖樣每次立即讀回全部像素；不讀取或修改使用者桌面。另測兩種桌面的初始化順序、失敗資源釋放／備援及黑色比例診斷。
- 本機 broker probe 與可選串流追蹤增加擷取 backend、耗時與稀疏黑色比例，只記錄統計、不保存螢幕影像。這些資料用於後續分辨來源畫面已黑與傳送／解碼錯誤；不宣稱已在遠端安裝驗證此擷取修正。
- 最終 native／engine／desktop／securedesktop race 回歸及 focused vet 通過；離屏 GDI 同步回歸通過。capture 套件整體仍因既有 TestGDIRepeatedInitReleasesHandles 的 Access is denied 失敗，沒有略過或放寬。APP／Web 已重建，大小與雜湊見 BUILD-SIZES.txt；未自行替換已安裝服務或重啟使用者 APP。

## 2026-12-01 中繼卡頓實測與雙遠端對照

- 對使用者指定測試目標執行 35 秒只接收影像的診斷，使用明確指定的既有加密狀態與已儲存連線密碼，密碼只在記憶體中使用。沒有送出鍵盤、滑鼠或剪貼簿，也沒有變更既有設定／身分。測試使用另一個臨時診斷觀看連線，因此不是單一觀看者的基準。
- 實際路徑確認為 NanoDesk UDP 中繼。35 秒收到並解碼 718 幀，解碼錯誤 0，最終 RTP lost 0；有 6 次暫時 sequence gap、10 次 late recovery，沒有 assembly drop。Go 接收／解碼迴圈的最大幀間隔約 470ms，不能以整體測試 PASS 宣告順暢。
- 去除起始 2 秒後的 30 秒視窗為 20.9FPS，解碼輸出間隔 P50 33.764ms、P95 66.323ms、P99 469.739ms、最大 477.875ms；17 次超過 250ms。約 212KB 的大影格接收組幀約 420–435ms，觀看端 queue_age 最大 8.377ms、decode.feed 最大 51.961ms。缺少同一時段主機／伺服器量測，尚不能把停頓精確歸因於伺服器 CPU、鏈路或來源傳送節流。
- 使用者補充 Google／NanoDesk 同時連著時，正在操作的那套更卡；中斷 Google 後先回報稍有改善、仍間歇卡頓，隨後回報順暢。這是並行遠端影響的證據，但沒有把它宣告為全部黑底／卡頓的唯一原因。未修改、重建或部署 Server。
- 詳細數據保留在本機忽略目錄 `nanodesk-diagnostics/lock-relay-check/`；伺服器及線上 release 不變。

## 2026-12-01 鎖定桌面黑塊與串流恢復

- 修正原生 MF 解碼器收到 MF_E_NOTACCEPTING 時直接釋放並略過輸入影格的問題：保留同一 sample，先取出待處理輸出，再重送一次；仍失敗則回報解碼失敗，沿用 IDR 恢復，避免繼續使用不完整參考鏈。時間戳只在成功接受後登記。
- 新增忙碌後成功、持續忙碌的有界重試、輸出失敗及正常接收的回歸；原生 1080p／1440p H.264 動態 round-trip、解析度切換及既有 video sink／組幀恢復測試通過。
- 服務擷取 worker 重建擷取器時遞增來源世代，經原有 pipe 傳回 host；新世代第一幀立即要求 IDR，不受一般遺失恢復節流影響。新增 producer 回歸，連續同尺寸世代切換必須產生 IDR，世代內不額外要求。
- DXGI 尚未取得第一張有效畫面時回傳未就緒，不將零初始化緩衝編碼；GDI BitBlt 加入 CAPTUREBLT，包含分層視窗。
- native／engine／desktop／securedesktop race 測試及 app／native／engine／desktop／securedesktop focused vet 通過。capture 套件既有 TestGDIRepeatedInitReleasesHandles 在此環境仍失敗，本次為 Access is denied，未略過或放寬測試。尚未以遠端 6652401542 的鎖定畫面驗證黑塊消失，沒有把程式缺陷直接宣告為使用者黑框的唯一原因。
- 本機 APP／Web 建置供測試；未修改或部署 Server，也未更新線上 release。使用者需更新觀看端 APP、被控端 APP，並從新版被控端 APP 執行「安裝／更新服務」，才能完整套用來源世代與擷取修正。

## 2026-12-01 自啟動系統匣未就緒時的關閉行為

- 修正系統匣建立失敗時，按 X／自啟動隱藏反而將完整視窗重新打開的處理；改為保留可還原的工作列最小化視窗並持續重試，圖示成功後完成原本的隱藏要求。使用者主動還原時取消待隱藏狀態，避免稍後突然消失；保留原先隱藏的獨立遠端視窗。
- Explorer 重建後若暫時不能加入圖示，使用相同可還原的最小化流程。NIM_ADD 失敗時嘗試 NIM_MODIFY 復原可能已存在的圖示。圖示恢復後清除過期提示，但不覆蓋較新的連線狀態。工作列最小化時不攔截遠端輸入。
- 原生 TestWorkspaceWindows 新增自啟動失敗、X 最小化、重試成功接續隱藏、手動還原取消隱藏、Explorer 重建失敗／恢復、既有圖示復原及提示清除測試；沿用明確離開、連線確認、未儲存設定與圖示清理測試。使用真實視窗訊息及可替換 shell 回傳值，不宣稱已實際重新開機或重啟使用者 Explorer。
- `NANODESK_TEST_WORKSPACE_GUI=1` 的 TestWorkspaceWindows race 回歸通過（3.775 秒），app／native vet 及 diff check 通過。
- 只重建 APP 並更新 BUILD-SIZES.txt；自啟動仍使用已安裝於 Program Files 的 APP，需從新版 APP 執行「安裝／更新服務」以更新該副本。未修改排程、伺服器或線上 release。

## 2026-11-29 雙向剪貼簿覆蓋與資料夾回歸

- 在私有 Windows 剪貼簿實際重現 WriteBatch 回傳版本早於 CloseClipboard 產生的最終版本，會令自己的同步寫入被誤判成本機變更。已改為關閉後讀取版本並確認 owner，再標記為遠端來源；回歸確認回傳值與最終版本一致，舊封包不能取代後續本機新複製。檔案 OLE 發布也回傳其已提交版本，避免呼叫者稍後讀到另一筆複製的版本並錯配內容。
- 新增協商式 clipboardProtocol 2，使用被控端 Windows 剪貼簿版本作為條件寫入基準、每個來源的遞增 change ID 及確認／衝突／重試回覆。延遲的舊上傳不能跨過本機新複製或其他來源更新；同一來源可連續上傳尚未收到上一筆確認的新複製。寫入途中版本變更會回送衝突，暫時忙碌會自動重試。保留舊版協定相容，但完整保護要求兩端新版。
- APP 不再每 100ms 無條件把本機新版本當成可覆寫基準，而是保護尚未送出／確認的本機新複製；舊確認不能解除較新複製的保護。新連線不主動推送本機既有內容；Ctrl+V 避免重新上傳已同步過的同一份內容。原有剪貼簿角色、共享及撤權／檔案讀取限制保留。
- ReadBatch 依字串終止位置處理 Windows HGLOBAL 的配置空間，略過無法攜帶的附帶格式；不再讓多餘配置位元組或無效縮圖使整筆檔案／資料夾被接收端拒絕。保留接收端格式驗證。檔案／資料夾清單、傳送及安裝錯誤由原本靜默改為狀態訊息，同一版本／原因不重複洗訊息；來源錯誤不傳送來源絕對路徑。
- 新增版本競爭測試：被控端先複製、較舊上傳稍後抵達；連續上傳、過期重播、寫入途中被另一筆複製打斷、暫時忙碌恢復；以及新版確認／版本 0／32-bit 回繞。core/clipboard、core/desktop 及 app/engine race 回歸通過。
- 新增真實 Windows Shell 檔案系統 DropTarget 測試，驗證中文資料夾、子資料夾、空資料夾及檔案內容；涵蓋 CF_HDROP 來源讀取、清單建立、PublishClipboardFiles、OleSetClipboard／OleGetClipboard 與貼上，並加入無效縮圖和配置尾端非零資料的回歸。OLE 測試在子程序建立私有 window station／desktop，不變更使用者剪貼簿。另驗證遠端 OLE 讀取不會被誤認為本機新複製。
- app/engine 的實際雙向 WebRTC 檔案傳輸測試擴充為中文資料夾、子資料夾、空資料夾及巢狀檔案索引，兩個方向通過；Web transport race 與 app／native／engine／desktop focused vet 通過。尚未以使用者發生問題的原始資料夾完成跨實體電腦驗收，因此不把所有廠商／所有資料夾情境宣告為已驗收。
- 本次重建 APP 及使用共用剪貼簿核心的 Web，更新 BUILD-SIZES.txt；Server 未變更、重建或部署。

## 2026-11-29 擴充鍵、組合鍵與滑鼠側鍵

- APP 與被控端共用 VK／code 對應，補 F13～F24、瀏覽器、音量／媒體、啟動鍵、可辨識的 IME／OEM／傳統擴充鍵。擷取過濾器由同一對應表初始化，未知／保留／IME process／packet 事件不再被低階 hook 吞掉。僅觀看角色不攔截鍵盤，控制角色仍只在已授權遠端畫面取得焦點時攔截。
- 支援 XBUTTON1／2 的按下、放開、滑鼠擷取、跨視窗拖動及失焦釋放，並更新 SYSTEM broker 驗證範圍。數字鍵盤 Enter 保留獨立 extended 身分；NumLock 關閉時由 scan code 辨識數字鍵盤，注入時使用實體 keypad scan；修正 Divide／PrintScreen／CapsLock 的擴充鍵標記。
- 為自行注入的鍵鼠事件加入標記，避免 APP 回送；其他工具產生的標準鍵盤巨集可轉送。WM_APPCOMMAND 功能命令由原生 APP 擷取並經原有角色／主控權檢查傳送，支援前景程式的媒體、麥克風及編輯等命令；訊息有範圍驗證及逾時，避免對 NanoDesk viewer 自行回送。
- 快捷鍵選單增加鎖定遠端電腦（Win+L），僅完全控制且持有主控權可用；一般控制的 Win+L 組合在任意按鍵順序下均受限制，放開不阻擋。Ctrl+Alt+Del 沿用服務及原有 Windows 原則限制。沒有為測試鎖定使用者電腦或修改系統原則。
- core/input、core/securedesktop、core/desktop、app/engine race 測試通過，涵蓋對應往返、keypad、五鍵滑鼠注入格式／放開、broker 邊界、一般／完全控制／僅觀看及主控權、SAS／鎖定權限。原生 TestWorkspaceWindows 通過，使用真實 HWND、焦點及訊息，但低階鍵盤 callback 使用合成結構，且替換前景 HWND 查詢以避開 Windows 前景啟用限制；不是實體硬體或所有驅動驗收。已驗證組合鍵事件順序、軟體巨集與自行注入回送排除、側鍵事件、HID 命令及失焦釋放。
- app／native／engine／desktop／securedesktop focused vet 通過；直接 vet core/input 仍回報 override.go 既有兩處 Win32 callback unsafe.Pointer 警告。未重跑未變更的 capture／既有 GDI 失敗，不宣稱全套測試全綠。實體遠端、服務鎖定操作及各廠商 Fn／私有 HID 仍待實機驗收。
- 重新建置 APP 與 Web：Web 使用共用輸入／桌面核心，因此同步更新。Server 不依賴此次修改的套件，未重建或部署伺服器。兩端 APP 及被控端已安裝服務需更新後才能使用全部新增功能。

## 2026-11-29 服務更新參數與自啟動勾選狀態

- 修正既有服務更新漏填 ServiceType：CreateService 會補預設值，UpdateConfig 則直接把 0 傳給 ChangeServiceConfig；改為明確使用 SERVICE_WIN32_OWN_PROCESS。服務更新、檔案安裝、復原、權限及啟動錯誤補上失敗階段。此工具未持有 Windows 提升權限，尚未實際執行管理員更新驗收。
- 唯讀查到使用者的 NanoDesk 登入排程已存在且 Ready，XML 匯出省略預設為 true 的 Settings.Enabled／LogonTrigger.Enabled。decodeTask 現在套用 Windows 預設值，再解析明確設定；新增缺省、明確停用與明確啟用回歸。以修正版 StartupEnabled 在實際使用者身分唯讀查詢既有排程，結果 enabled=true、error=nil，沒有更動排程。
- 設定頁分別顯示鎖定畫面服務及 APP 登入自啟動兩行狀態，勾選框標明 APP。原生視窗回歸涵蓋服務運作但 APP 自啟動未啟用，以及已啟用兩種情況。
- securedesktop 全套 race、原生 TestWorkspaceWindows race（3.761 秒）、app／securedesktop／native vet、diff check 通過。只重建 APP；沒有重啟使用者 APP、更新已安裝服務或重新開機。

## 2026-11-29 自啟動失敗修正

- 首次查詢不存在的排程時，辨識 Windows 本地化的找不到檔案／路徑訊息，回傳尚未啟用；不再因無法讀取 System32\Tasks 而誤報 exit status 1。保留存取拒絕等其他錯誤，避免覆寫未驗證的排程。
- 排程檔改用帶 BOM 的 UTF-16LE，宣告與資料一致。Windows Task Scheduler 的記憶體內 TaskDefinition.XmlText 原生解析通過；沒有建立測試排程。原本 UTF-8 宣告透過此 BSTR 解析路徑會重現 unable to switch the encoding，這不代表已確認使用者實際 schtasks 失敗的唯一原因。
- 排程建立／移除／查詢錯誤保留 Windows 原始說明及操作名稱，支援 OEM 字碼頁與 UTF-16 輸出；使用者操作失敗會顯示完整錯誤對話框。
- `go test -race -buildvcs=false ./core/securedesktop -count=1 -timeout 60s`、`go vet ./app ./core/securedesktop` 通過；包含實際查詢隨機不存在排程及原生 XML 解析。只重建 NanoDesk-App.exe 並更新 BUILD-SIZES.txt；伺服器與 Web 未重建。尚未以提升權限註冊真實自啟動排程或重新登入／開機驗收。

## 2026-11-29 系統匣與主視窗關閉行為

先提交目前服務版為本機備份 `41c60d6`，標記 `backup/pre-system-tray-20261129`，再開始修改。

- 主視窗 X／Alt+F4 只隱藏至系統匣，不送出離開事件、不儲存／捨棄設定、不結束遠端分頁；同時隱藏目前開啟的原生獨立視窗並釋放操作焦點／按鍵。雙擊圖示、鍵盤啟用圖示或右鍵「開啟」還原；「離開」才進入確認、儲存及關閉流程。個別遠端視窗的關閉語意維持。
- 使用 Windows 通知區域圖示；處理 Explorer 的 `TaskbarCreated` 重新加入圖示，圖示建立失敗時保留可見主視窗並重試。只對提升權限視窗開放圖示回呼與 taskbar 重建訊息，不開放 `WM_COMMAND`。離開時刪除圖示、取消重試計時器，優先送出程序退出事件。
- 儲存後離開須等後端保存成功；保存失敗或取消保留程式執行。登入自動啟動改為隱藏至系統匣。Windows 結束工作階段仍正常清理，並在主視窗系統選單提供明確的「離開 NanoDesk」。
- 啟用 `NANODESK_TEST_WORKSPACE_GUI=1` 的 `TestWorkspaceWindows` 通過 race 檢查（3.811 秒，測試本體 2.40 秒）。使用真實 Win32 視窗／訊息，僅替換 shell 圖示 API 的成功／失敗結果；驗證主視窗隱藏與雙擊／開啟還原、獨立遠端視窗保留、重建通知、圖示失敗不隱藏、右鍵選單文字、未儲存設定隱藏、離開取消、保存失敗／成功及圖示刪除。沒有以測試模擬結果宣稱已實際重啟使用者的 Explorer。
- `go test -race -buildvcs=false ./app/native ./app/engine ./core/securedesktop ./core/desktop ./core/input -count=1 -timeout 180s`、相關套件 vet 及新版 APP 的 `TestConfiguredAppExport` 通過。`build.ps1` 重建三個 EXE 成功，Web 為 7,977,984 bytes；本次未更動擷取器，也未重跑先前失敗的 GDI 測試或宣稱全套回歸全綠。

## 2026-11-29 鎖定畫面服務實作（待管理員實機驗收）

先建立本機備份提交 `4330a3c` 與標記 `backup/pre-lockscreen-support-20261129`，再於 `codex/lockscreen-support` 分支修改。原有執行檔另保留於本機、不納入 Git 的 `nanodesk-diagnostics/pre-lockscreen-4330a3c/`。

- 新增 LocalSystem 自動啟動服務、實體主控台工作階段中的無視窗輔助程序、受保護的安裝目錄及檔案、服務控制 ACL、父程序 job 清理和停止事件。服務／輔助模式在載入 APP 身分、DPAPI 與 GUI 前分流，不持有網路連線或角色密碼。
- 擷取、輸入、狀態走不同的本機 named pipe；拒絕遠端 pipe client，檢查工作階段、SYSTEM／提升權限 token 與執行檔雜湊。訊息與像素尺寸／長度有上限，維持既有角色及主控權檢查。擷取及輸入在專屬 OS thread 跟隨目前輸入桌面；切換桌面、實體操作、管線斷線及正常停止時釋放按鍵。擷取重建保留服務工廠，不回退為無服務的一般桌面擷取器。
- APP「一般」新增安裝／更新、移除服務、登入 Windows 後以最高權限最小化啟動。自動啟動排程使用目前使用者的 `InteractiveToken`／`HighestAvailable`，不存 Windows 密碼。Ctrl+Alt+Del 限完全控制，只有既有 Windows 原則允許服務產生 SAS 時才呼叫 `SimulateSAS`，不自動更改該原則。
- `core/securedesktop` 的 race 測試通過：真實本機 overlapped pipe 傳送 1 MiB 像素、取消等待、拒絕非 SYSTEM 假服務／跨工作階段 client／未提升權限 client，正式 pipe ACL 拒絕目前一般權限使用者，以及訊息／像素上限、排程 XML 與 UTF-16 回讀。重解析點建立測試因目前帳戶無符號連結權限而明確跳過，未宣稱該案例已實測通過。
- 角色限制、服務擷取工廠重建、一般輸入、APP 引擎及既有原生編解碼回歸通過。啟用 `NANODESK_TEST_WORKSPACE_GUI=1` 的原生視窗 race 測試通過，包含服務尚未安裝時、處理中及自動啟動勾選的介面狀態。
- 廣泛 `go test -race -buildvcs=false ./core/... ./app/engine ./app/native ./server ./web/... -count=1 -timeout 240s` 中，除 `core/capture.TestGDIRepeatedInitReleasesHandles` 回報 `GDI BitBlt 失敗: The handle is invalid.` 外，其餘套件通過，server 110.838 秒。該 GDI 測試單獨重跑仍失敗；與備份提交比較，`core/capture` 原始碼沒有變更，先前驗證記錄亦曾出現同樣錯誤。未跳過或放寬此測試，不將完整回歸宣告為全綠。
- 目前執行工具即使在 sandbox 外仍為未提升權限的使用者。尚未實際安裝／啟動 SYSTEM 服務、測試服務崩潰重啟與移除、註冊登入排程、重開機，或完成鎖定畫面擷取／輸入／解鎖。這些是下一步必要的管理員實機驗收，不能由通過的單元及 pipe 測試取代。

## 2026-11-29 最近連線卡片與桌布

- 本機 ID 下方加入可捲動的連線卡片；點擊連線、儲存密碼自動登入、右鍵編輯名稱／密碼及移除紀錄。只在授權成功後記住新連線及手動輸入的密碼；同一工作階段不重疊發送密碼與人工授權請求，避免把另一筆嘗試的密碼存成成功密碼。
- 最多 100 筆成功連線紀錄，以最近連線時間排序，依伺服器隔離；名稱、密碼與桌布一併存進既有 DPAPI 加密狀態檔。編輯開啟後若伺服器已切換，拒絕把舊伺服器密碼寫到另一台同 ID 電腦。清除密碼、刪除後遲到的桌布回覆、保存失敗回復均有處理。
- 每次授權成功後請求被控端桌布，以 Windows API 取得桌布並產生 480×270 JPEG 縮圖，限制 64 KiB；接收端限制尺寸及解碼格式。主機僅對已授權連線回覆，每個連線最多取一次，傳送前重查授權。舊版主機不回覆時維持原背景／預設底色。
- 新增加密持久化、伺服器隔離、排序容量、修改清除、儲存失敗回復及縮圖驗證測試；實際直連與共享中繼的授權／桌布分段傳送整合測試通過 race 檢查。原生桌布擷取與 JPEG 驗證通過。
- 啟用 `NANODESK_TEST_WORKSPACE_GUI=1` 的 `TestWorkspaceWindows` 通過 race 檢查，包含卡片點擊產生快速連線事件與設定頁隱藏卡片。另以無身分檔、無網路的合成資料預覽，經 computer-use 實際檢查卡片、右鍵選單、密碼遮蔽編輯視窗及捲動至最後一列。
- `go test ./app` 的測試 EXE 會繼承 APP 的 `requireAdministrator` manifest，目前一般權限測試程序啟動遭 Windows 拒絕（要求提升權限）；未關閉正式 APP 的 UAC 設定。APP 正式程式另以實際建置及 vet 檢查；上述 engine、identity、native 與整合測試採各自不含 APP 啟動 manifest 的測試程序。

## 2026-11-29 APP 啟動要求系統管理員權限

- APP 專用資源加入 `requireAdministrator`、`uiAccess=false` 的 Windows manifest，一般版與伺服器匯出的預設連線版皆要求提升權限。既有僅觀看／一般控制／完全控制及主控權規則維持。
- `build.ps1` 成功重建；從正式 APP 的 PE manifest 資源讀回並解析確認要求系統管理員權限，實際匯出預設連線版後再次讀回，確認 manifest 完整保留。`TestConfiguredAppExport`、`TestRoleAndControlIsolation`、`TestStandardShortcutsAllOrderings` 均通過 race 檢查。
- 未在互動桌面觸發或核准 UAC，也未驗收實際工作管理員操作。本次設定不加入安全桌面支援；UAC 提示方式依 Windows 原有設定決定。

## 2026-11-29 Shift 與直連動態畫質修正

- 原生遠端畫布取得操作焦點時，低階鍵盤掛鉤直接轉送實體按鍵並攔截本機處理，避免本機輸入法先消耗 Shift 或組字按鍵。補齊掛鉤回報的左右 Shift／Ctrl／Alt 鍵碼；被控端的修飾鍵以掃描碼注入，正常放開與失焦釋放使用相同格式，右 Ctrl／Alt 保留擴展鍵旗標。
- 影像目標由固定最高 3.5 Mbps 改為依螢幕解析度調整：1080p 為 8 Mbps，上限 12 Mbps，小解析度保留 3.5 Mbps。實際選中直連時不再受預留備用中繼限制；切至中繼後仍限制在中繼容量的 70%，保留多人觀看最低預算、丟包降速及產生端節奏控制。
- `go test -race -buildvcs=false ./app/engine ./app ./app/native ./core/input ./core/desktop ./core/encoder -count=1 -timeout 180s` 通過。涵蓋修飾鍵掃描碼、左右鍵映射、解析度預算、備用中繼與實際路徑切換、丟包降速、既有輸入授權及影像預算回歸。
- 新增 `TestNativeMotionBudgetsRoundTrip`，以移動細節圖樣驗證 1920×1080／8 Mbps 與 2560×1440／12 Mbps 的實際 Media Foundation 編解碼，兩組通過。此測試另行執行；未把可解碼視為畫質量測。
- 使用者回報模糊出現在 APP 直連。尚未在使用者雙機環境重現或驗收 Shift 切換輸入法及動態清晰度；上述測試不代表實機問題已確認消失。直連較高碼率會增加網路用量。

## 2026-11-17 串流診斷與本機故障重現

遠端階段亦已完成：固定 HTML 動態負載的 UDP／觀看端 TLS、雙觀看者與有效可見視窗十五分鐘長測，並取得被控端完整 JSONL。確認 33 ms 輪詢放大產生間隔，以及觀看佇列溢位／IDR 節流放大停頓；測試機外部畫面停止事件獨立註記。模式覆蓋限制、診斷統計修正、具體數據與回歸結果見 [STREAM-TRACE-REMOTE-RESULTS.md](STREAM-TRACE-REMOTE-RESULTS.md)。

新增預設關閉的 `NANODESK_STREAM_TRACE_DIR` 診斷、各階段事件、每秒百分位摘要、RTP 關聯及離線停頓分析。完成三分鐘合成靜態／動態基準、三種碼率動態／雜訊矩陣、原生視窗十秒呈現驗證，以及缺包時間窗口、慢傳送、共用觀看佇列、編碼器重建故障測試。具體數據、回歸限制與尚未執行的遠端測試見 [STREAM-TRACE-RESULTS.md](STREAM-TRACE-RESULTS.md)，使用方式見 [STREAM-TRACE.md](STREAM-TRACE.md)。沒有修改既有串流控制策略，當時尚未開始實際遠端測試；後續結果見上方遠端階段紀錄。

## 2026-11-15 v0.12.0 預設連線 APP 匯出

- 伺服器匯出實際建置的 APP 範本、內嵌設定讀回、重新匯出、保留其他 PE 資源及不修改來源範本測試通過。無效範本、損壞設定、憑證與網址不符及受保護目的地會拒絕匯出。
- 新裝置與已有設定兩種情況均驗證：內嵌網址與公開 CA 優先使用；儲存偏好與裝置 ID 不會覆寫原有網址／CA；裝置私鑰保留，其他偏好正常保存。後端也會拒絕以設定事件繞過鎖定。
- 內嵌 CA 從記憶體參與實際 TLS 握手，原生 GUI 的網址／CA 鎖定與其他連線模式可編輯測試通過。上述功能測試與原生視窗回歸均通過 race 檢查；相關 Go 套件 vet 通過。
- 完整 `go test -race -buildvcs=false ./... -count=1 -timeout 240s` 中，除既有 `core/capture.TestGDIRepeatedInitReleasesHandles` 回報 `GDI BitBlt 失敗: The handle is invalid.` 外，其餘套件通過。該擷取測試單獨重跑仍失敗，未修改或跳過；使用者回報自動啟動擷取曾受桌面存取限制，手動啟動可擷取，並確認本次實際遠端測試正常。環境限制尚未以自動化獨立證實，不將完整回歸宣告為全綠。
- 三個 release EXE 已重建；本次發布另外附上原始 MIT LICENSE。體積與 SHA-256 見 BUILD-SIZES.txt。

## 2026-11-15 被控通知視窗行為修正

連入工作階段小窗由永久置頂工具視窗改為一般可最小化的工作列視窗。只在新授權連入時短暫置頂兩秒，逾時、失去啟用狀態或最小化時解除。角色、主控權、聊天及移除工作階段等更新不重新置頂或還原小窗；最小化後有新的授權連入才再提示一次。

啟用互動桌面回歸的 `NANODESK_TEST_WORKSPACE_GUI=1 go test -race -buildvcs=false ./app/native -run '^TestWorkspaceWindows$' -v -count=1 -timeout 45s` 通過。測試驗證一般視窗／工作列／最小化樣式、實際兩秒計時解除置頂、最小化維持、更新時不還原、新連入再提示，以及失去啟用狀態後解除置頂，並保留分頁、聊天與結束連線的既有驗證。測試使用合成工作階段，不建立真實遠端連線。

## 2026-11-15 原生影像與中繼壅塞修正

- 接收端原本的 128 個 RTP 封包組幀窗口，會在完整收到 222 個封包的 256 KiB 關鍵幀時仍丟失影像。已增加窗口、限制過期影像時間，並於 RTP 缺包後等待完整 IDR。
- 限制每個遺失封包的 NACK 請求次數，避免舊影像無限重試。回歸涵蓋永久缺包、遲到封包、新缺包的獨立重試預算。
- 中繼傳送節奏依預留頻寬保留協定餘裕，並增加 UDP 接收緩衝。使用真實本機 UDP、正式的 5 Mbit/s／64 KB 突發限流器測試 240 個封包：未節流時曾丟 186 包，加入節奏控制後完整通過、零中繼丟包。
- 編碼器移除妨礙降低畫質的 QP 限制，採 CBR 目標；產生端另依實際編碼大小安排下一次擷取，避免將編碼目標誤當成任意畫面皆不會超過的硬上限。動態視訊區域與極端全畫面雜訊使用不同測試，後者檢查完整產生管線的時間／位元組預算。
- 關鍵幀請求合併並限制頻率；同一桌面使用已授權觀看者中較低的影像頻寬預算。RTCP ReceiverReport 的實際丟包回饋會快速降低目標碼率，低丟包持續恢復後才逐步提高。
- 原生畫布不再每幀先以 GDI 清空背景，統一由 WM_PAINT 提交畫面；使用者已確認閃爍消失。保留 Direct3D 不可用時的 GDI 影像備援。

更新後的一台授權測試主機，以雙串流可見負載做三分鐘強制中繼測試：收到及成功解碼 1,800 幀，零解碼錯誤，累積 RTP 序號缺失統計 367，最大兩幀間隔 3.1449071 秒，零次五秒抽查命中超過四秒停滯，結束前最後一幀距離 2.713 秒。此輪通過四秒連續性門檻，但仍有數秒停頓；解碼成功不等同逐像素視覺驗證，也不能推論所有網路條件都已穩定。

先前版本的十五分鐘長測與雙串流負載曾失敗；最新自適應版本尚未完成新的十五分鐘長測。本機原始診斷、裝置資料及 EXE 封存位於不納入 Git 的 `nanodesk-diagnostics/`；遠端診斷預設不執行，須自行提供測試環境變數並先取得目標主機授權。

三個正式命名的 EXE 由 `build.ps1` 重建，Web 維持小於 8,000,000 bytes 的限制；App 仍超過 8 MB 目標，未藉刪除功能達標。各檔案大小與 SHA-256 見 `BUILD-SIZES.txt`。舊 `NanoDesk.exe` 保留，階段性修正版 EXE 已移入本機封存。

最終完整 `go test -race -buildvcs=false ./... -count=1 -timeout 240s` 全部通過，包含 capture、原生編解碼、桌面、中繼、伺服器及 Web transport；前端語法檢查與 9 項前端測試通過。`go vet ./app/engine ./core/desktop ./core/encoder ./core/relay ./core/protocol` 通過。前序一次原生連線整合測試首跑曾失敗，單獨重跑與最終全套均通過；該次原因尚未確認，未跳過測試或放寬超時。



## 2026-11-04 伺服器原生管理介面

- 雙擊 `NanoDesk-Server.exe` 預設開啟原生 Win32 GUI，release 改為 Windows GUI subsystem；舊 CLI 參數保留。主控台包含啟動／停止、APP 網址複製、在線統計、即時紀錄與資料庫備份；設定由右上角按鈕開啟獨立分頁，分為一般、憑證與 ID 資料、進階連接埠。
- 設定原子儲存於 LocalAppData，可選擇下次開啟程式時啟動服務。提供憑證／私鑰檔案選取、自簽憑證建立及公開 CA 匯出；不自動修改系統信任、防火牆、路由器或 Windows 開機設定。
- 新增設定往返與無效值拒絕測試，失敗儲存不變更舊設定。自簽憑證透過真實 x509 信任鏈與主機名稱驗證；公開 CA 匯出拒絕私鑰並保留既有目的檔。
- 真實 TLS 服務生命週期測試包含 `/health`、已註冊及待驗證 WebSocket、閒置 TURN TLS 與未完成 TLS 握手在停止時關閉、埠、中繼配置與資料庫鎖釋放、重新啟動 ID 不變、執行中與停止後備份、禁止覆寫作用中的資料庫、HTTPS 埠被占用時回收已建立資源，以及啟動途中要求停止。
- Windows x64 原生 API 結構大小（視窗類別、訊息、分頁與檔案選擇器）及有界 UTF-8 紀錄緩衝區有自動測試。`go test -race ./server` 與 `go vet ./server` 通過。
- 介面自動化嘗試回報 `Computer Use app approval timed out`，此次未啟動 GUI 或服務做畫面驗收。設定分頁、檔案選擇器、自簽／匯出按鈕、啟動／停止狀態、DPI 及關閉時未儲存提示，仍待實際點選驗收；後端整合測試不等同 GUI 操作已驗收。
- 三個 EXE 的最新大小及 SHA-256 以 `BUILD-SIZES.txt` 為準。

## 2026-11-04 原生 APP 與 ID／中繼服務

已新增 `web/`、`app/`、`core/`、`server/` 入口與共用核心。Web 靜態資源僅移至 `web/assets/`；既有 `NanoDesk.exe` 未覆寫。新建置的 Web 仍檢查小於 8,000,000 bytes。

### 已完成驗證

- `go test -race ./...`：全部套件通過。第一次受限環境執行時，既有 GDI 測試回報 `BitBlt: The handle is invalid`；在可存取互動桌面的執行環境重跑 GDI 與完整回歸均通過，未跳過或刪除該測試。
- 原生 Media Foundation H.264 編碼／解碼迴圈，驗證非空畫面、尺寸與連線中解析度變更（640×480 → 800×600／編碼對齊 608）；不擷取實際桌面。另驗證接收端 GOP 佇列超載後，丟棄相依畫面並等待 IDR 恢復。
- 使用真實 TLS WebSocket 協調及兩個原生連線引擎：直連、強制 TURN 中繼、僅 TURN TLS 中繼均通過，包含 200 KB 控制訊息分段重組。額外 CA 同時用於協調及 TURN TLS，未關閉憑證／主機名稱驗證。
- ID 併發唯一性、bbolt 重開持久化、錯誤簽章、重複上線、工作階段路由隔離及中繼來源／目的地限制。
- DPAPI 身分與設定往返、無明文金鑰／密碼、損壞狀態拒絕；無人值守預設關閉及變更設定撤權。
- 合成桌面完整管線：未授權輸入拒絕、錯誤密碼、人工核准僅觀看、H.264 RTP 畫面、僅觀看禁止鍵鼠／傳檔、一般控制鍵盤指令。測試使用假的輸入裝置，不向目前桌面注入事件。
- 檔案整合使用測試暫存目錄，涵蓋內容比對、同名加序號不覆寫、取消清理、接收端上限與撤權；不寫入使用者桌面。
- `node --check web/assets/app.js`、9 項前端測試，以及修正搬移路徑後的旋轉 0／90／180／270／row pitch 原生測試通過。
- `go vet ./...` 仍為既有 9 處 Win32 `unsafe.Pointer` 警告（目前路徑為 `core/clipboard` 與 `core/input`），無新增警告；未停用檢查。
- `build.ps1` 成功建置三個單一 EXE；體積與 SHA-256 見根目錄 `BUILD-SIZES.txt`。APP 超過 8 MB 目標，未為達標刪除功能。PE 匯入檢查未發現額外 MinGW DLL，仍需要 Windows 系統的媒體／Direct3D／UCRT 元件。

### 尚待實機驗收

原生 APP 已能啟動，但 computer-use 截圖先後回報 `FrameArrived timed out`、`window capture timed out`，未能完成視窗視覺驗收。此限制不等同介面已檢查通過。

1. Windows 10／11 主頁與右上角設定入口、只開一個設定分頁、未儲存變更提示；切換／關閉分頁不影響連線。
2. 圖示與約 500 ms 中文提示、等待／錯誤／停用／選中狀態、鍵盤焦點、窄視窗、100／150／200% DPI。
3. 多螢幕編號、高亮、橫向捲動、旋轉、熱插拔；編號在同一次連線中穩定，切換同步至其他觀看者。
4. 兩台實體電腦的畫面、實際鍵鼠、Windows／Alt+Tab 等快捷鍵、多人接管、本機優先、雙向角色同時運作與失焦無卡鍵。
5. 實際文字／PNG 剪貼簿跨程式同步及多連線隔離；大檔、磁碟不足、實際桌面重新導向與網路中斷。
6. 真正跨 NAT／企業防火牆、網路切換、睡眠／鎖定恢復、Direct3D／解碼器裝置故障。
7. 雙機長時間壓力與重複連斷，觀察記憶體、GDI、USER、handle、執行緒；本次沒有把短整合測試視為長時間壓測。

合成本機測試不替代上述實機情境。首版不支援登入畫面、UAC 安全桌面、開機服務或真正 Ctrl+Alt+Del。

驗證環境：Windows 10 22H2（10.0.19045）、Go 1.25.6、MinGW-w64。2026-10-03。

## 2026-11-02 傳輸上限與滑鼠事件修正

- 被控端小控制台新增「每批傳輸上限」與獨立「套用並儲存」按鈕，預設 1 GiB，儲存於既有加密設定。主機以 atomic 值更新上限並通知瀏覽器；進行中的傳輸保留開始時的上限。
- 修正顯示元素的 mouseup 冒泡到 window 時重複傳送放開事件；只釋放由遠端畫面按下的按鍵，保留拖曳到畫面外的放開處理。
- 通過 `go test -race . ./auth ./input ./config ./gui`（gui 無自動測試），涵蓋上限數值驗證、超限串流中止與暫存檔清理、加密設定保存上限及原有授權／輸入測試。Go 快取改用暫存目錄以避開原快取權限限制。
- 通過 JavaScript 語法檢查與 9 項前端測試，新增超過 4 GiB 的前端上限判斷、即時更新上限不重建解碼器、Canvas／Video 雙擊事件順序、畫面外放開及失焦釋放。
- 正式建置 `NanoDesk.exe` 為 7,872,000 bytes，低於 8,000,000 bytes 上限。
- 依使用者要求，未啟動 GUI 或操作實機測試。控制台排版、按鈕套用／重啟保留、實際大於 1 GiB 的檔案傳輸與兩台電腦間雙擊開啟，留由使用者驗收；事件序列測試不等同端到端雙擊已確認修復。

## 自動化範圍

- `go test -race ./...`：授權限流、Token 到期／撤銷、角色與主控權、旁觀者斷線不釋放主控輸入、廣播／關閉競爭與 GOP 恢復。
- 真實 HTTP／WebSocket 整合：HTTP／WS 共用登入額度、Origin 限制、授權失效 close 1008；HTTPS 使用產品產生的憑證及明確信任池驗證 WSS，沒有停用憑證檢查。
- 上傳：並行同名不覆蓋、截斷、取消、失效 Token、目的地不可寫、僅觀看權限。使用測試暫存目錄，不寫入使用者桌面。
- 設定：DPAPI 往返、明文遷移、BOM、空白角色保存、損壞加密資料拒絕。
- 原生：DIB 範圍與方向、PNG 像素／容量上限、真實 Media Foundation 編碼與重複 Close、旋轉 0／90／180／270 的矩陣與 row pitch。
- `node --test tests/frontend.test.cjs`：6 項 VM 測試，涵蓋惡意暱稱 DOM 文字、主控者剪貼簿、Token 傳輸、逐檔上傳結果、SPS／解碼器恢复、畫面停滯與撤銷狀態。
- Windows 10 實際啟動 release 執行檔，以 Codex 內建 Chromium 瀏覽器 HTTP 僅觀看登入，畫面串流約 30 FPS，沒有瀏覽器警告／錯誤；原生介面控制項與網址選單已檢查。

## go vet 剩餘警告

`go vet ./...` 仍有 9 處 `possible misuse of unsafe.Pointer`，未隱藏或停用檢查：

| 位置 | 核對內容 |
| --- | --- |
| clipboard/clipboard.go:97 | GlobalLock 指標僅在鎖定期間存取；先檢查 GlobalSize 2 bytes 至 2 MiB，UTF-16 掃描有界 |
| clipboard/clipboard.go:134 | 原生配置大小由 UTF-16 長度計算，寫入使用相同上限的 slice |
| clipboard/clipboard.go:205、215 | PNG 預先驗證尺寸與像素數，再配置完整 DIB header／row pitch；slice 限制在配置範圍 |
| clipboard/clipboard.go:277 | GlobalSize 40 bytes 至 128 MiB，DIB parser 再驗證 header、像素格式及 row pitch／高度範圍 |
| clipboard/clipboard.go:364、369 | CF_HDROP 配置 header 加 UTF-16 陣列；寫入範圍與配置相符 |
| input/override.go:100、113 | Windows hook 回呼提供的 MSLLHOOKSTRUCT／KBDLLHOOKSTRUCT；僅在 nCode >= 0、lParam 非零時讀取，未保存指標 |

這些是外部 Win32 指標轉換，Go 靜態檢查無法證明有效性；上述檢查不等同形式化證明。Go race detector 也不涵蓋所有 C++／Windows 原生 API 的競爭。

## 待實機驗收

尚未完成 Windows 11、獨立 Chrome／Edge 在 HTTP／HTTPS 的完整矩陣，亦未做長時間、多名實際操作者或完整滲透測試。請依下列操作驗收，尤其是驅動與安全桌面情境：

1. 三角色登入、核准／逾期、改密碼踢除、5 次失敗後冷卻；檢查 HTTP 加密提示。
2. 兩名控制者與旁觀者同時連線，接管、按住鍵鼠後斷線、本機搶佔、租約到期，确认無卡鍵且旁觀者不能讀剪貼簿。
3. 切換剪貼簿開關與主控者；瀏覽器拒絕剪貼簿權限時確認操作提示。
4. 並行同名、取消、大檔超限、磁碟空間不足與桌面被重新導向；核對逐檔結果及暫存檔清理。
5. 人為降低網速、背景分頁、斷網後恢復、解碼器失敗；確認心跳正常時仍能偵測畫面停滯。
6. 多螢幕實際旋轉 90／270、熱插拔、鎖定／解除鎖定、DXGI 失效／GDI 回退。矩陣單元測試不等同實際驅動驗證。

第一階段未加入手機觸控、錄影、音訊、任意檔案瀏覽或真正 Ctrl+Alt+Del。

## 2026-10-03 資源洩漏與睡眠補查

目前工作電腦不是使用者的測試機。其電源設定與事件不能解釋測試機先前的故障，也未用於判定測試機的睡眠原因。

確認並修正：

- GDI Init 每次以 closure 呼叫 syscall.NewCallback，callback 在程序存活期間不會釋放，反覆失效重建會累積 callback 與保留的列舉資料，最終也可能耗盡 callback 名額。改用單一共用 callback、序列化列舉並清除暫存參照。
- GDI 重複 Init 會覆蓋舊 DC／DIB handle；改為先清理，並補上 CreateDIBSection／SelectObject 失敗的清理。
- DXGI Close 清除 Go 像素緩衝區與螢幕資料，避免舊擷取器被其他參照保留時仍占用畫面記憶體。
- 編碼器保存啟用物件，關閉時 ShutdownObject／Release；NEED_MORE_INPUT 分支也釋放可能傳回的 sample／events。
- 前端 drawImage 使用 finally 關閉 VideoFrame，避免例外路徑保留解碼資源。

通過：Go race 回歸測試、2,400 次 GDI 列舉（共用 callback）、30 輪雙重 Init／Close 的 GDI handle 不增長檢查、6 項前端回歸測試，以及編碼器單元測試。這些不是多小時洩漏實測，也不代表所有顯卡驅動都無洩漏。

產品不主動要求 Windows 睡眠，也未使用 SetThreadExecutionState 阻止 Windows 自動睡眠或關閉顯示器。只有觀看畫面時，系統仍可能依電源政策進入閒置。睡眠、顯示器關閉、鎖定、顯卡驅動重設与程式當機必須分別判斷；此次沒有修改系統電源設定或加入防睡眠政策。

### 在測試機取得證據

把 `tests/monitor-nanodesk.ps1` 複製到測試機，先正常啟動 NanoDesk，再執行：

```powershell
.\monitor-nanodesk.ps1 -Minutes 30 -OutputDirectory .\nanodesk-diagnostics
```

有多個 NanoDesk 時以 `-ProcessId 1234` 指定目標。此工具只觀測既有程序，不啟動擷取／編碼負載、不注入鍵鼠，也不修改電源設定。它每 5 秒記錄 private bytes、working set、handle、thread、GDI／USER objects，結束時另保存測試期間可取得的睡眠、喚醒、非正常關機、BugCheck 與顯卡重設事件。

請在問題發生時記下時間與是否仍能在本機操作。觀察 warm-up 後 private bytes／handle 是否跨多次連線及斷線持续升高；單次 working set 或 Go heap 升高不足以證明洩漏。事件缺失也不能排除睡眠或其他故障。

另有 `go run ./tests/soak -duration 30m -rebuild 10s` 的主動擷取／編碼壓力工具，僅適合可中斷工作的測試機。此次在目前非測試機執行 soak 的要求被自動核准審查拒絕，未執行；未產生任何長時間壓力測試結果。

參考：[Go NewCallback](https://github.com/golang/go/blob/master/src/syscall/syscall_windows.go)、[IMFActivate ShutdownObject](https://learn.microsoft.com/en-us/windows/win32/api/mfobjects/nf-mfobjects-imfactivate-shutdownobject)、[SetThreadExecutionState](https://learn.microsoft.com/en-us/windows/win32/api/winbase/nf-winbase-setthreadexecutionstate)。

## 2026-11-14 共用 UDP 埠池本機量測

執行環境為 Windows amd64、AMD Ryzen 5 5600、12 個邏輯處理器。每個案例維持 20 組 UDP 通道，以 Go benchmark 的 12 個並行工作者進行往返。每個案例量測 1 秒，重複 3 次，另有每工作者等待 100ms 的低負載案例。完整輸出保存在 [relay-benchmark.txt](tests/relay-benchmark.txt)。

重跑命令為 `go test ./core/relay -run '^$' -bench BenchmarkRelayPorts -benchtime 1s -count=3 -timeout 90s`。

下表為 1200-byte payload、無額外節流案例的中位數。吞吐量計入雙向應用資料，CPU 是客戶端與中繼所在整個測試程序占全部邏輯處理器的比例。

| UDP Port 數 | 雙向 payload MB/s | 平均 RTT ms | 測試程序 CPU % |
|---|---|---|---|
| 1 | 84.36 | 0.3412 | 34.32 |
| 2 | 116.41 | 0.2470 | 50.79 |
| 5 | 122.34 | 0.2345 | 52.97 |

所有案例的讀寫錯誤與中繼佇列丟包均為零。低負載案例的總吞吐量相近；低負載下的極短 RTT 和接近零的 CPU 數值受 Windows 計時解析度影響。

本機結果顯示，多 socket 能改善此工作負載的處理量，但 2 個增加到 5 個的收益較小。這項量測包含客戶端加密驗證、資料複製與 echo 處理，沒有經過實體網卡、NAT 或外網，也未證明整機 CPU 或實體頻寬已飽和。實體網卡滿載、不同線路容量與跨機延遲仍需測試。

已另通過 20 組並存 WebRTC 資料通道共用一個 Port、IPv4 與 IPv6 跨端點轉送、UDP／HTTPS TLS／混合中繼，以及傳檔與剪貼簿按需讀取跨越路徑改派的自動化驗證。GUI 畫面擷取回報 FrameArrived timed out，點擊回報 coordinate input geometry is unavailable，目前僅確認程序啟動與主控台可存取性，完整介面操作與雙機多網卡驗收仍待完成。

### 本機交付驗證與暫緩項目

2026-11-14 已通過 `TestTwentySharedPortMixedSessions`。二十組 App 工作階段及四十個中繼端同時保持在線，共用單一 UDP socket；逐組檢查模擬桌面的 H.264 視訊、模擬輸入計數、獨立聊天訊息、檔案內容與剪貼簿按需讀取。建立裝置分兩批，保留每來源每分鐘三十次註冊的正式限制。

本機另已驗證 STUN 來源權限、IPv4／IPv6 跨端點、容量滿載拒絕、預設模式在中繼滿載時繼續直連、UDP 不可達時選 TLS、UDP／TLS 混合連線、立即停用 TLS 端點後改派、設定儲存失敗復原與舊設定備份遷移。`core/relay` 的 race 檢查，以及伺服器新中繼／恢復整合流程的 race 檢查通過。

完整 `go test ./... -count=1 -timeout 240s` 中，App、原生元件、中繼、伺服器、Web transport 及其他套件通過。既有 `core/capture.TestGDIRepeatedInitReleasesHandles` 在此環境的 `CaptureFrame` 回報 `GDI BitBlt 失敗: The handle is invalid.`，全套命令因此以失敗結束；本次沒有更改或跳過該測試。

`go vet ./app/engine ./core/relay ./core/protocol ./server` 指出既有 Win32 回呼中的兩處 `possible misuse of unsafe.Pointer`，位於 `server/gui_theme_windows.go` 與 `server/gui_windows.go`。這兩處原生訊息指標轉換仍需人工檢視，未把 vet 宣告為全綠。

GUI 可啟動並讀取主控台的可存取性樹。啟用視窗後再試，畫面擷取仍回報 `window capture timed out`，先前點擊也回報 `coordinate input geometry is unavailable`，因此設定頁的實際操作及視覺驗收尚未完成。

使用者已指示暫緩第二台 Windows、實體多網卡與跨 NAT 驗收，這些項目記為暫緩。實體頻寬滿載測試也尚無結果。交付執行檔已重新建置，大小與 SHA256 見 [BUILD-SIZES.txt](BUILD-SIZES.txt)。

### 2026-11-17 串流修正候選版

已實作單一 deadline timer、來源時間 RTP 時鐘、工作階段獨立 MF 解碼 worker、有界快照／WM_APP 通知、即時有界組幀器與 epoch IDR 恢復。來源沿用緩衝有獨立狀態提示。完整變更、對照與未驗收限制見 [STREAM-FIX-RESULTS.md](STREAM-FIX-RESULTS.md)。

修改元件 `go test -race ./app/engine ./core/desktop ./app/native` 通過。原生視窗停止 Poll 兩秒仍解碼 61 幀，恢復後提交最新快照約 0.538 ms，快照池三張；最小化／還原、縮放、五幀集中交付、兩工作階段、解析度切換與世代隔離通過。RTP 回繞、STAP-A、FU-A 大 IDR、遺失／無後續封包到期、IDR 重複本地丟棄與 250/500ms 請求間隔測試通過。34ms 預算的控制時間測試與實際 producer 測試不再出現 66ms ticker 量化，保留頻寬與極端雜訊回歸。

完整 `go test -race ./... -count=1 -timeout 180s` 的其餘套件通過，仍因既有 GDI `BitBlt invalid handle` 測試失敗而退出非零；未跳過或放寬。`go vet ./...` 仍有既有 input、clipboard、server unsafe.Pointer 警告。紀錄在 `nanodesk-diagnostics/fix-full-final.log` 與 `fix-vet.log`。

App、Web 候選版已獨立建置，保留正式 EXE；App 約 11.85MB、Web 約 7.97MB。另提供候選 ZIP 與自動設定診斷輸出目錄的 Start-Candidate.cmd。1920x1080 實際遠端效能、純 TLS、故障網路一秒恢復與十五分鐘長測尚待使用者準備完成，不宣稱遠端已達 28FPS 或全部驗收完成。

### 2026-11-18 修正候選版遠端驗收

已完成觀看端 UDP、觀看端 TLS、共同 180 秒雙觀看者，以及兩端設定僅 TLS 後的完整 900 秒長測，均為原生視窗只觀看。詳見 [STREAM-FIX-REMOTE-RESULTS.md](STREAM-FIX-REMOTE-RESULTS.md)。

UDP 與雙觀看者約 23.3FPS，沒有超過 500ms 的新畫面間隔。觀看端 TLS 三分鐘有三次大影格傳輸／預算事件，最大新畫面間隔約 0.833 秒；已以來源毫秒與 RTP timestamp 固定偏移匹配主機／觀看端事件，未直接相減兩端時鐘。

兩端設定 TLS 的十五分鐘窗口成功解碼與新畫面提交各 20687 幀、22.986FPS、新畫面 P95 56.938ms，11 次超過 500ms、最大 1.312 秒，零解碼錯誤。完整程序 private bytes 約 167.23–173.90MiB，未見持續上升。**未達 28FPS／P95 50ms／沒有 500ms 停頓驗收**；診斷工具 PASS 不能代替本計畫驗收。主機新設定截圖已取得，後段實際主機路徑與 IDR 接受仍待完整主機 JSONL；Relay 服務端計數缺少。

主機檔的 DXGI AcquireNextFrame P50 19.044ms、P95 35.496ms，Capture P50 26.010ms，Encode P50 8.146ms；deadline 額外遲到 P95 僅 0.726ms。剩餘穩態 FPS 限制已定位至擷取等待，來源真實 Present 節奏仍需新診斷，未宣稱硬體故障。

另建置候選 v2：新恢復 epoch 立即清除單一 session 待解碼佇列，拒絕晚到舊 epoch，並增加 DXGI Present／累積更新／GPU讀回分段診斷。v2 的 Engine、Native、Desktop race 回歸及 GUI blocked／五幀 burst／世代／epoch／解析度測試通過；原生 UI 全域生命週期測試使用子程序隔離，避免 OLE apartment 污染後續 MTA 編碼器測試。focused vet 與 diff check 通過。Capture 測試仍重現既有 GDI invalid handle，未跳過／放寬。v2 尚未部署到遠端，上述遠端成績屬原候選版。

### 2026-11-18 完整長測主機配對與補正

更新後 `remote-host/stream-10544-3026905614.jsonl` 已完整涵蓋長測。配對全部 21376 個接收樣本，主機 929 筆 route 事件全為 TLS，確認雙端實際 TLS。每次停頓的主機／觀看端時間線及兩張未恢復 IDR 的封包集合見 [STREAM-FIX-REMOTE-RESULTS.md](STREAM-FIX-REMOTE-RESULTS.md)。

前四次約 0.81–0.85 秒停頓伴隨主機 TLS Write 約 0.38–0.58 秒阻塞與三格主機傳送佇列溢位。相鄰 RTP 寫入完成間隔小，不能排除完整 Write 呼叫本身阻塞；分析器已加對應回歸與零耗時事件統計檢查。

另確認影格 27757 是新 IDR，與 queue_overflow 同時被舊邏輯丟掉。v2 已改為清除舊 GOP 後保留當前可用的新 IDR，不再為它多請求一張；容量、頻寬與權限保留。新增滿佇列新 IDR 回歸，Desktop、Relay、Engine、Native race 測試通過。另加 SwitchConn 接收／佇列等待／丟棄診斷，以及完整新 IDR 淘汰舊幀時的明確組幀丟棄事件。

使用者補充測試機 USB 網卡較慢且不穩定；目前沒有已確認可用的穩定連線供對照。網路因素與編碼／擷取因素分開保留，未直接宣稱 USB 網卡是唯一原因，未自行修改網路、驅動或電源設定。v2 已重新建置獨立 App／Web EXE 與 App ZIP，正式版和已測候選保留；v2 尚待遠端驗收。

### v0.12.5 預發行建置驗證

2026-11-18 三個 release EXE 由目前修正源碼重新建置，雜湊與位元組數更新至 BUILD-SIZES.txt；先前正式 EXE 保留於本機忽略的備份目錄。

`go test -race ./... -count=1 -timeout 180s` 已完成：除既有 GDI `TestGDIRepeatedInitReleasesHandles` 的 BitBlt invalid handle 外，其餘套件（含 Server／Web transport）通過；未跳過／放寬此測試。七項 Python 診斷分析測試、JavaScript syntax check 與九項前端測試通過。整體 vet 仍回報既有 input／clipboard／server Win32 unsafe.Pointer 警告，修改元件的 focused vet 通過。原生 GUI／MF 與新增主機 IDR 保留回歸的結果見前述紀錄。

本版為 Beta Preview；發行包含長測後新增的 IDR 保留、epoch 邊界與擷取／Relay 診斷。先前遠端約 23FPS 與 TLS 停頓結果保留，尚未替本版重新宣告遠端驗收通過。發行說明見 RELEASE-NOTES-v0.12.5.md。
