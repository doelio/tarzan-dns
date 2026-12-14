// Builds public/demo: the app's real interface with a stand-in backend, so
// the landing page can show a working copy of the window. Nothing in it
// touches DNS; the switch only changes what the page shows.
import { cpSync, rmSync, readFileSync, writeFileSync } from "node:fs";

const out = "public/demo";
rmSync(out, { recursive: true, force: true });
cpSync("../frontend", out, { recursive: true });
rmSync(out + "/fonts", { recursive: true, force: true });

const catalog = readFileSync("../internal/catalog/providers.json", "utf8");
const version = readFileSync("../VERSION", "utf8").trim();
const oblivious = readFileSync("../internal/catalog/oblivious.json", "utf8");

writeFileSync(out + "/mock.js", `// Stand-in for the app's Go backend.
(() => {
  const lang = new URLSearchParams(location.search).get("lang");
  if (lang) { try { localStorage.setItem("tz.lang", lang); } catch (_) {} }
  const cat = ${catalog.trim()};
  const obl = ${oblivious.trim()};
  const speed = { dnssb: 24, ffmuc: 31, ledns: 20, dnsforge: 28, adguard: 21, dnsbunker: 23, appliedprivacy: 38, digitalcourage: 30, dns4eu: 19, nksc: 48, certlv: 50, uncensoreddns: 33, cznic: 36, restena: 24, dns4all: 21, fdn: 22, aquilenet: 31, lacontrevoie: 32, dismail: 30 };
  const ms = new Proxy(speed, { get: (o, k) => o[k] || 30 }); // any resolver added since gets a plain figure
  const p = (navigator.userAgentData && navigator.userAgentData.platform) || navigator.platform || "";
  const os = /win/i.test(p) ? "windows" : /linux|x11/i.test(p) && !/android/i.test(navigator.userAgent) ? "linux" : "darwin";
  let settings = { selection: ["dnssb:unfiltered", "ffmuc:unfiltered", "ledns:unfiltered"], mode: "priority", protocol: "auto", direct: [], pause: { wifi: false, wired: false, networks: [] } };
  // The network the stand-in computer is on. Pausing on it works like the real thing.
  const net = { kind: "wifi", id: "02:00:00:00:00:01", name: "" };
  const saved = () => settings.pause.networks.find((n) => n.id === net.id);
  const paused = () => on && (settings.pause.wifi || !!saved());
  let on = true, queries = 1284, hits = 526;
  const wait = (t) => new Promise((r) => setTimeout(r, t));
  const find = (key) => {
    const [pid, vid] = key.split(":");
    const prov = cat.find((x) => x.id === pid);
    return prov && { prov, variant: prov.variants.find((v) => v.id === vid) || prov.variants[0] };
  };
  const status = () => {
    const up = on && !paused();
    return Object.assign(running(up), { paused: paused(), pausedOn: (saved() || {}).name || "", pausedKind: net.kind });
  };
  const running = (on) => {
    const ups = on && settings.oblivious ? obl.targets.map((x, i) => ({ key: "oblivious:" + x.id, label: x.name, served: i ? 0 : queries - hits, ms: 92 + 9 * i, proto: "ODoH", healthy: true, error: "" }))
      : on ? settings.selection.map(find).filter(Boolean).map(({ prov, variant }, i) => {
      const can = { DoH: !!variant.doh, DoT: !!variant.dotHost, DoQ: !!variant.doq };
      const proto = can[settings.protocol] ? settings.protocol : can.DoQ ? "DoQ" : can.DoH ? "DoH" : "DoT";
      return { key: prov.id + ":" + variant.id, label: prov.name, served: i ? 3 : queries - hits, ms: ms[prov.id] + (proto === "DoQ" ? -3 : 0), proto, healthy: true, error: "" };
    }) : [];
    let active = ups[0];
    if (settings.mode === "fastest") for (const u of ups) if (u.ms < active.ms) active = u;
    if (on) { const n = Math.floor(Math.random() * 4); queries += n; hits += Math.random() < .4 ? Math.min(n, 1) : 0; }
    return { connected: on, listen: "127.0.0.1:53", warning: "", since: 0, recovered: false, os, version: "${version}", update: "",
      stats: { queries: on ? queries : 0, cacheHits: on ? hits : 0, failures: 0, active: active ? active.key : "", upstreams: ups } };
  };
  window.go = { main: { App: {
    GetCatalog: async () => cat,
    GetSettings: async () => settings,
    GetOblivious: async () => obl,
    SaveSettings: async (s) => { settings = s; },
    GetStatus: async () => status(),
    Connect: async (s) => {
      if (s) settings = s;
      if (!settings.selection.length && !settings.oblivious) throw new Error("E_PICK_ONE");
      await wait(650); on = true; return status();
    },
    Disconnect: async () => { await wait(250); on = false; return status(); },
    Probe: async () => {
      await wait(900);
      return cat.flatMap((x) => x.variants.map((v) => ({ key: x.id + ":" + v.id, doh: v.doh ? ms[x.id] + 6 : -1, dot: v.dotHost ? ms[x.id] + 2 : -1, doq: v.doq ? ms[x.id] - 3 : -1, error: "" })));
    },
    OpenURL: async (url) => { window.open(url, "_blank", "noopener"); },
    OpenReleases: async () => { window.open("https://github.com/doelio/tarzan-dns/releases", "_blank", "noopener"); },
    SetLanguage: async () => {},
    GetNetwork: async () => net,
    CheckUpdate: async () => { await wait(700); return ""; },
    InstallUpdate: async () => {},
    ShowWindow: async () => {},
  } } };

  // The list scrolls only after someone has clicked into the window, so a
  // page scroll that passes over it is never captured.
  addEventListener("pointerdown", () => document.documentElement.classList.add("engaged"));
  document.documentElement.addEventListener("mouseleave", () => document.documentElement.classList.remove("engaged"));
})();
`);

writeFileSync(out + "/demo.css", `/* Only for the copy shown on the website. */
@font-face { font-family: "Allo"; src: url("/fonts/Allo.woff2") format("woff2"); font-weight: 100 900; font-display: block; }
body { background: #1b1b1d; }\n.control { position: relative; }
:root[data-os="mac"] { --left: #242426; }
:root[data-os="windows"] { --left: #202020; }
html:not(.engaged) .scroll { overflow: hidden; }
/* window buttons, as macOS draws them */
:root[data-os="mac"] .control::before {
  content: ""; position: absolute; top: 19px; left: 20px; width: 12px; height: 12px; border-radius: 50%;
  background: #ff5f57; box-shadow: 20px 0 #febc2e, 40px 0 #28c840;
}
`);

let html = readFileSync(out + "/index.html", "utf8");
html = html
  .replace('<link rel="stylesheet" href="style.css">', '<link rel="stylesheet" href="style.css">\n  <link rel="stylesheet" href="demo.css">\n  <meta name="robots" content="noindex">')
  .replace('<script src="lang/en.js">', '<script src="mock.js"></script>\n  <script src="lang/en.js">');
writeFileSync(out + "/index.html", html);
console.log("demo: wrote " + out);
