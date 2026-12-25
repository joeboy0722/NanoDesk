# 研究進度紀錄（P0 修正 + P1a-R1）

- **更新日期**：2026-12-24
- **目前階段**：P1a-R2 最小範圍 ABI 補齊與驗證完成（停止並等待 P1b 實機測試環境確認）

## P1a-R2 補充檢查清單
- [x] 補齊 `USBFILTER` (312B)、`USBSUP_GETDEV` (8B)、`USBSUP_GETDEV_MON` (4B)、`USBSUP_DEVID` (520B)、`USBSUP_USB_CHANGE` (8B)、`stop_attach_attempts` (1108B)、`get_imported_devices` (1136B) 及全數 IOCTL 之 MSVC x64 官方 Header 獨立基準（[abi-reference-msvc-x64.txt](file:///d:/KVM/research/usb_redirect/evidence/abi-reference-msvc-x64.txt)）；已先刪除舊檔後重新編譯執行，`cl.exe` (`CL_EXIT=0`) 與 `verify_abi.exe` (`RUN_EXIT=0`) 雙 exit code 均為 `0`（產出時間 `2026-12-24 21:46:39`，`3392` bytes）
- [x] 補齊 Go 結構體與 `abi_test.go` / `vhci_test.go` 全部 `sizeof`/`offsetof`/`CTL_CODE` 核對斷言
- [x] `go vet ./...` 與 `go test -v -count=1 ./...` 全部通過（`OVERLAPPED`/`CancelIoEx` 與完整 USB/IP Protocol Engine 依指示延後）

## P1a-R1 修正檢查清單
- [x] **獨立 ABI 基準驗證**：使用 MSVC x64 直接編譯官方 `vhci.h` 與 `usblib-win.h` 產出 [abi-reference-msvc-x64.txt](file:///d:/KVM/research/usb_redirect/evidence/abi-reference-msvc-x64.txt)；修正 `PluginHardware` 因 C++ 繼承對齊產生的真實大小 (`1124` bytes，`Serial` @ `1104`, `WSKEvents` @ `1120`)；未納入基準之結構標記為 `UNVERIFIED`
- [x] **Win32 API 封裝修正**：修正 `enum_windows.go` 於 `SetupDiGetDeviceInterfaceDetailW` 失敗（含 `ERROR_INSUFFICIENT_BUFFER`）時直接回報錯誤；`Win32Device` 加入 `sync.RWMutex` 防護並明記同步 IOCTL 限制
- [x] **USB Descriptor 強化**：補強 `TotalLength` 上下界、截斷殘留、孤立 Endpoint 與 `NumEndpoints`/`NumInterfaces` 一致性檢查；新增異常輸入測試與 `FuzzParseDeviceDescriptor` / `FuzzParseConfigurationTree`
- [x] **USB/IP 邊界釐清**：明確區分基礎 Header Codec 與完整 Protocol Engine，補充截斷串流、過短緩衝區、未知 Command 與 Unlink 測試
- [x] **CDDL 授權腳本修正**：[audit_vbox_cddl.py](file:///d:/KVM/research/usb_redirect/evidence/audit_vbox_cddl.py) 嚴格區分 `EXPLICIT_SPDX_CDDL`、`FULL_CDDL_NOTICE` 與 `UNCERTAIN`，明記 Makefile 行區間限制，將完整建置相依性標記為 `CONDITIONAL`
- [x] **P1b 測試計畫修正**：[TEST_PLAN.md](file:///d:/KVM/research/usb_redirect/TEST_PLAN.md) 移除手動建服務與預設 `/force` 卸載，並將裝置所有者明確授權、使用狀態、獨占管理與斷線復原列為正式功能必要驗收項目

## 離線驗證結果
- `go vet ./...`：通過（exit code 0）
- `go test -v -count=1 ./...`：全部 6 個套件通過
- `go test ./usbdesc -fuzz=... -fuzztime=3s`：兩個 Fuzz Target 均無 panic/crash 通過
