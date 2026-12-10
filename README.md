# tarzanDNS

Encrypted DNS for your whole computer, through European resolvers you pick.
When one stops answering, it swings to the next.

![Switching tarzanDNS on, adding a resolver and opening its details](docs/demo.gif)

Try it in the browser at [tarzandns.eu](https://tarzandns.eu).

## Install

**macOS and Linux**

    curl -fsSL https://tarzandns.eu/install.sh | sh

**Windows** ([Scoop](https://scoop.sh))

    scoop bucket add tarzandns https://github.com/doelio/tarzan-dns
    scoop install tarzandns

Or download a build from [tarzandns.eu](https://tarzandns.eu/#download) or the
[releases page](https://github.com/doelio/tarzan-dns/releases/latest). The
macOS build is signed and notarised by Apple. The Windows build is not signed
by Microsoft yet, so SmartScreen warns the first time; the site's Download tab
says what to allow.

Linux needs systemd-resolved. The app checks tarzandns.eu once a day for
updates. No account, no telemetry.

## What it does

- Encrypts every lookup over DNS-over-HTTPS, TLS or QUIC.
- Fails over: if a resolver has not answered in 400 ms, the next one is asked
  too.
- Puts your DNS settings back when you disconnect or quit, or at the next
  launch after a crash.
- Shows each resolver's operator, country, logging policy and court-ordered
  blocks.

## Limits

- It sets DNS on this computer only, not on your router or other devices.
- A VPN or mesh client that manages DNS itself (Tailscale MagicDNS, WARP)
  wins over it.
- Browsers with their own "secure DNS" turned on bypass it.

## Build from source

Needs Go 1.24+ and the [Wails](https://wails.io) CLI
(`go install github.com/wailsapp/wails/v2/cmd/wails@latest`).

    scripts/build-mac.sh                   # macOS
    wails build -platform windows/amd64    # Windows, also cross-builds from macOS
    scripts/build-linux.sh                 # Linux: needs libgtk-3-dev and libwebkit2gtk-4.1-dev

Tests: `go test ./...` (`-short` skips the ones that need live resolvers).
More in [docs/development.md](docs/development.md).

## Licence

[MIT](LICENSE). The bundled Allo typeface is under the SIL Open Font License.
