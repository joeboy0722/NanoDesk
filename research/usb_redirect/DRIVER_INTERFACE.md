# 驅動控制介面與技術可行性分析（DRIVER INTERFACE）

## 1. 實體 USB 接管端：`VBoxUSBMon.sys` + `VBoxUSB.sys`

### 1.1 安裝與服務註冊
- **`VBoxUSBMon.sys`**：透過 `VBoxUSBMon.inf`（`DefaultInstall.NTAMD64`）或等效 SetupAPI / `pnputil` 安裝為 `KernelService`，建立裝置物件 `\Device\VBoxUSBMon` 與符號連結 `\\.\VBoxUSBMon`。
- **`VBoxUSB.sys`**：透過 `pnputil /add-driver VBoxUSB.inf` 預先匯入 Driver Store（無須手動建立裝置節點）。

### 1.2 接管與釋放機制（依據 `VBoxUsbMon.cpp` 原始碼）
1. **過濾器註冊**：Go 控制端開啟 `\\.\VBoxUSBMon`（`CreateFileW`），呼叫 `SUPUSBFLT_IOCTL_ADD_FILTER` 傳入目標裝置之 VID / PID / Revision 等過濾規則。
2. **觸發重枚舉與接管**：呼叫 `SUPUSBFLT_IOCTL_RUN_FILTERS`（或 `SUPUSBFLT_IOCTL_CAPTURE_DEVICE`），`VBoxUSBMon.sys` 會對符合規則之 USB Hub Port 執行 Port Cycle（重設），並在其掛載於 USB Hub 分派常式的 Hook 中，將 `IRP_MN_QUERY_ID` (`BusQueryHardwareIDs`) 動態改寫為 `USB\VID_80EE&PID_CAFE`。
3. **驅動切換**：Windows PnP 隨即為該實體裝置載入 `VBoxUSB.sys`，`VBoxUSB.sys` 註冊裝置介面 GUID `GUID_CLASS_VBOXUSB` (`{00873fdf-cafe-80ee-aa5e-00c04fb1720b}`)，並透過內部 IOCTL (`VBOXUSBIDC_INTERNAL_IOCTL_PROXY_STARTUP`) 通知 `VBoxUSBMon.sys`。
4. **釋放裝置**：Go 控制端呼叫 `SUPUSBFLT_IOCTL_REMOVE_FILTER` / `SUPUSBFLT_IOCTL_RELEASE_DEVICE`，`VBoxUSBMon` 再次執行 Port Cycle 並還原真實 Hardware ID，Windows 即自動恢復原生驅動。

### 1.3 主要使用者態 IOCTL（來源：`include/VBox/usblib-win.h`）
- **對 `VBoxUSBMon` (`\\.\VBoxUSBMon`)**：
  - `SUPUSBFLT_IOCTL_GET_VERSION` (`0x610`, `METHOD_BUFFERED`) — 檢查版本（5.0）
  - `SUPUSBFLT_IOCTL_GET_NUM_DEVICES` (`0x602`) / `SUPUSBFLT_IOCTL_GET_DEVICE` (`0x617`) — 列舉裝置與狀態
  - `SUPUSBFLT_IOCTL_ADD_FILTER` (`0x611`) / `SUPUSBFLT_IOCTL_REMOVE_FILTER` (`0x612`) — 新增/移除過濾規則
  - `SUPUSBFLT_IOCTL_CAPTURE_DEVICE` (`0x613`) / `SUPUSBFLT_IOCTL_RELEASE_DEVICE` (`0x614`) — 接管/釋放特定裝置
  - `SUPUSBFLT_IOCTL_RUN_FILTERS` (`0x615`) / `SUPUSBFLT_IOCTL_USB_CHANGE` (`0x604`) — 套用過濾與等待異動
- **對 `VBoxUSB`（透過 `SetupDiGetClassDevs(&GUID_CLASS_VBOXUSB)` 開啟裝置路徑）**：
  - `SUPUSB_IOCTL_GET_VERSION` (`0x60F`) / `SUPUSB_IOCTL_GET_DEVICE` (`0x603`) / `SUPUSB_IOCTL_IS_OPERATIONAL` (`0x60D`)
  - `SUPUSB_IOCTL_USB_CLAIM_DEVICE` (`0x60B`) / `SUPUSB_IOCTL_USB_RELEASE_DEVICE` (`0x60C`)
  - `SUPUSB_IOCTL_USB_SET_CONFIG` (`0x60A`) / `SUPUSB_IOCTL_USB_SELECT_INTERFACE` (`0x609`)
  - `SUPUSB_IOCTL_SEND_URB` (`0x607`) — 傳送 `USBSUP_URB`（Control / Bulk / Interrupt / Isochronous）
  - `SUPUSB_IOCTL_USB_RESET` (`0x608`) / `SUPUSB_IOCTL_USB_CLEAR_ENDPOINT` (`0x60E`) / `SUPUSB_IOCTL_USB_ABORT_ENDPOINT` (`0x610`)

---

## 2. 虛擬 USB 接收端：`usbip2_ude.sys` + `usbip2_filter.sys`

### 2.1 安裝與裝置節點建立（不引入 `devnode.exe`）
- **`usbip2_filter.inf`**：直接透過 `pnputil /add-driver usbip2_filter.inf /install` 安裝（為 `USB\ROOT_HUB30` 註冊 Upper Filter）。
- **`usbip2_ude.inf`**：須先建立一個根列舉虛擬裝置節點，Hardware ID 為 `ROOT\USBIP_WIN2\UDE`，再將驅動綁定至該節點。NanoDesk Go 可直接呼叫 Windows `setupapi.dll`（`SetupDiCreateDeviceInfoList`、`SetupDiCreateDeviceInfoW`、`SetupDiSetDeviceRegistryPropertyW(SPDRP_HARDWAREID)`、`SetupDiCallClassInstaller(DIF_REGISTERDEVICE)`）與 `newdev.dll`（`UpdateDriverForPlugAndPlayDevicesW` / `DiInstallDriverW`）完成，**無須引入 `devnode.exe`**。

### 2.2 主要使用者態 IOCTL（來源：`include/usbip/vhci.h`）
- **介面 GUID**：`GUID_DEVINTERFACE_USBIP_VHCI` (`{B4030C06-DC5F-4FCC-87EB-E5515A0935C0}`)
- **IOCTL 控制碼**（`CTL_CODE(FILE_DEVICE_UNKNOWN, func, METHOD_BUFFERED, FILE_READ_DATA | FILE_WRITE_DATA)`）：
  - `PLUGIN_HARDWARE` (`0x800`) — 傳入 `plugin_hardware` 結構（`host[1025]`, `service[32]`, `busid[32]`, `serial`, `wsk_events`），成功後回傳分配之 `port`（`>= 1`）與 `location_hash`；支援斷線自動重連
  - `PLUGIN_HARDWARE_ONCE` (`0x806`) — 單次掛載，連線失敗不自動重試（推薦由 NanoDesk Go 控管重連時使用）
  - `PLUGOUT_HARDWARE` (`0x801`) — 傳入 `port`（或 `PORT_ALL = 0` / `PORT_ALL_CLOSEONLY = -2`）卸載虛擬裝置
  - `GET_IMPORTED_DEVICES` (`0x802`) — 查詢目前已掛載虛擬裝置清單、VID/PID、Speed 與 `port`
  - `STOP_ATTACH_ATTEMPTS` (`0x805`) — 取消自動重試連線
  - `SET_PERSISTENT` (`0x803`) / `GET_PERSISTENT` (`0x804`) — 持久掛載設定

## 3. Go 獨立實作評估

- **結論**：**完全可行（CONDITIONAL，待 P1 實機驗證）**。
- Windows `golang.org/x/sys/windows` 已提供 `CreateFile`、`DeviceIoControl`、`SetupDi*`、`UpdateDriverForPlugAndPlayDevices` 等完整 Win32 API 綁定；`USBSUP_URB` 與 `usbip::vhci::ioctl::*` 結構體佈局（含 `#pragma pack(4)` / 自然對齊與 `size` 欄位）均可於 Go 中以固定大小 Struct 精確定義並加上編譯期/單元測試驗證 `unsafe.Sizeof` 與 `unsafe.Offsetof`。
- `VBoxUSBMon.sys` 與 `VBoxUSB.sys` 之實際 USB 資料傳輸（URB 封裝、Control Setup 封包格式、`USBSUP_URB.ep` 端點索引對應）及與 `usbip-win2` USB/IP v1.1.1 封包雙向轉換，可完全以純 Go 實作，無須任何 C/C++ DLL 或外部服務。
