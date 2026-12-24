"use strict";
const app = document.getElementById("app"), nav = document.getElementById("nav");
let timer = null, authed = false;
// Routes are the URL hash, so every page can be bookmarked: #machines, #machine/<id>/<tab>, #audit, #tokens, #password.
// A link click hands rustdesk:// to the OS without unloading the page (location.href froze it while the browser asked).
// The server adds the password only where Tether set it; otherwise the link carries the ID alone.
const hasRd = m => /^\d+$/.test(m.rustdesk || ""); // an ID is digits; never show "null" or blanks
const rdBtn = (m, stop) => h("button", { class: "lbl open", title: "Remote", "aria-label": "Remote", onclick: e => { if (stop) e.stopPropagation(); openRustDesk(m); } }, ic("remote", 14));
const openRustDesk = async m => {
  let r = { id: m.rustdesk, password: "" }; try { r = await api("api/machines/" + m.id + "/remote", {}); } catch { /* fall back to the ID */ }
  const l = document.createElement("a"); l.href = "rustdesk://connection/new/" + r.id + (r.password ? "?password=" + encodeURIComponent(r.password) : ""); l.click();
};
const go = r => location.hash === "#" + r ? route() : (location.hash = r);
function route() {
  if (!authed) return;
  const [p, a, b] = location.hash.slice(1).split("/");
  ({ overview: showOverview, alerts: showAlerts, scripts: showScripts, automations: showAutomations, hypervisors: showHypervisors, backups: showBackups, storage: showStorage, network: showNetwork, updates: showUpdates, kb: showKB, links: showLinks, links: showLinks, audit: showAudit, tokens: showTokens, password: showPassword, about: showAbout, credentials: () => showCredentials(a), settings: showSettings, lab: showLab }[p] || (p === "machine" && a ? () => showMachine(a, b) : showMachines))();
}
addEventListener("hashchange", route);

// h builds elements with textContent only, so server data is never parsed as HTML.
// replaceChildren(null) would print the word "null"; skip empty slots like h() does.
{ const rc = Element.prototype.replaceChildren; Element.prototype.replaceChildren = function (...k) { return rc.apply(this, k.filter(c => c != null && c !== false)); }; }
function h(tag, attrs, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) k.startsWith("on") ? (e[k] = v) : v === false ? 0 : e.setAttribute(k, v === true ? "" : v);
  for (const c of kids.flat()) if (c != null) e.append(c);
  return e;
}
async function api(path, body) {
  const r = await fetch(path, body === undefined ? {} : { method: "POST", headers: { "X-Tether": "1", "Content-Type": "application/json" }, body: JSON.stringify(body) });
  if (r.status === 401 && path !== "api/login" && path !== "api/login/totp") { showLogin(); throw new Error("signed out"); }
  if (!r.ok) throw new Error((await r.text()).trim() || r.statusText);
  return r.json();
}
const getMachines = () => api("api/machines");
// Click-to-sort for tables. State is per table key and lives until reload, so auto refreshes keep the order.
// Untouched = original order. get[i](row) returns a number (sorted numerically) or text; ties keep the original order.
const sortSt = {};
function sortClick(key, i, redraw) { const s = sortSt[key]; sortSt[key] = s && s.i === i ? { i, d: -s.d } : { i, d: 1 }; redraw(); }
const sortArrow = (key, i) => { const s = sortSt[key]; return s && s.i === i ? (s.d > 0 ? " ▲" : " ▼") : ""; };
const sortTh = (key, label, i, redraw) => h("th", { class: "sortth", "aria-sort": sortArrow(key, i) ? (sortSt[key].d > 0 ? "ascending" : "descending") : "none", onclick: () => sortClick(key, i, redraw) }, label + sortArrow(key, i));
function sortRows(key, rows, get) {
  const s = sortSt[key]; if (!s) return rows;
  return [...rows].sort((a, b) => { const x = get[s.i](a), y = get[s.i](b); return s.d * (typeof x === "number" && typeof y === "number" ? x - y : String(x).localeCompare(String(y), undefined, { numeric: true })); });
}
// Phone cards hide the heading row, so this strip of buttons (phone only) does the same job.
const sortBar = (key, labels, redraw) => h("div", { class: "sortbar" }, "Sort: ", ...labels.map((l, i) => h("button", { class: sortArrow(key, i) ? "on" : "", onclick: () => sortClick(key, i, redraw) }, l + sortArrow(key, i))));
const gb = n => (n / 1073741824).toFixed(1) + " GB";
const when = ts => new Date(ts * 1000).toLocaleString();
function uptime(s) { const d = Math.floor(s / 86400), hr = Math.floor(s % 86400 / 3600); return d ? `${d}d ${hr}h` : `${hr}h ${Math.floor(s % 3600 / 60)}m`; }

const GCOL = { red: "#e5484d", orange: "#f08c32", yellow: "#e5c322", green: "#3fb950", teal: "#20b2aa", blue: "#4c8dff", purple: "#9b6bff", pink: "#ec6bb0" };
// Row of colour dots; the chosen one has a ring. Clicking the chosen one again clears it ("" = none).
const swatches = (cur, pick) => h("span", { class: "swatches", role: "group", "aria-label": "Group colour" }, ...Object.entries(GCOL).map(([n, hex]) => h("button", { class: "sw" + (cur === n ? " on" : ""), title: n, "aria-label": n, "aria-pressed": String(cur === n), style: "background:" + hex, onclick: () => pick(cur === n ? "" : n) })));
// tool-* icons draw in currentColor, which an <img> cannot inherit (it showed black on dark): paint them with a CSS mask in the shared icon colour (--ico).
const ic = (n, s = 16) => n.startsWith("tool-") ? h("i", { class: "ic icm", style: `--i:url(icons/${n}.svg);width:${s}px;height:${s}px` }) : h("img", { src: `icons/${n}.svg`, alt: "", width: s, height: s, class: "ic" });
// Shared page pieces (Knowledge, Updates, Scripts, Alerts): heading with icon, header tile, "Needs a look" box (level = warn or bad), status dot.
const pageHead = (icon, title, ...right) => h("div", { class: "bar-row" }, h("h2", { class: "lbl", style: "margin:0" }, ic(icon, 22), title), h("span", { class: "row", style: "margin:0;justify-content:flex-end" }, ...right));
const tile = (label, icon, val, sub, level) => h("div", { class: "stt" + (level ? " " + level : "") }, h("div", { class: "mute" }, ic(icon), label), h("b", {}, val), sub ? h("div", { class: "mute" }, sub) : null);
const needsLook = (level, ...rows) => rows.length ? h("div", { class: "card", style: "margin-bottom:12px;border-color:var(--" + level + ")" }, h("h2", { class: "lbl" }, ic("warning"), "Needs a look"), ...rows) : null;
// Shared alert controls (Alerts page, Network box): Acknowledge hides it until it clears and returns; Mute also silences messages. `f` is a row from api/alerts.
const MUTE_FOR = [["1h", "1 hour"], ["1d", "1 day"], ["back", "Until it comes back"]];
const alertAct = (f, again, url, body) => api(url, Object.assign({ machine: f.machine, kind: f.kind }, body)).then(again).catch(e => alert(e.message));
const alertBtns = (f, again) => h("span", { class: "row", style: "margin:0" },
  h("button", { class: "link", onclick: () => alertAct(f, again, "api/alerts/dismiss", { dismiss: true }) }, "Acknowledge"),
  h("select", { title: "Mute: no messages for this alert", "aria-label": "Mute", style: "width:auto;flex:none", onchange: ev => ev.target.value && alertAct(f, again, "api/alerts/mute", { for: ev.target.value }) },
    h("option", { value: "" }, "Mute…"), ...MUTE_FOR.map(([v, t]) => h("option", { value: v }, t))));
const mutedList = (items, again) => items.length ? h("details", { class: "mute", style: "margin-bottom:12px" }, h("summary", {}, `Muted (${items.length})`),
  ...items.map(f => h("div", { class: "arow" }, h("span", { class: "amsg" }, f.msg.replace(/^Tether: /, ""), h("div", { class: "mute" }, f.mute < 0 ? "muted until it comes back" : "muted until " + when(f.mute))),
    h("button", { class: "link", onclick: () => alertAct(f, again, "api/alerts/mute", { for: "off" }) }, "Unmute")))) : null;
const sdot = (lv, t) => h("span", { class: "vdot " + lv, title: t || lv });
function meter(label, pct, right, icon) {
  const cls = pct > 90 ? "bad" : pct > 75 ? "warn" : "";
  const fill = h("i", { class: cls }); fill.style.width = Math.min(100, pct) + "%";
  return h("div", { class: "meter" }, h("div", {}, h("span", { class: "lbl" }, ic(icon), label, pct > 90 ? ic("warning") : null), h("span", { class: "mute" }, right)), h("div", { class: "bar" }, fill));
}

function showLogin() {
  authed = false;
  clearInterval(timer); nav.replaceChildren(); document.getElementById("subnav").replaceChildren(); document.body.classList.remove("hmenu");
  const err = h("div", { class: "err" });
  const u = h("input", { autocomplete: "username" }), p = h("input", { type: "password", autocomplete: "current-password" });
  const form = h("form", { class: "card login" }, h("h2", {}, "Sign in"), h("label", {}, "Username"), u, h("label", {}, "Password"), p, err, h("button", { class: "primary", type: "submit" }, "Continue"), forgotPanel());
  form.onsubmit = async ev => {
    ev.preventDefault(); err.textContent = "";
    try { showMFA(await api("api/login", { username: u.value, password: p.value })); } catch (e) { err.textContent = e.message; }
  };
  app.replaceChildren(brandLoop(), form); u.focus();
  restoreLink(showLogin).then(l => l && form.append(l));
}

// The mark with a light tracing an endless loop (CSS only; stops for reduced motion, see style.css).
function brandLoop() {
  const d = h("div", { class: "brand", "aria-hidden": "true" });
  const P = "M100 50C130 8 190 8 190 50S130 92 100 50 10 92 10 50 70 8 100 50Z";
  d.innerHTML = `<svg viewBox="0 0 200 100"><path class="trk" d="${P}"/><path class="spark" pathLength="100" d="${P}"/><path class="spark s2" pathLength="100" d="${P}"/></svg><img src="icons/logo.svg" alt="" width="52" height="52">`;
  return d;
}

function copyText(t, btn) {
  const done = () => { btn.textContent = "Copied"; setTimeout(() => btn.textContent = "Copy", 1500); };
  if (navigator.clipboard) { navigator.clipboard.writeText(t).then(done, () => {}); return; } // plain-HTTP pages have no clipboard API
  const ta = h("textarea", { style: "position:fixed;opacity:0" }); ta.value = t; document.body.append(ta); ta.select(); document.execCommand("copy"); ta.remove(); done();
}

// Lost password or phone: there is deliberately no web reset, so this shows the server commands.
function forgotPanel() {
  const cmd = t => h("div", {}, h("pre", {}, t), h("button", { type: "button", onclick: e => copyText(t, e.target) }, "Copy"));
  return h("details", { class: "mute forgot" }, h("summary", {}, "Forgot password / lost your phone?"),
    h("p", {}, "This cannot be reset from this page, on purpose: anyone who could would be able to take over your server. Run one of these on the computer that runs Tether. Being able to do that is the proof it is you."),
    h("strong", {}, "Docker"), h("p", {}, "In the folder with docker-compose.yml:"),
    h("p", {}, "New password (the two-step phone code stays):"), cmd("docker compose exec tether /app/tether-server --data /data --reset-admin-password"),
    h("p", {}, "Lost the phone (password stays; you set up two-step again):"), cmd("docker compose exec tether /app/tether-server --data /data --reset-admin-mfa"),
    h("strong", {}, "Without Docker"), h("p", {}, "Use your own data folder after --data. New password:"), cmd("./dist/tether-server --data ~/tether-data --reset-admin-password"),
    h("p", {}, "Lost the phone:"), cmd("./dist/tether-server --data ~/tether-data --reset-admin-mfa"),
    h("p", {}, "Have a recovery code? Sign in as usual and type the code where the 6-digit number goes."));
}

// Settings card: recovery codes left, and make a new set (asks the password; the old set stops working).
async function recoveryCard() {
  const st = await api("api/recovery-codes");
  if (st.left < 0) return null;
  const err = h("div", { class: "err" }), pw = h("input", { type: "password", autocomplete: "current-password", placeholder: "Your password" });
  const card = h("form", { class: "card", style: "margin-top:12px" }, h("strong", {}, "Recovery codes"),
    h("div", { class: "mute", style: "margin:4px 0 12px" }, `${st.left} of ${st.of} left. Each signs you in once if you lose your phone. Making a new set cancels the old ones.`),
    pw, err, h("button", { type: "submit" }, "Make new recovery codes"));
  card.onsubmit = async ev => {
    ev.preventDefault(); err.textContent = "";
    try { const r = await api("api/recovery-codes", { password: pw.value }); showCodes(r.codes, showSettings); } catch (e) { err.textContent = e.message; }
  };
  return card;
}

// Shown once, right after two-step set-up or a new set: copy or download, then carry on.
function showCodes(codes, next) {
  const text = codes.join("\n");
  const dl = h("a", { class: "button", href: "data:text/plain;charset=utf-8," + encodeURIComponent("Tether recovery codes (each works once)\n\n" + text + "\n"), download: "tether-recovery-codes.txt" }, "Download");
  const form = h("div", { class: "card login" }, h("h2", {}, h("span", { class: "lbl" }, ic("key", 22), "Save your recovery codes")),
    h("p", { class: "mute" }, "If you lose your phone, each code signs you in once in place of the 6-digit number. They are shown only now. Keep them somewhere safe, not on this server."),
    h("pre", {}, text), h("div", { class: "row" }, h("button", { type: "button", onclick: e => copyText(text, e.target) }, "Copy"), dl),
    h("button", { class: "primary", style: "margin-top:12px", onclick: next }, "I saved them, continue"));
  app.replaceChildren(form);
}

function showMFA(res) {
  const err = h("div", { class: "err" });
  const code = h("input", { inputmode: res.enroll ? "numeric" : false, autocomplete: "one-time-code", maxlength: "24" }); // sign-in also takes a recovery code
  const form = h("form", { class: "card login" }, h("h2", {}, h("span", { class: "lbl" }, ic("mfa", 22), res.enroll ? "Set up two-step sign-in" : "Two-step code")));
  if (res.enroll) form.append(h("p", { class: "mute" }, "Scan this code with an authenticator app (Aegis, 1Password, Google Authenticator…), then enter the 6-digit code."), h("img", { src: res.qr, alt: "QR code", width: 220, height: 220, style: "background:#fff;padding:8px;display:block;margin:8px auto" }), h("details", { class: "mute" }, h("summary", {}, "Can't scan?"), "Type this key into the app:", h("pre", {}, res.secret)));
  form.append(h("label", {}, res.enroll ? "6-digit code" : "6-digit code (or a recovery code)"), code, err, h("button", { class: "primary", type: "submit" }, "Sign in"));
  form.onsubmit = async ev => {
    ev.preventDefault(); err.textContent = "";
    try {
      const r = await api("api/login/totp", { ticket: res.ticket, code: code.value.trim() }); authed = true;
      if (r.codes) showCodes(r.codes, route);
      else if (r.recovery_left !== undefined) go("settings"); // a recovery code was used: Settings shows how many are left and makes a new set
      else route();
    } catch (e) { err.textContent = e.message; }
  };
  app.replaceChildren(form); code.focus();
}

function showPassword() {
  setNav("password"); clearInterval(timer);
  const err = h("div", { class: "err" });
  const f = n => h("input", { type: "password", autocomplete: n });
  const cur = f("current-password"), n1 = f("new-password"), n2 = f("new-password");
  const form = h("form", { class: "card login" }, h("h2", {}, "Change password"), h("label", {}, "Current password"), cur,
    h("label", {}, "New password (at least 12 characters)"), n1, h("label", {}, "New password again"), n2, err, h("button", { class: "primary", type: "submit" }, "Change password"));
  form.onsubmit = async ev => {
    ev.preventDefault(); err.textContent = "";
    if (n1.value !== n2.value) { err.textContent = "The two new passwords differ"; return; }
    try { await api("api/password", { current: cur.value, new: n1.value, confirm: n2.value }); showLogin(); document.querySelector(".login").prepend(h("p", { class: "mute" }, "Password changed. Sign in with the new one.")); }
    catch (e) { err.textContent = e.message; }
  };
  app.replaceChildren(form); cur.focus();
}

// ---- Machines: list (#machines) and detail (#machine/<id>/<tab>) ----
function osIcon(m, s) { const o = (m.hello || {}).os || m.os; return /windows/i.test(o) ? ic("windows", s) : /linux/i.test(o) ? ic("linux", s) : null; }
// Machine type (laptop, tablet, desktop, vm, server). No type known = the plain machine icon, never a guess.
const KIND_NAME = { laptop: "Laptop", tablet: "Tablet", desktop: "Desktop", vm: "Virtual machine", server: "Server" };
const kindIcon = (m, s) => { const k = KIND_NAME[m.kind] ? m.kind : "", i = ic(k ? (k === "vm" ? "vm" : "kind-" + k) : "kind-unknown", s); i.title = k ? KIND_NAME[k] + (m.kindSet ? "" : " (detected)") : "Type not known"; i.alt = i.title; return i; };
// Lets you set the type by hand (saved per machine); empty = the agent decides. Suggests the "often off" preset for laptops and tablets.
function kindPicker(m, onSaved) {
  const sel = h("select", { "aria-label": "Machine type", style: "width:auto", onchange: async () => { try { await api("api/machines/" + m.id + "/kind", { kind: sel.value }); onSaved && onSaved(); } catch (e) { alert(e.message); } } },
    h("option", { value: "", selected: !m.kindSet }, "Automatic" + (!m.kindSet && m.kind ? " (" + KIND_NAME[m.kind] + ")" : "")), ...Object.entries(KIND_NAME).map(([v, t]) => h("option", { value: v, selected: !!m.kindSet && m.kind === v }, t)));
  const tip = (m.kind === "laptop" || m.kind === "tablet") && !m.oftenOff ? h("span", { class: "mute" }, "A " + m.kind + " is often off. ", h("button", { class: "link", onclick: async () => {
    try { const c = (await api("api/machines/" + m.id + "/alerts")).cfg, off = new Set(c.rulesOff || []).add("offline"); await api("api/machines/" + m.id + "/alertcfg", { ...c, rulesOff: [...off], laptop: true }); onSaved && onSaved(); } catch (e) { alert(e.message); } } }, "Use the often-off alert preset")) : null;
  return h("div", { class: "roles" }, h("span", { class: "mute" }, "Type:"), sel, tip);
}
// One small popover at a time (group editors and pickers); Escape or a click elsewhere closes it. build() returns its contents and is re-run after each change.
let popClose = null;
const closePop = () => popClose && popClose();
function openPop(anchor, build) {
  const same = popClose && popClose.anchor === anchor; closePop(); if (same) return;
  const p = h("div", { class: "gpop", role: "dialog" }), fill = () => p.replaceChildren(...build());
  popClose = () => { p.remove(); popClose = null; anchor.isConnected && anchor.focus(); }; popClose.anchor = anchor; popClose.fill = fill;
  fill(); document.body.append(p);
  const r = anchor.getBoundingClientRect(); p.style.left = Math.max(8, Math.min(r.left + scrollX, innerWidth - p.offsetWidth - 8)) + "px"; p.style.top = r.bottom + scrollY + 4 + "px";
  p.querySelector("input,button")?.focus();
}
document.addEventListener("keydown", e => e.key === "Escape" && closePop());
document.addEventListener("mousedown", e => popClose && !e.target.closest(".gpop,[data-gpop]") && closePop());
const CARD_FIELDS = [["vm", "VM controls"], ["tags", "Groups and roles"], ["backups", "Backup folders"], ["veeam", "Veeam"], ["updates", "Updates waiting"], ["cpu", "CPU"], ["memory", "Memory"], ["drives", "Drives (Hide a drive here)"], ["links", "Links"]];
// Links for a machine card: the ones the user tied to it (always win) plus unlinked ones whose address host matches exactly this one machine (its IP, or the first label of its name). Never guesses between two.
function addrIs(x, url) { // does this machine's IP or name match the link's address host
  let host = ""; try { host = new URL(linkHref(url)).hostname.toLowerCase(); } catch {}
  return !!host && (x.ip === host || (!/^[\d.:]+$/.test(host) && x.name.toLowerCase().split(".")[0] === host.split(".")[0]));
}
function linksOf(m, all, machines) {
  return all.flatMap(l => l.machine ? (l.machine === m.id ? [{ l, by: "chosen" }] : []) : addrIs(m, l.url) && machines.filter(x => addrIs(x, l.url)).length === 1 ? [{ l, by: "address" }] : []);
}
const serverBadge = (m, s) => { if (!m.isServer) return null; const i = ic("server", s); i.title = "Tether server"; i.alt = "Tether server"; return i; };
// Free-form Arrange canvas for Endpoints: cards (CW wide, any height) sit at saved x,y.
const CW = 340, GAP = 10, SNAP = 10, NEAR = 8;
const hit = (a, b) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;
// Nearest spot to r (x,y,w,h) inside width W that clears every rect in others: the wanted spot, or beside/above/below another card. score ranks spots (default: distance).
function freeSpot(r, others, W, score) {
  const x0 = Math.max(0, Math.min(r.x, W - r.w)), c = [{ x: x0, y: Math.max(0, r.y) }, { x: 0, y: 0 }];
  for (const o of others) c.push({ x: o.x + o.w + GAP, y: o.y }, { x: o.x, y: o.y + o.h + GAP }, { x: o.x - r.w - GAP, y: o.y }, { x: o.x, y: o.y - r.h - GAP }, { x: x0, y: o.y + o.h + GAP }, { x: x0, y: o.y - r.h - GAP }, { x: o.x + o.w + GAP, y: r.y }, { x: o.x - r.w - GAP, y: r.y });
  const sc = score || (p => Math.hypot(p.x - r.x, p.y - r.y));
  const best = c.filter(p => p.x >= 0 && p.y >= 0 && p.x + r.w <= W && !others.some(o => hit({ ...r, ...p }, o))).sort((a, b) => sc(a) - sc(b))[0];
  return best || { x: x0, y: Math.max(0, ...others.map(o => o.y + o.h + GAP)) };
}

// Shared by Endpoints and Links. Children of cv are the cards, o.ids their keys in order, o.pos {id:[x,y]} saved spots.
// Each card goes to its saved spot; one with none, or that now overlaps (taller after a change), goes to the nearest free spot. Returns the spots used.
// When o.arranging a card can be dragged anywhere: snaps to the grid and to neighbours' edges (guide lines), never overlaps. Pointer events, so touch works too.
function freeCanvas(cv, o) {
  const { W, cw } = o, placed = [], pos = {}, els = [...cv.children];
  const rows = o.ids.map((id, i) => { const p = o.pos[id]; els[i].style.width = cw + "px"; return { id, el: els[i], p: Array.isArray(p) && p.length === 2 ? p : null, w: cw, h: els[i].offsetHeight }; });
  rows.sort((a, b) => (a.p ? 0 : 1) - (b.p ? 0 : 1) || (a.p ? a.p[1] - b.p[1] || a.p[0] - b.p[0] : 0));
  for (const r of rows) {
    const want = r.p ? { x: r.p[0], y: r.p[1], w: r.w, h: r.h } : { x: 0, y: 0, w: r.w, h: r.h };
    r.s = r.p && r.p[0] >= 0 && r.p[0] + cw <= W && !placed.some(q => hit(want, q)) ? want : { ...want, ...freeSpot(want, placed, W, r.p ? null : p => p.y * 1e4 + p.x) };
    placed.push(r.s); pos[r.id] = [r.s.x, r.s.y]; r.el.style.left = r.s.x + "px"; r.el.style.top = r.s.y + "px";
  }
  cv.style.height = Math.max(0, ...placed.map(q => q.y + q.h)) + (o.arranging ? 240 : 0) + "px";
  if (!o.arranging) return pos;
  const guide = (cls, st) => { const g = h("div", { class: "mguide " + cls, style: st }); cv.append(g); return g; };
  cv.onpointerdown = ev => {
    const c = ev.target.closest(".card"); if (ev.button || !c || ev.target.closest("button,a,input,select")) return;
    const me = rows.find(r => r.el === c); if (!me) return; const others = placed.filter(q => q !== me.s);
    const d = { x0: ev.clientX, y0: ev.clientY, ox: me.s.x, oy: me.s.y, moved: false, gs: [] }; c.setPointerCapture(ev.pointerId);
    c.onpointermove = e => {
      const dx = e.clientX - d.x0, dy = e.clientY - d.y0; if (!d.moved && Math.hypot(dx, dy) < 4) return;
      if (!d.moved) { d.moved = true; o.drag(true); c.classList.add("dragging"); }
      const near = (v, cands) => { let best = null; for (const [p, line] of cands) if (Math.abs(p - v) <= NEAR && (!best || Math.abs(p - v) < Math.abs(best[0] - v))) best = [p, line]; return best; };
      const nx = d.ox + dx, ny = d.oy + dy, sx = near(nx, others.flatMap(q => [[q.x, q.x], [q.x + q.w - me.w, q.x + q.w], [q.x + q.w + GAP, q.x + q.w + GAP / 2], [q.x - me.w - GAP, q.x - GAP / 2]])), sy = near(ny, others.flatMap(q => [[q.y, q.y], [q.y + q.h - me.h, q.y + q.h], [q.y + q.h + GAP, q.y + q.h + GAP / 2], [q.y - me.h - GAP, q.y - GAP / 2]]));
      const x = Math.max(0, Math.min(sx ? sx[0] : Math.round(nx / SNAP) * SNAP, W - me.w)), y = Math.max(0, sy ? sy[0] : Math.round(ny / SNAP) * SNAP);
      me.s.x = x; me.s.y = y; c.style.left = x + "px"; c.style.top = y + "px"; c.classList.toggle("bad", others.some(q => hit(me.s, q)));
      d.gs.forEach(g => g.remove()); d.gs = [];
      if (sx) d.gs.push(guide("v", `left:${sx[1]}px`)); if (sy) d.gs.push(guide("hz", `top:${sy[1]}px`));
      cv.style.height = Math.max(parseFloat(cv.style.height), y + me.h + 240) + "px";
      if (e.clientY < 70) scrollBy(0, -24); else if (e.clientY > innerHeight - 70) scrollBy(0, 24);
    };
    c.onpointerup = c.onpointercancel = () => {
      c.onpointermove = c.onpointerup = c.onpointercancel = null; d.gs.forEach(g => g.remove());
      if (!d.moved) return; o.drag(false);
      const s = freeSpot(me.s, others, W); pos[me.id] = [s.x, s.y]; o.save(me.id, [s.x, s.y]); // dropped on a card: nearest free slot
    };
  };
  return pos;
}

async function showMachines() {
  setNav("machines"); clearInterval(timer);
  const grid = h("div"), extra = h("div"), add = h("button", { class: "primary", onclick: addMachine }, "Download agent");
  let layout = { g: null, m: {}, o: [], p: {}, go: [] }, arranging = false, dragging = false, useCv = false; const expanded = new Set(); // p = canvas positions {id:[x,y]}; o = Arrange order (machine ids); expanded = cards with the "..." details open
   // card layout saved on the server (setting card_layout): g = global field list, m = per-machine lists; a field not in a list is hidden
  const cardOrder = id => layout.m[id] || layout.g || CARD_FIELDS.map(f => f[0]);
  const saveLayout = async () => { const l = { m: layout.m, o: layout.o }; if (layout.go.length) l.go = layout.go; if (layout.g) l.g = layout.g; if (Object.keys(layout.p).length) l.p = layout.p; await api("api/settings", { card_layout: JSON.stringify(l) }); draw(); };
  let view = { q: "", os: "", kind: "", type: "", sort: "custom", group: "" }; // kept across reloads; "custom" = the saved Arrange order (same as name until something is arranged)
  try { Object.assign(view, JSON.parse(localStorage.getItem("tether-machines-view") || "{}")); } catch { /* default view */ }
  if (view.sv !== 2) { if (view.sort === "name") view.sort = "custom"; view.sv = 2; } // one time: a saved Arrange order shows on every device, not only where Arrange was last used
  const save = () => { try { localStorage.setItem("tether-machines-view", JSON.stringify(view)); } catch { /* private mode */ } };
  const opts = (sel, list) => list.map(([v, t]) => h("option", { value: v, selected: v === sel }, t));
  // Editor popover: tick to show, arrows to reorder (drag works too). With a machine it edits that card alone; with null, the global layout.
  const layoutEditor = (anchor, m) => openPop(anchor, () => {
    const err = h("div", { class: "err" }), own = m && layout.m[m.id], on = [...(own || layout.g || CARD_FIELDS.map(f => f[0]))], off = CARD_FIELDS.map(f => f[0]).filter(f => !on.includes(f));
    const put = list => { if (m) layout.m[m.id] = list; else layout.g = list; return saveLayout().then(() => popClose && popClose.fill()).catch(x => { err.textContent = x.message; }); };
    const move = (f, to) => { const o = on.filter(x => x !== f); o.splice(to, 0, f); put(o); };
    const rows = [...on, ...off].map(f => { const isOn = on.includes(f), i = on.indexOf(f), name = CARD_FIELDS.find(x => x[0] === f)[1];
      return h("div", { class: "lrow", draggable: isOn ? "true" : "false", ondragstart: e => { e.dataTransfer.setData("text/layout", f); }, ondragover: e => e.preventDefault(),
        ondrop: e => { e.preventDefault(); const from = e.dataTransfer.getData("text/layout"); if (from && from !== f && isOn) move(from, i); } },
        h("label", {}, h("input", { type: "checkbox", checked: isOn, "aria-label": "Show " + name, onchange: e => put(e.target.checked ? [...on, f] : on.filter(x => x !== f)) }), name + (isOn ? "" : " (hidden)")),
        h("button", { "aria-label": "Move " + name + " up", disabled: !isOn || i === 0, onclick: () => move(f, i - 1) }, "↑"), h("button", { "aria-label": "Move " + name + " down", disabled: !isOn || i === on.length - 1, onclick: () => move(f, i + 1) }, "↓")); });
    const clear = () => { if (m) delete layout.m[m.id]; else layout.g = null; return saveLayout().then(() => popClose && popClose.fill()).catch(x => { err.textContent = x.message; }); };
    return [h("strong", {}, m ? "This card: " + m.name : "All cards"), h("div", { class: "mute" }, m ? (own ? "This card has its own layout." : "Using the global layout. Any change makes this card its own.") : "Tick what shows; arrows or drag to reorder."),
      ...rows, m ? (own ? h("button", { onclick: clear }, "Use global layout") : null) : (layout.g ? h("button", { onclick: clear }, "Reset to default") : null), err]; });
  // Arrange: cards get arrows and can be dragged onto each other; the order is saved on the server (card_layout.o) and shown as "Sort: my order".
  const reorder = (id, target, before) => { const ids = listMachines(last, { sort: "custom", order: layout.o }).map(m => m.id).filter(x => x !== id); const t = ids.indexOf(target); if (t < 0) return; ids.splice(t + (before ? 0 : 1), 0, id); layout.o = ids; layout.p = {}; // a grid move changes the order, so the free spots restart from it
    saveLayout().catch(x => alert(x.message)); };
  const arrBtn = h("button", { "aria-pressed": "false", title: "Drag cards anywhere to arrange (arrow buttons on a narrow screen)" }, "Arrange"), resetBtn = h("button", { hidden: true }, "Reset layout");
  arrBtn.onclick = () => { arranging = !arranging; arrBtn.textContent = arranging ? "Done" : "Arrange"; arrBtn.setAttribute("aria-pressed", String(arranging)); resetBtn.hidden = !arranging; if (arranging) { view.sort = "custom"; sortSel.value = "custom"; save(); } arranging ? draw() : refresh(); };
  resetBtn.onclick = () => { if (confirm("Forget the arranged layout and go back to the automatic grid, sorted by name?")) { layout.o = []; layout.p = {}; layout.go = []; view.sort = "custom"; sortSel.value = "custom"; save(); saveLayout().catch(x => alert(x.message)); } };
  const customize = h("button", { "data-gpop": "1", onclick: e => layoutEditor(e.currentTarget, null) }, "Customize cards");
  let last = [], groups = [], showHidden = new Set(), vmmap = {}, vmAt = 0, npmData = null, linkList = [];
  const vmRows = new Map();
  const search = h("input", { type: "search", placeholder: "Search by name", value: view.q, "aria-label": "Search machines", oninput: () => { view.q = search.value; save(); draw(); } });
  const osSel = h("select", { "aria-label": "Filter by OS", onchange: () => { view.os = osSel.value; save(); draw(); } }, ...opts(view.os, [["", "All systems"], ["windows", "Windows"], ["linux", "Linux"], ["other", "Other"]]));
  const kindSel = h("select", { "aria-label": "Virtual or physical", onchange: () => { view.kind = kindSel.value; save(); draw(); } }, ...opts(view.kind, [["", "All machines"], ["virtual", "Virtual"], ["physical", "Physical"]]));
  const typeSel = h("select", { "aria-label": "Filter by machine type", onchange: () => { view.type = typeSel.value; save(); draw(); } }, ...opts(view.type, [["", "All types"], ...Object.entries(KIND_NAME), ["none", "Type not known"]]));
  const gbar = h("div", { class: "gbar", role: "toolbar", "aria-label": "Groups" }), picked = new Set(), selBar = h("div"); let selecting = false;
  const selBtn = h("button", { "aria-pressed": "false", onclick: () => { selecting = !selecting; picked.clear(); selBtn.textContent = selecting ? "Done selecting" : "Select machines"; selBtn.setAttribute("aria-pressed", String(selecting)); drawSel(); draw(); } }, "Select machines");
  const sortSel = h("select", { "aria-label": "Sort machines", onchange: () => { view.sort = sortSel.value; save(); draw(); } }, ...opts(view.sort, [["name", "Sort: name"], ["custom", "Sort: my order"], ["os", "Sort: system"], ["status", "Sort: online first"], ["seen", "Sort: last seen"], ["backup", "Sort: oldest backup"], ["updates", "Sort: most updates waiting"]]));
  closePop();
  app.replaceChildren(h("div", { class: "bar-row" }, h("strong", {}, NAV.machines), h("span", { class: "row" }, arrBtn, resetBtn, customize, add)), gbar, h("div", { class: "filters" }, search, osSel, kindSel, typeSel, sortSel, selBtn), selBar, extra, grid);
  // The Linux one-liner comes from the server (/install.sh) and carries a single-use token; shown once.
  let known = null; // machine ids when the panel opened; a new id means one was added, so the panel closes
  const closeAdd = () => { known = null; extra.replaceChildren(); add.textContent = "Download agent"; };
  function addMachine() {
    if (known) return closeAdd(); // the button toggles
    known = new Set(last.map(m => m.id)); add.textContent = "Close";
    const err = h("div", { class: "err" }), out = h("div");
    let base = location.origin; // replaced by the server's advertised address (TETHER_PUBLIC_URL) below
    const dl = h("a", { class: "button primary", href: "api/setup-installer", download: "tether-setup.exe" }, "Windows: download installer");
    const linux = h("button", { onclick: async () => {
      err.textContent = "";
      try {
        const cmd = `curl -fsSL ${base}/install.sh | sudo sh -s -- --token ${(await api("api/enroll-tokens", { uses: 1 })).token}`;
        out.replaceChildren(h("div", { class: "mute", style: "margin-top:8px" }, "Run this on the Linux machine (one machine, valid 1 hour; shown once):"), h("pre", { style: "white-space:pre-wrap;word-break:break-all" }, cmd),
          h("button", { onclick: e => { navigator.clipboard?.writeText(cmd); e.target.textContent = "Copied"; } }, "Copy"));
      } catch (e) { err.textContent = e.message; }
    } }, "Linux: show install command");
    const lan = h("div", { class: "mute", style: "margin-top:8px" }), lanBtn = h("button", {});
    const showLan = on => { lanBtn.textContent = on ? "Switch off" : "Switch on"; lanBtn.onclick = async () => showLan((await api("api/lan-key", { on: !on })).on);
      const rot = h("button", { onclick: async () => { if (!confirm("Make a new key? Installer files already downloaded stop working; PCs already installed keep working.")) return; await api("api/lan-key", { on: false }); showLan((await api("api/lan-key", { on: true })).on); } }, "New key");
      lan.replaceChildren(on ? `Shared installer is ON: anyone on this network can open ${base}/setup and add a PC. ` : "Shared installer (one file for many PCs, no sign-in needed to download) is off. ", lanBtn, ...(on ? [" ", rot] : [])); };
    api("api/me").then(m => { base = m.base || base; return api("api/lan-key"); }).then(r => showLan(r.on));
    extra.replaceChildren(h("div", { class: "card", style: "margin-bottom:12px" }, h("div", { class: "bar-row" }, h("strong", {}, "Download agent"), h("button", { onclick: closeAdd }, "Close")),
      h("div", { class: "mute" }, "Windows: download, double-click, answer Yes (works once, for 1 hour)."), h("div", { class: "row", style: "margin-top:6px" }, dl, linux), err, out, lan, customToken()));
  }
  // Custom token (e.g. for a VM template): own expiry, optional never / unlimited uses. Those two need "I understand".
  function customToken() {
    const label = h("input", { placeholder: "Label (e.g. template)", maxlength: "60" }), exp = h("select", {}, h("option", { value: "1" }, "Expires in 1 day"), h("option", { value: "7" }, "7 days"), h("option", { value: "30" }, "30 days"), h("option", { value: "custom" }, "Custom days…"), h("option", { value: "never" }, "Never expires"));
    const days = h("input", { type: "number", min: "1", max: "3650", value: "90", style: "width:80px;display:none" }), unl = h("input", { type: "checkbox" }), ack = h("input", { type: "checkbox" });
    const warn = h("div", { class: "err", style: "display:none" }, "Anyone with this token can enrol a machine as yours. It can only be cancelled by revoking it, which breaks every template that has it baked in."), ackRow = h("label", { style: "display:none" }, ack, " I understand");
    const out = h("div"), list = h("div", { class: "mute" }), err = h("div", { class: "err" });
    const risky = () => exp.value === "never" || unl.checked;
    const sync = () => { days.style.display = exp.value === "custom" ? "" : "none"; warn.style.display = ackRow.style.display = risky() ? "" : "none"; };
    exp.onchange = unl.onchange = sync;
    const load = async () => { const r = await api("api/enroll-tokens"); list.replaceChildren(...r.map(t => h("div", { class: "row" }, `${t.label || "(no label)"}: ${t.unlimited ? "unlimited uses" : `${t.uses}/${t.maxUses} used`}, ${t.never ? "never expires" : "expires " + when(t.expires)} `,
      h("button", { onclick: async () => { if (confirm("Revoke this token? Any template with it baked in stops working.")) { await api("api/enroll-tokens/" + t.id + "/revoke", {}); load(); } } }, "Revoke")))); };
    const make = h("button", { onclick: async () => {
      err.textContent = ""; out.replaceChildren();
      if (risky() && !ack.checked) { err.textContent = "Tick “I understand” first."; return; }
      try {
        const r = await api("api/enroll-tokens", { uses: unl.checked ? 1 : 500, unlimited: unl.checked, never: exp.value === "never", days: exp.value === "never" ? 0 : +(exp.value === "custom" ? days.value : exp.value) || 1, label: label.value, understood: ack.checked });
        out.replaceChildren(h("div", { class: "mute" }, "Token (shown once):"), h("pre", { style: "white-space:pre-wrap;word-break:break-all" }, r.token)); load();
      } catch (e) { err.textContent = e.message; }
    } }, "Create token");
    load().catch(() => {});
    return h("details", { class: "mute", style: "margin-top:8px" }, h("summary", {}, "Custom token (templates, many machines)"), h("div", { class: "row", style: "margin-top:6px" }, label, exp, days, h("label", {}, unl, " Unlimited uses")), warn, ackRow, h("div", { class: "row" }, make), err, out, list);
  }
  const vmOf = m => vmmap[m.name.toLowerCase().split(".")[0]];
  function card(m) {
    const s = m.stats, hello = m.hello || {}, tick = () => { picked.has(m.id) ? picked.delete(m.id) : picked.add(m.id); drawSel(); draw(); }, open = () => arranging ? 0 : selecting ? tick() : go("machine/" + m.id);
    const gc = (m.groups || []).map(id => groups.find(g => g.id === id)).find(g => g && GCOL[g.color]); // first coloured group
    const pad = h("span", { class: "mpad", role: "group", "aria-label": "Move " + m.name }, ...[["Move earlier", "←", -1], ["Move later", "→", 1]].map(([t, g, d]) => h("button", { type: "button", title: t, "aria-label": t + ": " + m.name, onclick: e => { e.stopPropagation(); const n = d < 0 ? c.previousElementSibling : c.nextElementSibling; if (n && n.dataset.id) reorder(m.id, n.dataset.id, d < 0); } }, g)));
    const c = h("div", { "data-id": m.id, class: "card click" + (arranging ? " arr" : "") + (expanded.has(m.id) ? " more" : "") + (gc ? " gc" : "") + (selecting && picked.has(m.id) ? " picked" : ""), tabindex: "0", draggable: useCv && arranging ? "false" : "true", onclick: open, ...(gc ? { style: "--gc:" + GCOL[gc.color] } : {}),
      ondragstart: e => e.dataTransfer.setData(arranging ? "text/card" : "text/plain", selecting && picked.has(m.id) ? [...picked].join(",") : m.id),
      ...(arranging && !useCv ? { ondragover: e => { e.preventDefault(); c.classList.add("over"); }, ondragleave: () => c.classList.remove("over"), ondrop: e => { e.preventDefault(); c.classList.remove("over"); const id = e.dataTransfer.getData("text/card"); if (id && id !== m.id) reorder(id, m.id, true); } } : {}) },
      h("h2", {}, h("span", { class: "lbl" }, selecting ? h("input", { type: "checkbox", checked: picked.has(m.id), "aria-label": "Select " + m.name, style: "width:auto;margin:0", onclick: e => e.stopPropagation(), onchange: tick }) : null, h("span", { class: "mname", title: m.name }, m.name)), h("span", { class: "lbl" }, m.isServer ? h("span", { class: "hic srvpulse", title: "This machine runs the Tether server" }, ic("logo", 20)) : null, h("span", { class: "hic", title: "Tether agent status" }, agentIcon(m)), h("span", { class: "hic", title: m.online ? "Online" : "Offline" }, ic(m.online ? "online" : "offline", 20)), arranging ? pad : h("button", { class: "lbl open", title: "More: roles, groups, customize this card", "aria-label": "More for " + m.name, "aria-expanded": String(expanded.has(m.id)), onclick: e => { e.stopPropagation(); expanded.has(m.id) ? expanded.delete(m.id) : expanded.add(m.id); draw(); } }, h("i", { class: "ic icm dots", style: "--i:url(icons/tool-more.svg);width:16px;height:16px" })))),
      h("div", { class: "msub" }, osIcon(m, 16), kindIcon(m, 16), serverBadge(m, 16), (lk => lk ? lockEl(lk) : null)((m.online && m.ip ? tlsLock(m.ip + ":443") : null) || npmLock(npmData, m.name, m.ip)), h("span", { class: "mute msum" }, m.online ? `${hello.os || m.os} ${hello.arch || ""}${isVirtual(m, vmOf) ? " · VM" : ""} · up ${uptime(s.uptime)}` : "Offline · last seen " + (m.lastSeen ? when(m.lastSeen) : "never"))));
    const P = {}, ref = vmOf(m); // card parts by field id; the saved layout picks which show and in what order
    const acts = h("div", { class: "macts" }); // always-visible actions row, last on the card: remote control, then VM buttons
    P.vm = () => { if (!ref) return; // an ESXi VM we may control: the row is kept between redraws so an open panel survives
      const key = m.id + ref.power + ref.ops; // row kept between redraws so an open panel survives; a power change makes a fresh one
      if (!vmRows.has(key)) vmRows.set(key, vmButtons(ref, h("div"), () => { vmAt = 0; }));
      acts.append(h("div", { class: "vmact" }, h("span", { class: "mute" }, "Virtual machine"), vmRows.get(key)));
    };
    const roles = m.roles || [], editRoles = async e => { // roles are saved per machine on the server
      e.stopPropagation(); const v = prompt("Roles for " + m.name + " (comma separated, up to 8; empty clears):", roles.join(", "));
      if (v === null) return;
      try { m.roles = (await api("api/machines/" + m.id + "/roles", { roles: v.split(",") })).roles; draw(); } catch (x) { alert(x.message); } };
    P.tags = () => c.append(h("div", { class: "roles xtra" }, ...(m.groups || []).map(id => groups.find(g => g.id === id)).filter(Boolean).map(g => h("span", { class: "role grp", title: "Group" }, g.name)), ...roles.map(r => h("span", { class: "role" }, r)), h("button", { class: "lbl open", title: "Edit roles", "aria-label": "Edit roles", onclick: editRoles }, roles.length ? "Edit" : "+ roles"), h("button", { class: "lbl open", "data-gpop": "1", title: "Add to or remove from groups", "aria-label": "Groups for " + m.name, onclick: e => { e.stopPropagation(); groupPicker(e.currentTarget, [m.id], "Groups for " + m.name); } }, "+ group")));
    P.backups = () => { for (const w of m.backups || []) { // colour: ok under 75% of the alert limit, warn up to it, bad past it or unreadable
      const age = w.newest ? Date.now() / 1000 - w.newest : 0, lim = m.backupMax * 3600;
      const cls = !w.checked ? "" : w.err || !w.newest || age > lim ? "bad" : age > lim * 0.75 ? "warn" : "ok";
      c.append(h("div", { class: "pill " + cls, style: "margin-top:6px;display:inline-block;margin-right:4px", title: w.path }, "Backup " + w.path + ": " + (!w.checked ? "not checked yet" : w.err ? "cannot read" : w.newest ? ago(w.newest) + " old" : "no files")));
    } };
    P.veeam = () => { if (m.veeam) c.append(veeamDot(m.veeam, e => { e.stopPropagation(); go("machine/" + m.id + "/backups"); })); };
    const pt = m.patches; // updates waiting: bad when security ones wait, warn for others, ok when none; nothing shown when updates are ignored or blocked (detail lives in the Patching tab)
    P.updates = () => { if (!(m.neverRun || m.ignoreWarn) && pt && !pt.err) c.append(h("div", { class: "pill " + (pt.security ? "bad" : pt.pending ? "warn" : "ok"), style: "margin-top:6px;display:inline-block;margin-right:4px;cursor:pointer", title: "Open the Patching tab", onclick: e => { e.stopPropagation(); go("machine/" + m.id + "/patching"); } },
      pt.pending ? `${pt.pending} update${pt.pending > 1 ? "s" : ""} waiting` + (pt.security ? `, ${pt.security} security` : "") : "up to date", pt.reboot ? " · restart needed" : "")); };
    c.onkeydown = e => { if (e.key === "Enter" && e.target === c) open(); };
    P.cpu = () => m.online && c.append(meter("CPU", s.cpu, s.cpu.toFixed(0) + "%", "cpu"));
    P.memory = () => m.online && c.append(meter("Memory", s.memTotal ? s.memUsed / s.memTotal * 100 : 0, `${gb(s.memUsed)} / ${gb(s.memTotal)}`, "memory"));
    P.drives = () => { if (!m.online) return;
      const hid = m.hiddenDrives || [], shown = showHidden.has(m.id);
      const setHidden = async (mount, on) => { // saved per machine as "id|mount" in the hidden_drives setting
        const cur = ((await api("api/settings")).hidden_drives || "").split(",").map(x => x.trim()).filter(x => x && x !== m.id + "|" + mount);
        if (on) cur.push(m.id + "|" + mount); await api("api/settings", { hidden_drives: cur.join(",") }); m.hiddenDrives = on ? [...hid, mount] : hid.filter(x => x !== mount); draw(); };
      for (const d of s.disks || []) {
        const isH = hid.includes(d.mount); if (isH && !shown) continue;
        const row = meter("Disk " + d.mount + (isH ? " (hidden)" : ""), d.used / d.total * 100, `${gb(d.used)} / ${gb(d.total)}`, "disk");
        row.firstChild.append(h("button", { class: "lbl open", title: isH ? "Stop hiding this drive" : "Hide this drive (no space warnings)", "aria-label": isH ? "Unhide drive " + d.mount : "Hide drive " + d.mount, onclick: e => { e.stopPropagation(); setHidden(d.mount, !isH).catch(() => {}); } }, isH ? "◉" : "⊘"));
        c.append(row);
      }
      if (hid.length) c.append(h("a", { href: "#", class: "mute", onclick: e => { e.preventDefault(); e.stopPropagation(); shown ? showHidden.delete(m.id) : showHidden.add(m.id); draw(); } }, shown ? "hide hidden drives" : "show hidden drives (" + hid.length + ")"));
    };
    P.links = () => { const mine = linksOf(m, linkList, last); if (!mine.length) return; // up to 3 icon buttons, "+N" (or just a count on a phone) opens the full list
      const one = ({ l, by }) => h("a", { class: "lbl lkicon", href: linkHref(l.url), target: "_blank", rel: "noopener noreferrer", title: l.name + (by === "address" ? " (matched by address)" : ""), "aria-label": "Open " + l.name, onclick: e => e.stopPropagation() }, badge(l.name, brandOf(l.icon, l.name, l.url)));
      const narrow = matchMedia("(max-width:700px)").matches, shown = narrow ? [] : mine.slice(0, 3), more = mine.length - shown.length;
      c.append(h("div", { class: "lbl lkrow" }, h("span", { class: "mute" }, "Links"), ...shown.map(one), more ? h("button", { class: "lbl open", "data-gpop": "1", "aria-label": mine.length + " links for " + m.name, onclick: e => { e.stopPropagation(); openPop(e.currentTarget, () => [h("strong", {}, "Links for " + m.name), ...mine.map(({ l, by }) => h("a", { class: "lbl", href: linkHref(l.url), target: "_blank", rel: "noopener noreferrer" }, badge(l.name, brandOf(l.icon, l.name, l.url)), l.name, by === "address" ? h("span", { class: "mute" }, " matched by address") : null))]); } }, narrow ? String(more) : "+" + more) : null)); };
    if (hasRd(m)) acts.append(h("button", { class: "rcbtn", title: "Open remote control for " + m.name, onclick: e => { e.stopPropagation(); openRustDesk(m); } }, ic("remote", 18), "Remote control"));
    else if (m.rdState === "failed" || m.rdState === "running") acts.append(h("div", { class: "mute", title: m.rdDetail || "" }, m.rdState === "failed" ? "Remote control install failed" + (m.rdDetail ? ": " + m.rdDetail.slice(-120) : "") : "Remote control install started, no result yet" + (m.rdDetail ? " (last try failed: " + m.rdDetail.slice(-100) + ")" : "")));
    for (const id of cardOrder(m.id)) P[id] && P[id]();
    if (acts.children.length) c.append(acts);
    c.append(h("div", { class: "xtra" }, h("button", { "data-gpop": "1", onclick: e => { e.stopPropagation(); layoutEditor(e.currentTarget, m); } }, "Customize this card")));
    return c;
  }
  // Groups: a chip bar under the heading filters the grid; "..." on a chip edits it; machines are added from the card, by Select machines, or by dragging a card onto a chip. Editors are one small popover (Escape closes).
  const run = async (err, fn) => { err.textContent = ""; try { await fn(); await refresh(); return true; } catch (x) { err.textContent = x.message; return false; } };
  const member = (gid, ids, on) => Promise.all(ids.map(id => api(`api/groups/${gid}/member`, { machine: id, in: on })));
  // Name + colour + Create; the new group also gets `ids` (the machine(s) the picker was opened for).
  const newRow = (err, ids, done) => { let col = ""; const nn = h("input", { placeholder: "New group name", maxlength: "40", "aria-label": "New group name" }), sw = h("span"), setC = c => { col = c; sw.replaceChildren(swatches(col, setC)); }; setC("");
    const create = async () => { if (nn.value.trim() && await run(err, async () => { const r = await api("api/groups", { name: nn.value, color: col }); if (ids.length) await member(r.id, ids, true); })) done(); };
    nn.onkeydown = ev => ev.key === "Enter" && create();
    return h("div", {}, h("div", { class: "row" }, nn, h("button", { class: "primary", onclick: create }, "Create")), sw); };
  const groupMenu = (gid, anchor) => openPop(anchor, () => { const g = groups.find(x => x.id === gid); if (!g) return [];
    const err = h("div", { class: "err" }), nm = h("input", { value: g.name, maxlength: "40", "aria-label": "Group name" }), ren = () => run(err, () => api("api/groups", { id: g.id, name: nm.value }));
    nm.onkeydown = ev => ev.key === "Enter" && ren();
    return [h("strong", {}, "Group"), h("div", { class: "row" }, nm, h("button", { class: "primary", onclick: ren }, "Rename")), swatches(g.color, c => run(err, () => api("api/groups", { id: g.id, name: g.name, color: c }))),
      h("button", { class: "link", onclick: async () => { if (confirm(`Delete group "${g.name}"? The machines stay.`) && await run(err, () => api(`api/groups/${g.id}/delete`, {}))) closePop(); } }, "Delete group"), err]; });
  // Pick groups for machines: one toggle per group (a tick as well as the colour), plus a new-group row.
  const groupPicker = (anchor, ids, title) => openPop(anchor, () => { const err = h("div", { class: "err" });
    return [h("strong", {}, title), ...groups.map(g => { const n = ids.filter(i => g.machines.includes(i)).length, all = n === ids.length;
      return h("button", { class: "gpick" + (all ? " on" : ""), "aria-pressed": String(all), onclick: () => run(err, () => member(g.id, ids.filter(i => g.machines.includes(i) === all), !all)) }, (all ? "✓ " : n ? "– " : "") + g.name + (ids.length > 1 ? ` (${n}/${ids.length})` : "")); }),
      newRow(err, ids, closePop), err]; });
  let barSig = "";
  function drawBar() {
    const sig = view.group + "|" + last.length + "|" + groups.map(g => g.id + g.name + g.color + g.machines.length).join("|"); if (sig === barSig) return; barSig = sig; popClose && popClose.fill(); // the open popover follows the new data (not on every poll, so typing survives)
    const set = id => { view.group = view.group === id ? "" : id; save(); drawBar(); draw(); };
    const drop = (g, el) => { el.ondragover = ev => { ev.preventDefault(); el.classList.add("over"); }; el.ondragleave = () => el.classList.remove("over");
      el.ondrop = async ev => { ev.preventDefault(); el.classList.remove("over"); const ids = (ev.dataTransfer.getData("text/plain") || "").split(",").filter(i => last.some(m => m.id === i)); if (ids.length) { try { await member(g.id, ids, true); await refresh(); } catch (x) { alert(x.message); } } }; return el; };
    const chip = (id, name, n, col, g) => { const on = view.group === id, el = h("span", { class: "gchip" + (on ? " on" : "") }, h("button", { class: "gname", "aria-pressed": String(on), onclick: () => set(id) }, GCOL[col] ? h("span", { class: "gdot", style: "background:" + GCOL[col] }) : null, name, h("span", { class: "mute" }, " " + n)),
      g ? h("button", { class: "gmore", "data-gpop": "1", title: "Rename, colour or delete", "aria-label": "Options for group " + g.name, onclick: ev => groupMenu(g.id, ev.currentTarget) }, "…") : null); return g ? drop(g, el) : el; };
    gbar.replaceChildren(chip("", "All", last.length, "", null), ...groups.map(g => chip(g.id, g.name, g.machines.length, g.color, g)), h("button", { class: "gchip gnew", "data-gpop": "1", onclick: ev => openPop(ev.currentTarget, () => { const err = h("div", { class: "err" }); return [h("strong", {}, "New group"), newRow(err, [], closePop), err]; }) }, "+ New group"));
  }
  // Select machines: tick cards, then add them all to a group.
  function drawSel() {
    if (!selecting) return selBar.replaceChildren();
    const n = picked.size, ids = [...picked];
    selBar.replaceChildren(h("div", { class: "selbar" }, h("span", {}, n + " selected"), h("button", { onclick: () => { listMachines(last, view, vmOf).forEach(m => picked.add(m.id)); drawSel(); draw(); } }, "Select all shown"),
      h("button", { class: "primary", disabled: n ? false : true, "data-gpop": "1", onclick: ev => groupPicker(ev.currentTarget, ids, "Add to group") }, "Add to group")));
  }
  const placeCards = (cv, list) => { const p = freeCanvas(cv, { ids: list.map(m => m.id), pos: layout.p, cw: CW, W: Math.max(CW, cv.clientWidth), arranging, drag: b => { dragging = b; }, save: (id, xy) => { layout.p[id] = xy; const at = i => layout.p[i] || [1e9, 1e9]; layout.o = last.map(m => m.id).sort((a, b) => at(a)[1] - at(b)[1] || at(a)[0] - at(b)[0]); saveLayout().catch(x => alert(x.message)); } }); if (arranging) Object.assign(layout.p, p); }; // the order follows the spots so a phone sees the same order
  const gorder = () => { const ids = [...groups.map(g => g.id), "_"], r = id => { const i = layout.go.indexOf(id); return i < 0 ? 1e6 + ids.indexOf(id) : i; }; return ids.sort((a, b) => r(a) - r(b)); }; // "_" = Ungrouped
  const gto = (from, to) => { const ids = gorder(), i = ids.indexOf(from), j = ids.indexOf(to); if (i < 0 || j < 0 || i === j) return; ids.splice(j, 0, ids.splice(i, 1)[0]); layout.go = ids; saveLayout().catch(x => alert(x.message)); }; // auto spots are kept, and saved on the first drop
  async function refresh() {
    try { let cs; [last, groups, cs] = await Promise.all([getMachines(), api("api/groups"), api("api/settings")]); const l = JSON.parse(cs.card_layout || "{}"); layout = { g: Array.isArray(l.g) ? l.g : null, m: l.m && typeof l.m === "object" ? l.m : {}, o: Array.isArray(l.o) ? l.o : [], go: Array.isArray(l.go) ? l.go : [], p: arranging ? layout.p : l.p && typeof l.p === "object" ? l.p : {} }; } catch { return; }
    if (view.group && !groups.some(g => g.id === view.group)) { view.group = ""; save(); } // a filter on a deleted group is dropped
    for (const id of [...picked]) if (!last.some(m => m.id === id)) picked.delete(id);
    drawBar(); drawSel();
    if (Date.now() - vmAt > 60000) { vmAt = Date.now(); api("api/vm-map").then(x => { vmmap = x; }).catch(() => { /* no ESXi actions login: no VM row */ }); api("api/links").then(x => { npmData = x.npm; linkList = x.links || []; }).catch(() => {}); /* Nginx locks */ }
    if (known && last.some(m => !known.has(m.id))) closeAdd();
    draw(); certFetch(draw);
  }
  function draw() {
    if (dragging) return; // a redraw would drop the card being dragged
    if (!last.length) { grid.replaceChildren(h("p", { class: "mute" }, "No machines yet. Use Download agent.")); return; }
    const list = listMachines(last, { ...view, order: layout.o }, vmOf);
    // Canvas: wide screen, no filter, and Arrange on or a layout saved. Otherwise the grouped grid (narrow: arrow buttons).
    useCv = !matchMedia("(max-width:700px)").matches && !(view.q || view.os || view.kind || view.type || view.group) && (arranging || Object.keys(layout.p).length > 0);
    // Re-attaching the kept VM-action row blurs a focused input (e.g. the type-the-name confirm box); put focus and caret back.
    const a = document.activeElement, keep = a && grid.contains(a) && a.matches("input,select,textarea") ? a : null;
    const s = keep && [keep.selectionStart, keep.selectionEnd];
    // One section per group (in the saved group order); a machine in several groups sits under its first. No groups at all: one plain section.
    // On a wide screen with an arranged layout each section is its own free canvas, so groups and the tiles inside them both keep their place.
    const first = m => groups.find(g => (m.groups || []).includes(g.id)), grouped = groups.length && !view.group, cvs = [];
    const secs = grouped ? gorder().map(id => ({ id, g: groups.find(g => g.id === id), ms: list.filter(m => (first(m) || { id: "_" }).id === id) })) : [{ id: "_", ms: list }];
    const ghandle = id => arranging && grouped ? h("span", { class: "ghandle", draggable: "true", title: "Drag to move this group", ondragstart: e => e.dataTransfer.setData("text/grp", id) }, "⠿") : null;
    const gdrag = id => arranging && grouped ? { ondragover: e => { if (e.dataTransfer.types.includes("text/grp")) e.preventDefault(); }, ondrop: e => { const f = e.dataTransfer.getData("text/grp"); if (f) { e.preventDefault(); gto(f, id); } } } : {};
    const shown = secs.filter(x => x.ms.length), out = shown.flatMap((x, i) => {
      const name = !grouped ? "" : x.g ? x.g.name : "Ungrouped", btns = arranging && grouped ? h("span", { class: "lbl gmove" }, ...[["up", "↑", -1], ["down", "↓", 1]].map(([t, c, d]) => h("button", { type: "button", title: "Move group " + t, "aria-label": "Move group " + name + " " + t, onclick: () => shown[i + d] && gto(x.id, shown[i + d].id) }, c))) : null;
      const body = h("div", { class: "grid mgrid" + (useCv ? " mcanvas" + (arranging ? " arr" : "") : "") }, ...x.ms.map(card)); if (useCv) cvs.push([body, x.ms]);
      return [name && h("h3", { class: "ghead", ...gdrag(x.id) }, ghandle(x.id), x.g && GCOL[x.g.color] && h("span", { class: "gdot", style: "background:" + GCOL[x.g.color] }), name, h("span", { class: "mute" }, " " + x.ms.length), btns), body].filter(Boolean);
    });
    grid.replaceChildren(...(out.length ? out : [h("p", { class: "mute" }, "No machine matches the search.")]));
    cvs.forEach(([cv, ms]) => placeCards(cv, ms));
    if (keep && keep.isConnected) { keep.focus(); try { keep.setSelectionRange(s[0], s[1]); } catch {} } // number inputs throw
  }
  await refresh(); timer = setInterval(refresh, 3000);
}

async function showMachine(id, tabId) {
  setNav("machines"); clearInterval(timer);
  const tab = TABS.find(t => t.id === tabId) || TABS[0];
  const head = h("div"), vmslot = h("div"), panel = h("div");
  const tabs = h("div", { class: "tabs", role: "tablist" }, ...TABS.map(t => h("button", { class: "tab" + (t === tab ? " on" : ""), role: "tab", title: t.about, onclick: () => go(`machine/${id}/${t.id}`) }, ic(t.icon, 14), t.label)));
  app.replaceChildren(h("button", { class: "link lbl", style: "padding-left:0", onclick: () => go("machines") }, ic("back", 16), "Back to endpoints"), head, vmslot, tabs, h("div", { class: "mute", style: "margin-bottom:10px" }, tab.about), panel);
  let first = true;
  async function refresh() {
    let m, groups = []; try { [m, groups] = await Promise.all([getMachines().then(l => l.find(x => x.id == id)), api("api/groups")]); } catch { return; }
    if (!m) { head.replaceChildren(); panel.replaceChildren(h("div", { class: "card mute" }, "This machine was not found. It may have been revoked.")); clearInterval(timer); return; }
    head.replaceChildren(h("h2", { class: "mhead" }, h("span", { class: "lbl" }, osIcon(m, 24), kindIcon(m, 24), h("span", { class: "mname", title: m.name }, m.name), serverBadge(m, 22)), h("span", { class: "lbl" }, h("button", { class: "link", title: "Add or replace a saved login for this machine", onclick: () => go("credentials/" + m.id) }, "Credentials"), hasRd(m) ? rdBtn(m) : null, ic(m.online ? "online" : "offline", 20))));
    head.append(kindPicker(m, refresh));
    if (groups.length) head.append(h("div", { class: "roles" }, h("span", { class: "mute" }, "Groups:"), ...groups.map(g => { const b = h("input", { type: "checkbox", style: "width:auto;display:inline" }); b.checked = (m.groups || []).includes(g.id);
      b.onchange = async () => { try { await api(`api/groups/${g.id}/member`, { machine: m.id, in: b.checked }); } catch (e) { alert(e.message); } refresh(); };
      return h("label", { style: "display:inline-flex;gap:4px;align-items:center;margin:0 10px 0 0" }, b, g.name); })));
    if (first) api("api/vm-map").then(x => { const ref = x[m.name.toLowerCase().split(".")[0]]; if (ref) vmslot.replaceChildren(vmButtons(ref, h("div"), () => {})); }).catch(() => { /* no ESXi actions login: no buttons */ });
    if (first || tab.live) { first = false; const v = await tab.render(m, refresh); if (location.hash.slice(1).split("/")[1] === id) panel.replaceChildren(v); }
  }
  await refresh(); timer = setInterval(refresh, 3000);
}

async function showAudit() {
  setNav("audit"); clearInterval(timer);
  const rows = await api("api/audit");
  app.replaceChildren(h("div", { class: "bar-row" }, h("strong", {}, "Audit log")),
    h("div", { class: "card", style: "overflow-x:auto" }, h("table", {}, h("tr", {}, ...["Time", "Who", "Action", "Detail", "IP"].map(x => h("th", {}, x))),
      ...rows.map(r => h("tr", {}, h("td", {}, when(r.ts)), h("td", {}, r.actor), h("td", {}, r.action), h("td", {}, r.detail), h("td", {}, r.ip))))));
}

async function showTokens() {
  setNav("tokens"); clearInterval(timer);
  const name = h("input", { placeholder: "e.g. backup-script", maxlength: "40" }), err = h("div", { class: "err" }), shown = h("div"), list = h("div"), scope = h("select", {}, h("option", { value: "" }, "Run commands"), h("option", { value: "enroll" }, "Only for adding machines (agents use it to install the Tether agent; it cannot run commands)"), h("option", { value: "read" }, "Only for reading Knowledge and Credentials entries (credentials show names only, never secret values)"), h("option", { value: "docs" }, "Only for writing Knowledge and Credentials entries (it cannot read secrets, run commands or reach machines)"));
  async function load() {
    const rows = await api("api/tokens");
    list.replaceChildren(rows.length ? h("table", {}, h("tr", {}, ...["Name", "Type", "Created", "Last used", ""].map(x => h("th", {}, x))),
      ...rows.map(t => h("tr", {}, h("td", {}, t.name), h("td", {}, t.scope === "enroll" ? "Adding machines only" : t.scope === "docs" ? "Writing entries only" : t.scope === "read" ? "Reading entries only" : "Run commands"), h("td", {}, when(t.created)), h("td", {}, t.lastUsed ? when(t.lastUsed) : "never"),
        h("td", {}, h("button", { class: "link", onclick: async () => { if (confirm(`Revoke token "${t.name}"? Anything using it stops working.`)) { await api(`api/tokens/${t.id}/revoke`, {}); load(); } } }, "Revoke"))))) : h("p", { class: "mute" }, "No tokens yet."));
  }
  const form = h("form", { class: "card", style: "margin-bottom:12px" }, h("strong", {}, "New API token"),
    h("p", { class: "mute" }, "A token lets a program run commands on your machines (as the agent's user). Treat it like a root password. See docs/api-commands.md."),
    h("label", {}, "Name"), name, h("label", {}, "Type"), scope, err, h("button", { class: "primary", type: "submit" }, "Create token"), shown);
  form.onsubmit = async ev => {
    ev.preventDefault(); err.textContent = "";
    try {
      const t = await api("api/tokens", { name: name.value, scope: scope.value });
      shown.replaceChildren(h("p", { class: "mute" }, "Copy it now. It is shown once and cannot be looked up later:"), h("input", { readonly: "true", value: t.token, style: "width:100%;font-family:monospace", onclick: e => e.target.select(), onfocus: e => e.target.select() }), h("button", { type: "button", onclick: e => copyText(t.token, e.target) }, "Copy")); name.value = ""; load();
    } catch (e) { err.textContent = e.message; }
  };
  app.replaceChildren(h("div", { class: "bar-row" }, h("strong", {}, "API tokens")), form, h("div", { class: "card" }, list));
  load();
}

// Update banner: remember the version this page loaded with; poll every 60 s and when the tab regains focus.
let loadedVer = "", serverVer = "";
const verNum = v => String(v).split(".").map(Number);
const olderThan = (a, b) => { const x = verNum(a), y = verNum(b); for (let i = 0; i < 3; i++) if ((x[i] || 0) !== (y[i] || 0)) return (x[i] || 0) < (y[i] || 0); return false; };
const agentOld = m => !!(m.hello && m.hello.version && serverVer && olderThan(m.hello.version, serverVer));
// Small agent icon on the machine card: orange = older than the server (it updates itself), green = current.
function agentIcon(m) {
  const v = m.hello && m.hello.version; if (!v) return null;
  const old = agentOld(m), t = `Agent ${v}, ${old ? "update pending" : "up to date"}`;
  return h("img", { src: `icons/agent-${old ? "old" : "ok"}.svg`, alt: t, title: t, width: 18, height: 18, class: "ic" });
}
async function checkVersion() {
  let v; try { v = (await (await fetch("api/version", { cache: "no-store" })).json()).version; } catch { return; }
  serverVer = v;
  const ver = document.getElementById("ver");
  if (!loadedVer) { loadedVer = v; ver.textContent = "v" + v; return; }
  if (v === loadedVer || document.getElementById("upd")) return;
  const t = "Update available: v" + v; // small icon after the version; click reloads onto the new version
  ver.append(h("button", { id: "upd", title: t, "aria-label": t, onclick: () => location.reload() }));
}
checkVersion(); setInterval(checkVersion, 60000);
document.addEventListener("visibilitychange", () => { if (!document.hidden) checkVersion(); });
api("api/me").then(() => { authed = true; route(); }, showLogin);
