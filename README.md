# tarzanDNS

tarzanDNS encrypts every DNS lookup your computer makes and sends it to
European resolvers you pick. If one fails, it asks the next.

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

## Features

- Encrypts every lookup over DNS-over-HTTPS, TLS or QUIC.
- Asks the next resolver if the first has not answered in 400 ms.
- Restores your DNS settings when you disconnect or quit, or at the next
  launch after a crash.
- Shows each resolver's operator, country, logging policy and court-ordered
  blocks.

## Privacy

What a resolver or your internet provider can learn, and what tarzanDNS does
about it:

- **Your provider** sees an encrypted connection to a resolver, not the names
  you look up. It still sees the IP addresses of the sites you then visit; no
  DNS tool changes that.
- **Each lookup** is rebuilt before it leaves: only the name and record type
  are kept, it is padded to a multiple of 128 bytes
  ([RFC 8467](https://www.rfc-editor.org/rfc/rfc8467)) so its length does not
  reveal the name, and it tells the resolver not to pass your subnet on to
  other name servers ([RFC 7871](https://www.rfc-editor.org/rfc/rfc7871)).
- **Spread mode** assigns each website to one of your resolvers and keeps it
  there, so each resolver sees a share of your lookups and none sees all of
  them.
- **Oblivious DoH** ([RFC 9230](https://www.rfc-editor.org/rfc/rfc9230),
  `tarzand up -oblivious`) sends each lookup, sealed, through a relay. The
  relay sees your IP address and cannot read the lookup; the resolver reads
  the lookup and sees the relay's address. Relays: Numa (Germany) and sh2o
  (Spain). Resolvers: dnscry.pt in Frankfurt, Düsseldorf and Amsterdam. The
  two would have to share logs to link a name to you. Lookups take about
  100 ms instead of 30.

## Without a window

`tarzand` is the same engine with no interface, for a server, a Raspberry Pi
or a router. It reads the settings the app saves, or takes them as flags.

    curl -fsSLo tarzand https://tarzandns.eu/download/tarzand-linux-amd64 && chmod +x tarzand

Or build it for any platform (needs only Go; no GTK, no WebKit):

    git clone https://github.com/doelio/tarzan-dns && cd tarzan-dns
    CGO_ENABLED=0 go build ./cmd/tarzand

    tarzand up                          # saved settings; Ctrl-C restores the system DNS
    tarzand up -set dnssb:unfiltered,ffmuc:unfiltered -mode spread
    tarzand up -oblivious
    tarzand up -listen 0.0.0.0:53       # answer for the whole network, leave system DNS alone
    tarzand list
    tarzand restore                     # after a crash

With `-listen` it changes nothing on the machine, so it also runs where there
is no systemd-resolved: point `/etc/resolv.conf`, your DHCP server or your own
Unbound or Pi-hole at it. A systemd unit is in
[docs/development.md](docs/development.md#tarzand).

## Limits

- It sets DNS on this computer only, not on your router or other devices.
- A VPN or mesh client that manages DNS itself (Tailscale MagicDNS, WARP)
  wins over it.
- Browsers with their own "secure DNS" turned on bypass it.

## Build from source

Needs Go 1.26+ and the [Wails](https://wails.io) CLI
(`go install github.com/wailsapp/wails/v2/cmd/wails@latest`).

    scripts/build-mac.sh                   # macOS
    wails build -platform windows/amd64    # Windows, also cross-builds from macOS
    scripts/build-linux.sh                 # Linux: needs libgtk-3-dev and libwebkit2gtk-4.1-dev

Tests: `go test ./...` (`-short` skips the ones that need live resolvers).
More in [docs/development.md](docs/development.md).

## Licence

[MIT](LICENSE). The bundled Allo typeface is under the SIL Open Font License.
