# NanoDesk USB Redirect P0 研究總覽

本目錄存放 NanoDesk 雙向 USB 裝置重導向功能的 P0 階段研究、官方套件驗證、授權審查、相依性與介面分析及 P1 實機驗證規劃。

> [!IMPORTANT]
> 本次 P0 階段**未安裝、卸載或啟動任何核心驅動**，**未修改 Windows 安全設定**，亦**未修改任何 NanoDesk 正式程式碼**。

## 驗收項目總表

| 驗收項目 | 狀態 | 摘要說明 | 詳細文件 |
| :--- | :--- | :--- | :--- |
| 官方來源與雜湊驗證 | **PASS** | VirtualBox 7.2.24 (r175303) 與 usbip-win2 v.0.9.8.1 安裝檔及原始碼均來自官方發布通道，SHA-256 與官方發布摘要完全相符 | [SOURCE_PROVENANCE.md](file:///d:/KVM/research/usb_redirect/SOURCE_PROVENANCE.md) |
| 核心驅動靜態數位簽章驗證 | **PASS** | 兩組共 12 個檔案（SYS/INF/CAT）均通過 `signtool verify /kp /c` 與 `Get-AuthenticodeSignature` 驗證，CAT 具 `Microsoft Windows Hardware Compatibility Publisher` 正式簽章 | [SIGNATURE_AUDIT.md](file:///d:/KVM/research/usb_redirect/SIGNATURE_AUDIT.md) |
| 實機 HVCI 與核心載入相容性 | **UNVERIFIED** | 靜態簽章通過不等於實機 HVCI 載入通過；須於 P1b 在開啟 Secure Boot + HVCI 環境實測 | [SIGNATURE_AUDIT.md](file:///d:/KVM/research/usb_redirect/SIGNATURE_AUDIT.md) |
| 完整授權審查 | **CONDITIONAL** | VirtualBox 靜態檢查之 `VBoxUSB*` 與 `RuntimeR0Drv` Win64 來源具明確 `CDDL-1.0`，惟未執行完整 `kBuild` 建置展開，正式發布前須複核；usbip-win2 全數為 `BSD-2-Clause` | [LICENSE_AUDIT.md](file:///d:/KVM/research/usb_redirect/LICENSE_AUDIT.md) |
| 靜態相依性審查 | **PASS** | 兩組驅動皆僅相依 Windows 原生核心模組（`ntoskrnl.exe`、`USBD.SYS`、`WDFLDR.SYS`、`NETIO.SYS`、`WppRecorder.sys`），無 VirtualBox 或 `.NET`/使用者態 DLL 相依 | [DEPENDENCY_AUDIT.md](file:///d:/KVM/research/usb_redirect/DEPENDENCY_AUDIT.md) |
| 獨立運作實機驗證 | **UNVERIFIED** | 依 P0 規範未在主機安裝或載入驅動，實機無 VirtualBox/usbipd-win 環境獨立運作需於 P1 實機驗證 | [TEST_PLAN.md](file:///d:/KVM/research/usb_redirect/TEST_PLAN.md) |
| Go 獨立實作與架構可行性 | **CONDITIONAL** | `usbip2_ude.sys` 內建 WSK TCP Client，NanoDesk 須於接收端建立本機 `127.0.0.1` USB/IP Proxy 供驅動連線，即可完全由 Go 掌控網路傳輸且不改驅動 | [ARCHITECTURE.md](file:///d:/KVM/research/usb_redirect/ARCHITECTURE.md) |

## 目錄結構

- [PROGRESS.md](file:///d:/KVM/research/usb_redirect/PROGRESS.md) — P0 研究進度與檢查紀錄
- [ARCHITECTURE.md](file:///d:/KVM/research/usb_redirect/ARCHITECTURE.md) — 雙向重導向架構與 Go 本機代理橋接設計
- [LICENSE_AUDIT.md](file:///d:/KVM/research/usb_redirect/LICENSE_AUDIT.md) — CDDL-1.0 與 BSD-2-Clause 完整授權審查與義務清單
- [SOURCE_PROVENANCE.md](file:///d:/KVM/research/usb_redirect/SOURCE_PROVENANCE.md) — 官方來源、下載網址、版本與雜湊驗證
- [SIGNATURE_AUDIT.md](file:///d:/KVM/research/usb_redirect/SIGNATURE_AUDIT.md) — 數位簽章、憑證鏈、時間戳記與安全政策分析
- [DEPENDENCY_AUDIT.md](file:///d:/KVM/research/usb_redirect/DEPENDENCY_AUDIT.md) — `dumpbin /IMPORTS` 靜態相依性與執行期系統需求
- [DRIVER_INTERFACE.md](file:///d:/KVM/research/usb_redirect/DRIVER_INTERFACE.md) — IOCTL 介面、資料結構與裝置接管/虛擬化流程
- [TEST_PLAN.md](file:///d:/KVM/research/usb_redirect/TEST_PLAN.md) — P1 最小實機驗證方案與安全回滾計畫
- [manifest.json](file:///d:/KVM/research/usb_redirect/manifest.json) — 驅動版本、雜湊與驗證狀態清單
- `evidence/` — `signtool`、`dumpbin`、官方 `SHA256SUMS`、GitHub Release JSON 與 FAQ 原始證據
- `drivers/capture/` — 解包後未修改之 VirtualBox 7.2.24 Capture 驅動（6 檔，已排除於 Git）
- `drivers/emulation/` — 解包後未修改之 usbip-win2 v.0.9.8.1 Emulation 驅動（6 檔，已排除於 Git）
- `downloads/` 與 `tools/` — 官方原始安裝包、原始碼及可攜式 `innounp-2` 工具（已排除於 Git）
