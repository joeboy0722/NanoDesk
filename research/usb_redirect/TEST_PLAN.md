# P1b 實機安裝、驗證與安全回滾計畫（TEST PLAN）

> [!CAUTION]
> P1b 驗證涉及核心驅動安裝與 USB 匯流排重設（`usbip2_filter` 會重啟所有 `USB\ROOT_HUB30`），務必在**獨立虛擬機（VM）或隔離測試機**執行，並於測試前建立系統還原點與 VM 快照。
> **嚴禁使用包含重要或不可復原資料的 USB 儲存裝置進行測試**，請使用專用的空白/測試隨身碟。

---

## 1. 測試環境前置要求與基準快照
- 作業系統：Windows 10 x64 1903+ 或 Windows 11 x64（未安裝 VirtualBox 與 usbipd-win）。
- 安全設定：**維持開啟** Secure Boot、核心隔離與記憶體完整性（HVCI），**禁止開啟** `TESTSIGNING`。
- **驅動安裝前基準記錄（必須執行）**：
  1. 建立 VM 快照與 Windows 系統還原點。
  2. 匯出安裝前 Driver Store 基準清單，避免事後誤刪既有系統或 VirtualBox 驅動：
     ```powershell
     pnputil /enum-drivers > before_drivers.txt
     ```

## 2. 階段性實機驗證項目

### 階段 A：無依賴安裝、HVCI 相容性與精確 OEM INF 記錄
1. **Capture 端安裝**（保留原始 INF/CAT 安裝流程，逐一執行並記錄輸出之 `Published Name: oemXX.inf`）：
   - `pnputil /add-driver VBoxUSB.inf /install` → 記錄為 `$VBOXUSB_OEM`
   - `pnputil /add-driver VBoxUSBMon.inf /install` → 記錄為 `$VBOXUSBMON_OEM`
   - 驗證：`sc query VBoxUSBMon` 狀態為 `RUNNING`；檢視事件檢視器 `Microsoft-Windows-CodeIntegrity/Operational` 確認無 HVCI 阻擋事件。
2. **Emulation 端安裝**（先測試最小雙驅動組合，亦可選擇性對照純 `usbip2_ude` 單驅動行為）：
   - `pnputil /add-driver usbip2_filter.inf /install` → 記錄為 `$FILTER_OEM`（觀察是否有 `USB\ROOT_HUB30` 重啟或需重開機）
   - 使用 P1a Go SDK（`SetupDi*` + `DiInstallDriverW`）建立 `ROOT\USBIP_WIN2\UDE` 並安裝 `usbip2_ude.inf` → 記錄為 `$UDE_OEM`
   - 驗證：裝置管理員出現「USBip 3.X Emulated Host Controller」，無黃色驚嘆號；`Get-CimInstance Win32_SystemDriver` 顯示 `usbip2_ude`、`usbip2_filter` 正常運行且無 CodeIntegrity 錯誤。

### 階段 B：Capture 端 IOCTL 與 URB 讀取驗證
1. Go 控制程式開啟 `\\.\VBoxUSBMon`，呼叫 `SUPUSBFLT_IOCTL_GET_VERSION`（預期 5.0）。
2. 加入專用測試隨身碟之 VID/PID 過濾器（`SUPUSBFLT_IOCTL_ADD_FILTER`），呼叫 `SUPUSBFLT_IOCTL_RUN_FILTERS`。
3. 驗證：隨身碟切換為 `VBoxUSB` 驅動；透過 `GUID_CLASS_VBOXUSB` 開啟裝置並執行 `SUPUSB_IOCTL_SEND_URB` 讀取 Device/Configuration Descriptor。
4. 呼叫 `SUPUSBFLT_IOCTL_REMOVE_FILTER` 釋放裝置，確認隨身碟恢復為正常磁碟機。

### 階段 C：Emulation 端與隨身碟分階段驗證
使用 `127.0.0.1:<port>` 本機 USB/IP Proxy 搭配 `PLUGIN_HARDWARE_ONCE` 掛載虛擬隨身碟，依序完成以下 4 項獨立檢查：
1. **Descriptor 驗證**：裝置管理員正確辨識 VID/PID、USB 速度、Configuration/Interface/Endpoint 描述符，並自動載入原生 `usbstor.sys`。
2. **唯讀驗證**：開啟虛擬磁碟機讀取預先寫入之測試檔案，比對檔案大小與讀取內容正確無誤（不執行寫入）。
3. **寫入驗證**：向虛擬磁碟機寫入隨機測試檔案（例如 10 MB `test_payload.bin`）並執行 Flush / 安全移除或卸載後重新掛載。
4. **資料完整性驗證**：對比寫入前後與重新掛載後讀回之 `test_payload.bin` SHA-256 雜湊值完全一致。
5. 呼叫 `PLUGOUT_HARDWARE` 乾淨卸載虛擬裝置。

### 階段 D：精確回滾與系統復原計畫
**嚴禁使用 `oem*.inf` 通配符**，預設採用不強制卸載的安全方式，僅針對階段 A 記錄的 4 個精確 `Published Name` 執行移除：
```powershell
# 1. 移除虛擬主控制器裝置節點 ROOT\USBIP_WIN2\UDE（透過 Go SetupDiRemoveDevice）
# 2. 先解除裝置接管並確認無裝置使用後，依精確 Published Name 安全卸載本次實驗新增之 OEM INF
pnputil /delete-driver $UDE_OEM /uninstall
pnputil /delete-driver $FILTER_OEM /uninstall
pnputil /delete-driver $VBOXUSB_OEM /uninstall
pnputil /delete-driver $VBOXUSBMON_OEM /uninstall

# 3. 與安裝前基準 before_drivers.txt 比對，確認無多餘殘留且未影響既有系統或 VirtualBox 驅動
pnputil /enum-drivers > after_drivers.txt
Compare-Object (Get-Content before_drivers.txt) (Get-Content after_drivers.txt)
```
若發生裝置仍被佔用導致 `CR_REMOVE_VETOED` 或無法卸載，應先關閉測試程式並依系統提示重新開機後再執行卸載，避免強制移除影響既有系統或 VirtualBox 驅動；必要時使用測試前建立之 VM 快照或系統還原點還原。

---

## 3. 後續正式功能必要驗收項目（P2 正式整合準則）
正式將 USB 重導向整合進 NanoDesk 前，必須實作並通過以下安全與生命週期驗收：
1. **裝置所有者明確授權**：被接管實體 USB 裝置必須經過本機使用者明確授權同意（Consent UI / ACL 白名單），禁止遠端未經授權自動接管本機 USB 裝置。
2. **使用狀態與獨占管理**：即時追蹤裝置狀態（閒置 / 接管中 / 遠端使用中），確保同一實體 USB 裝置同一時間僅能由單一遠端連線獨占存取。
3. **斷線復原與自動釋放**：當網路連線異常中斷、遠端關閉或程式異常退出時，Capture 端須自動呼叫 `ReleaseDevice` 還原實體裝置原生驅動，Emulation 端須自動呼叫 `Plugout` 卸載虛擬裝置，避免裝置永久卡死於接管狀態。
