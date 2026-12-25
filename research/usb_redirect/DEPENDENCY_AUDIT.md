# 驅動相依性與執行環境審查（DEPENDENCY AUDIT）

- **檢查工具**：Visual Studio 2022 `dumpbin.exe` (`14.44.35225.0`, Hostx64/x64)
- **完整輸出存檔**：
  - [vbox-7.2.24-signature-and-dumpbin.txt](file:///d:/KVM/research/usb_redirect/evidence/vbox-7.2.24-signature-and-dumpbin.txt)
  - [usbip-win2-0.9.8.1-signature-and-dumpbin.txt](file:///d:/KVM/research/usb_redirect/evidence/usbip-win2-0.9.8.1-signature-and-dumpbin.txt)

---

## 一、靜態相依性檢查（`dumpbin /IMPORTS` 與 `/HEADERS`）

| 驅動檔案 | 架構 / 子系統 | 匯入系統模組 | 第三方 DLL / 服務相依 |
| :--- | :--- | :--- | :--- |
| `VBoxUSB.sys` | `x64` (`8664`) / Native `6.00` | `ntoskrnl.exe`、`USBD.SYS` | **無** |
| `VBoxUSBMon.sys` | `x64` (`8664`) / Native `6.00` | `ntoskrnl.exe` | **無** |
| `usbip2_ude.sys` | `x64` (`8664`) / Native `10.00` | `ntoskrnl.exe`、`WppRecorder.sys`、`WDFLDR.SYS`、`NETIO.SYS` | **無** |
| `usbip2_filter.sys` | `x64` (`8664`) / Native `10.00` | `ntoskrnl.exe`、`WppRecorder.sys` | **無** |

## 二、INF 定義之系統服務與作業系統相依性

1. **`VBoxUSB.inf`**：
   - `DestinationDirs`: `DefaultDestDir = 12` (`System32\drivers`)
   - `Hardware ID`: `USB\VID_80EE&PID_CAFE`（由 `VBoxUSBMon` 動態改寫 PnP Hardware ID 觸發匹配）
   - `StartType`: `3` (`SERVICE_STARTTYPE_DEMAND`)
   - `PnpLockdown=1`
   - 無額外服務或 Coinstaller 相依。

2. **`VBoxUSBMon.inf`**：
   - `DestinationDirs`: `DefaultDestDir = 12` (`System32\drivers`)
   - `DriverPackageType=KernelService`
   - `StartType`: `1` (`SERVICE_STARTTYPE_AUTO`)
   - `EventLog`: 引用系統內建 `%SystemRoot%\System32\IoLogMsg.dll`
   - `PnpLockdown=1`
   - 無額外 VirtualBox 服務（如 `VBoxDrv` / `VBoxSup` / `VBoxSVC`）相依。

3. **`usbip2_ude.inf`**：
   - `DestinationDirs`: `DefaultDestDir = 13` (`DriverStore` 隔離目錄)
   - `Hardware ID`: `ROOT\USBIP_WIN2\UDE`
   - `Dependencies`: `ucx01000, udecx, tcpip`（皆為 Windows 10 1809+ 內建核心元件：USB Host Controller Extension、USB Device Emulation Class Extension、TCP/IP 核心驅動）
   - `Include=machine.inf` / `Needs=PciD3ColdSupported.HW`
   - `StartType`: `3` (`SERVICE_DEMAND_START`)
   - `PnpLockdown=1`

4. **`usbip2_filter.inf`**：
   - `DestinationDirs`: `DefaultDestDir = 13` (`DriverStore` 隔離目錄)
   - `Class`: `Extension` / `AddFilter = usbip2_filter` (`FilterPosition = Upper`)
   - `Target Hardware ID`: `USB\ROOT_HUB30`（Windows 10 1903+，build `18362+`，支援 `AddFilter` INF 指令）
   - `StartType`: `3` (`SERVICE_DEMAND_START`)
   - `PnpLockdown=1`

## 三、執行期間相依性與獨立運作評估

- **作業系統最低需求**：因 `usbip2_filter.inf` 使用 Windows 10 1903 新增的 `[*.Filters]` / `AddFilter` 語法（`NT$ARCH$.10.0...18362`），故整個方案最低支援 **Windows 10 x64 1903 (Build 18362) 及 Windows 11 x64**。
- **是否依賴 VirtualBox / usbipd-win / VC++ Redist / .NET**：
  - 4 顆核心驅動均不依賴任何使用者態執行階段（不需 `vc_redist`、`.NET Runtime`、`VBoxSVC`、`usbip.exe` 或 `libusbip.dll`）。
  - **為何不將靜態相依性視為已驗證**：核心驅動在未安裝 VirtualBox 與 usbipd-win 的乾淨系統中，仍可能受到 Windows Driver Store 權限、`ROOT\USBIP_WIN2\UDE` 裝置節點建立、或 HVCI 記憶體完整性檢驗（例如 `VBoxUSBMon.sys` 動態 Hook `USBHUB` 分派函式）的影響。因此獨立運作能力目前標記為 **UNVERIFIED**，須於 P1 在乾淨環境實機驗證。
