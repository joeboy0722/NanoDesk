## ⚠️ 重要聲明與免責條款 (Disclaimer)
*當您下載並使用本專案之任何編譯成品（包含但不限於 NanoDesk 相關執行檔）時，即代表您已閱讀並完全同意以下條款：*

1. **授權模式**：本專案採用 MIT License 開源授權。
2. **按現狀提供 (AS IS)**：本軟體由作者基於個人技術分享免費提供，*不提供任何形式的明示或暗示保證*。
3. **作者完全免責**：本軟體涉及遠端桌面與系統操控相關操作。在任何情況下，對於因使用或無法使用本軟體而產生的任何直接、間接、附帶、特別或衍生性損害（包括但不限於連線中斷、連線失敗、資訊安全漏洞、營業損失、資料遺失或業務中斷），*原作者均不承擔任何法律與損害賠償責任*。使用者須自行承擔所有操作、網路安全與資安風險。

## 🚨 重大資安公告
> **因重大資安隱患，過去所有舊版 Release 已全面刪除不再提供。**
> 請所有使用者務必立即停止使用舊版（v0.16.0 及更早版本），並全面升級至 **v0.16.1**（控制端、被控端與自建伺服器建議一併更新）。

## 💡 執行與安全提示
- **Windows SmartScreen 提示**：任何剛開源、尚未購買微軟數位憑證簽名的全新 `.exe`，其他使用者的 Windows SmartScreen 第一次執行時通常會跳出「Windows 已保護您的電腦」提示，使用者只需點擊 **「其他資訊」➔「仍要執行」** 即可正常使用。

## 更新內容

1. **端對端金鑰交換雙向 Ed25519 簽章與 TOFU 公鑰釘選（防中間人攻擊）**：
   - `ndlink` X25519 金鑰交換強制以雙方 Ed25519 身分私鑰簽章，並將 `SessionID` 與雙方暫時公鑰納入簽章範圍，驗簽失敗立即中止連線，徹底防範惡意信令／中繼發動中間人攻擊（MITM）。
   - 控制端歷史紀錄新增目標主機 Ed25519 公鑰釘選（TOFU）；若偵測到同一 ID 的對端公鑰變更，立即阻擋連線、自動移除該電腦舊有歷史紀錄與已儲存密碼，並彈出安全警告提示。
2. **防範未授權阻斷服務（DoS / OOM）強化**：
   - `ndlink` 重放保護改為「先驗證 AES-256-GCM 標籤通過後才更新滑動視窗」，杜絕外部偽造高序號 UDP 封包癱瘓連線。
   - `DataChannel` 增設單一訊息組裝上限（64 KiB）與待交付佇列上限（256 筆 / 8 MiB），超限即自動中斷連線；被控端在未通過授權前全面拒收分段控制封包與自動化通道封包。
3. **Web 獨立版安全強化**：
   - 預設啟用記憶體自簽 HTTPS 加密傳輸（`-https` 預設改為 `true`）；若手動關閉 HTTPS 會於終端顯示明文風險警告。
   - 預設隨機密碼升級為 10 碼高強度英數組合（排除 `0/O/1/I` 等易混淆字元）。
   - Session Token 強制綁定簽發來源 IP（防跨 IP 盜用），並針對 HTTP 與 WebSocket 登入新增全域防爆破限流。
4. **未授權前網路隱私保護與信令准入控制**：
   - 信令伺服器不再於連線建立前向控制端揭露被控端公網 IP；經中繼連線時，被控端亦延遲至授權成功後才經已加密通道補送內網直連候選位址並升級 P2P。
   - 新增選配 `AccessKey`（HMAC-SHA256）信令伺服器准入驗證，支援於伺服器匯出 APP 時自動內嵌，防止未授權節點註冊。

## 更新方式與相容性

- **控制端及被控端 APP 必須同步更新至 v0.16.1**：本版 `ndlink` 金鑰交換強制要求 Ed25519 雙向簽章（防降級攻擊），未帶簽章的舊版 APP（v0.16.0 及更早版本）將無法與 v0.16.1 建立連線。
- **建議一併更新 `NanoDesk-Server.exe` 與 `NanoDesk-Web.exe` 至 v0.16.1**：新版伺服器提供隱藏被控端公網 IP 與 `AccessKey` 准入控制；新版 Web 端預設啟用 HTTPS 並包含 Token IP 綁定與全域防爆破保護。
- 先從系統匣右鍵「離開」舊版，再開啟新版 **NanoDesk-App.exe**。原有身分、連線紀錄與設定沿用，MCP 仍為預設關閉。
- 曾安裝鎖定畫面支援服務者，請在新版 APP 按「設定 → 一般 → 安裝／更新服務」，讓受保護的服務副本與新版 APP 雜湊一致。

## 下載

- **NanoDesk-App.exe** — Windows 原生遠端桌面（v0.16.1，8,940,032 bytes），控制端與被控端共用，包含簽章防禦、TOFU 公鑰釘選、音訊串流、游標同步、MCP、持續 Shell 與共用續傳，也是伺服器匯出的原始範本。
- **NanoDesk-Server.exe** — 自架固定 ID、連線協調及中繼服務（8,304,640 bytes）。
- **NanoDesk-Web.exe** — 獨立 Web 版（7,962,624 bytes，預設啟用 HTTPS，維持小於 8,000,000 bytes）。
- **LICENSE** — MIT 授權條款。

## 驗證狀態與已知限制

- **資安專項與核心測試**：`app/ndlink`、`app/engine`、`core/auth`、`core/desktop`、`core/identity`、`core/appprofile`、`web/transport` 及 `server` 資安單元測試全數通過。
- **體積狀態**：`NanoDesk-App.exe` 為 **8,940,032 bytes**（約 8.53 MiB）；`NanoDesk-Web.exe` 為 **7,962,624 bytes**，維持小於 8,000,000 bytes。
- 既有需要互動桌面／管理員權限之測試限制（如 `core/capture` `TestGDIRepeatedInitReleasesHandles` 與 `APP` manifest 提升權限）及先前 `server` 舊版整合測試相容性項目沿用既有紀錄。

- [使用方式](https://github.com/joeboy0722/NanoDesk/blob/v0.16.1/README.md)
- [App 使用手冊](https://github.com/joeboy0722/NanoDesk/blob/v0.16.1/app/README.md)
- [MCP 操作說明與工具](https://github.com/joeboy0722/NanoDesk/blob/v0.16.1/MCP.md)
- [伺服器使用手冊](https://github.com/joeboy0722/NanoDesk/blob/v0.16.1/server/README.md)
- [驗證紀錄](https://github.com/joeboy0722/NanoDesk/blob/v0.16.1/TESTING.md)
- [建置體積與 SHA-256](https://github.com/joeboy0722/NanoDesk/blob/v0.16.1/BUILD-SIZES.txt)
- [MIT LICENSE](https://github.com/joeboy0722/NanoDesk/blob/v0.16.1/LICENSE)
