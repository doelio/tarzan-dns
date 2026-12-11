(() => {
  const api = window.go.main.App;
  const $ = (id) => document.getElementById(id);

  const PROTO_NAMES = { DoH: "HTTPS", DoT: "TLS", DoQ: "QUIC" };
  const OBLIVIOUS = "@oblivious"; // the detail view that explains the relay option

  // ----- language -----
  const LANGS = ["en", "fr", "es", "nl", "de"];
  const pickLang = () => {
    const saved = localStorage.getItem("tz.lang");
    if (LANGS.includes(saved)) return saved;
    const sys = (navigator.language || "en").slice(0, 2).toLowerCase();
    return LANGS.includes(sys) ? sys : "en";
  };
  let lang = pickLang();
  // t("key", {name: value}) returns the text in the current language.
  const t = (key, vars) => {
    const table = window.TZ_LANG || {};
    let s = (table[lang] && table[lang][key]) || (table.en && table.en[key]);
    if (s == null) return null;
    if (vars) for (const k in vars) s = s.replace("{" + k + "}", vars[k]);
    return s;
  };
  const nf = () => new Intl.NumberFormat(lang);

  // Round flags, drawn on a 24-unit square.
  const FLAGS = {
    DE: '<rect width="24" height="8" fill="#111"/><rect y="8" width="24" height="8" fill="#d00"/><rect y="16" width="24" height="8" fill="#ffce00"/>',
    FR: '<rect width="8" height="24" fill="#0055a4"/><rect x="8" width="8" height="24" fill="#fff"/><rect x="16" width="8" height="24" fill="#ef4135"/>',
    AT: '<rect width="24" height="24" fill="#ed2939"/><rect y="8" width="24" height="8" fill="#fff"/>',
    LT: '<rect width="24" height="8" fill="#fdb913"/><rect y="8" width="24" height="8" fill="#006a44"/><rect y="16" width="24" height="8" fill="#c1272d"/>',
    LV: '<rect width="24" height="24" fill="#9e3039"/><rect y="9.6" width="24" height="4.8" fill="#fff"/>',
    CZ: '<rect width="24" height="12" fill="#fff"/><rect y="12" width="24" height="12" fill="#d7141a"/><path d="M0 0 12 12 0 24Z" fill="#11457e"/>',
    NL: '<rect width="24" height="8" fill="#ae1c28"/><rect y="8" width="24" height="8" fill="#fff"/><rect y="16" width="24" height="8" fill="#21468b"/>',
    ES: '<rect width="24" height="24" fill="#aa151b"/><rect y="6" width="24" height="12" fill="#f1bf00"/>',
    CY: '<rect width="24" height="24" fill="#fff"/><path d="M5 12.3c1-2 4-2.4 6.500-2.200 2-.2 4.500-1.400 8-2.600-1.200 1.800-2.900 3-3.900 4-.6 1.200-2.200 2-3.800 1.800-1.200 1-2.800.8-3.400 0-1.400.4-2.800 0-3.400-1Z" fill="#d57800"/><path d="M8 16.500c1.500 1.300 3 1.600 4 1.600s2.500-.3 4-1.600" fill="none" stroke="#4e5b31" stroke-width="1.200" stroke-linecap="round"/>',
  };
  const flag = (cc, size) => {
    const span = document.createElement("span");
    span.className = "flag" + (size ? " " + size : "");
    span.innerHTML = `<svg viewBox="0 0 24 24" aria-hidden="true">${FLAGS[cc] || '<rect width="24" height="24" fill="#555"/>'}</svg>`;
    return span;
  };
  const CHECK = '<svg viewBox="0 0 12 12" aria-hidden="true"><path d="M2.500 6.400 5 8.800l4.500-5.400"/></svg>';
  const INFO = '<svg viewBox="0 0 18 18" aria-hidden="true"><circle cx="9" cy="9" r="7.200"/><path d="M9 8.200v4.300"/><circle cx="9" cy="5.600" r=".5" fill="currentColor"/></svg>';

  let catalog = [];
  let oblivious = { relays: [], targets: [] };
  let settings = { selection: [], mode: "priority", protocol: "auto" };
  let chosen = {};   // provider id -> variant id
  let speeds = {};   // key -> probe result
  let status = { connected: false, stats: { upstreams: [] } };
  let busy = false;
  let errorText = "";
  let openId = null; // provider shown in the detail view

  const el = (tag, cls, text) => {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text != null) e.textContent = text;
    return e;
  };
  const keyOf = (p) => p.id + ":" + chosen[p.id];
  const variantOf = (p) => p.variants.find((v) => v.id === chosen[p.id]);
  const posOf = (p) => settings.selection.indexOf(keyOf(p));
  const save = () => api.SaveSettings(settings).catch(() => {});

  function filterText(v) {
    if (!v.filters.length) return t("filter.none");
    const blocks = v.filters.filter((f) => ["ads", "trackers", "malware"].includes(f)).map((f) => t("filter." + f));
    const parts = [];
    if (blocks.length) parts.push(t("filter.blocks", { list: blocks.join(", ") }));
    if (v.filters.includes("family")) parts.push(t("filter.family"));
    if (v.filters.includes("strict")) parts.push(t("filter.strict"));
    const out = parts.join(", ");
    return out.charAt(0).toUpperCase() + out.slice(1);
  }

  function bestSpeed(key) {
    const r = speeds[key];
    if (!r) return null;
    const all = [r.doh, r.dot, r.doq].filter((n) => n >= 0);
    return all.length ? Math.min(...all) : -1;
  }

  // ----- actions -----

  function toggleUse(p) {
    const i = posOf(p);
    if (i >= 0) {
      if (status.connected && settings.selection.length === 1) {
        errorText = "notice.keepOne";
        return render();
      }
      settings.selection.splice(i, 1);
    } else {
      settings.selection.push(keyOf(p));
    }
    errorText = "";
    save();
    render();
  }

  function pickVariant(p, id) {
    const i = posOf(p);
    chosen[p.id] = id;
    if (i >= 0) { settings.selection[i] = keyOf(p); save(); }
    render();
  }

  function makeFirst(p) {
    const i = posOf(p);
    if (i > 0) {
      settings.selection.unshift(settings.selection.splice(i, 1)[0]);
      save();
      render();
    }
  }

  async function runProbe() {
    const btn = $("probe");
    btn.disabled = true;
    btn.textContent = t("opt.testing");
    try {
      const results = await api.Probe();
      speeds = {};
      for (const r of results) speeds[r.key] = r;
    } catch (_) {}
    btn.disabled = false;
    btn.textContent = t("opt.test");
    render();
  }

  // ----- list -----

  function listRow(p) {
    const v = variantOf(p);
    const pos = posOf(p);
    const used = pos >= 0;
    const live = status.connected && status.stats.active === keyOf(p);
    const li = el("li", "row tap" + (used ? " used" : "") + (live ? " live" : ""));
    li.setAttribute("role", "checkbox");
    li.setAttribute("aria-checked", used);
    li.tabIndex = 0;

    const mark = el("span", "mark");
    if (used) {
      if (settings.mode === "priority" && settings.selection.length > 1) mark.textContent = pos + 1;
      else mark.innerHTML = CHECK;
    }
    li.appendChild(mark);
    li.appendChild(flag(p.cc));

    const label = el("div", "label");
    label.appendChild(el("b", null, p.name));
    const sub = el("span", p.caveatShort ? "warn" : null, p.caveatShort ? t("caveatShort." + p.id) || p.caveatShort : filterText(v));
    label.appendChild(sub);
    li.appendChild(label);

    const ms = bestSpeed(keyOf(p));
    if (ms != null) li.appendChild(el("span", "ms", ms < 0 ? t("noAnswer") : ms + " ms"));

    const info = el("button", "info");
    info.type = "button";
    info.innerHTML = INFO;
    info.setAttribute("aria-label", t("about", { name: p.name }));
    info.addEventListener("click", (e) => { e.stopPropagation(); openDetail(p.id); });
    li.appendChild(info);

    li.addEventListener("click", () => toggleUse(p));
    li.addEventListener("keydown", (e) => {
      if (e.target === li && (e.key === " " || e.key === "Enter")) { e.preventDefault(); toggleUse(p); }
    });
    return li;
  }

  // Turns the relay option on or off. Off needs a resolver to go back to.
  function toggleOblivious() {
    if (settings.oblivious && status.connected && settings.selection.length === 0) {
      errorText = "notice.keepOne";
      return render();
    }
    settings.oblivious = !settings.oblivious;
    errorText = "";
    save();
    render();
  }

  // One switch above the list. While it is on, the list gives way to the
  // route the lookups take: the relay, then the resolvers behind it.
  function renderOblivious() {
    const on = !!settings.oblivious;
    const row = el("li", "row");
    const label = el("div", "label");
    label.appendChild(el("b", null, t("obl.title")));
    label.appendChild(el("span", null, t("obl.sub")));
    row.appendChild(label);
    const info = el("button", "info");
    info.type = "button";
    info.innerHTML = INFO;
    info.setAttribute("aria-label", t("about", { name: "Oblivious DoH" }));
    info.addEventListener("click", () => openDetail(OBLIVIOUS));
    row.appendChild(info);
    row.appendChild(smallSwitch(on, t("obl.title"), toggleOblivious));
    $("obl").replaceChildren(row);

    const path = $("obl-path");
    path.hidden = !on;
    if (!on) return;
    const group = (title, items) => {
      const ul = el("ul", "group");
      ul.append(...items);
      return [el("h3", null, title), ul];
    };
    const relays = oblivious.relays.map((r, i) => {
      const li = el("li", "row");
      li.appendChild(flag(r.cc));
      const l = el("div", "label");
      l.appendChild(el("b", null, r.name));
      l.appendChild(el("span", null, t(i === 0 ? "obl.relay.sees" : "obl.relay.spare")));
      li.appendChild(l);
      return li;
    });
    const targets = oblivious.targets.map((x) => {
      const live = status.connected && status.stats.active === "oblivious:" + x.id;
      const li = el("li", "row" + (live ? " live used" : ""));
      li.appendChild(flag(x.cc));
      const l = el("div", "label");
      l.appendChild(el("b", null, x.name));
      l.appendChild(el("span", null, t("obl.target.sees")));
      li.appendChild(l);
      return li;
    });
    path.replaceChildren(...group(t("obl.relay"), relays), ...group(t("resolvers"), targets));
  }

  function renderObliviousDetail(box) {
    const who = el("div", "who");
    const name = el("div");
    name.appendChild(el("b", null, "Oblivious DoH"));
    name.appendChild(el("span", null, t("obl.title")));
    who.appendChild(name);
    box.appendChild(who);
    const use = el("ul", "group");
    const row = el("li", "row");
    const l = el("div", "label");
    l.appendChild(el("b", null, t("useThis")));
    row.appendChild(l);
    row.appendChild(smallSwitch(!!settings.oblivious, t("obl.title"), toggleOblivious));
    use.appendChild(row);
    box.appendChild(use);
    for (const n of [1, 2, 3, 4]) box.appendChild(el("p", "note", t("obl.how." + n)));
  }

  function renderList() {
    renderOblivious();
    const used = catalog.filter((p) => posOf(p) >= 0).sort((a, b) => posOf(a) - posOf(b));
    const rest = catalog.filter((p) => posOf(p) < 0);
    $("used").replaceChildren(...used.map(listRow));
    $("rest").replaceChildren(...rest.map(listRow));
    const off = !!settings.oblivious; // the route is shown in place of the list
    $("used").hidden = $("used-title").hidden = off || used.length === 0;
    $("rest").hidden = $("rest-title").hidden = off || rest.length === 0;
    $("used-title").textContent = t("inUse");
    $("rest-title").textContent = used.length ? t("available") : t("chooseOne");

    for (const seg of document.querySelectorAll(".seg[data-setting]")) {
      for (const b of seg.children) b.setAttribute("aria-pressed", settings[seg.dataset.setting] === b.dataset.value);
      // Through a relay there is one protocol and one operator: nothing to choose.
      seg.setAttribute("aria-disabled", off);
      for (const b of seg.children) b.disabled = off;
    }
  }

  // ----- detail -----

  function openDetail(id) {
    openId = id;
    $("detail-view").hidden = false;
    renderDetail();
    requestAnimationFrame(() => document.querySelector(".pane").classList.add("pushed"));
    $("back").focus({ preventScroll: true });
  }

  function closeDetail() {
    if (!openId) return;
    openId = null;
    document.querySelector(".pane").classList.remove("pushed");
    setTimeout(() => { if (!openId) $("detail-view").hidden = true; }, 300);
  }

  function smallSwitch(on, label, action) {
    const b = el("button", "switch");
    b.type = "button";
    b.setAttribute("role", "switch");
    b.setAttribute("aria-checked", on);
    b.setAttribute("aria-label", label);
    b.appendChild(el("span", "knob"));
    b.addEventListener("click", action);
    return b;
  }

  function renderDetail() {
    const box = $("detail");
    const top = box.scrollTop;
    if (openId === OBLIVIOUS) {
      box.textContent = "";
      renderObliviousDetail(box);
      box.scrollTop = top;
      return;
    }
    const p = catalog.find((x) => x.id === openId);
    if (!p) return;
    const v = variantOf(p);
    const pos = posOf(p);
    box.textContent = "";

    const who = el("div", "who");
    who.appendChild(flag(p.cc, "large"));
    const name = el("div");
    name.appendChild(el("b", null, p.name));
    name.appendChild(el("span", null, t("country." + p.cc) || p.country));
    who.appendChild(name);
    box.appendChild(who);

    const use = el("ul", "group");
    const useRow = el("li", "row");
    const useLabel = el("div", "label");
    useLabel.appendChild(el("b", null, t("useThis")));
    useRow.appendChild(useLabel);
    useRow.appendChild(smallSwitch(pos >= 0, t("useThis"), () => toggleUse(p)));
    use.appendChild(useRow);
    if (pos > 0 && settings.mode === "priority") {
      const first = el("li", "row tap");
      const l = el("div", "label");
      l.appendChild(el("b", "link", t("moveFirst")));
      first.appendChild(l);
      first.tabIndex = 0;
      first.setAttribute("role", "button");
      first.addEventListener("click", () => makeFirst(p));
      first.addEventListener("keydown", (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); makeFirst(p); } });
      use.appendChild(first);
    }
    box.appendChild(use);

    if (p.variants.length > 1) {
      const group = el("ul", "group");
      group.setAttribute("role", "radiogroup");
      for (const opt of p.variants) {
        const row = el("li", "row tap");
        row.setAttribute("role", "radio");
        row.setAttribute("aria-checked", opt.id === v.id);
        row.tabIndex = 0;
        const l = el("div", "label");
        l.appendChild(el("b", null, t("variant." + opt.name) || opt.name));
        l.appendChild(el("span", null, filterText(opt)));
        row.appendChild(l);
        const mark = el("span", "mark");
        if (opt.id === v.id) mark.innerHTML = CHECK;
        row.appendChild(mark);
        row.addEventListener("click", () => pickVariant(p, opt.id));
        row.addEventListener("keydown", (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); pickVariant(p, opt.id); } });
        group.appendChild(row);
      }
      box.appendChild(group);
    } else {
      box.appendChild(el("p", "note", filterText(v) + "."));
    }

    const sp = speeds[keyOf(p)];
    const protoGroup = el("ul", "group");
    for (const [proto, has, field] of [["DoH", v.doh, "doh"], ["DoT", v.dotHost, "dot"], ["DoQ", v.doq, "doq"]]) {
      if (!has) continue;
      const row = el("li", "row");
      const l = el("div", "label");
      l.appendChild(el("b", null, PROTO_NAMES[proto]));
      row.appendChild(l);
      const n = sp ? sp[field] : null;
      row.appendChild(el("span", "value", n == null ? "" : n < 0 ? t("noAnswer") : n + " ms"));
      protoGroup.appendChild(row);
    }
    box.appendChild(protoGroup);

    if (p.caveat) box.appendChild(el("p", "note warn", t("caveat." + p.id) || p.caveat));
    box.appendChild(el("p", "note", t("logging." + p.id) || p.logging));

    const site = el("ul", "group");
    const siteRow = el("li", "row tap");
    siteRow.tabIndex = 0;
    siteRow.setAttribute("role", "link");
    const sl = el("div", "label");
    sl.appendChild(el("b", "link", new URL(p.website).hostname.replace(/^www\./, "")));
    siteRow.appendChild(sl);
    const open = () => api.OpenURL(p.website);
    siteRow.addEventListener("click", open);
    siteRow.addEventListener("keydown", (e) => { if (e.key === "Enter") open(); });
    site.appendChild(siteRow);
    box.appendChild(site);

    box.scrollTop = top;
  }

  // ----- left pane -----

  function renderControl() {
    $("app").dataset.state = busy ? "busy" : status.connected ? "on" : "off";
    const sw = $("toggle");
    sw.setAttribute("aria-checked", status.connected);
    $("state").textContent = t(busy ? (status.connected ? "state.disconnecting" : "state.connecting") : status.connected ? "state.on" : "state.off");

    const via = $("via");
    via.textContent = "";
    const ups = status.stats.upstreams || [];
    if (status.connected && !busy) {
      const live = ups.find((u) => u.key === status.stats.active) || ups.find((u) => u.healthy);
      if (live) {
        const p = catalog.find((x) => live.key.startsWith(x.id + ":")) || oblivious.targets.find((x) => live.key === "oblivious:" + x.id);
        if (p) via.appendChild(flag(p.cc, "small"));
        const bits = [p ? p.name : live.label];
        if (live.proto === "ODoH") bits.push(t("obl.via"));
        else if (live.proto) bits.push(PROTO_NAMES[live.proto] || live.proto);
        if (live.ms) bits.push(Math.round(live.ms) + " ms");
        via.append(bits.join(" · "));
      }
    }

    const notes = [];
    if (errorText) notes.push(t(errorText) || errorText);
    if (status.warning) {
      const [code, ip] = status.warning.split("|");
      notes.push(t(code, { ip }) || status.warning);
    }
    const down = ups.filter((u) => !u.healthy).map((u) => u.label);
    if (status.connected && down.length) notes.push(t("notice.down", { names: down.join(", ") }));
    if (!status.connected && status.recovered && !errorText) notes.push(t("notice.recovered"));
    if (!status.connected && status.replaced && !errorText) notes.push(t("notice.replaced", { ip: status.replaced }));
    $("notice").hidden = notes.length === 0;
    $("notice").textContent = notes.join(" ");

    const s = status.stats;
    const show = status.connected && s.queries > 0;
    $("tally").hidden = !show;
    if (show) {
      const cached = Math.round((100 * s.cacheHits) / s.queries);
      $("tally").textContent = t("tally", { n: nf().format(s.queries), p: cached });
    }

    const ver = $("ver");
    ver.hidden = !status.version;
    ver.textContent = status.version;
    ver.title = t("version.notes", { v: status.version });
    ver.setAttribute("aria-label", ver.title);
    const up = $("update");
    up.hidden = !status.update;
    if (status.update && !up.disabled) up.textContent = t("update.available", { v: status.update });
  }

  // Fixed text that is not rebuilt on every render.
  function renderStatic() {
    document.documentElement.lang = lang;
    $("toggle").setAttribute("aria-label", t("switch.label"));
    $("title").textContent = t("resolvers");
    $("back-label").textContent = t("resolvers");
    $("options").setAttribute("aria-label", t("options"));
    for (const node of document.querySelectorAll("[data-t]")) node.textContent = t(node.dataset.t);
    $("eu").setAttribute("title", t("eu"));
    $("eu").setAttribute("aria-label", t("eu"));
    for (const b of $("langs").children) b.setAttribute("aria-pressed", b.dataset.value === lang);
    api.SetLanguage(lang).catch(() => {});
  }

  function render() {
    renderStatic();
    renderList();
    renderControl();
    if (openId) renderDetail();
  }

  async function refresh() {
    if (busy) return;
    try {
      const before = [status.connected, status.stats.active].join();
      status = await api.GetStatus();
      renderControl();
      if (before !== [status.connected, status.stats.active].join()) renderList();
    } catch (_) { /* window closing */ }
  }

  // ----- wiring -----

  $("toggle").addEventListener("click", async () => {
    if (busy) return;
    busy = true;
    errorText = "";
    renderControl();
    try {
      status = status.connected ? await api.Disconnect() : await api.Connect(settings);
      status.recovered = false;
    } catch (e) {
      errorText = String(e && e.message ? e.message : e);
      try { status = await api.GetStatus(); } catch (_) {}
    }
    busy = false;
    render();
  });

  const menu = $("menu");
  const setMenu = (open) => { menu.hidden = !open; $("options").setAttribute("aria-expanded", open); };
  $("options").addEventListener("click", (e) => { e.stopPropagation(); setMenu(menu.hidden); });
  menu.addEventListener("click", (e) => e.stopPropagation());
  document.addEventListener("click", () => setMenu(false));
  document.addEventListener("keydown", (e) => {
    if (e.key !== "Escape") return;
    if (!menu.hidden) setMenu(false);
    else closeDetail();
  });
  for (const seg of document.querySelectorAll(".seg[data-setting]")) {
    for (const b of seg.children) {
      b.addEventListener("click", () => { settings[seg.dataset.setting] = b.dataset.value; save(); render(); });
    }
  }
  // Twelve stars in a ring: the EU mark in the corner.
  {
    const star = "M0-1 .225-.309H.951L.363.118.588.809 0 .382-.588.809-.363.118-.951-.309H-.225Z";
    let g = "";
    for (let i = 0; i < 12; i++) {
      const a = (i * Math.PI) / 6;
      g += `<path transform="translate(${(12 + 8.6 * Math.sin(a)).toFixed(2)} ${(12 - 8.6 * Math.cos(a)).toFixed(2)}) scale(1.7)" d="${star}"/>`;
    }
    $("eu-stars").innerHTML = g;
  }
  $("probe").addEventListener("click", runProbe);
  for (const code of LANGS) {
    const b = el("button", null, code.toUpperCase());
    b.type = "button";
    b.dataset.value = code;
    b.setAttribute("aria-label", (window.TZ_LANG[code] || {}).name || code);
    b.addEventListener("click", () => { lang = code; localStorage.setItem("tz.lang", code); render(); });
    $("langs").appendChild(b);
  }
  $("ver").addEventListener("click", () => api.OpenReleases());
  $("update").addEventListener("click", async () => {
    const up = $("update");
    up.disabled = true;
    up.textContent = t("update.working");
    try { await api.InstallUpdate(); } catch (e) { errorText = String(e && e.message ? e.message : e); }
    up.disabled = false;
    render();
  });
  $("back").addEventListener("click", closeDetail);

  (async function init() {
    [catalog, settings, status] = await Promise.all([api.GetCatalog(), api.GetSettings(), api.GetStatus()]);
    try { oblivious = await api.GetOblivious(); } catch (_) {}
    document.documentElement.dataset.os = status.os === "darwin" ? "mac" : status.os;
    for (const p of catalog) {
      const picked = p.variants.find((v) => settings.selection.includes(p.id + ":" + v.id));
      chosen[p.id] = (picked || p.variants[0]).id;
    }
    render();
    setInterval(refresh, 1000);
    runProbe();
  })();
})();
