#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${1:-0.18.0}"
ARCH="amd64"
DIST_DIR="$ROOT_DIR/dist"
PKG_ROOT="$DIST_DIR/deb_build"
TAR_ROOT="$DIST_DIR/nanodesk_${VERSION}_linux_${ARCH}"

rm -rf "$PKG_ROOT" "$TAR_ROOT"
mkdir -p "$DIST_DIR"

echo "=== 1. 建置統一 Linux 執行檔 ==="
"$ROOT_DIR/scripts/build-linux.sh" "$DIST_DIR/nanodesk-linux"

echo "=== 2. 組裝 .deb 套件 (${VERSION}_${ARCH}) ==="
mkdir -p \
  "$PKG_ROOT/DEBIAN" \
  "$PKG_ROOT/usr/bin" \
  "$PKG_ROOT/usr/share/applications" \
  "$PKG_ROOT/usr/share/icons/hicolor/256x256/apps" \
  "$PKG_ROOT/lib/systemd/system" \
  "$PKG_ROOT/usr/lib/systemd/user" \
  "$PKG_ROOT/usr/share/doc/nanodesk"

install -m 0755 "$DIST_DIR/nanodesk-linux" "$PKG_ROOT/usr/bin/nanodesk-linux"
install -m 0644 "$ROOT_DIR/deploy/linux/nanodesk.desktop" "$PKG_ROOT/usr/share/applications/nanodesk.desktop"
install -m 0644 "$ROOT_DIR/logo.png" "$PKG_ROOT/usr/share/icons/hicolor/256x256/apps/nanodesk.png"
install -m 0644 "$ROOT_DIR/deploy/systemd/nanodesk-headless.service" "$PKG_ROOT/lib/systemd/system/nanodesk-headless.service"
install -m 0644 "$ROOT_DIR/deploy/systemd/nanodesk-desktop.service" "$PKG_ROOT/usr/lib/systemd/user/nanodesk-desktop.service"
install -m 0644 "$ROOT_DIR/app/cmd/nanodesk-linux/README.md" "$PKG_ROOT/usr/share/doc/nanodesk/README.md"
install -m 0644 "$ROOT_DIR/app/native/THIRD_PARTY_NOTICES.txt" "$PKG_ROOT/usr/share/doc/nanodesk/THIRD_PARTY_NOTICES.txt"
install -m 0644 "$ROOT_DIR/LICENSE" "$PKG_ROOT/usr/share/doc/nanodesk/copyright"

if command -v desktop-file-validate >/dev/null 2>&1; then
  desktop-file-validate "$PKG_ROOT/usr/share/applications/nanodesk.desktop"
fi

cat > "$PKG_ROOT/DEBIAN/control" <<EOF
Package: nanodesk
Version: ${VERSION}
Section: net
Priority: optional
Architecture: ${ARCH}
Maintainer: NanoDesk <nanodesk@local>
Depends: libc6, libstdc++6
Recommends: libx11-6, libxext6, libxrandr2, libxtst6, libxfixes3, libsdl2-2.0-0, libsdl2-ttf-2.0-0, libopenh264-7, libpulse0, libgtk-3-0, libayatana-appindicator3-1
Description: NanoDesk Remote Desktop (Unified GUI, CLI & Headless)
 NanoDesk Linux unified binary supporting SDL2 GUI controller/host,
 X11 CLI host, and zero-dependency Headless service mode.
EOF

cat > "$PKG_ROOT/DEBIAN/postinst" <<'EOF'
#!/bin/sh
set -e
if command -v gtk-update-icon-cache >/dev/null 2>&1; then
  gtk-update-icon-cache -q -t -f /usr/share/icons/hicolor || true
fi
if command -v update-desktop-database >/dev/null 2>&1; then
  update-desktop-database -q /usr/share/applications || true
fi
if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
  systemctl daemon-reload || true
fi
EOF
chmod 0755 "$PKG_ROOT/DEBIAN/postinst"

cat > "$PKG_ROOT/DEBIAN/prerm" <<'EOF'
#!/bin/sh
set -e
if [ "$1" = "remove" ] && command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
  systemctl stop nanodesk-headless.service >/dev/null 2>&1 || true
fi
EOF
chmod 0755 "$PKG_ROOT/DEBIAN/prerm"

DEB_OUT="$DIST_DIR/nanodesk_${VERSION}_${ARCH}.deb"
dpkg-deb --build --root-owner-group "$PKG_ROOT" "$DEB_OUT"

echo "=== 3. 組裝可攜式 .tar.gz 發布包 ==="
mkdir -p "$TAR_ROOT/systemd"
install -m 0755 "$DIST_DIR/nanodesk-linux" "$TAR_ROOT/nanodesk-linux"
install -m 0644 "$ROOT_DIR/deploy/linux/nanodesk.desktop" "$TAR_ROOT/nanodesk.desktop"
install -m 0644 "$ROOT_DIR/logo.png" "$TAR_ROOT/nanodesk.png"
install -m 0644 "$ROOT_DIR/deploy/systemd/nanodesk-headless.service" "$TAR_ROOT/systemd/nanodesk-headless.service"
install -m 0644 "$ROOT_DIR/deploy/systemd/nanodesk-desktop.service" "$TAR_ROOT/systemd/nanodesk-desktop.service"
install -m 0644 "$ROOT_DIR/app/cmd/nanodesk-linux/README.md" "$TAR_ROOT/README.md"
install -m 0644 "$ROOT_DIR/app/native/THIRD_PARTY_NOTICES.txt" "$TAR_ROOT/THIRD_PARTY_NOTICES.txt"
install -m 0644 "$ROOT_DIR/LICENSE" "$TAR_ROOT/LICENSE"

TAR_OUT="$DIST_DIR/nanodesk_${VERSION}_linux_${ARCH}.tar.gz"
tar -czf "$TAR_OUT" -C "$DIST_DIR" "nanodesk_${VERSION}_linux_${ARCH}"

rm -rf "$PKG_ROOT" "$TAR_ROOT" "$DIST_DIR/nanodesk-linux"
echo "✅ 打包完成："
ls -lh "$DEB_OUT" "$TAR_OUT"
