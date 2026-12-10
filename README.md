# tarzanDNS

Encrypted DNS for your whole computer, through European resolvers you pick.
When one stops answering, it swings to the next.

![Switching tarzanDNS on, adding a resolver and opening its details](docs/demo.gif)

Public resolvers keep leaving countries: OpenDNS and Quad9 left France, and
Cloudflare's 1.1.1.1 stops answering in Belgium on 2 January 2027. tarzanDNS
keeps several resolvers in play, so losing one does not take your internet
with it. Try it in the browser at [tarzandns.eu](https://tarzandns.eu).

## Install

**macOS and Linux**

    curl -fsSL https://tarzandns.eu/install.sh | sh

**Windows** ([Scoop](https://scoop.sh))

    scoop bucket add tarzandns https://github.com/doelio/tarzan-dns
    scoop install tarzandns

Or download a build from [tarzandns.eu](https://tarzandns.eu/#download) or the
[releases page](https://github.com/doelio/tarzan-dns/releases/latest). The
builds are not signed by Apple or Microsoft yet, so a downloaded copy shows a
warning the first time; [the site explains how to open it](https://tarzandns.eu/#open).
The two commands above avoid that warning.

Linux needs systemd-resolved. The app updates itself: it checks tarzandns.eu
once a day and verifies each update's Ed25519 signature. It has no account and
no telemetry.

## What it does

- **Encrypts every lookup** over DNS-over-HTTPS, TLS or QUIC. Your provider
  sees a connection to a resolver, not the names you ask for.
- **Fails over.** If the current resolver has not answered in 400 ms, the next
  one is asked too and the first answer wins.
- **Puts your settings back** when you disconnect or quit, and at the next
  launch after a crash.
- **Says who you are trusting.** 11 resolvers, 20 variants, each with its
  operator, country, logging policy and whether it applies court-ordered
  blocks (DNS4EU, NKSC and CERT.LV do).

It runs from the menu bar or notification area. Closing the window keeps it
running.

## Limits

- It changes DNS on the computer it runs on, not on your router or other
  devices.
- A VPN or mesh client that manages DNS itself (Tailscale MagicDNS, WARP)
  wins over it.
- Browsers with their own "secure DNS" turned on bypass the system resolver.

## Build from source

Needs Go 1.24+ and the [Wails](https://wails.io) CLI
(`go install github.com/wailsapp/wails/v2/cmd/wails@latest`).

    scripts/build-mac.sh                   # macOS
    wails build -platform windows/amd64    # Windows, also cross-builds from macOS
    scripts/build-linux.sh                 # Linux: needs libgtk-3-dev and libwebkit2gtk-4.1-dev

Tests: `go test ./...` talks to live resolvers; `-short` skips those.
`go run ./cmd/probe` checks every endpoint in the catalog,
`internal/catalog/providers.json`.

[docs/development.md](docs/development.md) covers how each platform sets DNS,
the landing page, the icon and how releases are made.

## Licence

[MIT](LICENSE). The bundled Allo typeface is under the SIL Open Font License.
