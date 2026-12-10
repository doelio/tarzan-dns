#!/bin/sh
# Builds the macOS app, installs the Icon Composer icon into the bundle and
# signs it (see the end of this file for the two variables that control that).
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

# Signing. With MAC_SIGN_IDENTITY set to a "Developer ID Application: ..."
# certificate in the keychain, the app is signed for distribution; with
# MAC_NOTARY_PROFILE also set (a profile saved by "xcrun notarytool
# store-credentials"), Apple notarises it and the ticket is stapled on, so
# it opens without a Gatekeeper warning. Without either it gets an ad-hoc
# signature, which Apple Silicon needs to run it at all.
if [ -n "$MAC_SIGN_IDENTITY" ]; then
  codesign --force --options runtime --timestamp -s "$MAC_SIGN_IDENTITY" "$APP"
  codesign --verify --strict --verbose=2 "$APP"
  if [ -n "$MAC_NOTARY_PROFILE" ]; then
    ZIP=$(mktemp -d)/tarzanDNS.zip
    ditto -c -k --keepParent "$APP" "$ZIP"
    xcrun notarytool submit "$ZIP" --keychain-profile "$MAC_NOTARY_PROFILE" --wait
    xcrun stapler staple "$APP"
    spctl --assess --type execute --verbose=2 "$APP"
    rm -rf "$(dirname "$ZIP")"
  else
    echo "MAC_NOTARY_PROFILE is not set: signed but not notarised, macOS will still warn."
  fi
else
  codesign --force --deep -s - "$APP"
  echo "MAC_SIGN_IDENTITY is not set: ad-hoc signature only."
fi
echo "Built $APP"
