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

Two ways to use the set: **In order** (the first answers, the rest are spares)
or **Fastest** (whichever is answering quickest). The recent-lookups list is
held in memory only and never written to disk.

## Resolvers

The catalog is `internal/catalog/providers.json`, built from the
[eualternative.eu list](https://eualternative.eu/guides/quad9-alternatives/)
and each operator's own documentation: DNS.SB, dnsforge, le_dns, AdGuard DNS,
DNSBunker, Applied Privacy, FFMUC, Digitalcourage, DNS4EU, NKSC (Lithuania)
and CERT.LV (Latvia).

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
