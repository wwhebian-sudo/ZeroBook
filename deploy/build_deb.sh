#!/bin/sh
set -eu

VERSION="${1:-1.0.0}"
STAGE="$(mktemp -d)"
trap 'rm -rf "$STAGE"' EXIT

APP_DIR="$STAGE/usr/share/APPLaunch/apps/zerobook"
mkdir -p "$STAGE/DEBIAN" \
         "$APP_DIR" \
         "$STAGE/usr/share/APPLaunch/applications" \
         "$STAGE/usr/share/APPLaunch/share/images"

cat > "$STAGE/DEBIAN/control" <<EOF
Package: zerobook
Version: ${VERSION}
Section: utils
Priority: optional
Architecture: arm64
Maintainer: wwhebian-sudo <wwhebian-sudo@users.noreply.github.com>
Recommends: fonts-noto-cjk, poppler-utils, p7zip-full
Description: Fast pocket e-book and comic reader for CardputerZero
 Lightweight native Go framebuffer e-book and comic reader supporting
 TXT, MD, EPUB, MOBI/AZW3, FB2, PDF, DOCX, RTF, HTML, CBZ, CBR and 7Z
 with CJK typography, disk-cached pagination, themes, search, backlight
 control and built-in LAN drag-and-drop book uploader.
EOF

cp ./zerobook "$APP_DIR/zerobook"
cp ./deploy/run.sh "$APP_DIR/run.sh"
cp ./deploy/zerobook.desktop "$STAGE/usr/share/APPLaunch/applications/zerobook.desktop"
cp ./assets/zerobook.png "$STAGE/usr/share/APPLaunch/share/images/zerobook.png"

chmod 0755 "$STAGE" "$APP_DIR/zerobook" "$APP_DIR/run.sh"
chmod 0644 "$STAGE/usr/share/APPLaunch/applications/zerobook.desktop" \
           "$STAGE/usr/share/APPLaunch/share/images/zerobook.png"

OUT="zerobook_${VERSION}_arm64.deb"
dpkg-deb --root-owner-group --build "$STAGE" "$OUT"
echo "Built $OUT"
