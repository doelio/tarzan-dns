#!/bin/sh
# Builds the macOS app and installs the Icon Composer icon into the bundle.
set -e
PATH=$PATH:$HOME/go/bin   # where "go install" puts the Wails CLI
cd "$(dirname "$0")/.."
ICTOOL="/Applications/Xcode.app/Contents/Applications/Icon Composer.app/Contents/Executables/ictool"
APP=build/bin/tarzanDNS.app

# Flat PNG of the icon, used by Wails for Windows/Linux and as the fallback.
"$ICTOOL" build/AppIcon.icon --export-image --output-file build/appicon.png \
  --platform macOS --rendition Default --width 1024 --height 1024 --scale 1 >/dev/null

wails build -platform "${1:-darwin/universal}" -ldflags "-X main.version=$(cat VERSION)"

# Compile the layered icon (Liquid Glass on macOS 26, .icns before that).
OUT=$(mktemp -d)
xcrun actool build/AppIcon.icon --compile "$OUT" --app-icon AppIcon --platform macosx \
  --minimum-deployment-target 11.0 --output-partial-info-plist "$OUT/partial.plist" >/dev/null
cp "$OUT/Assets.car" "$OUT/AppIcon.icns" "$APP/Contents/Resources/"
PB=/usr/libexec/PlistBuddy
$PB -c "Set :CFBundleIconFile AppIcon" "$APP/Contents/Info.plist"
$PB -c "Add :CFBundleIconName string AppIcon" "$APP/Contents/Info.plist" 2>/dev/null ||
  $PB -c "Set :CFBundleIconName AppIcon" "$APP/Contents/Info.plist"
rm -rf "$OUT"
codesign --force --deep -s - "$APP"
echo "Built $APP"
