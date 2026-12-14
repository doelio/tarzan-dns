<p align="center">
  <img src="docs/demo.gif" width="860" alt="tarzanDNS on a Mac: switching it off and on, adding a resolver, opening its details and hiding your IP address">
</p>

# tarzanDNS

Encrypted DNS through EU resolvers you pick. If one is down or blocked, you're
on the next one.

## Install

macOS and Linux:

    curl -fsSL https://tarzandns.eu/install.sh | sh

Windows, with [Scoop](https://scoop.sh):

    scoop bucket add tarzandns https://github.com/doelio/tarzan-dns
    scoop install tarzandns

Or download it from the [releases page](https://github.com/doelio/tarzan-dns/releases/latest).
The Windows build isn't signed yet, so SmartScreen asks once: More info, then
Run anyway.

## Why

<img src="docs/leaving.jpg" width="860" alt="A hooded figure walks past a row of doors: OpenDNS and Quad9 in France are broken open, it knocks on 1.1.1.1 in Belgium, and the last door has a question mark">

Public DNS services are being switched off country by country after court
orders. France lost OpenDNS and Quad9; Belgium loses OpenDNS on 17 December
and 1.1.1.1 on 2 January. With a few smaller EU resolvers lined up instead of
one big one, you're never stuck.

## How it works

<img src="docs/how.svg" width="860" alt="Your apps ask tarzanDNS on your computer; it sends the lookup encrypted to the first resolver, and if that one is down or blocked, to the next">

- Encrypts every lookup (DNS over HTTPS, TLS or QUIC)
- Next resolver after 400 ms without an answer
- **Hide my IP address**: lookups go through a relay (see below)
- **Spread mode**: each site sticks to one of your resolvers, so none of them
  sees everything
- **[Exceptions](https://tarzandns.eu/exceptions/)**: domains you leave to your
  network's own DNS, like a work intranet or your router's page
- **[Networks](https://tarzandns.eu/networks/)**: pause on a network you pick,
  on all Wi-Fi or on all wired networks; you're connected again when you leave
- Your old DNS settings come back when you quit (or at the next launch, after a
  crash)

No account, no telemetry. It checks tarzandns.eu once a day for updates, or
when you ask it to in the options.

## Hide my IP address

<img src="docs/odoh.svg" width="860" alt="You send a sealed lookup to a relay, which sees your IP but can't read it; the relay passes it to the resolver, which reads it but only sees the relay's IP">

Each lookup is also padded to 128 bytes, so its length gives nothing away
([RFC 8467](https://www.rfc-editor.org/rfc/rfc8467)), and asks the resolver not
to pass your subnet on ([RFC 7871](https://www.rfc-editor.org/rfc/rfc7871)).

## Without a window

`tarzand` is the same thing for a server, a Raspberry Pi or a router:

    tarzand up                          # use the app's saved settings
    tarzand up -mode spread             # spread mode
    tarzand up -oblivious               # hide your IP address
    tarzand up -listen 0.0.0.0:53       # answer for your whole network
    tarzand up -direct lan,corp.example # leave these to the network's own DNS
    tarzand restore                     # put the old DNS back

With `-listen` it leaves the machine's own DNS alone, so you can point Pi-hole,
AdGuard Home or your router at it. Get it with
`curl -fsSLo tarzand https://tarzandns.eu/download/tarzand-linux-amd64` or build
it with `CGO_ENABLED=0 go build ./cmd/tarzand`. There's a systemd unit in
[docs/development.md](docs/development.md#tarzand).

## Good to know

- It changes DNS on the computer it runs on, not on your phone or router. For
  the whole house, run `tarzand up -listen` on something that's always on.
- A VPN that handles DNS itself, or a browser with its own secure DNS, takes
  over from it.
- Your internet provider can't read your lookups, but still sees the addresses
  of the sites you visit.
- On Linux it needs systemd-resolved.

## Build from source

Needs Go 1.26+ and the [Wails](https://wails.io) CLI.

    scripts/build-mac.sh                   # macOS
    wails build -platform windows/amd64    # Windows, also from macOS
    scripts/build-linux.sh                 # Linux, needs libgtk-3-dev and libwebkit2gtk-4.1-dev

Tests: `go test ./...` (`-short` skips the ones that need the internet). More in
[docs/development.md](docs/development.md).

## Licence

[MIT](LICENSE). The bundled Allo typeface is under the SIL Open Font License.
