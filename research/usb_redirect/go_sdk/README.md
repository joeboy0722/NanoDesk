# NanoDesk USB Redirect 獨立 Go SDK（P1a-R1）

本模組為 P1a 階段建立之獨立研究 SDK（MIT 授權），零外部相依，未整合進 NanoDesk 主專案。

## 套件與實作範圍
- `ioctl`：Windows `CTL_CODE` 完整位元計算
- `winapi`：Win32 `DeviceIoControl` 基礎封裝與 `SetupDi` 裝置介面列舉
  - **已知限制**：目前僅支援同步 `DeviceIoControl`（未使用 `OVERLAPPED` / `CancelIoEx`），`Close()` 採 `sync.RWMutex` 防護但需等待進行中的同步 IOCTL 返回
- `vboxusb`：`VBoxUSBMon.sys` 與 `VBoxUSB.sys` 使用者態 IOCTL 與 `#pragma pack(4)` ABI 封裝
- `usbipude`：`usbip2_ude.sys` 使用者態 IOCTL 與結構體定義
- `usbipproto`：**基礎 Header Codec**（僅包含 `OpCommon` 與 48-byte `Header` 編解碼；**尚未實作**完整 Protocol Engine、`OP_REP_DEVLIST`/`OP_REP_IMPORT` 裝置明細及 Isochronous 陣列）
- `usbdesc`：USB Device / Configuration / Interface / Endpoint Descriptor 解析（含長度、孤立端點與數量一致性檢查）
- `mock`：模擬 Driver Backend 與端對端離線控制測試

## ABI 驗證基準與狀態
- **已由 MSVC x64 直接編譯官方 Header 驗證（PASS）**：詳見 [abi-reference-msvc-x64.txt](file:///d:/KVM/research/usb_redirect/evidence/abi-reference-msvc-x64.txt)，已全數涵蓋：
  - VirtualBox：`USBSUP_URB` (104B)、`USBSUP_ISOCPKT` (8B)、`USBSUP_CAPTURE` (6B)、`USBSUP_FLTADDOUT` (12B)、`USBSUP_GETDEV` (8B)、`USBSUP_GETDEV_MON` (4B)、`USBSUP_USB_CHANGE` (8B)、`USBSUP_DEVID` (520B)、`USBFILTER` (312B) 與所有 `SUPUSBFLT_IOCTL_*` / `SUPUSB_IOCTL_*`。
  - usbip-win2：`plugin_hardware` (1124B)、`stop_attach_attempts` (1108B)、`imported_device` (1132B)、`plugout_hardware` (8B)、`get_imported_devices` (1136B) 與所有 `IOCTL_USBIP_VHCI_*`。

## 離線測試與 Fuzz 驗證
```powershell
cd d:\KVM\research\usb_redirect\go_sdk
go vet ./...
go test -v -count=1 ./...
go test ./usbdesc -fuzz=FuzzParseConfigurationTree -fuzztime=3s
```
