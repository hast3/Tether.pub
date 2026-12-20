"use strict";
// Links: addresses, management interfaces and web UIs, grouped and searchable. Addresses only, never passwords.
// Nginx Proxy Manager hosts come in read-only (api/npm); their certificates show as a days pill.

const LINK_GROUPS = ["Hypervisors", "Storage and backup", "Network", "Home", "Game servers", "Services", "Other"]; // plus any group already in use
const LINK_KINDS = ["Web UI", "Management", "SSH", "Other"];
const NPM_GROUP = "NPM proxy hosts";
// Brand icons (simple-icons, CC0, stored in icons/brand, never fetched at run time): [match on name + address, brand colour].
const BRANDS = {
  synology: [/synology|diskstation|dsm/, "B5B5B6"], vmware: [/esxi|vmware|vcenter/, "607078"], proxmox: [/proxmox|pve|pbs/, "E57000"], veeam: [/veeam/, "00B336"],
  homeassistant: [/home.?assistant|hass/, "18BCF2"], nginxproxymanager: [/nginx|npm/, "F15833"], unraid: [/unraid/, "F15A2C"], truenas: [/truenas|freenas/, "0095D5"],
  pfsense: [/pfsense/, "212121"], opnsense: [/opnsense/, "E44A20"], ubiquiti: [/unifi|ubiquiti/, "0559C9"], portainer: [/portainer/, "13BEF9"], pihole: [/pi-?hole/, "96060C"],
  grafana: [/grafana/, "F46800"], plex: [/plex/, "EBAF00"], jellyfin: [/jellyfin/, "00A4DC"], docker: [/docker/, "6172FF"], cloudflare: [/cloudflare/, "F38020"],
  tailscale: [/tailscale/, "242424"], github: [/github/, "181717"], gitea: [/gitea/, "609926"], nextcloud: [/nextcloud/, "0082C9"], wireguard: [/wireguard/, "88171A"],
  openmediavault: [/openmediavault|omv/, "5DACDF"], qnap: [/qnap/, "0C2E82"], netdata: [/netdata/, "00AB44"], uptimekuma: [/uptime.?kuma/, "5CDD8B"],
  sonarr: [/sonarr/, "2596BE"], radarr: [/radarr/, "FFCB3D"], steam: [/steam/, "000000"], linux: [/linux/, "FCC624"], mikrotik: [/mikrotik|routeros/, "293239"],
  tplink: [/tp-?link|omada/, "4ACBD6"], asus: [/asus/, "000000"]
};
// "none" = the letter badge, "" = pick from the name and address. The name decides first, so a link called Proxmox is Proxmox whatever its address.
const brandOf = (icon, name, addr) => icon === "none" ? null : BRANDS[icon] ? icon : Object.keys(BRANDS).find(k => BRANDS[k][0].test(name.toLowerCase())) || Object.keys(BRANDS).find(k => BRANDS[k][0].test((addr || "").toLowerCase())) || null;
function badge(name, brand) {
  if (!brand) return h("span", { class: "lletter", "aria-hidden": "true" }, (name[0] || "?").toUpperCase());
  const hex = BRANDS[brand][1], lum = (parseInt(hex.slice(0, 2), 16) * 299 + parseInt(hex.slice(2, 4), 16) * 587 + parseInt(hex.slice(4), 16) * 114) / 1000;
  return h("span", { class: "lletter lbrand", style: `background:#${hex};color:${lum > 150 ? "#111" : "#fff"}`, title: brand, "aria-hidden": "true" }, h("i", { style: `-webkit-mask-image:url(icons/brand/${brand}.svg);mask-image:url(icons/brand/${brand}.svg)` }));
}
const linkHref = a => /^[a-z][a-z0-9+.-]*:\/\//i.test(a) ? a : "https://" + a;
const certLeft = exp => exp ? Math.floor((exp - Date.now() / 1000) / 86400) : null;

function certPill(exp) {
  const d = certLeft(exp);
  if (d === null) return null;
  return h("span", { class: "pill " + (d < 14 ? "bad" : d < 30 ? "warn" : "ok") }, d < 0 ? "cert expired" : `cert ${d} days`);
}

// Nginx lock: the NPM proxy host that answers to a name (its public domain, or the name's first label for a machine) or forwards to an address.
// Returns null when NPM is not connected or nothing matches; otherwise {cls, text}. Used by the Links tiles and the Endpoints cards.
function npmLock(npm, name, ip) {
  if (!npm || !npm.configured || !npm.checked) return null;
  const n = (name || "").toLowerCase(), fwd = x => x.forward.replace(/:\d+$/, "").toLowerCase();
  const x = (npm.hosts || []).find(x => x.enabled && ((x.domains || []).some(d => (d = d.toLowerCase()) === n || d.split(".")[0] === n) || (ip && fwd(x) === ip) || (n && fwd(x) === n)));
  if (!x) return null;
  const c = (npm.certs || []).find(c => c.id === x.cert), d = c && c.expires ? certLeft(c.expires) : null;
  return { d, c, x, cls: d === null || d < 0 ? "bad" : d < 14 ? "warn" : "ok", text: "Behind Nginx Proxy Manager. " + (d === null ? "No TLS certificate found" : d < 0 ? "TLS certificate expired" : `TLS certificate valid, ${d} days left`) };
}
// Direct TLS lock: certificate expiry read by the Tether server itself (api/certs), no NPM needed. Green valid, amber under 30 days, red expired.
// A name that cannot be read, or is not https, gets no lock. certWant collects what the page shows; certFetch asks once and redraws.
const certMap = {}, certWant = new Set();
const certKey = a => { try { const u = new URL(linkHref(a)); return u.protocol === "https:" && u.hostname ? u.hostname + ":" + (u.port || 443) : ""; } catch { return ""; } };
function tlsLock(key) {
  if (!key) return null;
  certWant.add(key);
  const r = certMap[key], d = r && r.expires ? certLeft(r.expires) : null;
  return d === null ? null : { d, exp: r.expires, cls: d < 0 ? "bad" : d < 30 ? "warn" : "ok", text: d < 0 ? "TLS certificate expired" : "TLS certificate valid, " + d + (d === 1 ? " day" : " days") + " left" };
}
async function certFetch(redraw) {
  const need = [...certWant].filter(k => !(k in certMap)).slice(0, 80);
  if (!need.length) return;
  need.forEach(k => { certMap[k] = {}; });
  try { Object.assign(certMap, await api("api/certs?" + need.map(k => "h=" + encodeURIComponent(k)).join("&"))); redraw(); } catch { need.forEach(k => { delete certMap[k]; }); }
}
function lockEl(l, label) {
  const i = h("span", { class: "lbl" });
  i.innerHTML = '<svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="4" y="11" width="16" height="10" rx="2"/><path d="' + (l.cls === "bad" ? "M8 11V7a4 4 0 0 1 7.5-2" : "M8 11V7a4 4 0 0 1 8 0v4") + '"/></svg>';
  if (l.pop) { const b = h("button", { type: "button", class: "nlock " + l.cls, "data-gpop": "1", title: l.text + ". Click for details", "aria-label": l.text + ". Details", onclick: ev => { ev.stopPropagation(); openPop(b, l.pop); } }, i, label || ""); return b; } // Links tiles: click opens the certificate details
  return h("span", { class: "nlock " + l.cls, title: l.text, role: "img", "aria-label": l.text }, i, label || "");
}

async function showLinks() {
  setNav("links"); clearInterval(timer);
  const body = h("div"), form = h("div"), npmBox = h("div"), box = h("div"), top = h("div");
  const q = h("input", { type: "search", placeholder: "Search name, address, tags, notes", "aria-label": "Search", style: "margin:0" });
  app.replaceChildren(pageHead("inventory", "Links"), body);
  let data, ms = [], tag = "", arrange = false, focusAfter = "", pos = {}, useCv = false, dragging = false; // pos = canvas spots {key:[x,y]}; the canvas is the wide-screen Arrange view and the saved layout shown read-only
  try { ms = await getMachines(); } catch {}
  const mname = id => (ms.find(m => m.id === id) || {}).name || "";
  const copy = (a, b) => { (navigator.clipboard ? navigator.clipboard.writeText(a) : Promise.reject()).then(() => { b.textContent = "Copied"; setTimeout(() => b.textContent = a, 1200); }, () => {}); };

  // Certificate details for a tile's lock: expiry from the server's own TLS read and/or the Nginx Proxy Manager host and certificate. Says so when NPM is not connected; invents nothing.
  const certPop = (tls, np, name) => {
    const n = data.npm, date = s => new Date(s * 1000).toLocaleDateString(), left = d => d < 0 ? "expired " + -d + (d === -1 ? " day" : " days") + " ago" : d + (d === 1 ? " day" : " days") + " left";
    const row = (k, ...v) => h("div", { class: "lbl" }, h("span", { class: "mute" }, k), ...v);
    return [h("strong", {}, "Certificate: " + name),
      tls ? row("Expires", date(tls.exp) + " (" + left(tls.d) + "), read from the server itself") : null,
      np ? row("Proxy host", (np.x.domains || []).join(", ") + " forwards to " + np.x.forward) : null,
      np && np.c ? row("Certificate", (np.c.domains || []).join(", ") || np.c.name, " from " + (np.c.provider || "unknown issuer")) : null,
      np && np.c && np.c.expires ? row("Expires", date(np.c.expires) + " (" + left(np.d) + ")") : null,
      np && !np.c ? row("Certificate", "none found on this proxy host") : null,
      row("Alerts", n.configured ? "Tether warns at " + (n.days || "14,3") + " days left, set in the Nginx Proxy Manager pill" : "Nginx Proxy Manager is not connected. Press its pill on this page to read its certificates and get alerts."),
      n.configured && n.url ? h("a", { class: "lbl", href: n.url.replace(/\/$/, "") + "/nginx/certificates", target: "_blank", rel: "noopener noreferrer" }, ic("open", 16), "Open in NPM") : null].filter(Boolean);
  };

  // The tile: product icon, then the name as the main line (like the Endpoints cards), the address under it, quiet pills.
  const tileOf = (key, name, addr, kind, extra, edit, e) => {
    const addrBtn = h("button", { class: "link laddr", title: "Copy address" }, addr);
    addrBtn.onclick = () => copy(addr, addrBtn);
    let host = ""; try { host = new URL(linkHref(addr)).hostname; } catch {}
    const tls = tlsLock(certKey(addr)), np = npmLock(data.npm, host, host), base = tls || np, lock = base && { ...base, pop: () => certPop(tls, np, name) };
    const pad = h("span", { class: "lpad", role: "group", "aria-label": "Move " + name }, ...[["left", "\u2190", "left"], ["up", "\u2191", "up"], ["down", "\u2193", "down"], ["right", "\u2192", "right"]].map(([d, g, t]) =>
      h("button", { type: "button", title: "Move " + t, "aria-label": `Move ${name} ${t}`, "data-k": key, "data-d": d, onclick: () => step(key, d) }, g)));
    const card = h("div", { class: "card ltile", "data-k": key },
      h("div", { class: "lhead" }, badge(name, brandOf(e ? e.icon : "", name, addr)), h("strong", { class: "mname", title: name }, name), lock ? lockEl(lock, lock.d === null ? "" : lock.d < 0 ? "expired" : lock.d + " d") : null,
        arrange ? null : h("span", { class: "lbl lmenu" }, e ? h("button", { class: "link", title: "Edit", "aria-label": "Edit " + name, onclick: () => edit(e) }, "Edit") : null,
          e ? h("button", { class: "link", title: "Delete", "aria-label": "Delete " + name, onclick: async () => { if (confirm(`Delete "${name}"?`)) { await api(`api/links/${e.id}/delete`, {}); load(); } } }, ic("tool-delete", 16)) : null)),
      h("div", { class: "lbl lsub" }, addrBtn, arrange ? pad : h("a", { class: "lopen", href: linkHref(addr), target: "_blank", rel: "noopener noreferrer", title: "Open " + name, "aria-label": "Open " + name }, ic("open", 16))),
      h("div", { class: "lbl lmeta" }, h("span", { class: "pill" }, kind), lock && lock.text.startsWith("Behind") ? h("span", { class: "pill", title: lock.text }, "Nginx") : null, ...extra));
    if (arrange && !useCv) {
      card.draggable = true;
      card.ondragstart = ev => { ev.dataTransfer.setData("text/plain", key); ev.dataTransfer.effectAllowed = "move"; card.classList.add("drag"); };
      card.ondragend = () => card.classList.remove("drag");
      card.ondragover = ev => { ev.preventDefault(); card.classList.add("over"); };
      card.ondragleave = () => card.classList.remove("over");
      card.ondrop = ev => { ev.preventDefault(); ev.stopPropagation(); card.classList.remove("over"); drop(ev.dataTransfer.getData("text/plain"), key); };
    }
    return card;
  };

  // Machine on a tile: your choice (with Clear link back to automatic), the one automatic match, or a Pick machine button (the candidates if several match, else every machine). Never guesses between two.
  const setMachine = async (e, id) => { try { await api("api/links", { id: e.id, name: e.name, url: e.url, kind: e.kind, group: e.group, tags: e.tags, machine: id, icon: e.icon, notes: e.notes }); load(true); } catch (ex) { alert(ex.message); } };
  const machineBits = e => {
    const cand = ms.filter(m => addrIs(m, e.url));
    if (e.machine) return h("span", { class: "lbl" }, h("span", { class: "pill", title: "Chosen by you" }, mname(e.machine) || "machine"), arrange ? null : h("button", { class: "link", title: "Go back to automatic matching", "aria-label": "Clear link to " + mname(e.machine), onclick: () => setMachine(e, "") }, "Clear link"));
    if (cand.length === 1) return h("span", { class: "pill", title: "Matched by its address. Not saved; pick a machine to fix it." }, cand[0].name + " (matched by address)");
    if (arrange || !ms.length) return null;
    return h("button", { class: "link", "data-gpop": "1", onclick: ev => openPop(ev.currentTarget, () => [h("strong", {}, cand.length ? "Which machine?" : "Pick machine"), ...(cand.length ? cand : ms).map(m => h("button", { class: "lbl", onclick: () => { closePop(); setMachine(e, m.id); } }, m.name))]) }, "Pick machine");
  };

  // Layout: {groups:[{name, keys}]} saved on the server. Links not in it go at the end of their own group.
  const entries = () => [...data.links.map(e => ({ key: e.id, group: e.group, e })), ...(data.npm.hosts || []).map(x => ({ key: "npm:" + x.id, group: NPM_GROUP, x }))];
  function groupsNow(ents) {
    const keys = new Set(ents.map(t => t.key)), lay = data.layout && data.layout.groups;
    const gs = (lay || []).map(g => ({ name: g.name, keys: g.keys.filter(k => keys.has(k)) })), placed = new Set(gs.flatMap(g => g.keys));
    const at = n => gs.find(g => g.name === n) || gs[gs.push({ name: n, keys: [] }) - 1];
    if (!lay) [...LINK_GROUPS, ...data.links.map(e => e.group)].forEach(at);
    ents.filter(t => !placed.has(t.key)).forEach(t => at(t.group).keys.push(t.key));
    return gs;
  }
  async function commit(gs) {
    data.layout = { groups: gs, p: pos }; paint();
    try { await api("api/links/layout", data.layout); } catch (ex) { alert(ex.message); load(); }
  }
  function gto(from, to) { // group `from` takes the place of group `to`
    const gs = groupsNow(entries()), i = gs.findIndex(g => g.name === from), j = gs.findIndex(g => g.name === to);
    if (i < 0 || j < 0 || i === j) return;
    gs.splice(j, 0, gs.splice(i, 1)[0]); focusAfter = `[data-g="${CSS.escape(from)}"]`; commit(gs);
  }
  function drop(key, before, gname) { // before = key of the tile to go in front of, or null for the end of group gname
    if (!key || key === before) return;
    pos = {}; // a grid move changes the order, so the free spots restart from it
    const gs = groupsNow(entries());
    gs.forEach(g => g.keys = g.keys.filter(k => k !== key));
    const g = before ? gs.find(g => g.keys.includes(before)) : gs.find(g => g.name === gname);
    if (!g) return;
    g.keys.splice(before ? g.keys.indexOf(before) : g.keys.length, 0, key); commit(gs);
  }
  function step(key, d) {
    pos = {};
    const gs = groupsNow(entries()), gi = gs.findIndex(g => g.keys.includes(key)), g = gs[gi], i = g.keys.indexOf(key);
    const grid = box.querySelectorAll(".lgrid")[gi], cols = grid ? getComputedStyle(grid).gridTemplateColumns.split(" ").length : 1;
    let n = i + ({ left: -1, right: 1, up: -cols, down: cols })[d];
    if (n > g.keys.length - 1 && Math.floor(i / cols) < Math.floor((g.keys.length - 1) / cols)) n = g.keys.length - 1; // down from a row above a short last row
    g.keys.splice(i, 1);
    if (n < 0 || n > g.keys.length) {
      const o = gs[gi + (n < 0 ? -1 : 1)];
      if (!o) return; // already at the very start or end
      o.keys.splice(n < 0 ? o.keys.length : 0, 0, key);
    } else g.keys.splice(n, 0, key);
    focusAfter = `[data-k="${key}"][data-d="${d}"]`; commit(gs);
  }

  function paint() {
    if (dragging) return; // a redraw would drop the tile being dragged
    const npm = data.npm, certs = npm.certs || [], hosts = npm.hosts || [];
    const certOf = id => certs.find(c => c.id === id);
    const words = q.value.toLowerCase().split(/\s+/).filter(Boolean);
    const matches = t => words.every(w => t.toLowerCase().includes(w));
    const mine = data.links.filter(e => (!tag || e.tags.split(" ").includes(tag)) && matches([e.name, e.url, e.tags, e.notes, e.group, mname(e.machine)].join(" ")));
    const npmTiles = tag ? [] : hosts.filter(x => matches(x.domains.join(" ") + " " + x.forward + " npm"));
    const allTags = [...new Set(data.links.flatMap(e => e.tags.split(" ").filter(Boolean)))].sort();
    const used = new Set(hosts.map(x => x.cert));
    const orphan = certs.filter(c => !used.has(c.id) && matches((c.domains || []).join(" ") + " " + c.name));
    const bad = certs.filter(c => { const d = certLeft(c.expires); return d !== null && d < 14; });
    top.replaceChildren(
      allTags.length ? h("div", { class: "row lchips" }, ...["", ...allTags].map(t => h("button", { class: "gchip" + (tag === t ? " on" : ""), "aria-pressed": String(tag === t), onclick: () => { tag = t; paint(); } }, t || "All"))) : "",
      needsLook(bad.some(c => certLeft(c.expires) < 0) ? "bad" : "warn",
        ...bad.map(c => h("div", { class: "lbl kbrow" }, certPill(c.expires), h("span", { class: "mname" }, (c.domains || [])[0] || c.name), h("span", { class: "mute" }, "certificate in NPM"))),
        ...(npm.configured && npm.fails ? [h("div", { class: "lbl kbrow" }, h("span", { class: "pill bad" }, "NPM"), h("span", {}, "cannot be read: " + npm.err))] : [])));
    const ents = entries(), byKey = new Map(ents.map(t => [t.key, t]));
    useCv = !matchMedia("(max-width:700px)").matches && !tag && !q.value.trim() && (arrange || Object.keys(pos).length > 0);
    const make = t => t.e ? tileOf(t.key, t.e.name, t.e.url, t.e.kind, [machineBits(t.e), ...t.e.tags.split(" ").filter(Boolean).map(g => h("span", { class: "mute" }, "#" + g))], edit, t.e)
      : tileOf(t.key, t.x.domains[0] || "(no name)", t.x.domains[0] || t.x.forward, "Web UI", [certPill((certOf(t.x.cert) || {}).expires), h("span", { class: "mute" }, "forwards to " + t.x.forward), t.x.enabled ? null : h("span", { class: "pill" }, "disabled")]);
    const shown = new Set(arrange ? ents.map(t => t.key) : [...mine.map(e => e.id), ...npmTiles.map(x => "npm:" + x.id)]);
    const tiles = groupsNow(ents).map(g => [g.name, g.keys.filter(k => shown.has(k)).map(k => make(byKey.get(k)))]).filter(([, ts]) => ts.length || arrange);
    box.classList.toggle("arranging", arrange);
    const gmove = (g, d) => { const i = tiles.findIndex(t => t[0] === g), o = tiles[i + d]; if (o) gto(g, o[0]); };
    const gbtns = g => h("span", { class: "lbl gmove" }, ...[["up", "↑", -1], ["down", "↓", 1]].map(([t, c, d]) => h("button", { type: "button", title: "Move group " + t, "aria-label": "Move group " + g + " " + t, "data-g": g, onclick: ev => { ev.preventDefault(); ev.stopPropagation(); gmove(g, d); } }, c)));
    const ghandle = g => arrange ? h("span", { class: "ghandle", draggable: "true", title: "Drag to move this group", ondragstart: ev => ev.dataTransfer.setData("text/grp", g) }, "⠿") : null;
    const gdrag = g => arrange ? { ondragover: ev => { if (ev.dataTransfer.types.includes("text/grp")) ev.preventDefault(); }, ondrop: ev => { const f = ev.dataTransfer.getData("text/grp"); if (f) { ev.preventDefault(); ev.stopPropagation(); gto(f, g); } } } : {};
    const cvs = []; // one free canvas per group on a wide screen: groups keep their order, tiles move inside their group
    box.replaceChildren(...tiles.flatMap(([g, ts], i) => [h("details", { class: "lgroup", open: arrange || i === 0 || !matchMedia("(max-width:700px)").matches },
      h("summary", { class: "ghead", "data-gs": g, ...gdrag(g) }, ghandle(g), g, h("span", { class: "mute" }, " " + ts.length), arrange ? gbtns(g) : null),
      useCv ? (cvs.push(h("div", { class: "mcanvas" + (arrange ? " arr" : "") }, ...ts)), cvs[cvs.length - 1])
        : h("div", { class: "lgrid" + (arrange && !ts.length ? " empty" : ""), ondragover: arrange ? ev => ev.preventDefault() : null, ondrop: arrange ? ev => { ev.preventDefault(); drop(ev.dataTransfer.getData("text/plain"), null, g); } : null }, ...ts))]),
      orphan.length ? h("details", { class: "lgroup", open: true }, h("summary", { class: "ghead" }, "Certificates without a host", h("span", { class: "mute" }, " " + orphan.length)),
        ...orphan.map(c => h("div", { class: "lbl kbrow" }, certPill(c.expires), h("span", { class: "mname" }, (c.domains || []).join(", ") || c.name), h("span", { class: "mute" }, c.provider)))) : "",
      tiles.length || orphan.length ? "" : h("p", { class: "mute" }, data.links.length || hosts.length ? "Nothing matches." : "No links yet. Add one, or connect Nginx Proxy Manager."));
    const byPos = (x, y) => ((pos[x] || [0, 0])[1] - (pos[y] || [0, 0])[1]) || ((pos[x] || [0, 0])[0] - (pos[y] || [0, 0])[0]);
    for (const cv of cvs) { const p = freeCanvas(cv, { ids: [...cv.children].map(c => c.dataset.k), pos, cw: 300, W: Math.max(300, cv.clientWidth), arranging: arrange, drag: b => { dragging = b; }, save: (k, xy) => { pos[k] = xy; const gs = groupsNow(entries()); gs.forEach(g => g.keys.sort(byPos)); commit(gs); } }); if (arrange) Object.assign(pos, p); } // auto spots are kept, and saved on the first drop; the order follows the spots so a phone sees the same order
    if (focusAfter) { const f = box.querySelector(focusAfter); focusAfter = ""; if (f) f.focus(); }
  }

  function edit(e) {
    const x = e || { name: "", url: "", kind: "Web UI", group: "Other", tags: "", machine: "", icon: "", notes: "" };
    const f = (v, ph, tag = "input") => { const i = h(tag, { placeholder: ph, "aria-label": ph }); i.value = v; return i; };
    const name = f(x.name, "Name"), url = f(x.url, "Address, like https://192.0.2.30:8006 or 192.0.2.30:22"), group = f(x.group, "Group"), tags = f(x.tags, "Tags, separated by spaces"), notes = f(x.notes, "Notes (no passwords: say where the login is kept)", "textarea"), err = h("div", { class: "err" });
    group.setAttribute("list", "lgroups");
    const dl = h("datalist", { id: "lgroups" }, ...[...new Set([...LINK_GROUPS, ...data.links.map(l => l.group)])].map(g => h("option", { value: g })));
    const kind = h("select", { "aria-label": "Kind" }, ...LINK_KINDS.map(k => h("option", { value: k }, k))); kind.value = x.kind;
    const icon = h("select", { "aria-label": "Icon" }, h("option", { value: "" }, "Icon: automatic"), h("option", { value: "none" }, "Icon: letter only"), ...Object.keys(BRANDS).map(k => h("option", { value: k }, "Icon: " + k)));
    icon.value = x.icon || "";
    const mach = h("select", { "aria-label": "Machine" }, h("option", { value: "" }, "No machine"), ...ms.map(m => h("option", { value: m.id }, m.name))); mach.value = x.machine || "";
    const save = async confirmed => {
      err.textContent = "";
      try { await api("api/links", { id: x.id, name: name.value, url: url.value, kind: kind.value, group: group.value, tags: tags.value, machine: mach.value, icon: icon.value, notes: notes.value, confirm: confirmed });
        if (e && e.group !== group.value.trim() && data.layout) await api("api/links/layout", { groups: data.layout.groups.map(g => ({ name: g.name, keys: g.keys.filter(k => k !== e.id) })), p: pos }); // a moved group means "end of the new group"
        load(); }
      catch (ex) { err.textContent = ex.message; if (ex.message.startsWith("SECRET?")) err.append(" ", h("button", { type: "button", onclick: () => save(true) }, "Save anyway")); }
    };
    notes.rows = 3;
    form.replaceChildren(h("form", { class: "card", style: "margin-bottom:12px", onsubmit: ev => { ev.preventDefault(); save(false); } }, h("strong", {}, e ? "Edit link" : "New link"),
      h("div", { class: "mute" }, "Addresses only, never passwords. Every signed-in user can read links."), name, url, kind, group, dl, tags, mach, icon, notes, err,
      h("div", { class: "row" }, h("button", { class: "primary", type: "submit" }, "Save"), h("button", { type: "button", onclick: () => form.replaceChildren() }, "Cancel"))));
    name.focus();
  }

  function npmForm() {
    const n = data.npm, f = (v, ph, type = "text") => { const i = h("input", { type, placeholder: ph, "aria-label": ph, autocomplete: "off" }); i.value = v || ""; return i; };
    const url = f(n.url, "NPM admin address, like http://192.0.2.5:81"), email = f(n.email, "Email of the Tether view-only user", "email"), days = f(n.days || "14,3", "Warn at these days left, like 14,3");
    const pass = f("", n.configured ? "Password saved. Type to replace" : "Password", "password"); pass.setAttribute("autocomplete", "new-password");
    const ins = h("input", { type: "checkbox", style: "width:auto" }); ins.checked = !!n.insecure;
    const msg = h("div", { class: "mute", role: "status" });
    const run = async (label, fn) => { msg.className = "mute"; msg.textContent = label + "..."; try { await fn(); } catch (ex) { msg.className = "err"; msg.textContent = ex.message; } };
    const save = () => api("api/npm", { url: url.value, email: email.value, password: pass.value, days: days.value, insecure: ins.checked });
    npmBox.replaceChildren(h("div", { class: "card", style: "margin-bottom:12px" }, h("strong", {}, "Nginx Proxy Manager (read-only)"),
      h("div", { class: "mute" }, "Use a separate NPM user with view-only access and two-factor off, never an admin. Tether logs in and reads two lists (certificates and proxy hosts) and changes nothing. The password is stored encrypted and never shown again."),
      url, email, pass, days, h("label", {}, ins, " Allow a self-signed NPM certificate"), msg,
      h("div", { class: "row" },
        h("button", { class: "primary", onclick: () => run("Saving and testing", async () => { await save(); const r = await api("api/npm/test", {}); await load(true); msg.className = "ok"; msg.textContent = `Connected: login and one read worked (${r.certs} certificates).`; }) }, "Save and test"),
        n.configured ? h("button", { onclick: () => run("Refreshing", async () => { await api("api/npm/refresh", {}); await load(true); }) }, "Refresh now") : null,
        n.configured ? h("button", { class: "link", onclick: async () => { if (confirm("Disconnect NPM and forget the saved login?")) { await api("api/npm/delete", {}); load(); } } }, "Disconnect") : null,
        h("button", { onclick: () => npmBox.replaceChildren() }, "Close"))));
  }

  async function load(keepNpm) {
    try { data = await api("api/links"); } catch (e) { body.replaceChildren(errBox(e)); return; }
    pos = data.layout && data.layout.p && typeof data.layout.p === "object" ? data.layout.p : {};
    form.replaceChildren(); if (!keepNpm) npmBox.replaceChildren();
    const n = data.npm, st = !n.configured ? "not set up" : n.fails ? "error" : n.checked ? "connected" : "not read yet";
    npmPill.className = "pill " + (n.fails ? "bad" : n.checked ? "ok" : "");
    npmPill.textContent = "Nginx Proxy Manager: " + st;
    document.getElementById("nhint").textContent = n.configured ? "" : "Nginx lock icons need Nginx Proxy Manager connected: press the NPM pill below, then a lock shows on every link that sits behind NPM with a valid certificate.";
    paint(); certFetch(paint);
  }
  const npmPill = h("button", { class: "pill", title: "Nginx Proxy Manager connection", onclick: () => data && npmForm() });
  const ahint = h("p", { class: "mute", hidden: true, role: "status" }, "Arranging: drag a tile anywhere, or use its arrow buttons on a phone. Tiles snap to the grid and never overlap. Every move is saved at once. Press Done when finished.");
  const arrBtn = h("button", { class: "lbl", "aria-pressed": "false", title: "Drag tiles, or use the arrow buttons, to arrange" }, ic("tool-mode-move", 16), "Arrange"), resetBtn = h("button", { class: "lbl", hidden: true }, "Reset layout");
  arrBtn.onclick = () => { arrange = !arrange; if (!arrange) data && (pos = data.layout && data.layout.p || {}); arrBtn.lastChild.textContent = arrange ? "Done" : "Arrange"; arrBtn.setAttribute("aria-pressed", String(arrange)); resetBtn.hidden = ahint.hidden = !arrange; data && paint(); };
  resetBtn.onclick = async () => { if (confirm("Put every tile back in its own group, in name order?")) { await api("api/links/layout/reset", {}); await load(true); } };
  q.oninput = () => data && paint();
  body.replaceChildren(h("p", { class: "mute nhint", id: "nhint" }), h("div", { class: "row kbtools", style: "margin-bottom:8px" }, q, h("button", { class: "lbl", onclick: () => data && edit(null) }, ic("tool-duplicate", 16), "Add link"), arrBtn, resetBtn, npmPill), ahint, form, npmBox, top, box);
  await load();
}
