# NanoDesk Linux Preview（統一執行檔）建置與使用說明

`nanodesk-linux` 為單一整合執行檔（目前僅支援 **x86_64 / X11**，Wayland 與 ARM64 尚未支援），依執行環境與旗標自動切換：
- **GUI 模式**（預設於 `DISPLAY` 存在時，或 `--gui`）：提供視窗控制端與被控端（動態載入 `libSDL2-2.0.so.0`、`libSDL2_ttf-2.0.so.0`、`libopenh264.so`），支援系統匣常駐與登入自動啟動。
- **CLI 被控端模式**（`--cli`）：僅執行 X11 被控端（`XShm` + `XTest` + `OpenH264` + `PulseAudio` + `X11 Selection`）。
- **Headless 模式**（`--headless` 或無 `DISPLAY` 自動切換）：**不載入任何 X11／Wayland／SDL2／影音函式庫**，僅提供 `/bin/sh`、檔案傳輸（可搭配 `--receive-dir` 指定接收目錄）與適用 MCP 工具。

---

## 1. 安裝方式（Preview）

### Debian / Ubuntu（`.deb`）
```bash
sudo dpkg -i NanoDesk-Linux-amd64-v0.18.0-preview.deb
# 若需啟用 GUI／影音／系統匣選用功能，再依需求補齊 Recommends 套件：
sudo apt-get install -f
```
> `.deb` 僅將 `libc6`、`libstdc++6` 列為強制依賴（`Depends`），Headless 環境無需安裝桌面與影音套件。

### 可攜式封存（`.tar.gz`）
```bash
tar -xzf NanoDesk-Linux-amd64-v0.18.0-preview.tar.gz
cd nanodesk_0.18.0_linux_amd64
./nanodesk-linux
```

---

## 2. 從原始碼建置（Ubuntu / Debian）

```bash
sudo apt-get update
sudo apt-get install -y build-essential pkg-config \
  libx11-dev libxext-dev libxrandr-dev libxtst-dev \
  libopenh264-dev libopenh264-7 libsdl2-dev libsdl2-ttf-dev
./scripts/build-linux.sh
```

---

## 3. 執行期依賴與授權／散布說明

| 元件 | 授權 | 載入方式 | 適用模式 | 散布與專利注意事項 |
| :--- | :--- | :--- | :--- | :--- |
| **X11 (`libX11`, `libXext`, `libXrandr`, `libXtst`, `libXfixes`)** | MIT | `dlopen` | GUI / CLI 被控端 | 動態載入系統既有函式庫，無須隨專案散布 |
| **SDL2 / SDL2_ttf** | zlib | `dlopen` | GUI 模式 | 與 MIT 完全相容；缺少時自動提示並可回退 CLI |
| **PulseAudio (`libpulse-simple.so.0`)** | LGPL-2.1 | `dlopen` | GUI / CLI 音訊 | 僅執行期動態載入，相容 MIT 散布 |
| **OpenH264 (`libopenh264.so`)** | BSD-2-Clause | `dlopen` | GUI / CLI 視訊 | 建議由終端用戶安裝系統套件或自 Cisco 官方下載，避免自行重新編譯散布 |
| **GTK3 / Ayatana AppIndicator3** | LGPL-2.1 / LGPL-3.0 | `dlopen` | GUI 系統匣 | 選用；缺少時仍可執行 GUI 視窗 |

> **Headless 環境**：無須安裝上述任何圖形或影音套件即可直接執行（`ldd` 僅依賴 `libc`、`libstdc++`、`libm`、`libgcc_s`）。

---

## 4. 常用指令與 systemd 服務

```bash
# 1. GUI 模式（自動讀取 ~/.config/nanodesk/state.json）
DISPLAY=:0 /usr/bin/nanodesk-linux

# 2. CLI 被控端模式
DISPLAY=:0 /usr/bin/nanodesk-linux --cli --server https://<SERVER>:<PORT> --password <PASS> --auto-approve

# 3. Headless 模式（指定檔案接收目錄）
/usr/bin/nanodesk-linux --headless --receive-dir /srv/nanodesk-files --server https://<SERVER>:<PORT> --password <PASS>
```

systemd 服務範本位於 `deploy/systemd/`：
- 桌面工作階段：`nanodesk-desktop.service`（安裝至 `~/.config/systemd/user/`）。
- Headless 伺服器：`nanodesk-headless.service`（安裝至 `/etc/systemd/system/`）。

---

## 5. 已知限制（v0.18.0 Preview）

- **僅支援 X11（x86_64）**：Wayland 與 ARM64 尚未支援。
- **跨平台檔案剪貼簿**：Linux → Windows 資料夾剪貼簿與超大型檔案剪貼簿（同步暫存逾時 30 秒）仍有限制，大型檔案或資料夾傳輸建議使用內建檔案傳輸工具（支援 Nautilus 作用中視窗／分頁目錄自動判斷）。
- **長時間碼率壓測**：OpenH264 固定 QP 控速已完成短時測試，長時間高動態／低頻寬壓測尚未完成。
