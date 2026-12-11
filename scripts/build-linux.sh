#!/bin/sh
# Run on a Linux machine: builds the binary and a .deb into build/bin.
# Needs Go, the Wails CLI, libgtk-3-dev and libwebkit2gtk-4.1-dev.
set -e
cd "$(dirname "$0")/.."
V=$(cat VERSION)
ARCH=$(dpkg --print-architecture)
wails build -tags webkit2_41 -ldflags "-X main.version=$V"
cp build/bin/tarzanDNS "build/bin/tarzanDNS-linux-$ARCH"
# The version without a window: no GTK or WebKit, one static file.
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$V" -o "build/bin/tarzand-linux-$ARCH" ./cmd/tarzand

D=$(mktemp -d)
install -Dm755 build/bin/tarzanDNS "$D/usr/bin/tarzandns"
install -Dm644 build/appicon.png "$D/usr/share/icons/hicolor/512x512/apps/tarzandns.png"
mkdir -p "$D/usr/share/applications" "$D/DEBIAN"
cat > "$D/usr/share/applications/tarzandns.desktop" <<DESKTOP
[Desktop Entry]
Type=Application
Name=tarzanDNS
Comment=Encrypted DNS through EU resolvers
Exec=tarzandns
Icon=tarzandns
Categories=Network;
StartupWMClass=tarzanDNS
DESKTOP
cat > "$D/DEBIAN/control" <<CONTROL
Package: tarzandns
Version: $V
Architecture: $ARCH
Maintainer: tarzanDNS <hello@tarzandns.eu>
Depends: libgtk-3-0t64 | libgtk-3-0, libwebkit2gtk-4.1-0, systemd-resolved | systemd (<< 251)
Recommends: polkitd | policykit-1
Section: net
Priority: optional
Homepage: https://tarzandns.eu
Description: Encrypted DNS through EU resolvers
 Sends DNS lookups over HTTPS, TLS or QUIC to EU resolvers you choose,
 and asks the next one if the first fails.
CONTROL
dpkg-deb --root-owner-group --build "$D" "build/bin/tarzanDNS-linux-$ARCH.deb" >/dev/null
rm -rf "$D"
ls -lh build/bin
