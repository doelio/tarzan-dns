#!/bin/sh
# Installs tarzanDNS on macOS or Linux.
#
#   curl -fsSL https://tarzandns.eu/install.sh | sh
#
# It downloads the current build from tarzandns.eu, checks it against the
# published SHA-256 list, and puts it in /Applications (macOS), installs the
# .deb (Debian, Ubuntu), or copies the binary to ~/.local/bin (other Linux).
# Source: https://github.com/doelio/tarzan-dns
set -eu
BASE=${TARZANDNS_BASE:-https://tarzandns.eu/download}
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

fetch() { curl -fsSL --proto '=https' --tlsv1.2 "$1" -o "$2"; }
sha() { if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1"; else shasum -a 256 "$1"; fi | cut -d' ' -f1; }
get() {
  echo "Downloading $1"
  fetch "$BASE/$1" "$TMP/$1"
  want=$(awk -v f="$1" '$2 == f || $2 == "*" f { print $1 }' "$TMP/SHA256SUMS")
  [ -n "$want" ] || { echo "No checksum published for $1." >&2; exit 1; }
  [ "$(sha "$TMP/$1")" = "$want" ] || { echo "Checksum mismatch for $1; nothing was installed." >&2; exit 1; }
}

fetch "$BASE/SHA256SUMS" "$TMP/SHA256SUMS"
case "$(uname -s)" in
Darwin)
  get tarzanDNS-mac.zip
  ditto -x -k "$TMP/tarzanDNS-mac.zip" "$TMP/app"
  DEST=${TARZANDNS_DEST:-/Applications}
  [ -w "$DEST" ] || { DEST="$HOME/Applications"; mkdir -p "$DEST"; }
  osascript -e 'quit app "tarzanDNS"' >/dev/null 2>&1 || true
  rm -rf "$DEST/tarzanDNS.app"
  mv "$TMP/app/tarzanDNS.app" "$DEST/"
  echo "Installed $DEST/tarzanDNS.app"
  open "$DEST/tarzanDNS.app"
  ;;
Linux)
  case "$(uname -m)" in
  x86_64 | amd64) ;;
  *) echo "Only 64-bit Intel/AMD builds exist so far. Build from source: https://github.com/doelio/tarzan-dns" >&2; exit 1 ;;
  esac
  if command -v apt-get >/dev/null 2>&1; then
    get tarzanDNS-linux-amd64.deb
    chmod 644 "$TMP/tarzanDNS-linux-amd64.deb"; chmod 755 "$TMP"
    echo "Installing the package (asks for your password)"
    sudo apt-get install -y "$TMP/tarzanDNS-linux-amd64.deb"
    echo "Installed. Start tarzanDNS from your applications menu."
  else
    get tarzanDNS-linux-amd64
    mkdir -p "$HOME/.local/bin"
    install -m 755 "$TMP/tarzanDNS-linux-amd64" "$HOME/.local/bin/tarzandns"
    echo "Installed $HOME/.local/bin/tarzandns"
    echo "It needs GTK 3, WebKitGTK 4.1 and systemd-resolved from your distribution."
  fi
  ;;
*)
  echo "This script covers macOS and Linux. Windows: https://tarzandns.eu" >&2; exit 1 ;;
esac
