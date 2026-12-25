# 數位簽章與核心簽章政策審查（SIGNATURE AUDIT）

- **驗證工具**：Windows SDK `signtool.exe` (`10.0.26100.0\x64\signtool.exe`) 與 PowerShell `Get-AuthenticodeSignature`
- **驗證命令**：`signtool verify /kp /v` 與 `signtool verify /kp /v /c <file.cat> <file.sys|file.inf>`
- **完整輸出存檔**：
  - [vbox-7.2.24-signature-and-dumpbin.txt](file:///d:/KVM/research/usb_redirect/evidence/vbox-7.2.24-signature-and-dumpbin.txt)
  - [vbox-7.2.24-cat-verify.txt](file:///d:/KVM/research/usb_redirect/evidence/vbox-7.2.24-cat-verify.txt)
  - [usbip-win2-0.9.8.1-signature-and-dumpbin.txt](file:///d:/KVM/research/usb_redirect/evidence/usbip-win2-0.9.8.1-signature-and-dumpbin.txt)

---

## 一、VirtualBox 7.2.24 (r175303) 簽章驗證結果

### 1. 目錄簽章（CAT）與檔案對應驗證（`/kp /v /c`）
| 檔案 | CAT 對應驗證 (`/kp /c`) | 簽署者 (Signer) | 憑證發行者 (Issuer) | 憑證指紋 (Thumbprint) | 時間戳記 (UTC+8) |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `VBoxUSB.cat` | **PASS** | `Microsoft Windows Hardware Compatibility Publisher` | `Microsoft Windows Third Party Component CA 2014` | `6022340C9F4CB00307DF8DB036D392ADAC766212` | `2026-12-15 05:19:29` |
| `VBoxUSB.sys` | **PASS** (via `VBoxUSB.cat`) | (目錄內簽署同上) | (同上) | (同上) | (同上) |
| `VBoxUSB.inf` | **PASS** (via `VBoxUSB.cat`) | (目錄內簽署同上) | (同上) | (同上) | (同上) |
| `VBoxUSBMon.cat` | **PASS** | `Microsoft Windows Hardware Compatibility Publisher` | `Microsoft Windows Third Party Component CA 2014` | `6022340C9F4CB00307DF8DB036D392ADAC766212` | `2026-12-15 05:19:30` |
| `VBoxUSBMon.sys` | **PASS** (via `VBoxUSBMon.cat`) | (目錄內簽署同上) | (同上) | (同上) | (同上) |
| `VBoxUSBMon.inf` | **PASS** (via `VBoxUSBMon.cat`) | (目錄內簽署同上) | (同上) | (同上) | (同上) |

- **CAT 信任鏈**：`Microsoft Root Certificate Authority 2010` → `Microsoft Windows Third Party Component CA 2014` → `Microsoft Windows Hardware Compatibility Publisher`（含 Microsoft Time-Stamp Service 時間戳記）。
- **SYS 內嵌 Authenticode 簽章**：`VBoxUSB.sys` 與 `VBoxUSBMon.sys` 另內嵌有 `Oracle America, Inc.` 簽章（發行者 `DigiCert Trusted G4 Code Signing RSA4096 SHA384 2021 CA1`，指紋 `2B1BD188256EB612578949A943DE0DDC52D1DF79`，時間戳記 `2026-12-15 03:35:24`）。單獨對 `.sys` 執行 `signtool verify /kp` 會因該內嵌簽章非微軟根憑證而報錯，此為正常現象，核心驅動裝載係以 `.cat` 內含的 Microsoft WHCP 簽章為準。

---

## 二、usbip-win2 v.0.9.8.1 簽章驗證結果

### 1. 目錄簽章（CAT）與檔案對應驗證（`/kp /v /c`）
| 檔案 | CAT 對應驗證 (`/kp /c`) | 簽署者 (Signer) | 憑證發行者 (Issuer) | 憑證指紋 (Thumbprint) | 時間戳記 (UTC+8) |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `usbip2_ude.cat` | **PASS** | `Microsoft Windows Hardware Compatibility Publisher` | `Microsoft Windows Third Party Component CA 2012` | `32B4E7CE92A59C722B8BDF7AE3E66520CFB9DE21` | `2026-09-26 21:09:38` |
| `usbip2_ude.sys` | **PASS** (via `usbip2_ude.cat`) | (目錄內簽署同上) | (同上) | (同上) | (同上) |
| `usbip2_ude.inf` | **PASS** (via `usbip2_ude.cat`) | (目錄內簽署同上) | (同上) | (同上) | (同上) |
| `usbip2_filter.cat` | **PASS** | `Microsoft Windows Hardware Compatibility Publisher` | `Microsoft Windows Third Party Component CA 2012` | `32B4E7CE92A59C722B8BDF7AE3E66520CFB9DE21` | `2026-09-26 21:09:37` |
| `usbip2_filter.sys` | **PASS** (via `usbip2_filter.cat`) | (目錄內簽署同上) | (同上) | (同上) | (同上) |
| `usbip2_filter.inf` | **PASS** (via `usbip2_filter.cat`) | (目錄內簽署同上) | (同上) | (同上) | (同上) |

- **CAT 信任鏈**：`Microsoft Root Certificate Authority 2010` → `Microsoft Windows Third Party Component CA 2012` → `Microsoft Windows Hardware Compatibility Publisher`（含 Microsoft Time-Stamp Service 時間戳記）。
- **重要技術備註（SYS 內嵌測試憑證）**：`usbip2_ude.sys` 與 `usbip2_filter.sys` 檔案本身之 PE Authenticode 簽章仍保留建置時期的測試憑證（`WDKTestCert vadim,134005124067433767`，無時間戳記）。但透過微軟 Partner Center Attestation/WHLK 簽署後，其 `.cat` 目錄檔已由 `Microsoft Windows Hardware Compatibility Publisher` 簽署且含有效時間戳記；`Get-AuthenticodeSignature` 對這兩顆 `.sys` 回傳 `Status: Valid`（因系統透過 `.cat` 目錄驗證通過），且 `signtool verify /kp /v /c <cat> <sys>` 亦完全通過。
- **安裝注意事項**：正式環境安裝必須透過帶 `.cat` 的 INF 驅動套件安裝流程（`pnputil /add-driver` 或 `SetupDi` / `DiInstallDriver`），使 Windows Driver Store 註冊 `.cat` 目錄憑證，**不可**僅複製 `.sys` 建立服務（否則會因 PE 內嵌測試簽章而無法在 Secure Boot 環境載入）。

## 三、簽章驗證與實機 HVCI 相容性分項結論

| 檢查項目 | 狀態 | 說明 |
| :--- | :--- | :--- |
| 靜態數位簽章與 CAT 驗證 | **PASS** | 兩組共 12 個檔案皆通過 `signtool verify /kp /v /c` 及 `Get-AuthenticodeSignature`，具備有效 Microsoft WHCP 目錄簽章與時間戳記，無須開啟 `TESTSIGNING` |
| 實機 HVCI（記憶體完整性）相容性 | **UNVERIFIED** | 依 P0 規範未載入核心驅動。`VBoxUSBMon.sys` 涉及 USB Hub Dispatch Hook，`usbip2_ude.sys` 涉 WSK 與 UDE 呼叫，實機啟用 Secure Boot + HVCI 下的載入與執行穩定性須於 P1b 實測驗證 |
