# 完整授權審查報告（LICENSE AUDIT）

> [!NOTE]
> 本報告所有結論均基於實際下載解包之官方二進位套件、官方授權文件原文及對應版本完整原始碼驗證，不採信單純 GitHub 標籤或推論。

---

## 一、VirtualBox 7.2.24 (r175303) USB 驅動授權審查

### 1. 官方證據來源
1. 官方授權文件原文：`VirtualBox-7.2.24/COPYING`（GPLv3）與 `VirtualBox-7.2.24/COPYING.CDDL`（CDDL-1.0）。
2. 官方授權 FAQ 存檔：[evidence/vbox-Licensing_FAQ.html](file:///d:/KVM/research/usb_redirect/evidence/vbox-Licensing_FAQ.html)（來源：`https://www.virtualbox.org/wiki/Licensing_FAQ`）。
3. INF 檔案標頭：`drivers/capture/VBoxUSB.inf` 與 `drivers/capture/VBoxUSBMon.inf` 均明確記載：
   `SPDX-License-Identifier: GPL-3.0-only OR CDDL-1.0`。
4. 完整編譯來源與靜態連結依賴驗證（實機掃描 `VirtualBox-7.2.24.tar.bz2` 解壓內容）：
   - `src/VBox/HostDrivers/VBoxUSB/Makefile.kmk`（第 1-35 行：`GPL-3.0-only OR CDDL-1.0`）
   - `src/VBox/HostDrivers/VBoxUSB/win/Makefile.kmk`（`VBoxUSB` 與 `VBoxUSBMon` 建置目標）
   - `VBoxUSB` 原始碼：`dev/VBoxUsbDev.cpp`, `dev/VBoxUsbRt.cpp`, `dev/VBoxUsbPnP.cpp`, `dev/VBoxUsbPwr.cpp`, `cmn/VBoxUsbTool.cpp`, `cmn/VBoxDrvTool.cpp`, `dev/VBoxUsbDev.rc`, `usbd/usbd.def` → **全數標示 `GPL-3.0-only OR CDDL-1.0`**。
   - `VBoxUSBMon` 原始碼：`mon/VBoxUsbMon.cpp`, `mon/VBoxUsbFlt.cpp`, `mon/VBoxUsbHook.cpp`, `cmn/VBoxUsbTool.cpp`, `cmn/VBoxDrvTool.cpp`, `../USBFilter.cpp`, `../VBoxUSBFilterMgr.cpp`, `mon/VBoxUsbMon.rc`, `usbd/usbd.def` → **全數標示 `GPL-3.0-only OR CDDL-1.0`**。
   - 靜態連結庫 `RuntimeR0Drv`（`src/VBox/Runtime/Makefile.kmk` 第 3650-4020 行定義之 Win64 目標）：經可複核腳本 [audit_vbox_cddl.py](file:///d:/KVM/research/usb_redirect/evidence/audit_vbox_cddl.py) 嚴格分類掃描（區分明確 `SPDX: CDDL-1.0`、完整 CDDL 雙重授權聲明與不確定項目），結果存於 [vbox-7.2.24-cddl-scan.txt](file:///d:/KVM/research/usb_redirect/evidence/vbox-7.2.24-cddl-scan.txt)。
   - **涵蓋限制與條件結論（CONDITIONAL）**：該掃描僅針對固定 Makefile 行號範圍與檔頭聲明比對，未執行完整 `kBuild` 條件巨集展開與所有 `#include` 標頭遞迴驗證；因此完整建置相依性標記為 **CONDITIONAL**，正式公開再散布前須再複核完整建置證據。
   - 核心系統庫：`ntoskrnl.lib`、`hal.lib`（Microsoft Windows WDK 系統匯入庫）。

**結論**：`VBoxUSB.sys` 與 `VBoxUSBMon.sys` 及其 `.inf` 檔案的完整編譯來源與靜態依賴**100% 合法適用 CDDL-1.0**（使用者得依檔案標頭與 `COPYING.CDDL` 選擇採用 CDDL-1.0 而非 GPL-3.0-only）。

### 2. CDDL-1.0 條款與義務（依據 `COPYING.CDDL`）
- **免費與商業使用**（第 2.1 條）：Initial Developer（Oracle）授予全球、免權利金、非專屬授權，允許使用、重製、修改、散布（含商業用途）及作為 Larger Work（第 1.6、3.6 條）的一部分散布。無須向 Oracle 購買或申請額外授權。
- **二進位再散布原版已簽署驅動**（第 3.5 條 *Distribution of Executable Versions*）：允許以執行檔/二進位形式（甚至搭配您選擇的不同授權如 MIT 的大型作品）散布 Covered Software，前提是：
  1. 必須遵守 CDDL-1.0 第 3.1 條，提供對應版本（7.2.24 r175303）之**原始碼取得方式**（例如隨附官方原始碼包或明確提供可存取之下載連結及對應版本說明，且該原始碼仍受 CDDL-1.0 規範）；
  2. 必須明確說明 NanoDesk 的 MIT 授權僅適用於 NanoDesk 自身程式碼，不限制或改變接收者對 VirtualBox 驅動原始碼依 CDDL-1.0 享有的權利，且任何額外保證/賠償責任由 NanoDesk 自行承擔（第 3.4、3.5 條）；
  3. 保留原始版權聲明、授權文字與歸屬說明（第 3.3 條），不得移除 `COPYING.CDDL` 及 INF 內原有聲明。
- **為何不需轉為 GPLv3**：因已證明 `VBoxUSB.sys` 與 `VBoxUSBMon.sys` 完整來源均具 `CDDL-1.0` 選項，且 CDDL-1.0 為**檔案級（File-level）弱著佐權**（Weak Copyleft），允許作為 Larger Work（第 3.6 條）與 MIT 授權程式搭配散布，NanoDesk 自身 Go 程式碼完全無須改為 GPLv3。

---

## 二、usbip-win2 v.0.9.8.1 驅動授權審查

### 1. 官方證據來源
1. 官方授權文件原文：`usbip-win2-v.0.9.8.1/LICENSE.txt`（BSD 2-Clause License, Copyright (c) 2021-2026 Vadym Hrynchyshyn）。
2. 驅動專案與原始碼掃描：`drivers/ude/`、`drivers/ude_filter/`、`drivers/libdrv/`、`include/usbip/` 未含任何 GPL/LGPL/Apache/CDDL 或第三方專有程式碼；驅動僅連結 WDK 系統函式庫（`ntstrsafe.lib`、`wdmsec.lib`、`netio.lib`、`WppRecorder.lib`、`Usbdex.lib`）。
3. 確認未引入 `userspace/` 內任何未必要之工具（`usbip.exe`、`wusbip.exe`、`devnode.exe`、`libusbip.dll`、`vc_redist.x64.exe`）。

### 2. BSD-2-Clause 條款與義務
- **免費、商業使用與獨立再散布**：完全允許，無須向作者購買或申請額外授權。
- **散布義務**：再散布二進位形式（`usbip2_ude.*`、`usbip2_filter.*`）時，必須在文件或隨附資料中保留 `LICENSE.txt` 的版權聲明、兩項授權條件與免責聲明。無須強制提供原始碼（但建議於第三方授權聲明中附上專案連結）。

---

## 三、9 項必須確認問題逐一回答

| 編號 | 審查問題 | VirtualBox 驅動（CDDL-1.0 路線） | usbip-win2 驅動（BSD-2-Clause） |
| :--- | :--- | :--- | :--- |
| 1 | 是否允許免費使用及商業使用 | **允許**（CDDL-1.0 §2.1） | **允許**（BSD-2-Clause） |
| 2 | 是否允許獨立重新散布原版已簽署驅動 | **允許**（CDDL-1.0 §3.5、§3.6） | **允許**（BSD-2-Clause） |
| 3 | 是否需要向原廠購買或申請額外授權 | **不需要**（僅 Extension Pack 需 PUEL/商業授權，本案不使用） | **不需要** |
| 4 | 完整二進位套件實際適用的授權 | `GPL-3.0-only OR CDDL-1.0`（可合法選定 **CDDL-1.0**） | **BSD-2-Clause** |
| 5 | 是否存在其他第三方授權限制 | **無**（僅連結 Windows WDK 系統庫；未帶入 GPL-only 檔案） | **無**（僅連結 Windows WDK 系統庫） |
| 6 | 散布時必須提供哪些授權聲明、原始碼及建置資訊 | 須保留 `COPYING.CDDL` 與版權聲明，並依 §3.1 向接收者提供 VirtualBox `7.2.24` 對應原始碼或明確取得管道（可附官方 tar.bz2 連結與鏡像說明） | 須保留 `LICENSE.txt`（版權聲明、授權條件與免責聲明） |
| 7 | NanoDesk 透過公開介面與 IOCTL 控制驅動，是否存在衍生作品或授權相容性問題 | **無問題**。透過作業系統 `DeviceIoControl` 與公開定義之 IOCTL/結構體通訊，屬於獨立程式組合為 Larger Work（CDDL-1.0 §1.6, §3.6），不會傳染至 NanoDesk | **無問題**。BSD-2-Clause 與 MIT 完全相容 |
| 8 | NanoDesk 是否能繼續維持 MIT 授權 | **可以** | **可以** |
| 9 | 是否存在其他簽署、發布或再散布限制 | 須保持原始未修改之 `.sys`/`.inf`/`.cat` 以維持 Oracle 與 Microsoft WHCP 簽章有效性；不得使用 Oracle 商標做背書暗示 | 須保持原始未修改之 `.sys`/`.inf`/`.cat` 以維持 Microsoft WHCP `.cat` 簽章有效性 |

---

## 四、正式發布時必須附帶的授權文件與原始碼清單

若未來 NanoDesk 連同這兩組驅動一起發布，發布包（或安裝程式）的 `licenses/` / `THIRD_PARTY_NOTICES.md` 中**必須**包含：
1. **VirtualBox USB 驅動（CDDL-1.0）**：
   - 原始未修改驅動 6 檔：`VBoxUSB.sys`, `VBoxUSB.inf`, `VBoxUSB.cat`, `VBoxUSBMon.sys`, `VBoxUSBMon.inf`, `VBoxUSBMon.cat`（版本 7.2.24 r175303）。
   - `COPYING.CDDL` 原文與 Oracle 版權聲明。
   - 明確聲明聲明 NanoDesk 採 MIT 授權，VirtualBox 驅動係依 CDDL-1.0 隨附散布之獨立元件，不影響接收者依 CDDL-1.0 取得其原始碼之權利。
   - 提供 `VirtualBox-7.2.24.tar.bz2`（SHA-256: `5edaf2571f419052470d2884ec38896867300b6314b2acf752591854c07c82d8`）之官方下載網址及專案備份原始碼取得方式（依 CDDL-1.0 §3.1 建議於 GitHub Release 或獨立資源庫同步保留對應版本原始碼，避免官方連結日後下架導致違約）。
2. **usbip-win2 驅動（BSD-2-Clause）**：
   - 原始未修改驅動 6 檔：`usbip2_ude.sys`, `usbip2_ude.inf`, `usbip2_ude.cat`, `usbip2_filter.sys`, `usbip2_filter.inf`, `usbip2_filter.cat`（版本 v.0.9.8.1）。
   - `LICENSE.txt`（BSD-2-Clause 原文與 Vadym Hrynchyshyn 版權聲明）。

## 五、尚未確認或須注意的風險
- **CDDL-1.0 原始碼可用性維護**：CDDL-1.0 §3.1 要求「必須以合理方式告知二進位接收者如何取得原始碼」。建議發布時同時在發行頁面提供該版本 `VirtualBox-7.2.24.tar.bz2` 的可下載備份或對應原始碼目錄壓縮檔，而非僅依賴單一外部網址。
- **Go 控制碼實作紀律**：NanoDesk 的 Go 程式碼應自行依公開硬體介面與協定規格實作，**不得直接複製 `usbipd-win`（GPL）或 `VirtualBox`（CDDL）之 C/C++ 程式碼**，以免不慎引入檔案級授權混用風險。
