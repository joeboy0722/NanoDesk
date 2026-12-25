# NanoDesk 雙向 USB Redirect 架構設計

## 1. 總體架構與角色切換

NanoDesk 兩端均部署相同驅動組合與 Go 控制模組，依使用者選擇的重導向方向動態扮演：
- **實體 USB 接管端（Capture / Server 端）**：使用 `VBoxUSBMon.sys` + `VBoxUSB.sys` 接管目標實體 USB 裝置，並由 NanoDesk Go 執行使用者態控制與 USB/IP v1.1.1 Server 協定轉換。
- **虛擬 USB 接收端（Emulation / Client 端）**：使用 `usbip2_ude.sys` + `usbip2_filter.sys` 建立虛擬 USB 3.x 主控制器與裝置，由 NanoDesk Go 透過 IOCTL 控制 `usbip2_ude.sys` 掛載/卸載裝置。

## 2. 關鍵架構發現：WSK 核心傳輸與 Go 本機代理設計

經過審查 `usbip-win2 v.0.9.8.1` 原始碼與 `dumpbin` 結果，確認 **`usbip2_ude.sys` 內部直接透過 Winsock Kernel (`NETIO.SYS` / `tcpip.sys`) 建立 TCP/IP 連線並收發 USB/IP v1.1.1 封包**。它並未對使用者態開放逐筆 URB 注入的 IOCTL，而是接收 `host`、`service (port)` 與 `busid` 後，由核心驅動自行連線。

為同時滿足：
1. 不修改或重新編譯 `usbip2_ude.sys`；
2. 不引入 `usbip.exe` / `libusbip.dll` / `usbipd-win`；
3. 網路傳輸、加密與隧道完全由 NanoDesk Go 獨立控制；

NanoDesk 採用 **本機迴環（Loopback）USB/IP Proxy** 架構：

```text
[實體 USB 裝置]
      │ (USB 匯流排)
      ▼
[VBoxUSB.sys / VBoxUSBMon.sys]  ◄── DeviceIoControl (SUPUSB_IOCTL_* / SUPUSBFLT_IOCTL_*)
      │
      ▼
[NanoDesk Go - Capture端]
  - 裝置列舉、Filter 接管/釋放
  - URB <-> USB/IP v1.1.1 (CMD_SUBMIT / RET_SUBMIT) 轉換
      │
      ▼  (NanoDesk 既有加密網路通道 / P2P / Relay)
      │
      ▼
[NanoDesk Go - Emulation端]
  - 監聽本機 127.0.0.1:<隨機可用 Port> (USB/IP v1.1.1 Server)
  - 呼叫 DeviceIoControl (IOCTL_USBIP_VHCI_PLUGIN_HARDWARE)
    指定 host="127.0.0.1", service="<Port>", busid="<busid>"
      │
      ▲ (WSK TCP Loopback: 127.0.0.1:<Port>)
      │
[usbip2_ude.sys] + [usbip2_filter.sys]
      │
      ▼
[Windows 隨插即用 / 原生設備驅動與 SDK]
```

### 架構優勢
1. **網路層完全隔離**：`usbip2_ude.sys` 僅連接 `127.0.0.1`，不直接對外網路開埠，無須額外處理 TLS、NAT 穿透或防火牆放行。
2. **雙向對稱**：兩端均保留 Capture 與 Emulation 驅動，隨時可依連線方向切換。
3. **極簡驅動組合**：僅保留 4 個核心驅動及其對應 INF/CAT（共 12 檔），不引入 VirtualBox 主程式、Extension Pack、`VBoxSVC`、`usbip.exe`、`wusbip.exe`、`libusbip.dll` 或 `.NET Runtime`。

## 3. `usbip2_filter.sys` 實際功能與是否可省略之深度評估

經實地審查 `usbip-win2 v.0.9.8.1` 的 `drivers/ude_filter/int_dev_ctrl.cpp` 與 `pnp.cpp` 原始碼，確認 `usbip2_filter.sys` 並非單純輔助元件，而是修補 Windows 原生 UDE 堆疊（`USBHUB3.SYS` → `ucx01000.sys` → `udecx.sys`）行為限制的關鍵過濾驅動：

1. **攔截並轉送被原生堆疊吞掉的關鍵 URB**：`USBHUB3.SYS` / `ucx01000.sys` / `udecx.sys` 會直接完成以下 URB 而不會向下轉發給 `usbip2_ude.sys`：
   - `URB_FUNCTION_SELECT_CONFIGURATION`（組態切換）
   - `URB_FUNCTION_SELECT_INTERFACE`（Alternate Setting 切換，如 UVC 攝影機、UAC 音效卡、多介面複合裝置）
   - `URB_FUNCTION_SYNC_RESET_PIPE_AND_CLEAR_STALL` / `SYNC_RESET_PIPE` / `SYNC_CLEAR_STALL`（端點錯誤恢復）
   `usbip2_filter.sys` 在完成常式中攔截這些 URB，並封裝為 `_URB_CONTROL_TRANSFER_EX` 向下傳遞給 `usbip2_ude.sys`。
2. **Legacy Vendor/Class Control 轉換**：將舊式 `URB_FUNCTION_VENDOR_*` 與 `URB_FUNCTION_CLASS_*` 轉換為標準 `URB_FUNCTION_CONTROL_TRANSFER`。
3. **USBDI 介面查詢修正**（`query_interface.cpp`）。

### 是否可省略 `usbip2_filter.sys`（僅使用 `usbip2_ude.sys`）？
- **相依性面**：`usbip2_ude.inf` 未宣告 `usbip2_filter` 為硬性服務相依，因此技術上可僅安裝 `usbip2_ude.sys` 建立 `ROOT\USBIP_WIN2\UDE` 虛擬主控制器。
- **功能邊界（純 UDE 最小架構）**：若省略 `usbip2_filter.sys`，僅單一介面/無 Alternate Setting 且不觸發端點 Stall 重置的簡單裝置（如基礎 HID 鍵鼠或部分單純隨身碟）**可能**運作；但**任何需要 `SELECT_INTERFACE` 或 `CLEAR_STALL` 的通用裝置（視訊、音訊、複合裝置、錯誤恢復）均會失敗**。
- **建議**：NanoDesk 預設保留 `usbip2_ude.sys` + `usbip2_filter.sys` 完整組合（並在軟體安裝時一次部署，避免連線時重啟 `USB\ROOT_HUB30`）；純 UDE 單驅動模式僅作為極受限環境的降級選項。

## 4. 已知架構限制與風險（須於 P1b 驗證）

1. **`usbip2_filter.sys` 安裝/移除會重啟系統所有 `USB\ROOT_HUB30`**：依 `drivers/ude_filter/readme.txt` 說明，因該驅動掛載於 `USB\ROOT_HUB30` 上層過濾器，安裝或移除當下 PnP 會嘗試重啟所有 USB 3.0 根集線器，可能短暫影響本機 USB 鍵鼠或引發 `CR_REMOVE_VETOED`（需重開機完成）。因此**強烈建議在軟體安裝時一次完成驅動註冊**，而非每次連線動態裝卸 `usbip2_filter.sys`。
2. **`VBoxUSBMon.sys` 預設啟用方式**：`VBoxUSBMon.inf` 的 `StartType` 為 `1` (`SERVICE_STARTTYPE_AUTO`)；可視需求確認是否維持隨系統啟動或改由 NanoDesk 服務按需啟動。
3. **安全軟體與 HVCI 相容性**：`VBoxUSBMon.sys` 透過 Hook USB Hub 驅動的分派常式（`VBoxUsbHook.cpp`）攔截 `IRP_MN_QUERY_ID`，在 Windows 11 啟用 HVCI / 記憶體完整性環境下的實際穩定性須於 P1 實機確認（兩者皆為正式簽署驅動，無無簽章或動態未簽章程式碼問題，但仍應實測）。
