"use strict";
// Overview: a free canvas of cards (machines, hosts, VMs). View mode only opens a pop-out; Edit mode drags cards.
// The layout is one saved set of positions for the whole site: {nodes:{<id>:{x,y}}} (api/overview).
const OV_W = 220, OV_H = 128; // card size in canvas units
const OV_GRID = 20, OV_ZC = ["#4f8ef7", "#3fb68b", "#e0a030", "#c06be0", "#e06b6b"]; // grid step; zone colours (a zone is also named, never colour alone)
const OV_IP = /^\d{1,3}(\.\d{1,3}){3}$/;
// The known IPv4 of a card: a machine's from its inventory, a VM's from the hypervisor, a host's from the address it was added with. Empty when unknown.
const ovIP = n => { const v = n.kind === "machine" ? n.m.ip : n.kind === "vm" ? n.v.ip : n.c.host; return OV_IP.test(v || "") ? v : ""; };
const OV_WORD = { ok: "OK", warn: "Warning", bad: "Problem", unknown: "Checking" };

// Cards without a saved place go in rows by kind: hosts on top, then machines, VMs, then storage.
function ovAutoPlace(nodes, saved) {
  const next = { host: 0, machine: 0, vm: 0, storage: 0, network: 0 }, base = { host: 20, machine: 170, vm: 0, storage: 0, network: 0 };
  base.vm = base.machine + Math.ceil(nodes.filter(n => n.kind === "machine").length / 4) * 150 + 20;
  base.storage = base.vm + Math.ceil(nodes.filter(n => n.kind === "vm").length / 4) * 150 + 20;
  base.network = base.storage + Math.ceil(nodes.filter(n => n.kind === "storage").length / 4) * 150 + 20;
  const pos = {}, taken = nodes.filter(n => saved[n.id]).map(n => saved[n.id]);
  const hit = p => taken.some(t => Math.abs(t.x - p.x) < OV_W && Math.abs(t.y - p.y) < OV_H);
  for (const n of nodes) {
    if (saved[n.id]) { pos[n.id] = saved[n.id]; continue; }
    let p; do { const i = next[n.kind]++; p = { x: 20 + (i % 4) * (OV_W + 20), y: base[n.kind] + Math.floor(i / 4) * 150 }; } while (hit(p)); // skip spots a saved card already covers
    pos[n.id] = p;
  }
  return pos;
}

const stOverall = r => [...r.pools, ...r.volumes, ...r.disks].reduce((a, x) => OV_RANK[x.health] > OV_RANK[a] ? x.health : a, "ok");
// Everything below is computed from the live node data on each poll; nothing is typed in.
const OV_LVL = p => p >= 90 ? "bad" : p >= 75 ? "warn" : "ok"; // bar colour by how full
const OV_RANK = { bad: 3, warn: 2, ok: 1, unknown: 0 };
const ovPct = (u, t) => t > 0 ? Math.min(100, Math.max(0, u / t * 100)) : null;
// Per card: usage bars [[label, %]], problems [{sev, text}], updates waiting, backup {level, ok: time of the last good run}.
function ovMetrics(n, now) {
  const bars = [], issues = [], out = { bars, issues, upd: 0, bk: null };
  const add = (l, p) => { if (p != null) bars.push([l, p]); };
  if (n.kind === "machine") {
    const m = n.m, s = m.stats || {};
    if (!m.online) { if (!m.oftenOff) issues.push({ sev: "bad", text: "Offline" }); } // a laptop being off is normal
    else {
      add("CPU", s.cpu); const mem = ovPct(s.memUsed, s.memTotal); add("MEM", mem);
      const ds = (s.disks || []).filter(d => d.total > 0), dp = ovPct(ds.reduce((a, d) => a + d.used, 0), ds.reduce((a, d) => a + d.total, 0)); add("DISK", dp);
      const worst = Math.max(0, ...ds.map(d => d.used / d.total * 100));
      if (worst >= 80) issues.push({ sev: worst >= 90 ? "bad" : "warn", text: `Disk ${Math.round(worst)}% full` });
      if (mem >= 90) issues.push({ sev: "warn", text: `Memory ${Math.round(mem)}% used` });
    }
    const p = m.patches;
    if (p && !p.err && p.pending) { out.upd = p.pending; if (p.security) issues.push({ sev: "warn", text: `${p.security} security update${p.security > 1 ? "s" : ""} waiting` }); }
    const lim = (m.backupMax || 0) * 3600, bk = [];
    if (m.veeam && m.veeam.job) bk.push({ level: m.veeam.level || "ok", ok: m.veeam.result === "Failed" ? 0 : m.veeam.newest });
    for (const w of m.backups || []) if (w.checked) {
      const age = w.newest ? now - w.newest : 0;
      bk.push({ level: w.err || !w.newest || (lim && age > lim) ? "bad" : lim && age > lim * 0.75 ? "warn" : "ok", ok: w.err ? 0 : w.newest });
    }
    if (bk.length) {
      out.bk = { level: bk.reduce((a, b) => OV_RANK[b.level] > OV_RANK[a] ? b.level : a, "ok"), ok: Math.min(...bk.map(b => b.ok || 0)) };
      if (out.bk.level !== "ok") issues.push({ sev: out.bk.level, text: out.bk.level === "bad" ? "Backup failed or too old" : "Backup warning" });
    }
  } else if (n.kind === "storage") {
    const d = n.d || {}, vs = d.volumes && d.volumes.length ? d.volumes : d.pools || [];
    out.cap = { used: vs.reduce((a, x) => a + x.used, 0), total: vs.reduce((a, x) => a + x.total, 0) }; add("USED", ovPct(out.cap.used, out.cap.total));
    if (d.err) issues.push({ sev: "bad", text: "Cannot reach it" });
    for (const x of vs) { const p = ovPct(x.used, x.total); if (p >= 80) issues.push({ sev: p >= 90 ? "bad" : "warn", text: `${x.name} ${Math.round(p)}% full` }); }
    for (const x of [...(d.pools || []), ...(d.volumes || []), ...(d.disks || [])]) if (x.health === "bad" || x.health === "warn") issues.push({ sev: x.health, text: `${x.name}: ${x.detail || x.health}` });
  } else if (n.kind === "network") {
    const d = n.d || {}, ds = d.devices || [];
    if (d.err) issues.push({ sev: "bad", text: "Cannot reach it" });
    for (const x of ds) if (x.health === "bad" || x.health === "warn") issues.push({ sev: x.health, text: `${x.name}: ${x.detail || x.health}` });
    for (const x of d.wan || []) if (!x.up) issues.push({ sev: "bad", text: `Internet ${x.name} is down` });
  } else if (n.kind === "host") {
    const hs = ((n.d && n.d.hosts) || []).filter(x => x.memTotalMB);
    if (hs.length) { add("CPU", hs.reduce((a, x) => a + x.cpuPct, 0) / hs.length); add("MEM", ovPct(hs.reduce((a, x) => a + x.memUsedMB, 0), hs.reduce((a, x) => a + x.memTotalMB, 0))); }
    if (n.d && n.d.err) issues.push({ sev: "bad", text: "Cannot reach it" });
    for (const x of (n.d && n.d.hosts) || []) if (x.health === "bad" || x.health === "warn") issues.push({ sev: x.health, text: `${x.name}: ${x.detail || x.health}` });
  } else {
    if (n.v.cpuPct >= 0) add("CPU", n.v.cpuPct);
    add("MEM", ovPct(n.v.memUsedMB, n.v.memTotalMB));
  }
  return out;
}
// The whole-site summary: totals, health, patching, backups, and the problem list (worst first). unplaced = cards with no saved place.
function ovSummary(list, now, saved) {
  const S = { machines: { on: 0, off: 0, rest: 0 }, hosts: 0, vms: { run: 0, stop: 0 }, cap: { cpu: [], memUsed: 0, memTotal: 0, diskUsed: 0, diskTotal: 0 }, health: { ok: 0, warn: 0, bad: 0 }, upd: { n: 0, sec: 0 }, bk: { ok: 0, bad: 0, oldest: null }, attention: [], unplaced: [], st: { n: 0, used: 0, total: 0 }, nw: 0 };
  for (const n of list) {
    const mx = n.mx; S.health[n.status] !== undefined && S.health[n.status]++;
    if (n.kind === "storage") { S.st.n++; if (mx.cap) { S.st.used += mx.cap.used; S.st.total += mx.cap.total; } }
    else if (n.kind === "network") S.nw++;
    else if (n.kind === "host") S.hosts++;
    else if (n.kind === "vm") S.vms[n.v.power === "on" ? "run" : "stop"]++;
    else {
      const m = n.m, s = m.stats || {}; S.machines[m.online ? "on" : m.oftenOff ? "rest" : "off"]++;
      if (n.on) S.vms[m.online ? "run" : "stop"]++;
      if (m.online) { S.cap.cpu.push(s.cpu || 0); S.cap.memUsed += s.memUsed || 0; S.cap.memTotal += s.memTotal || 0; for (const d of s.disks || []) { S.cap.diskUsed += d.used; S.cap.diskTotal += d.total; } }
      if (mx.upd) { S.upd.n++; S.upd.sec += (m.patches || {}).security || 0; }
      if (mx.bk) { S.bk[mx.bk.level === "ok" ? "ok" : "bad"]++; if (mx.bk.ok && (S.bk.oldest === null || mx.bk.ok < S.bk.oldest)) S.bk.oldest = mx.bk.ok; }
    }
    for (const i of mx.issues) S.attention.push({ id: n.id, name: n.name, sev: i.sev, text: i.text });
  }
  S.attention.sort((a, b) => OV_RANK[b.sev] - OV_RANK[a.sev] || a.name.localeCompare(b.name));
  S.cap.cpu = S.cap.cpu.length ? S.cap.cpu.reduce((a, b) => a + b, 0) / S.cap.cpu.length : null;
  S.bk.oldest = S.bk.oldest === null ? null : now - S.bk.oldest;
  const h = S.health; S.word = h.bad ? "bad" : h.warn ? "warn" : h.ok ? "ok" : "unknown";
  if (saved && Object.keys(saved).length) S.unplaced = list.filter(n => !saved[n.id]);
  return S;
}
if (typeof module !== "undefined") module.exports = { ovAutoPlace, ovMetrics, ovSummary };

async function showOverview() {
  setNav("overview"); clearInterval(timer); app.className = "wide";
  const err = h("div", { class: "err" });
  let layout, me, machines = [], hvs = [], sts = [], nws = [], stData = {}, nwData = {}, vmmap = {}, hvData = {}, pos = {}, saved = {}, savedZ = [], zs = [], z = 1, editing = false, openId = null, list = [], unplaced = new Set(), sumOpen = localStorage.getItem("ovsum") ? localStorage.getItem("ovsum") === "1" : innerWidth > 700;
  try { [layout, me, machines, hvs, sts, nws] = await Promise.all([api("api/overview"), api("api/me"), getMachines(), api("api/hypervisors"), api("api/storage"), api("api/network")]); }
  catch (e) { return app.replaceChildren(h("div", { class: "err" }, e.message)); }
  saved = (layout && layout.nodes) || {}; savedZ = (layout && layout.zones) || [];
  const canEdit = me.role !== "viewer";
  const kindWord = n => n.kind === "machine" ? "Machine" : n.kind === "host" ? "Host" : n.kind === "storage" ? "Storage" : n.kind === "network" ? "Network" : "VM";

  const nodes = () => {
    const out = [], hosted = new Set();
    for (const m of machines) {
      const ref = vmmap[m.name.toLowerCase().split(".")[0]];
      if (ref) hosted.add(ref.hv + "|" + ref.vm);
      out.push({ id: "m:" + m.id, kind: "machine", name: m.name, m, on: ref && "h:" + ref.hv, status: m.online ? "ok" : m.oftenOff ? "unknown" : "bad", word: m.online ? "Online" : m.oftenOff ? "Off (as usual)" : "Offline" });
    }
    for (const c of hvs) {
      const d = hvData[c.id], hs = (d && d.hosts) || [];
      const st = !d ? "unknown" : d.err ? "bad" : hs.some(x => x.health === "bad") ? "bad" : hs.some(x => x.health === "warn") ? "warn" : "ok";
      out.push({ id: "h:" + c.id, kind: "host", name: c.name, c, d, status: st, word: d && d.err ? "Unreachable" : OV_WORD[st] });
    }
    for (const c of hvs) for (const v of (hvData[c.id] || {}).vms || []) {
      if (hosted.has(c.id + "|" + v.name)) continue; // a VM with an agent is already a machine card
      out.push({ id: "v:" + c.id + ":" + v.name, kind: "vm", name: v.name, v, c, on: "h:" + c.id, status: v.power === "on" ? "ok" : "unknown", word: v.power === "on" ? "Powered on" : v.power === "off" ? "Powered off" : "Unknown" });
    }
    for (const c of sts) { // a NAS: no line to a datastore yet, because the hypervisor adapters list no datastores to match
      const d = stData[c.id], st = !d ? "unknown" : d.err ? "bad" : d.res.overall;
      out.push({ id: "s:" + c.id, kind: "storage", name: c.name, c, d: d && (d.err ? { err: d.err } : d.res), status: st, word: d && d.err ? "Unreachable" : OV_WORD[st] });
    }
    for (const c of nws) { // a router, firewall or controller: UniFi, OPNsense
      const d = nwData[c.id], st = !d ? "unknown" : d.err ? "bad" : nwOverall(d.res);
      out.push({ id: "n:" + c.id, kind: "network", name: c.name, c, d: d && (d.err ? { err: d.err } : d.res), status: st, word: d && d.err ? "Unreachable" : OV_WORD[st] });
    }
    const now = Date.now() / 1000;
    for (const n of out) { // fold each card's problems into its status; a card that was fine takes its worst problem as its word
      n.mx = ovMetrics(n, now);
      const w = n.mx.issues.slice().sort((a, b) => OV_RANK[b.sev] - OV_RANK[a.sev])[0];
      if (w && n.status === "ok") { n.status = w.sev; n.word = w.text; }
    }
    return out;
  };

  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg"), canvas = h("div", { class: "ovcanvas" }, svg), sizer = h("div", { class: "ovsizer" }, canvas), scroller = h("div", { class: "ovscroll" }, sizer), panel = h("aside", { class: "ovpanel", hidden: true, "aria-label": "Details" });
  const bar = h("div", { class: "bar-row" }), sumEl = h("section", { class: "ovsum", "aria-label": "Environment summary" });
  const memGB = mb => mb ? Math.round(mb / 1024 * 10) / 10 + " GB" : "";
  const nVMs = d => `${(d.vms || []).filter(v => v.power === "on").length} of ${(d.vms || []).length} VMs on`;

  function fact(n) {
    if (n.kind === "machine") return n.m.online ? `${(n.m.hello || {}).os || n.m.os} · CPU ${Math.round((n.m.stats || {}).cpu || 0)}%` : "Last seen " + (n.m.lastSeen ? when(n.m.lastSeen) : "never");
    if (n.kind === "storage") return n.mx.cap && n.mx.cap.total ? Math.round(n.mx.cap.used * 100 / n.mx.cap.total) + "% used" : n.d ? n.d.err ? "Cannot reach it" : "no capacity reported" : n.c.type;
    if (n.kind === "network") return n.d ? n.d.err ? "Cannot reach it" : nwSummary(n.d).split(" · ").slice(0, 2).join(" · ") : n.c.type;
    if (n.kind === "host") return n.d ? n.d.err ? "Cannot reach it" : nVMs(n.d) : n.c.type;
    return `${n.v.cpus || "?"} CPU · ${memGB(n.v.memTotalMB) || "? GB"}`;
  }
  const ovBar = (l, p) => { p = Math.round(p); return h("div", { class: "ovbar", title: `${l} ${p}%` }, h("b", {}, l), h("span", { class: "ovtrack" }, h("i", { class: OV_LVL(p), style: `width:${p}%` })), h("em", {}, p + "%")); };
  // draw() rebuilds every card; moving the same <img> into the new card (instead of making a new one) keeps the icons from blinking.
  const icons = new Map();
  function icon(n) {
    const i = n.kind === "machine" ? kindIcon(n.m, 16) : ic(n.kind === "host" ? "server" : n.kind === "storage" ? "nas" : n.kind === "network" ? "network" : "vm", 16), key = i.src + "|" + i.title, old = icons.get(n.id);
    if (old && old.key === key) return old.el;
    icons.set(n.id, { key, el: i }); return i;
  }
  function card(n) {
    const mx = n.mx, isNew = unplaced.has(n.id);
    const c = h("div", { class: "ovnode s-" + n.status + (n.id === openId ? " sel" : ""), tabindex: "0", role: "button", "data-id": n.id, "aria-label": `${n.name}, ${kindWord(n)}, ${n.word}`, title: fact(n) },
      h("div", { class: "ovname" }, icon(n), h("span", {}, n.name), isNew ? h("b", { class: "ovnew" }, "New") : null),
      h("div", { class: "ovstat" }, h("i", { class: "ovdot" }), h("span", {}, n.word), h("em", {}, kindWord(n))),
      h("div", { class: "ovbars" }, ...(mx.bars.length ? mx.bars.map(([l, p]) => ovBar(l, p)) : [h("div", { class: "mute ovfact" }, fact(n))])),
      h("div", { class: "mute ovfoot" }, h("span", {}, ovIP(n) || (mx.bars.length ? fact(n) : "")),
        mx.upd ? h("b", { class: "ovbadge", title: `${mx.upd} update${mx.upd > 1 ? "s" : ""} waiting` }, "↑" + mx.upd) : null,
        mx.bk ? h("i", { class: "vd vfront " + mx.bk.level, title: "Backup " + mx.bk.level }) : null));
    c.onkeydown = e => { if (e.key === "Enter") open(n.id); };
    c.onpointerdown = e => {
      if (!editing || e.button) return;
      const p = pos[n.id], sx = e.clientX, sy = e.clientY; let moved = false;
      c.setPointerCapture(e.pointerId); c.classList.add("drag");
      c.onpointermove = ev => {
        if (!moved && Math.abs(ev.clientX - sx) + Math.abs(ev.clientY - sy) <= 4) return;
        moved = true;
        pos[n.id] = { x: snap(p.x + (ev.clientX - sx) / z, ev), y: snap(p.y + (ev.clientY - sy) / z, ev) };
        put(c, n.id); fit(); drawLinks();
      };
      c.onpointerup = () => { c.onpointermove = c.onpointerup = null; c.classList.remove("drag"); if (!moved) open(n.id); };
    };
    c.onclick = () => { if (!editing) open(n.id); }; // in Edit mode a card moves; a tap without moving opens it (pointerup)
    return c;
  }
  const snap = (v, ev) => Math.max(0, ev.altKey ? Math.round(v) : Math.round(v / OV_GRID) * OV_GRID); // Alt = free placement
  const put = (c, id) => { c.style.left = pos[id].x + "px"; c.style.top = pos[id].y + "px"; };
  const extent = () => { const v = Object.values(pos); return [Math.max(600, ...v.map(p => p.x + OV_W + 40), ...zs.map(q => q.x + q.w + 40)), Math.max(400, ...v.map(p => p.y + OV_H + 40), ...zs.map(q => q.y + q.h + 40))]; };
  const fit = () => { // the canvas is a little bigger than its furthest card or zone, so the page can scroll to it; zoom scales it
    const [w, hh] = extent();
    canvas.style.width = w + "px"; canvas.style.height = hh + "px"; canvas.style.transform = `scale(${z})`;
    sizer.style.width = w * z + "px"; sizer.style.height = hh * z + "px";
  };
  function setZoom(nz, whole) {
    const cx = (scroller.scrollLeft + scroller.clientWidth / 2) / z, cy = (scroller.scrollTop + scroller.clientHeight / 2) / z;
    z = Math.min(2, Math.max(0.3, Math.round(nz * 100) / 100)); fit(); showZoom();
    if (whole) { scroller.scrollLeft = scroller.scrollTop = 0; return; }
    scroller.scrollLeft = cx * z - scroller.clientWidth / 2; scroller.scrollTop = cy * z - scroller.clientHeight / 2;
  }
  const showZoom = () => { const el = bar.querySelector(".ovpct"); if (el) el.textContent = Math.round(z * 100) + "%"; };
  const fitAll = () => { const [w, hh] = extent(); setZoom(Math.min(1, (scroller.clientWidth - 4) / w, (scroller.clientHeight - 4) / hh), true); };
  // Drag helper for zones: calls f(dx, dy, event) in canvas units until release.
  const track = (el, e, f) => {
    if (e.button) return; e.preventDefault(); e.stopPropagation();
    const sx = e.clientX, sy = e.clientY; el.setPointerCapture(e.pointerId);
    el.onpointermove = ev => f((ev.clientX - sx) / z, (ev.clientY - sy) / z, ev);
    el.onpointerup = () => { el.onpointermove = el.onpointerup = null; fit(); drawLinks(); };
  };
  function zoneEl(q) {
    const col = OV_ZC[q.c % OV_ZC.length], el = h("div", { class: "ovzone", style: `border-color:${col};background:${col}22` }), head = h("div", { class: "ovzhead", style: `background:${col}` }, h("span", {}, q.name || "Zone"));
    const place = () => Object.assign(el.style, { left: q.x + "px", top: q.y + "px", width: q.w + "px", height: q.h + "px" });
    place(); el.append(head);
    if (editing) {
      const btn = (t, f) => h("button", { onpointerdown: e => e.stopPropagation(), onclick: f }, t);
      head.append(btn("Rename", () => { const t = prompt("Zone name", q.name); if (t != null) { q.name = t.slice(0, 40); draw(); } }), btn("Colour", () => { q.c = (q.c + 1) % OV_ZC.length; draw(); }), btn("Delete", () => { zs = zs.filter(x => x !== q); draw(); }));
      const o = { x: q.x, y: q.y, w: q.w, h: q.h }, grab = h("i", { class: "ovzr", title: "Drag to resize" });
      head.onpointerdown = e => { if (e.target === head || e.target.tagName === "SPAN") { Object.assign(o, q); track(head, e, (dx, dy, ev) => { q.x = snap(o.x + dx, ev); q.y = snap(o.y + dy, ev); place(); }); } };
      grab.onpointerdown = e => { Object.assign(o, q); track(grab, e, (dx, dy, ev) => { q.w = Math.max(100, snap(o.w + dx, ev)); q.h = Math.max(80, snap(o.h + dy, ev)); place(); }); };
      el.append(grab);
    }
    return el;
  }
  const addZone = () => { zs.push({ id: "z" + Date.now().toString(36), name: "New zone", x: snap(scroller.scrollLeft / z + 20, {}), y: snap(scroller.scrollTop / z + 20, {}), w: 400, h: 240, c: zs.length % OV_ZC.length }); draw(); };
  // Ctrl+wheel zooms; a two-finger pinch zooms on a phone (one finger scrolls the page as usual).
  scroller.addEventListener("wheel", e => { if (e.ctrlKey || e.metaKey) { e.preventDefault(); setZoom(z * (e.deltaY < 0 ? 1.1 : 1 / 1.1)); } }, { passive: false });
  const fingers = new Map(); let pinch = 0;
  const gap = () => { const [a, b] = [...fingers.values()]; return Math.hypot(a.x - b.x, a.y - b.y); };
  scroller.addEventListener("pointerdown", e => { if (e.pointerType === "touch") { fingers.set(e.pointerId, { x: e.clientX, y: e.clientY }); if (fingers.size === 2) pinch = gap(); } });
  scroller.addEventListener("pointermove", e => { if (fingers.has(e.pointerId)) { fingers.set(e.pointerId, { x: e.clientX, y: e.clientY }); if (fingers.size === 2 && pinch) { const g = gap(); setZoom(z * g / pinch); pinch = g; } } });
  for (const t of ["pointerup", "pointercancel"]) scroller.addEventListener(t, e => { fingers.delete(e.pointerId); pinch = 0; });
  // Links come from the data Tether already has: a VM (or a machine that is a VM) runs on a host. Straight lines, edge to edge.
  const links = () => list.filter(n => n.on && list.some(x => x.id === n.on)).map(n => ({ a: n.id, b: n.on, text: `${n.name} runs on ${list.find(x => x.id === n.on).name}` }));
  function drawLinks() {
    const byId = Object.fromEntries(list.map(n => [n.id, n])), W = OV_W / 2, H = OV_H / 2;
    svg.setAttribute("width", canvas.style.width); svg.setAttribute("height", canvas.style.height);
    svg.replaceChildren(...links().map(l => {
      const A = pos[l.a], B = pos[l.b], dx = B.x - A.x, dy = B.y - A.y, k = Math.min(dx ? W / Math.abs(dx) : 9, dy ? H / Math.abs(dy) : 9); // both ends use the same fraction of the centre line
      const bad = byId[l.a].status === "bad" || byId[l.b].status === "bad", on = openId && (l.a === openId || l.b === openId);
      const e = document.createElementNS(svg.namespaceURI, "line");
      e.setAttribute("x1", A.x + W + dx * k); e.setAttribute("y1", A.y + H + dy * k); e.setAttribute("x2", B.x + W - dx * k); e.setAttribute("y2", B.y + H - dy * k);
      e.setAttribute("class", "ovlink" + (bad ? " bad" : "") + (on ? " hl" : openId ? " dim" : ""));
      const t = document.createElementNS(svg.namespaceURI, "title"); t.textContent = l.text + (bad ? " (a problem at one end)" : ""); e.append(t);
      return e;
    }));
  }
  // The summary band above the canvas: always the tiles; "Details" adds capacity meters, the problem list and the Unplaced tray.
  function band(S) {
    const tile = (cls, label, big, sub) => h("div", { class: "ovtile " + cls }, h("div", { class: "ovtl" }, label), h("div", { class: "ovbig" }, big), h("div", { class: "mute ovsub" }, sub));
    const mt = S.machines, hl = S.health, plural = (n, w) => `${n} ${w}${n === 1 ? "" : "s"}`;
    const meter = (label, p, text) => h("div", { class: "ovcap" }, h("div", {}, h("span", {}, label), h("span", { class: "mute" }, text)), h("span", { class: "ovtrack big" }, h("i", { class: p == null ? "" : OV_LVL(p), style: `width:${p || 0}%` })));
    const bytes = (u, t) => t ? `${gb(u)} of ${gb(t)}` : "no data";
    const age = secs => secs < 3600 ? Math.max(1, Math.round(secs / 60)) + " min" : secs < 172800 ? Math.round(secs / 3600) + " h" : Math.round(secs / 86400) + " days";
    const att = S.attention.map(a => h("button", { class: "ovitem s-" + a.sev, onclick: () => open(a.id, true) }, h("i", { class: "ovdot" }), h("b", {}, a.name), h("span", {}, a.text)));
    const tray = S.unplaced.map(n => h("button", { class: "ovitem s-" + n.status, onclick: () => open(n.id, true) }, h("i", { class: "ovdot" }), h("b", {}, n.name), h("span", {}, kindWord(n))));
    sumEl.replaceChildren(
      h("div", { class: "ovtiles" },
        tile("s-" + S.word, "Health", { ok: "All OK", warn: "Attention", bad: "Problem", unknown: "Checking" }[S.word], `${hl.ok} ok · ${hl.warn} warn · ${hl.bad} bad`),
        tile(mt.off ? "s-bad" : "", NAV.machines, `${mt.on}/${mt.on + mt.off}`, mt.off ? `${mt.off} offline` : mt.rest ? `${mt.rest} off as usual` : "all online"),
        tile("", "Hosts and VMs", plural(S.hosts, "host"), `${S.vms.run} VMs running · ${S.vms.stop} stopped`),
        tile(S.upd.n ? "s-warn" : "", "Updates", S.upd.n, S.upd.n ? `machines waiting${S.upd.sec ? " · " + S.upd.sec + " security" : ""}` : "all up to date"),
        tile(S.st.n && S.attention.some(a => a.id[0] === "s") ? "s-warn" : "", "Storage", S.st.n ? (S.st.total ? Math.round(S.st.used * 100 / S.st.total) + "% used" : "-") : "none", S.st.n ? plural(S.st.n, "NAS") + (S.attention.some(a => a.id[0] === "s") ? " · needs attention" : " · healthy") : "none connected"),
        tile(S.nw && S.attention.some(a => a.id[0] === "n") ? "s-warn" : "", NAV.network, S.nw ? plural(S.nw, "source") : "none", S.nw ? (S.attention.some(a => a.id[0] === "n") ? "needs attention" : "healthy") : "none connected"),
        tile(S.bk.bad ? "s-bad" : "", "Backups", `${S.bk.ok} ok`, S.bk.ok + S.bk.bad ? `${S.bk.bad} stale or failed` + (S.bk.oldest !== null ? ` · oldest ok ${age(S.bk.oldest)}` : "") : "none watched")),
      h("button", { class: "link ovtog", "aria-expanded": String(sumOpen), onclick: () => { sumOpen = !sumOpen; localStorage.setItem("ovsum", sumOpen ? "1" : "0"); draw(); } }, (sumOpen ? "Hide" : "Show") + " details" + (S.attention.length ? ` (${S.attention.length} need attention)` : "")),
      ...(sumOpen ? [h("div", { class: "ovmore" },
        h("div", {}, h("h3", {}, "Capacity (machines with an agent)"), meter("CPU, average load", S.cap.cpu, S.cap.cpu == null ? "no data" : Math.round(S.cap.cpu) + "%"), meter("Memory", ovPct(S.cap.memUsed, S.cap.memTotal), bytes(S.cap.memUsed, S.cap.memTotal)), meter("Disk", ovPct(S.cap.diskUsed, S.cap.diskTotal), bytes(S.cap.diskUsed, S.cap.diskTotal)), ...(S.st.n ? [meter("Storage (NAS)", ovPct(S.st.used, S.st.total), bytes(S.st.used, S.st.total))] : [])),
        h("div", {}, h("h3", {}, "Needs attention"), ...(att.length ? att : [h("div", { class: "mute" }, "Nothing needs attention")])),
        h("div", {}, h("h3", {}, "Unplaced"), ...(tray.length ? [h("div", { class: "mute" }, "New since the layout was saved. Edit, then Done, to keep their places."), ...tray] : [h("div", { class: "mute" }, "Every card has a place")])))] : []));
  }
  function draw() {
    list = nodes(); const S = ovSummary(list, Date.now() / 1000, saved); unplaced = new Set(S.unplaced.map(n => n.id)); band(S); pos = { ...ovAutoPlace(list, saved), ...(editing ? pos : {}) };
    if (!editing) zs = savedZ.map(q => ({ ...q }));
    canvas.replaceChildren(...zs.map(zoneEl), svg, ...list.map(n => { const c = card(n); put(c, n.id); return c; })); fit(); drawLinks();
    canvas.classList.toggle("editing", editing);
    canvas.classList.toggle("hasopen", !!openId);
    bar.replaceChildren(h("strong", {}, NAV.overview),
      h("span", { class: "row" }, h("button", { "aria-label": "Zoom out", onclick: () => setZoom(z / 1.25) }, "-"), h("span", { class: "mute ovpct" }, Math.round(z * 100) + "%"), h("button", { "aria-label": "Zoom in", onclick: () => setZoom(z * 1.25) }, "+"), h("button", { onclick: fitAll }, "Fit all"),
        ...(editing ? [h("span", { class: "mute ovhint" }, "Cards snap to the grid (hold Alt to place freely)"), h("button", { onclick: addZone }, "Add zone"), h("button", { onclick: cancel }, "Cancel"), h("button", { class: "primary", onclick: done }, "Done")]
          : [canEdit ? h("button", { onclick: () => { editing = true; draw(); } }, "Arrange layout") : h("span", { class: "mute" }, "Read-only")])));
    const n = list.find(x => x.id === openId); n ? fill(n) : close();
  }
  async function done() {
    err.textContent = "";
    const out = {}; for (const n of list) out[n.id] = pos[n.id];
    try { await api("api/overview", { nodes: out, zones: zs }); saved = out; savedZ = zs; editing = false; draw(); } catch (e) { err.textContent = e.message; }
  }
  const cancel = () => { editing = false; err.textContent = ""; draw(); };

  // Pop-out: a side panel on a wide screen, a bottom sheet on a phone (same element, the page's CSS decides).
  function close() { openId = null; panel.hidden = true; }
  function open(id, centre) { // centre: from the summary lists, scroll the canvas so the card is in view
    openId = id; draw();
    if (centre && pos[id]) { scroller.scrollIntoView({ block: "nearest" }); scroller.scrollLeft = (pos[id].x + OV_W / 2) * z - scroller.clientWidth / 2; scroller.scrollTop = (pos[id].y + OV_H / 2) * z - scroller.clientHeight / 2; }
  }
  const copy = t => navigator.clipboard.writeText(t).then(() => err.textContent = "", () => { err.textContent = "Could not copy " + t; });
  const dl = rows => h("dl", { class: "ovfacts" }, ...rows.filter(r => r[1] != null && r[1] !== "").flatMap(([k, v]) => [h("dt", {}, k), h("dd", {}, String(v), k === "IP address" ? h("button", { class: "link", onclick: e => { copy(v); e.target.textContent = "Copied"; } }, "Copy") : null)]));
  const linkRows = n => {
    const ls = links().filter(l => l.a === n.id || l.b === n.id).map(l => list.find(x => x.id === (l.a === n.id ? l.b : l.a)));
    return ls.length ? [h("h3", {}, "Linked to"), h("div", { class: "row" }, ...ls.map(x => h("button", { onclick: () => open(x.id) }, x.name)))] : [];
  };
  // Phone bottom sheet: tap the grip for taller/shorter, swipe down to close (grip is hidden on a wide screen).
  const grip = h("button", { class: "ovgrip", "aria-label": "Make the panel taller or shorter" });
  let gy = 0;
  grip.onpointerdown = e => { gy = e.clientY; grip.setPointerCapture(e.pointerId); };
  grip.onpointerup = e => { const d = e.clientY - gy; if (d > 60) close(); else if (d < -30) panel.classList.add("tall"); else if (Math.abs(d) < 8) panel.classList.toggle("tall"); };
  function fill(n) {
    let rows, acts = [];
    if (n.kind === "machine") {
      const m = n.m, s = m.stats || {}, hello = m.hello || {};
      rows = [["Status", n.word], ["Type", KIND_NAME[m.kind] ? KIND_NAME[m.kind] + (m.kindSet ? "" : " (detected)") : "not known"], ["IP address", ovIP(n)], ["System", `${hello.os || m.os} ${hello.arch || ""}`.trim()], ["Agent version", hello.version], ["CPU", m.online ? Math.round(s.cpu) + "%" : ""],
        ["Memory", m.online && s.memTotal ? `${gb(s.memUsed)} / ${gb(s.memTotal)}` : ""], ["Up for", m.online ? uptime(s.uptime) : ""], ["Last seen", m.lastSeen ? when(m.lastSeen) : "never"],
        ["Runs on", n.on && (list.find(x => x.id === n.on) || {}).name],
        ["Updates", m.patches && !m.patches.err ? (m.patches.pending ? `${m.patches.pending} waiting` + (m.patches.security ? `, ${m.patches.security} security` : "") : "up to date") + (m.patches.reboot ? ", restart needed" : "") : ""],
        ["Backup", m.veeam ? veeamText(m.veeam).replace(/^Veeam: /, "") : ""]];
      for (const d of m.online ? s.disks || [] : []) rows.push(["Disk " + d.mount, `${gb(d.used)} / ${gb(d.total)}`]);
      acts.push(h("button", { class: "primary", onclick: () => go("machine/" + m.id) }, "Open machine page"), h("button", { onclick: () => go("machine/" + m.id + "/patching") }, "Updates"), h("button", { onclick: () => go("machine/" + m.id + "/backups") }, "Backups"));
      if (hasRd(m)) acts.push(h("button", { onclick: () => openRustDesk(m) }, "Remote"));
    } else if (n.kind === "host") {
      rows = [["Status", n.word], ["IP address", ovIP(n)], ["Type", n.c.type], ["Address", n.c.host], ["VMs on", n.d && !n.d.err ? nVMs(n.d) : ""], ["Problem", n.d && n.d.err]];
      for (const x of (n.d && n.d.hosts) || []) rows.push([x.name, `${OV_WORD[x.health] || x.health}${x.detail ? " · " + x.detail : ""}${x.memTotalMB ? ` · CPU ${Math.round(x.cpuPct)}%, memory ${memGB(x.memUsedMB)} of ${memGB(x.memTotalMB)}` : ""}`]);
      acts.push(h("button", { class: "primary", onclick: () => go("hypervisors") }, "Open Hosts page"));
    } else if (n.kind === "network") {
      const d = n.d || {};
      rows = [["Status", n.word], ["IP address", ovIP(n)], ["Type", n.c.type], ["Address", n.c.host], ["Summary", d.devices ? nwSummary(d) : ""], ["Problem", d.err]];
      for (const x of d.wan || []) rows.push(["Internet " + x.name, `${x.up ? "up" : "DOWN"}${x.ip ? " · " + x.ip : ""}${x.latencyMs ? " · " + x.latencyMs + " ms" : ""}`]);
      for (const x of d.devices || []) rows.push([x.name, `${nwWord[x.state] || x.state}${x.detail ? " · " + x.detail : ""}${x.firmware ? " · firmware " + x.firmware : ""}`]);
      acts.push(h("button", { class: "primary", onclick: () => go("network") }, "Open Network page"));
    } else if (n.kind === "storage") {
      const d = n.d || {};
      rows = [["Status", n.word], ["IP address", ovIP(n)], ["Type", n.c.type], ["Address", n.c.host], ["Used", fact(n)], ["Problem", d.err]];
      for (const x of d.pools || []) rows.push(["Pool " + x.name, `${OV_WORD[x.health]}${x.detail ? " · " + x.detail : ""} · ${gb(x.used)} of ${gb(x.total)}`]);
      for (const x of d.volumes || []) rows.push(["Volume " + x.name, `${OV_WORD[x.health]}${x.detail ? " · " + x.detail : ""} · ${gb(x.used)} of ${gb(x.total)}`]);
      const bad = (d.disks || []).filter(x => x.health !== "ok");
      rows.push(["Disks", `${(d.disks || []).length} total${bad.length ? ", " + bad.map(x => x.name + ": " + (x.detail || x.health)).join("; ") : ", all OK"}`]);
      acts.push(h("button", { class: "primary", onclick: () => go("storage") }, "Open Storage page"));
    } else {
      rows = [["Status", n.word], ["IP address", ovIP(n)], ["Host", n.c.name], ["Power", n.v.power], ["CPUs", n.v.cpus], ["Memory", memGB(n.v.memTotalMB)], ["Memory in use", n.v.memUsedMB ? memGB(n.v.memUsedMB) : ""], ["CPU in use", n.v.cpuPct >= 0 ? Math.round(n.v.cpuPct) + "%" : ""], ["On host", n.v.host]];
      acts.push(h("button", { class: "primary", onclick: () => go("hypervisors") }, "Open Hosts page"));
    }
    acts.push(h("button", { onclick: refresh }, "Refresh"));
    panel.replaceChildren(grip, h("div", { class: "bar-row" }, h("strong", {}, n.name), h("button", { class: "link", onclick: close }, "Close")),
      h("div", { class: "ovstat s-" + n.status }, h("i", { class: "ovdot" }), n.word, " · ", kindWord(n)),
      h("h3", {}, "Facts"), dl(rows), h("h3", {}, "Actions"), h("div", { class: "row" }, ...acts),
      ...(n.kind === "machine" && canEdit ? [h("h3", {}, "Type"), kindPicker(n.m, refresh), h("h3", {}, "Alerts"), alertCtl(n.m, refresh)] : []), ...linkRows(n));
    panel.hidden = false;
    canvas.querySelectorAll(".sel").forEach(e => e.classList.remove("sel"));
    canvas.querySelector(`[data-id="${CSS.escape(n.id)}"]`)?.classList.add("sel");
  }

  // Live data: machines every 30 s; the hypervisors are asked live (slow), so cards appear first and VMs fill in.
  async function refresh() {
    if (editing) return;
    try { machines = await getMachines(); } catch { return; }
    draw();
  }
  function loadHosts() {
    api("api/vm-map").then(m => { vmmap = m || {}; draw(); }).catch(() => {});
    for (const c of sts) api(`api/storage/${c.id}/data`).then(r => stData[c.id] = { res: { ...r, overall: stOverall(r) } }).catch(e => stData[c.id] = { err: e.message }).finally(draw);
    for (const c of nws) api(`api/network/${c.id}/data`).then(r => nwData[c.id] = { res: r }).catch(e => nwData[c.id] = { err: e.message }).finally(draw);
    for (const c of hvs) api(`api/hypervisors/${c.id}/vms`).then(d => hvData[c.id] = d).catch(e => hvData[c.id] = { err: e.message, hosts: [], vms: [] }).finally(draw);
  }
  app.replaceChildren(bar, err, sumEl, h("div", { class: "ovwrap" }, scroller, panel));
  draw(); loadHosts();
  timer = setInterval(refresh, 30000);
}
