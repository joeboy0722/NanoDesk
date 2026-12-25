# NanoDesk Linux 移植進度與驗收紀錄

## 總覽

- **目標**：新增 Linux 原生版（優先支援 `x86_64` 被控端），與既有 Windows、Android、Web 平台保持通訊協定完全相容。
- **核心原則**：優先重用 `core/` 與 `app/engine`、`app/automcp` 既有跨平台架構與 Android 注入介面（`//go:build linux && !android` 與 `//go:build !windows` 區隔），最小化共用核心修改。

---

## Phase 1：Linux x86_64 X11 CLI 被控端 PoC（已驗收通過）

### 實作範圍
- X11 畫面擷取：`core/capture/x11_linux.*`（`XShm` + `XRandR` 多螢幕，失敗回退 `XGetImage`）。
- XTest 鍵鼠輸入：`core/input/input_linux.go`、`xtest_linux.*`（實作 `desktop.remoteInput`）。
- H.264 編碼：`core/encoder/encoder_linux.go`、`h264_linux.*`（探測 VA-API 並動態載入 BSD-2-Clause `libopenh264.so`）。
- CLI 被控端：`app/cmd/nanodesk-linux/main.go`、`scripts/build-linux.sh`。

### 實機驗收紀錄（2026-12-25 / 2026-12-26）
- **測試環境**：Oracle VirtualBox `ubuntu`（Ubuntu 24.04.4 LTS `x86_64`，X11 `1280x800`）透過 NAT 連線 Windows 主機 `NanoDesk Server`（`192.168.1.109:18443`），Windows 端以隔離設定檔之 `NanoDesk-App-PoC.exe` 連線裝置 `9355486100`。
- **驗收項目**：
  - [x] P2P 直連與加密連線建立。
  - [x] X11 桌面畫面顯示與快速拖曳視窗無卡死。
  - [x] 滑鼠移動、左／右／側鍵點擊與垂直滾輪方向（已修正為 DOM `deltaY` 一致）。
  - [x] 中英文輸入、方向鍵、Enter、Backspace 與斷線重連。
  - [x] Windows 既有單元測試與 Android `arm64` 建置皆不受影響。

### 待驗證事項（保留追蹤）
- **固定 QP 碼率穩定性**：目前 `h264_linux.cpp` 採用 `RC_OFF_MODE` + `bEnableFrameSkip=0` 搭配依目標碼率設定之固定 `iDLayerQp`，僅通過短時單元測試 `TestDynamicFramesRespectBitrateBudget`，**長時間高動態／低頻寬環境之碼率穩定性與自適應控速仍待後續實機壓測驗證**。

---

## Phase 2：功能補齊、Headless 模式與系統服務化（已完成實作與 VM 驗證）

- [x] Linux 音訊擷取與播放（重用 `core/audio/audio_other.go`，`dlopen` 載入 `libpulse-simple.so.0`）。
- [x] 文字、圖片（PNG）及檔案剪貼簿相容性（`core/clipboard/clipboard_linux.go` + `xclip`）。
- [x] 檔案傳輸接收目錄（`core/desktop/storage_other.go` 支援 Linux `DesktopPath()`）。
- [x] 裝置 ID、身分金鑰與設定持久化（`core/identity/state_linux.go` + `flock` 鎖定）。
- [x] MCP 既有功能（`/bin/sh`、檔案傳輸、Headless 環境）相容性驗證。
- [x] **Headless 模式**：`x11_linux.c`、`xtest_linux.c`、`pulse_linux.c` 與 `h264_linux.cpp` 全數改為 `dlopen` 動態載入，`ldd nanodesk-linux` 零 X11/Wayland/影音連結依賴，無 `DISPLAY` 亦可上線提供 Shell、檔案傳輸與適用 MCP。
- [x] `systemd` 服務化範本（`deploy/systemd/nanodesk-desktop.service` 與 `nanodesk-headless.service`）。

### Phase 2 端到端驗收結果
- **雙向檔案傳輸與 SHA256**：256 KB 隨機檔上傳至 Linux `/tmp` 再下載回 Windows，`SHA256` 完全一致（`463cf7f4...`）。
- **MCP 實機調用**：`info` 回報 `os=linux, shell=/bin/sh`，`shell_execute` + `shell_output` 成功執行 `uname -sm`（`Linux x86_64`）。
- **音訊**：`PulseAudio/PipeWire` 480 幀擷取／播放及 `SetAudioEnabled(true)` 通過。
- **剪貼簿**：`X11 xclip` 文字、PNG 圖片與檔案路徑通過；`adapter_other.go` 已補齊 `ImagePNG` 雙向格式。
- **身分持久化**：`nanodesk-linux` 重啟前後裝置 ID 一致（`6314213845`）。
- **systemd 實機驗證**：`nanodesk-headless.service` 執行 `start`（`active`）→ `restart`（`active`）→ `stop`（`inactive`）通過。
- **Headless 資源與依賴**：`nanodesk-linux` 執行檔 **6.6 MB**，`/proc/<pid>/maps` **零 X11／Wayland／影音函式庫**，閒置 RSS **~15.1 MB**、CPU **0.7%**。

---

## Phase 3：統一 Linux APP（GUI 控制端＋被控端＋CLI＋Headless，已驗收通過）

- **統一執行檔**：`app/cmd/nanodesk-linux`（整併原 `nanodesk-linux-gui`，已移除獨立 GUI 目錄），單一執行檔 `6.6 MB`。
- **全動態載入架構**：`SDL2`、`SDL2_ttf`、`X11`（`Xlib`/`Xext`/`Xrandr`/`XTest`）、`OpenH264` 與 `PulseAudio` 全數採用 `dlopen` 執行期載入；`ldd nanodesk-linux` 僅依賴 `libc`/`libstdc++`/`libm`/`libgcc_s`。
- **模式切換**：支援預設 GUI（`--gui` 強制）、CLI 被控端（`--cli`）與 Headless（`--headless` 或無 `DISPLAY` 自動進入）；共用單一 `Engine` 與 `identity.Load()`，不重複建立裝置 ID。
- **Headless 實測指標（60 秒連續閒置）**：`/proc/<pid>/maps` **零桌面與影音函式庫**；`t=5s` RSS **15,704 KB**、CPU **0.5%**，`t=65s` RSS **15,708 KB（~15.3 MB）**、CPU **0.0%**，與整併前（~15.1 MB）一致且無記憶體洩漏。
- **整併後實機與回歸驗證（已通過）**：
  - `go test -v ./app/cmd/nanodesk-linux` 7 項全數通過（含 300 幀 / 10 秒連續 X11+OpenH264 穩定性測試 `avgBitrate=31.3 kbps`、`keys=6` 關鍵幀恢復）。
  - 統一執行檔 `--cli` 模式通過 Windows 端 E2E 驗收（MCP `info` + `/bin/sh`、`SHA256` 雙向檔案傳輸、`SetAudioEnabled(true)`）。
  - 無 `DISPLAY` 下 `--gui` 明確報錯退出（exit 1），未設定 `--headless` 時自動切換為 Headless 模式。
  - `systemd --user`（`nanodesk-desktop.service`）與 `systemd`（`nanodesk-headless.service`）皆通過啟停驗證。
  - Windows 測試與 Android `arm64` 建置全數通過。

---

## Phase 4：產品部署與桌面整合（已驗收通過）

- **系統匣與背景常駐**：新增 `tray_linux.c/.h`（`dlopen` 載入 `libgtk-3.so.0` + `libayatana-appindicator3.so.1`，無需連結依賴），支援關閉視窗隱藏至系統匣常駐、從系統匣「顯示視窗」或「完整退出」。
- **登入自動啟動**：GUI 設定頁面新增「登入時自動啟動」開關，讀寫 `~/.config/autostart/nanodesk.desktop`。
- **應用程式啟動器與圖示**：新增 `deploy/linux/nanodesk.desktop` 與 `logo.png`（`256x256` PNG），通過 `desktop-file-validate` 與 `gtk-launch nanodesk` 實機啟動驗證。
- **自動化打包（`scripts/package-linux.sh`）**：產出 `amd64 .deb`（`3.5 MB`，`Depends` 僅含 `libc6, libstdc++6`，選用套件列於 `Recommends`）與 `.tar.gz`（`3.9 MB`）。
- **安裝、升級、移除與開機自啟實機驗收**：
  - `dpkg -i` `0.18.0` → 確認未自動啟用遠端服務（`disabled`）→ 升級 `0.18.1` → 移除 `dpkg -r`，`~/.config/nanodesk/state.json` SHA256 全程保持不變。
  - `systemctl enable nanodesk-headless` 後實際重開機 VM，開機後自動上線（`BOOT_ACTIVE=active`，ID `9859057042`），並驗證 `disable --now` 停用。

---

## 正式發布待辦清單

1. **套件與安裝打包**：提供 `.deb` / `.tar.gz` 發布包（包含 `nanodesk-linux`、systemd 單元檔與 `THIRD_PARTY_NOTICES`）。
2. **長時壓測**：於動態桌面／低頻寬情境進行長時固定 QP 碼率穩定性壓測（視需要補上動態 QP 微調）。
3. **後續平台擴展**：Wayland（PipeWire + Portal + `libei`）與 ARM64 實機驗證。
