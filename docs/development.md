# Development notes

## How it works

1. A small forwarder runs inside the app and listens for plain DNS on the
   loopback interface.
2. **Connect** checks that your chosen resolvers answer, then points the
   operating system's DNS at the forwarder. Your previous settings are saved
   first.
3. Every lookup is forwarded over DNS-over-HTTPS, DNS-over-TLS or
   DNS-over-QUIC. By default the app measures each protocol a resolver offers
   and uses the quickest; Options lets you prefer one. If the current resolver
   is slow (400 ms) the next one is asked too and the first answer wins; a
   resolver that fails is rested for a while.
4. **Disconnect**, or quitting the app, puts your previous DNS settings back.
   If the app is killed, it restores them the next time it starts.

Three ways to use the set: **In order** (the first answers, the rest are
spares), **Fastest** (whichever is answering quickest) or **Spread** (each
website goes to one resolver of the set, so none sees every lookup). Answers are cached in memory only and never
written to disk.

### What leaves the computer

`upstream.Client.Exchange` does not forward a query as it arrived. `prepare`
builds a new one from the question and the flags that change the answer (RD,
CD, AD, DO), adds a client-subnet option of /0 so the resolver passes no part
of the address on, and pads it to a multiple of 128 bytes. `tidy` takes the
resolver's padding and subnet echo back out of the answer. HTTP requests carry
an empty User-Agent.

Mode `spread` ranks the resolvers per registered domain (rendezvous hashing
over a 16-byte key kept in `spread.key` beside the settings). A site's lookups
go to its first-ranked resolver; if that one is cooling down, to its second,
and no other site moves.

### Exceptions

`Settings.Direct` lists domains that skip the resolvers (what a VPN client
calls split tunnelling, for DNS). `proxy.Server.Resolve` passes a lookup for
one of them, or for anything under it, to the network's own DNS server as
plain DNS and does not cache the answer. `sysdns.NetworkServers` finds that
server while the system resolver points at the forwarder: on macOS from the
DHCP lease (`ipconfig getpacket`), on Windows from `DhcpNameServer` in the
registry, on Linux from the backup; servers that were set by hand before
tarzanDNS took over come first.

### Pausing on a network

`Settings.Pause` holds two switches (every Wi-Fi network, every wired one) and
a list of saved networks. From Connect to Disconnect `engine.watchNetwork`
looks at the network every four seconds, and only while there is a rule: on a
network to pause on it puts the system DNS back and stops the forwarder, and
on any other it starts again. Without a default route, behind a tunnel, or
before the router has been heard from, it leaves things as they are.

A network is told apart by its router's hardware address (`sysdns.Network.ID`,
from the ARP or neighbour table), not by its Wi-Fi name. macOS since 14 and
Windows 11 since 24H2 give the name only to programs allowed to read the
computer's location, and asking for that would be odd for this app. The
address needs no permission and works for a cable too; the user names saved
networks themselves. Where the system still reveals the Wi-Fi name it is used
as the first name.

### Oblivious DoH

`internal/upstream/odoh.go` implements the client side of RFC 9230 on Go's
`crypto/hpke` (X25519, HKDF-SHA256, AES-128-GCM, the one suite resolvers
publish). Relays and targets are in `internal/catalog/oblivious.json`, taken
from the DNSCrypt project's public lists; no relay is run by the operator of a
target. A client stays on one relay until it fails, so one relay learns the
address, not all of them. The target's key is fetched from
`/.well-known/odohconfigs` directly (the target sees the address then, and no
question), kept six hours, and fetched again when a sealed query is rejected.
`go test ./internal/upstream -run ODoHLive` runs a query through every
relay and target pair.

### tarzand

`cmd/tarzand` drives `internal/engine`, the same code the app's window drives,
and links no GUI library (`CGO_ENABLED=0` builds it for any platform). As a
service on Linux:

    [Unit]
    Description=tarzanDNS
    After=network-online.target
    Wants=network-online.target

    [Service]
    Environment=XDG_CONFIG_HOME=/etc
    ExecStart=/usr/local/bin/tarzand up -quiet
    Restart=on-failure

    [Install]
    WantedBy=multi-user.target

Settings are then read from `/etc/tarzanDNS/settings.json` (the defaults if
there is none). systemd stops it with SIGTERM, on which it puts the previous
DNS settings back. Add `-listen 127.0.0.1:53` on a system without
systemd-resolved.

## Resolvers

The catalog is `internal/catalog/providers.json`, built from the
[eualternative.eu list](https://eualternative.eu/guides/quad9-alternatives/)
and each operator's own documentation: DNS.SB, dnsforge, le_dns, AdGuard DNS,
DNSBunker, Applied Privacy, FFMUC, Digitalcourage, DNS4EU, NKSC (Lithuania)
and CERT.LV (Latvia). Added in December 2026, from the operators' pages and
checked with `go run ./cmd/probe`: UncensoredDNS (Denmark), CZ.NIC ODVR
(Czechia), Restena (Luxembourg), DNS4ALL (Netherlands), FDN, Aquilenet and La
Contre-Voie (France) and dismail.de (Germany). A resolver goes in when its
operator sits in the EU, says so, and documents the endpoints; one that
applies blocking orders gets a caveat.

## Platform notes

- **macOS**: listens on port 53 and filters to loopback senders (macOS only
  allows unprivileged processes to bind low ports on the wildcard address).
  DNS is set per network service with `networksetup`; if that is refused, the
  system password dialog appears once. VPN and tunnel services are left alone.
- **Windows**: sets DNS on connected physical adapters through PowerShell,
  which shows a UAC prompt on connect and disconnect.
- **Linux**: requires systemd-resolved. Uses `resolvectl` per default-route
  interface and `resolvectl revert` to undo; falls back to port 5354 when
  port 53 is not permitted. On distros that only ship WebKitGTK 4.1, build
  with `-tags webkit2_41`.

## Icon

`build/AppIcon.icon` is an Icon Composer document (open it in Icon Composer,
which ships with Xcode 26). `scripts/build-mac.sh` compiles it into the app
bundle with `actool` and exports the flat PNG used on Windows and Linux. The
vine layer's vector source is `build/icon-src/vine.svg`; re-render it with
`swift tools/svg2png.swift build/icon-src/vine.svg build/AppIcon.icon/Assets/vine.png 2048`.

## Landing page

`site/` is an Astro site, published at https://tarzandns.eu in English,
French, Spanish, Dutch and German (`site/src/i18n/*.json`; the app's own
strings are in `frontend/lang/*.js`). The resolver table reads
`internal/catalog/providers.json` and `site/src/resolvers.ts`. The working
copy of the app in the hero is generated from `frontend/` on every build by
`site/scripts/demo.mjs`.

It is deployed to Cloudflare as static files only. There is no Worker script,
so no request runs billable code. Three zone settings do the rest, set through
the API rather than in this repository:

- a redirect rule sending `www.tarzandns.eu` to the bare domain,
- "Always Use HTTPS",
- a rate limit on `/download/` (15 requests per 10 seconds per address).

`/exceptions/` and `/networks/` explain those two settings (`Feature.astro`,
listed in `site/src/features.ts`, drawn by `FeatureScene.astro`). A new page
also needs its addresses in `site/public/sitemap.xml`, which is kept by hand.

### The DNS check

`/check/` and the pages about each switch-off show which DNS service the
visitor's device uses. The browser looks up a random name under
`ask.tarzandns.eu`; `cmd/whoasks` is the authoritative server for that zone,
so the lookup reaches it from the visitor's resolver, and the page then asks
it over HTTPS which addresses came for the name. It is the one part of the
site that is not a static file, and it does not run on Cloudflare. It needs:

- `whoasks` running somewhere with port 53 open (UDP and TCP), and its
  `-http` side behind a reverse proxy that adds HTTPS,
- an A record `whoasks.tarzandns.eu` pointing at that machine, and an NS
  record delegating `ask.tarzandns.eu` to `whoasks.tarzandns.eu`.

Both names are in `site/src/config.ts`. Under `npm run dev` there is no such
server, so the check plays a result back instead: add `?as=cloudflare` (or
`opendns`, `quad9`, `google`, `other`, `none`, `error`) to the address, or use
the links the box shows in development.

## Releasing

    LINUX_HOST=user@linux-machine scripts/release.sh 0.2.1

builds macOS and Windows here and Linux on that machine, signs the update
manifest (`site/public/releases/latest.json`), writes
`download/SHA256SUMS` for `install.sh`, deploys the site, updates the Scoop
manifest in `bucket/`, pushes, and creates the GitHub release. It needs
`CLOUDFLARE_API_TOKEN` in the environment and the `gh` CLI signed in.
Installed copies read the manifest once a day and show an update button; the
app downloads the build, checks its Ed25519 signature and hash, swaps itself
and restarts.

The signing key is in `~/.config/tarzandns-release/ed25519.key`, outside the
repository. Back it up: without it no installed copy accepts another update,
and whoever has it can ship code to all of them. `go run ./cmd/updatecheck`
verifies the live manifest and download the way an installed copy would.

### Signing the macOS build

`scripts/build-mac.sh` signs with a Developer ID certificate and notarises
when these are set, and falls back to an ad-hoc signature when they are not:

    export MAC_SIGN_IDENTITY="Developer ID Application: Name (TEAMID)"
    export MAC_NOTARY_PROFILE=tarzandns

One-time setup on the release machine: a "Developer ID Application"
certificate and its private key in a keychain `codesign` can use, and
notarisation credentials saved with `xcrun notarytool store-credentials
tarzandns` (either an App Store Connect API key via `--key`, `--key-id` and
`--issuer`, or `--apple-id`, `--team-id` and an app-specific password).

On the current release machine the key sits in a dedicated keychain in
`~/.config/tarzandns-release/`, and `. ~/.config/tarzandns-release/mac-signing.env`
unlocks it and sets the variables. Back that directory up with the update
key; none of it belongs in the repository.

The Windows build carries no Microsoft signature yet, so SmartScreen warns
before first launch of a downloaded copy.
