#!/bin/sh
# Builds every platform, signs the update manifest and publishes the site.
#
#   scripts/release.sh 0.2.1
#
# Installed copies see the new version within a day and offer to update.
# Needs the release key (go run ./cmd/release keygen, done once) and
# CLOUDFLARE_API_TOKEN in the environment. With the gh CLI signed in, the
# same files also go to a GitHub release, which the Scoop manifest points at.
#
# Linux is built on another machine over ssh. Point LINUX_HOST at it
# (and LINUX_SSH at an ssh command, if not plain "ssh"); without it the
# release goes out for macOS and Windows only.
set -e
PATH=$PATH:$HOME/go/bin   # where "go install" puts the Wails CLI
cd "$(dirname "$0")/.."
[ -n "$1" ] && echo "$1" > VERSION
V=$(cat VERSION)
SSH=${LINUX_SSH:-ssh}
OUT=site/public/download
sed -i '' "s/\"productVersion\": \"[^\"]*\"/\"productVersion\": \"$V\"/" wails.json
sed -i '' "s/^export const version = .*/export const version = \"$V\";/" site/src/config.ts

go vet ./... && go test ./internal/...

sh scripts/build-mac.sh
wails build -platform windows/amd64 -ldflags "-X main.version=$V"

mkdir -p "$OUT" site/public/releases
# Linux files are only replaced when Linux is rebuilt below; otherwise the
# previous build stays downloadable instead of the links going dead.
rm -f "$OUT"/tarzanDNS-mac.zip "$OUT"/tarzanDNS-windows.exe
ditto -c -k --keepParent build/bin/tarzanDNS.app "$OUT/tarzanDNS-mac.zip"
cp build/bin/tarzanDNS.exe "$OUT/tarzanDNS-windows.exe"
set -- "darwin=$OUT/tarzanDNS-mac.zip" "windows-amd64=$OUT/tarzanDNS-windows.exe"

if [ -n "$LINUX_HOST" ]; then
  rsync -az --delete -e "$SSH" --exclude site --exclude build/bin --exclude .git --exclude docs ./ "$LINUX_HOST:tarzandns/"
  $SSH "$LINUX_HOST" 'export PATH=$PATH:/usr/local/go/bin:$HOME/go/bin; sh tarzandns/scripts/build-linux.sh'
  rm -f "$OUT"/tarzanDNS-linux-* "$OUT"/tarzand-linux-*
  rsync -az -e "$SSH" "$LINUX_HOST:tarzandns/build/bin/tarzanDNS-linux-*" "$LINUX_HOST:tarzandns/build/bin/tarzand-linux-*" "$OUT/"
  set -- "$@" "linux-amd64=$OUT/tarzanDNS-linux-amd64"
else
  echo "LINUX_HOST is not set: Linux keeps its previous build and is left out of the update manifest."
fi

go run ./cmd/release manifest -version "$V" -out site/public/releases/latest.json "$@"
# The list install.sh checks its download against.
(cd "$OUT" && shasum -a 256 tarzanDNS-* tarzand-* > SHA256SUMS)
# Scoop installs the Windows build from the GitHub release of this version.
WINSHA=$(shasum -a 256 "$OUT/tarzanDNS-windows.exe" | cut -d' ' -f1)
sed -i '' -e "s/\"version\": \"[^\"]*\"/\"version\": \"$V\"/" \
  -e "s|releases/download/v[0-9][^/]*/|releases/download/v$V/|" \
  -e "s/\"hash\": \"[^\"]*\"/\"hash\": \"$WINSHA\"/" bucket/tarzandns.json
(cd site && npm run deploy)
if command -v gh >/dev/null 2>&1; then
  git add VERSION wails.json site/src/config.ts site/public/releases/latest.json bucket/tarzandns.json
  git commit -m "Release $V" && git push
  gh release create "v$V" "$OUT"/tarzanDNS-* "$OUT"/tarzand-* "$OUT/SHA256SUMS" --title "tarzanDNS $V" --generate-notes
else
  echo "gh is not installed: commit, push and create the GitHub release v$V by hand."
fi
echo "Released $V"
