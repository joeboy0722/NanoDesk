## ⚠️ 重要聲明與免責條款 (Disclaimer)
*當您下載並使用本專案之任何編譯成品（包含但不限於 NanoDesk 相關執行檔、APK 與 Linux 套件）時，即代表您已閱讀並完全同意以下條款：*

1. **授權模式**：本專案採用 MIT License 開源授權。
2. **按現狀提供 (AS IS)**：本軟體由作者基於個人技術分享免費提供，*不提供任何形式的明示或暗示保證*。
3. **作者完全免責**：本軟體涉及遠端桌面與系統操控相關操作。在任何情況下，對於因使用或無法使用本軟體而產生的任何直接、間接、附帶、特別或衍生性損害（包括但不限於連線中斷、連線失敗、資訊安全漏洞、營業損失、資料遺失或業務中斷），*原作者均不承擔任何法律與損害賠償責任*。使用者須自行承擔所有操作、網路安全與資安風險。

## 🚨 版本與相容性說明

- **新增 Linux Preview（x86_64 / X11）**：v0.18.0 正式加入 Linux 原生統一執行檔（Preview），與 v0.17.0 Windows APP、Android APP、Server 保持通訊協定與 `clip_*` 剪貼簿協議完全相容。
- **全平台統一自 v0.18.0 原始碼建置**：`NanoDesk-App.exe`、`NanoDesk-Server.exe`、Android APK（`arm64-v8a`／`x86_64`）與 Linux Preview（`amd64`）皆自 v0.18.0 原始碼建置；既有平台維持與 v0.17.0 完全相同的通訊協議、設定格式與身分識別。
- **Web Client**：維持自 v0.17.0 起之選用維護策略（保留 `web/` 原始碼，可用 `.\build.ps1 -WebOnly` 獨立建置）。

## 更新內容（Linux Preview）

1. **統一 Linux 執行檔（GUI 控制端＋被控端＋CLI＋Headless）**：
   - **GUI 模式**：SDL2／SDL2_ttf 原生視窗，支援多標籤頁、雙向畫面與鍵鼠輸入、系統匣背景常駐（GTK3／AppIndicator3）、登入自動啟動（XDG Autostart）與完整設定／MCP 授權管理介面。
   - **X11 被控端**：支援 `XShm` + `XRandR` 多螢幕擷取、`XTest` 鍵鼠輸入、VA-API 探測與 `libopenh264` 軟體編碼備援、`PulseAudio/PipeWire` 雙向音訊。
   - **Headless 模式**：無 `DISPLAY` 或指定 `--headless` 時不載入任何桌面與影音函式庫（`ldd` 僅依賴 `libc`/`libstdc++`/`libm`/`libgcc_s`），提供 `/bin/sh`、檔案傳輸（`--receive-dir`）與適用 MCP 工具，附 `systemd` 服務範本。
2. **Nautilus 作用中目錄與剪貼簿整合**：
   - 檔案傳輸工具可自動偵測目前作用中 Nautilus（GNOME Files）視窗／分頁目錄，無開啟時回退至桌面目錄。
   - 支援 X11 Selection Ownership（文字、PNG、檔案 URI）。
3. **打包與安裝方式**：
   - 提供 `NanoDesk-Linux-amd64-v0.18.0-preview.deb`（僅將 `libc6`、`libstdc++6` 列為 `Depends`，X11／SDL2／OpenH264／PulseAudio／AppIndicator3 列為選用 `Recommends`）與可攜式 `NanoDesk-Linux-amd64-v0.18.0-preview.tar.gz`。

## 安裝方式（Linux Preview）

```bash
# .deb 安裝（Ubuntu / Debian amd64）
sudo dpkg -i NanoDesk-Linux-amd64-v0.18.0-preview.deb
sudo apt-get install -f   # GUI 環境補齊選用 Recommends 套件；Headless 可略過

# 或使用 .tar.gz 可攜包
tar -xzf NanoDesk-Linux-amd64-v0.18.0-preview.tar.gz
```

## 下載

- **NanoDesk-Linux-amd64-v0.18.0-preview.deb** — Linux amd64（X11 Preview）Debian／Ubuntu 安裝包（4,076,986 bytes，SHA-256 `DB5B81B13A20BF8041B5CDBEECBBE070D906E02AB2DA7E50B6E7F61D3A35EBB0`）。
- **NanoDesk-Linux-amd64-v0.18.0-preview.tar.gz** — Linux amd64（X11 Preview）可攜式發布包（4,603,334 bytes，SHA-256 `8F5201655418951DC634DE4D0904489B554B74729DECF514615EE55B2812A622`）。
- **NanoDesk-App.exe** — Windows 原生 APP（9,179,136 bytes，SHA-256 `B19EFA2F988C8F0478D4D9B0FBF39465F216A03602C60D180E279F9D8397AA52`）。
- **NanoDesk-Server.exe** — 自架固定 ID／中繼伺服器（8,315,392 bytes，SHA-256 `1417546923CB2CB475B8D58F3B96678ED419091005336371F4CCA6445EBFCCC4`）。
- **app-arm64-v8a-release.apk** — Android ARM64 APK（7,208,198 bytes，SHA-256 `677D7CE7656FDB382D8695FD16A6FB0FEEDE8DEB0518BE71590165632F97EF7E`）。
- **app-x86_64-release.apk** — Android x86_64 APK（7,714,144 bytes，SHA-256 `5B54901B5F49BB7F048F11F5A4E92642D435B856E1EABDB530AEF8102A1DA90F`）。
- **LICENSE** — MIT 授權條款（第三方聲明詳見 [THIRD_PARTY_NOTICES.txt](https://github.com/joeboy0722/NanoDesk/blob/v0.18.0/app/native/THIRD_PARTY_NOTICES.txt)）。

## 已知限制（Linux Preview）

- **僅支援 X11（x86_64）**：Wayland 與 ARM64 尚未支援。
- **Linux → Windows 資料夾剪貼簿**：跨平台資料夾 `Ctrl+C`／`Ctrl+V` 仍有限制，建議改用內建檔案傳輸工具。
- **超大型檔案剪貼簿逾時**：Linux 端無 OLE 延遲讀取機制，採 `/tmp` 同步暫存，超過 30 秒之大檔會逾時，請改用檔案傳輸工具。
- **長時間碼率壓測未完成**：OpenH264 固定 QP 控速已完成短時與 10 秒測試，長時間高動態／低頻寬壓測尚未完成。

- [使用方式](https://github.com/joeboy0722/NanoDesk/blob/v0.18.0/README.md)
- [Linux 使用說明](https://github.com/joeboy0722/NanoDesk/blob/v0.18.0/app/cmd/nanodesk-linux/README.md)
- [App 使用手冊](https://github.com/joeboy0722/NanoDesk/blob/v0.18.0/app/README.md)
- [MCP 操作說明與工具](https://github.com/joeboy0722/NanoDesk/blob/v0.18.0/docs/MCP.md)
- [MIT LICENSE](https://github.com/joeboy0722/NanoDesk/blob/v0.18.0/LICENSE)
