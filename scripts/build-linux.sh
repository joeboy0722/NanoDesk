#!/usr/bin/env bash
set -euo pipefail

# NanoDesk Linux X11 PoC 原生建置腳本（於 Ubuntu / Debian Linux VM 內執行）

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT_BIN="${1:-$ROOT_DIR/nanodesk-linux}"

echo "=== 1. 檢查必要系統開發套件 ==="
MISSING=0
for hdr in X11/Xlib.h X11/extensions/XShm.h X11/extensions/Xrandr.h X11/extensions/XTest.h wels/codec_api.h SDL2/SDL.h SDL2/SDL_ttf.h; do
    if [ ! -f "/usr/include/$hdr" ] && [ ! -f "/usr/local/include/$hdr" ]; then
        echo "缺少標頭檔: $hdr"
        MISSING=1
    fi
done

if [ "$MISSING" -ne 0 ]; then
    echo ""
    echo "請先手動安裝必要依賴套件（Ubuntu / Debian）："
    echo "  sudo apt-get update"
    echo "  sudo apt-get install -y build-essential pkg-config libx11-dev libxext-dev libxrandr-dev libxtst-dev libopenh264-dev libopenh264-7 libsdl2-dev libsdl2-ttf-dev"
    exit 1
fi

if ! command -v go >/dev/null 2>&1; then
    echo "找不到 Go 編譯器，請先安裝 Go 1.25+"
    exit 1
fi

echo "=== 2. 檢查執行期 OpenH264 動態函式庫 ==="
if ldconfig -p | grep -q "libopenh264\.so"; then
    echo "✅ 已偵測到系統 libopenh264.so"
else
    echo "⚠️ 未於 ldconfig 偵測到 libopenh264.so；執行時請安裝 libopenh264-7 或設定 NANODESK_OPENH264_LIB=/path/to/libopenh264.so"
fi

echo "=== 3. 編譯 nanodesk-linux ==="
cd "$ROOT_DIR"
CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o "$OUT_BIN" ./app/cmd/nanodesk-linux

echo "✅ 建置完成: $OUT_BIN"
echo "範例執行："
echo "  DISPLAY=:0 $OUT_BIN --server https://<SERVER_HOST>:<PORT> --password <PASS> --auto-approve"
