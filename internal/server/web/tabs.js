"use strict";
// Machine tabs. Add a tab = add one entry to TABS (id, label, icon, one-line `about`, render).
// live:true tabs are redrawn every 3 s; the others are built once so typing is never lost.
// Every tab shows real data from the server; a tab that cannot be real is not listed.

const ago = ts => { const s = Math.max(0, Math.floor(Date.now() / 1000 - ts)); return s < 90 ? s + " s" : s < 5400 ? Math.round(s / 60) + " min" : s < 172800 ? (s / 3600).toFixed(1) + " h" : Math.round(s / 86400) + " days"; };
const errBox = e => h("div", { class: "card err" }, "Could not load: " + e.message);
const pct1 = v => v < 0 ? "no data yet" : v.toFixed(v >= 99.95 ? 0 : 1) + "%";

// ---- History: small charts and uptime from one stats sample a minute ----
const RANGES = [["1 hour", 1], ["24 hours", 24], ["7 days", 168], ["30 days", 720]];
let histHours = 24;
function chart(title, pts, col) {
  const NS = "http://www.w3.org/2000/svg", svg = document.createElementNS(NS, "svg");
  svg.setAttribute("viewBox", "0 0 100 40"); svg.setAttribute("preserveAspectRatio", "none"); svg.setAttribute("class", "chart"); svg.setAttribute("role", "img");
  const last = pts.length ? pts[pts.length - 1][col] : null;
  svg.setAttribute("aria-label", `${title} history` + (last == null ? ", no data" : `, now ${last.toFixed(0)}%`));
  for (const y of [10, 20, 30]) { const l = document.createElementNS(NS, "line"); l.setAttribute("x1", 0); l.setAttribute("x2", 100); l.setAttribute("y1", y); l.setAttribute("y2", y); svg.append(l); }
  if (pts.length === 1) pts = [[pts[0][0] - 1, ...pts[0].slice(1)], pts[0]]; // one sample so far: draw it as a flat line
  if (pts.length > 1) {
    const t0 = pts[0][0], span = pts[pts.length - 1][0] - t0 || 1, p = document.createElementNS(NS, "polyline");
    p.setAttribute("points", pts.map(q => `${((q[0] - t0) / span * 100).toFixed(2)},${(40 - Math.min(100, q[col]) * 0.4).toFixed(2)}`).join(" "));
    svg.append(p);
  }
  return h("div", { class: "sp" }, h("div", { class: "row", style: "justify-content:space-between;margin:0 0 4px" }, h("strong", {}, title), h("span", { class: "mute" }, last == null ? "no data yet" : "now " + last.toFixed(0) + "%")), svg);
}
async function historyTab(m) {
  const box = h("div");
  async function load() {
    try {
      const d = await api(`api/machines/${m.id}/history?hours=${histHours}`);
      box.replaceChildren(
        h("div", { class: "rng" }, ...RANGES.map(([l, n]) => h("button", { class: n === histHours ? "on" : "", onclick: () => { histHours = n; load(); } }, l))),
        h("div", {}, ...[["Last 24 hours", "day"], ["Last 7 days", "week"], ["Last 30 days", "month"]].map(([l, k]) => h("span", { class: "stat" }, h("b", {}, pct1(d.uptime[k])), h("span", { class: "mute" }, "Uptime, " + l.toLowerCase())))),
        h("div", { class: "mute sp" }, "Uptime is the share of minutes the machine reported in. Each chart covers " + RANGES.find(r => r[1] === histHours)[0] + " (" + d.points.length + " points)."),
        chart("CPU", d.points, 1), chart("Memory", d.points, 2), chart("Fullest disk", d.points, 3));
    } catch (e) { box.replaceChildren(errBox(e)); }
  }
  await load();
  return h("div", { class: "card" }, box);
}

// ---- Inventory: what the machine is ----
async function inventoryTab(m) {
  try {
    const { inv, updated } = await api(`api/machines/${m.id}/inventory`);
    if (!inv) return h("div", { class: "card mute" }, "This machine has not sent its inventory yet. It arrives a few seconds after the agent connects (agent v0.0.5 or newer).");
    const row = (k, v) => h("tr", {}, h("th", {}, k), h("td", {}, v || "unknown"));
    return h("div", { class: "card" }, h("table", {},
      row("Operating system", inv.osVersion), row("Kernel", inv.kernel), row("Processor", inv.cpuModel), row("Cores", inv.cpuCores ? String(inv.cpuCores) : ""),
      row("Memory", inv.memTotal ? gb(inv.memTotal) : ""), row("IP address", inv.ip), row("Last boot", inv.boot ? when(inv.boot) : ""),
      ...(inv.disks || []).map(d => row("Disk " + d.mount, `${gb(d.used)} used of ${gb(d.total)}`))),
      h("div", { class: "mute", style: "margin-top:8px" }, "Updated " + ago(updated) + " ago (refreshed every 6 hours)."));
  } catch (e) { return errBox(e); }
}

// ---- Commands: run one command (confirmed, rate limited, audited) and see the last runs ----
const cmdDraft = {};
async function commandsTab(m) {
  if (!m.online) return h("div", { class: "card mute" }, "Machine is offline. Commands need it online.");
  const list = h("div"), out = h("pre", { hidden: "" }), err = h("div", { class: "err" });
  const inp = h("input", { placeholder: "Command to run (60 s limit)", style: "margin:0;flex:1", autocomplete: "off", spellcheck: "false" });
  inp.value = cmdDraft[m.id] || ""; inp.oninput = () => { cmdDraft[m.id] = inp.value; };
  async function loadList() {
    try {
      const rows = await api(`api/machines/${m.id}/commands`);
      list.replaceChildren(rows.length ? h("div", {}, ...rows.map(r => h("details", { class: "run" },
        h("summary", {}, h("span", { class: "pill " + (r.state === "running" ? "" : r.exit === 0 ? "ok" : "bad") }, r.state === "running" ? "running" : "exit " + r.exit), " ", h("code", {}, r.cmd.slice(0, 80)), " ", h("span", { class: "mute" }, r.actor + ", " + ago(r.created) + " ago")),
        h("pre", {}, (r.detail ? r.detail + "\n" : "") + (r.stdout ? "--- stdout\n" + r.stdout : "") + (r.stderr ? "--- stderr\n" + r.stderr : "") || "(no output)")))) : h("p", { class: "mute" }, "Nothing has been run on this machine yet."));
    } catch (e) { list.replaceChildren(errBox(e)); }
  }
  const f = h("form", { class: "row" }, inp, h("button", { type: "submit", class: "primary lbl" }, ic("terminal", 16), "Run"));
  // Library: filtered live over name, description and command; the group follows the machine's OS.
  const osName = (m.hello && m.hello.os) || m.os || "";
  const win = /windows/i.test(osName), defGroup = win ? "ps" : "linux";
  const search = h("input", { type: "search", placeholder: 'Search commands (press / to focus)', style: "margin:0;flex:1;min-width:140px", autocomplete: "off", "aria-label": "Search commands" });
  const grp = h("select", { style: "margin:0", "aria-label": "Command group" }, ...CMDGROUPS.map(([k, l]) => h("option", { value: k }, l)), h("option", { value: "all" }, "All"));
  grp.value = defGroup;
  const lib = h("div", { class: "cmdlib", role: "list" });
  function drawLib() {
    const q = search.value.trim().toLowerCase(), g = grp.value, items = [];
    for (const [k, l] of CMDGROUPS) if (g === "all" || g === k) for (const [n, d, c, risky] of CMDLIB[k]) if (!q || (n + " " + d + " " + c).toLowerCase().includes(q)) items.push([k, l, n, d, c, risky]);
    lib.replaceChildren(...(items.length ? items.map(([k, l, n, d, c, risky]) => h("button", { type: "button", class: "cmditem", role: "listitem", title: c, onclick: () => { inp.value = c; cmdDraft[m.id] = c; inp.focus(); } },
      h("span", {}, h("strong", {}, n), risky ? h("span", { class: "pill bad", style: "margin-left:6px" }, "risky") : null, g === "all" ? h("span", { class: "mute", style: "margin-left:6px" }, l) : null),
      h("span", { class: "mute" }, d), h("code", {}, c.length > 90 ? c.slice(0, 90) + "…" : c))) : [h("p", { class: "mute", style: "padding:8px" }, q ? `No commands match "${search.value.trim()}". Try fewer words or pick All.` : "No commands in this group.")]));
  }
  search.oninput = grp.onchange = drawLib; drawLib();
  window._cmdSearch = search; // one global "/" key handler (below) focuses whichever search box is on screen
  const libBox = h("div", {}, h("div", { class: "row", style: "margin-bottom:6px" }, search, grp), lib);
  f.onsubmit = async ev => {
    ev.preventDefault(); err.textContent = ""; const cmd = inp.value.trim(); if (!cmd) return;
    // Confirm step: shows the machine and the exact command. Every run is written to the audit log.
    const risky = CMD_RISKY.test(cmd);
    if (!confirm((risky ? "RISKY: this can stop services, restart the machine or delete data.\n\n" : "") + `Run on ${m.name}?\n\n${cmd}\n\nIt runs as the agent's user and is recorded in the audit log.`)) return;
    out.hidden = false; out.textContent = "Running…";
    try {
      const { id } = await api(`api/machines/${m.id}/exec`, { cmd, timeout: 60, confirm: true });
      for (let r; ;) {
        await new Promise(ok => setTimeout(ok, 1000)); r = await api("api/commands/" + id);
        if (r.state !== "running") { out.textContent = `exit ${r.exit}${r.detail ? " (" + r.detail + ")" : ""}\n` + (r.stdout ? "--- stdout\n" + r.stdout : "") + (r.stderr ? "--- stderr\n" + r.stderr : ""); break; }
      }
    } catch (e) { out.hidden = true; err.textContent = e.message; }
    loadList();
  };
  await loadList();
  return h("div", { class: "card" }, f, err, out, h("h3", { style: "font-size:14px;margin:14px 0 6px" }, "Command library"), libBox, h("h3", { style: "font-size:14px;margin:14px 0 6px" }, "Recent runs"), list);
}
addEventListener("keydown", ev => { // "/" jumps to the command search, unless typing somewhere
  const s = window._cmdSearch;
  if (ev.key === "/" && s && s.isConnected && !/^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement.tagName)) { ev.preventDefault(); s.focus(); }
});

// ---- Alerts: rules, what is firing now, and what was sent ----
async function alertsTab(m, redraw) {
  try {
    const a = await api(`api/machines/${m.id}/alerts`);
    return h("div", { class: "card" },
      h("div", { class: "row", style: "justify-content:space-between" }, h("span", { class: "mute" }, a.off ? "Alerts are muted for this machine." : "A message goes to your notification channels when a rule starts firing and once when it recovers."),
        h("button", { onclick: async () => { await api(`api/machines/${m.id}/alerts`, { off: !a.off }); redraw(); } }, a.off ? "Turn alerts on" : "Mute this machine")),
      h("table", {}, ...a.rules.map(r => h("tr", {}, h("td", {}, ic(!r.known ? "offline" : r.firing ? "warning" : "online", 18)), h("td", {}, r.label), h("td", { class: "mute" }, r.detail)))),
      h("h3", { style: "font-size:14px;margin:14px 0 6px" }, "This machine's alerts"), alertCtl(m, redraw),
      h("h3", { style: "font-size:14px;margin:14px 0 6px" }, "Alert history"),
      a.log.length ? h("table", {}, ...a.log.map(l => h("tr", {}, h("td", { class: "mute" }, when(l.ts)), h("td", {}, l.msg), h("td", { class: "mute" }, l.sent)))) : h("p", { class: "mute" }, "Nothing has fired yet. Limits are in Settings."));
  } catch (e) { return errBox(e); }
}

// This machine's own alert choices: the "often off" preset, a switch per rule and its limit. Used on the Alerts tab and in the Overview pop-out.
// After a save, onSaved() runs so the caller redraws (the Overview needs the new "often off" flag).
function alertCtl(m, onSaved) {
  const box = h("div", { class: "alctl" });
  const RULES = [["offline", "Offline for too long", "offMin", "minutes", "offMin"], ["disk", "A disk is nearly full", "diskPct", "% full", "diskPct"],
    ["rollback", "Agent update rolled back"], ["outofdate", "Agent out of date", "oldDays", "days", "oldDays"]];
  (async () => {
    const a = await api(`api/machines/${m.id}/alerts`), c = a.cfg, off = new Set(c.rulesOff || []);
    const save = async patch => { const n = { ...c, rulesOff: [...off], ...patch }; try { await api(`api/machines/${m.id}/alertcfg`, n); } catch (e) { box.prepend(errBox(e)); return; } onSaved && onSaved(); };
    box.replaceChildren(
      h("button", { class: c.laptop ? "primary" : "", onclick: () => { c.laptop ? off.delete("offline") : off.add("offline"); save({ laptop: !c.laptop }); } },
        c.laptop ? "Often off (laptop): on. Tap to undo" : "This machine is often off (laptop)"),
      ...(c.laptop ? [h("p", { class: "mute" }, "Being off is normal here: no offline alert, and it never shows as a problem on the Overview.")] : []),
      ...RULES.map(([k, label, f, unit]) => h("label", { class: "row alrule" },
        h("input", { type: "checkbox", checked: !off.has(k), disabled: c.laptop && k === "offline", onchange: e => { e.target.checked ? off.delete(k) : off.add(k); save({}); } }),
        h("span", {}, label),
        f ? h("input", { type: "number", min: 1, value: c[f] || "", placeholder: a.defaults[f], style: "width:80px", title: "Empty = the standard limit", onchange: e => save({ [f]: Math.max(0, +e.target.value || 0) }) }) : null,
        f ? h("span", { class: "mute" }, unit) : null)));
  })().catch(e => box.replaceChildren(errBox(e)));
  return box;
}

// ---- Backups: Tether does not make backups; it watches how old the newest file in a folder is ----
// Veeam status text for a machine ("Veeam: Daily OK 3 h ago"); v comes from the server (null = Veeam not set up).
// Seven small circles, oldest left, today right: green ok, amber warning, red failed, grey no backup that day.
const hhmm = t => new Date(t * 1000).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
// Text for this machine's task in the running job ("" when no job is running).
const veeamLive = v => ({ run: `Backing up ${v.pct}%`, wait: "Waiting in queue", ok: "Succeeded", warn: "Succeeded with warning", bad: "Failed" }[v.live] || "") + ((v.live === "ok" || v.live === "warn" || v.live === "bad") && v.liveAt ? " " + hhmm(v.liveAt) : "");
const veeamStamp = v => v.at ? "Veeam updated " + hhmm(v.at) : "";
const veeamDots = v => {
  const names = { ok: "backup ran OK", warn: "warning", bad: "failed", "": v.none ? "not in a backup job" : "no backup" }, days = v.days || [];
  return h("span", { class: "vdots" }, ...[0, 1, 2, 3, 4, 5, 6].map(i => {
    const d = new Date(Date.now() - (6 - i) * 864e5), live = i === 6 && v.live ? v.live : "", lvl = live === "run" || live === "wait" ? live : days[i] || "";
    return h("i", { class: "vd " + lvl, title: d.toLocaleDateString(undefined, { weekday: "short", day: "numeric", month: "short" }) + ": " + (live ? veeamLive(v) : names[lvl]) });
  }));
};
// Front card: one small dot. Pulses while a job runs, else green / amber / red for the last run; the hover text carries the detail.
const veeamDot = (v, onclick) => h("i", { class: "vd vfront " + (v.err ? "bad" : v.none ? "" : v.live === "run" || v.live === "wait" ? v.live : v.level || "ok"), role: "button", "aria-label": "Backup status", onclick,
  title: "Backup: " + veeamShort(v) + (v.err ? " (" + v.err + ")" : "") + (v.at ? " · " + veeamStamp(v) : "") + ". Click for details." });
// Where Veeam keeps the backups (Veeam machine only): one line per repository.
const veeamRepos = v => (v && v.repos || []).map(r => h("div", { class: "mute", title: r.Type }, `Backups kept: ${r.Name} · ${r.Host ? r.Host + ": " : ""}${r.Path}` + (r.Cap > 0 ? ` · ${gb(r.Free)} free of ${gb(r.Cap)}` : " · size unknown (Veeam cannot reach it)")));
const veeamShort = v => v.err ? "Veeam: cannot be asked" : v.none ? "not in a backup job" : (v.live === "run" || v.live === "wait" ? veeamLive(v).toLowerCase() + " · " : "") + `${v.result === "Failed" ? "failed" : v.result === "Warning" ? "warning" : "OK"} ${v.newest ? ago(v.newest) + " ago" : "never"}`;
const veeamText = v => !v ? "" : v.err ? "Veeam: cannot be asked (" + v.err + ")" : v.none ? "not in any Veeam job" : `Veeam: ${v.job} ${v.result === "Failed" ? "FAILED" : v.result === "Warning" ? "warning" : "OK"}, newest ${v.newest ? ago(v.newest) + " ago" : "never"}`;
async function backupsTab(m) {
  const box = h("div"), err = h("div", { class: "err" });
  const path = h("input", { placeholder: m.os === "windows" ? "D:\\Backups\\Nightly" : "/mnt/backups/nightly", maxlength: "300" });
  async function load() {
    try {
      const d = await api(`api/machines/${m.id}/backups`);
      if (d.omit) { box.replaceChildren(h("p", { class: "mute" }, "Excluded from backups: no backup dot, info or alerts for this machine. Untick the box above to switch it back on.")); f.hidden = true; return; }
      f.hidden = false;
      const vt = d.veeam ? h("p", {}, h("span", { class: "pill " + d.veeam.level }, veeamText(d.veeam)), " ", d.veeam.err ? null : veeamDots(d.veeam),h("span", { class: "mute" }, " " + veeamStamp(d.veeam) + " (every minute while a job runs, else every 15 min), read-only")) : h("p", { class: "mute" }, "Veeam is not connected. See docs/veeam.md.");
      box.replaceChildren(vt, ...(d.veeam ? [h("p", { class: "mute" }, veeamShort(d.veeam)), ...veeamRepos(d.veeam)] : []), d.watches.length ? h("table", {}, h("tr", {}, ...["Folder", "Newest file", "Files", "Status", ""].map(x => h("th", {}, x))),
        ...d.watches.map(w => {
          const bad = w.checked && (w.err || !w.newest || Date.now() / 1000 - w.newest > d.maxHours * 3600);
          return h("tr", {}, h("td", {}, h("code", {}, w.path)), h("td", {}, w.newest ? ago(w.newest) + " old" : "-"), h("td", {}, w.checked ? String(w.files) : "-"),
            h("td", {}, h("span", { class: "pill " + (!w.checked ? "" : bad ? "bad" : "ok") }, !w.checked ? "not checked yet" : w.err ? "cannot read" : bad ? "too old" : "fresh")),
            h("td", {}, h("button", { class: "link", onclick: async () => { await api(`api/machines/${m.id}/backups`, { path: w.path, remove: true }); load(); } }, "Remove")));
        })) : h("p", { class: "mute" }, "No folders watched yet. Add the folder your backups land in."),
        h("p", { class: "mute" }, "Heads up: this only checks how old the newest file in the folder is. It does not prove the backup is complete, readable or restorable. Test a restore now and then. Tether only reads file dates here and runs nothing."),
        h("div", { class: "mute" }, `An alert is sent when the newest file is older than ${d.maxHours} hours (change in Settings). The machine checks every 5 minutes.`),
        h("button", { class: "link", onclick: load }, "Refresh"));
    } catch (e) { box.replaceChildren(errBox(e)); }
  }
  const f = h("form", { class: "row" }, path, h("button", { class: "primary", type: "submit" }, "Watch folder"));
  f.onsubmit = async ev => { ev.preventDefault(); err.textContent = ""; try { await api(`api/machines/${m.id}/backups`, { path: path.value }); path.value = ""; load(); } catch (e) { err.textContent = e.message; } };
  const omitBox = h("label", { style: "display:block;margin-bottom:10px" }, h("input", { type: "checkbox", checked: !!m.backupOmit, style: "width:auto;display:inline;margin-right:6px", onchange: async e => {
    err.textContent = ""; try { const cur = ((await api("api/settings")).backup_omit || "").split(",").map(x => x.trim()).filter(x => x && x !== m.id);
      if (e.target.checked) cur.push(m.id); await api("api/settings", { backup_omit: cur.join(",") }); m.backupOmit = e.target.checked; load(); } catch (x) { err.textContent = x.message; e.target.checked = !e.target.checked; } } }), "Exclude from backups (no backup dot, info or alerts for this machine)");
  await load();
  return h("div", { class: "card" }, omitBox, f, err, box);
}

// ---- Patching: what updates are waiting, install all or only security ones (asks first, is logged) ----
async function patchingTab(m) {
  const box = h("div"), out = h("pre", { hidden: "" }), err = h("div", { class: "err" });
  async function load() {
    try {
      const { patches: p, updated } = await api(`api/machines/${m.id}/patches`);
      if (!p) { box.replaceChildren(h("p", { class: "mute" }, "No update information yet. The agent reports a few minutes after it connects (agent v0.0.19 or newer)."), checkBtn()); return; }
      if (p.err) { box.replaceChildren(h("p", { class: "err" }, p.err), checkBtn()); return; }
      const busy = () => [...box.querySelectorAll("button")].forEach(b => b.disabled = true);
      const install = scope => h("button", { class: "primary", disabled: !m.online || !(scope === "security" ? p.security : p.pending), onclick: async () => {
        if (!confirm(`Install ${scope === "security" ? "security updates only" : "all updates"} on ${m.name}?\n\nIt runs as the agent's account, can take several minutes, and is recorded in the audit log. The machine is not restarted for you.`)) return;
        err.textContent = ""; busy(); out.hidden = false; out.textContent = "Installing… (up to 10 minutes)";
        try {
          const { id } = await api(`api/machines/${m.id}/patches/install`, { scope, confirm: true });
          for (let r; ;) { await new Promise(ok => setTimeout(ok, 3000)); r = await api("api/commands/" + id);
            if (r.state !== "running") { out.textContent = `exit ${r.exit}${r.detail ? " (" + r.detail + ")" : ""}\n` + (r.stdout || "") + (r.stderr ? "\n--- stderr\n" + r.stderr : ""); break; } }
        } catch (e) { out.hidden = true; err.textContent = e.message; }
        load();
      } }, scope === "security" ? "Install security updates" : "Install all updates");
      const quiet = m.neverRun || m.ignoreWarn; // nobody will install here: grey, read-only
      const ignoreBox = m.neverRun ? null : h("label", { style: "display:block;margin-top:10px" }, h("input", { type: "checkbox", checked: !!m.ignoreWarn, style: "width:auto;display:inline;margin-right:6px", onchange: async e => {
        err.textContent = ""; try { const cur = ((await api("api/settings")).patch_ignore || "").split(",").map(x => x.trim()).filter(x => x && x !== m.id);
          if (e.target.checked) cur.push(m.id); await api("api/settings", { patch_ignore: cur.join(",") }); m.ignoreWarn = e.target.checked; load(); } catch (x) { err.textContent = x.message; e.target.checked = !e.target.checked; } } }), "Ignore update warnings for this machine (grey, no install buttons)");
      // h() skips nulls; replaceChildren would print them as the text "null", so everything goes through one h("div")
      box.replaceChildren(h("div", {},
        h("div", {}, h("span", { class: "pill " + (quiet ? "" : p.security ? "bad" : p.pending ? "warn" : "ok") }, quiet ? (m.neverRun ? "Blocked, patch by hand" : "Updates ignored") : p.pending ? `${p.pending} waiting, ${p.security} security` : "up to date"), p.reboot && !quiet ? h("span", { class: "pill warn", style: "margin-left:6px" }, "restart needed") : null,
          quiet && p.pending ? h("span", { class: "mute", style: "margin-left:8px" }, `${p.pending} waiting, ${p.security} security (not counted)`) : null,
          h("span", { class: "mute", style: "margin-left:8px" }, `${p.manager}, checked ${ago(updated)} ago`)),
        h("div", { class: "row", style: "margin:10px 0" }, quiet ? null : [install("all"), install("security")], checkBtn()),
        p.updates && p.updates.length ? h("div", { style: "max-height:12em;overflow:auto;border:1px solid var(--line,#2a2f3a);border-radius:6px;padding:0 8px" }, h("table", {}, ...p.updates.map(u => h("tr", {}, h("td", {}, u.name), h("td", { class: "mute" }, u.version || ""), h("td", {}, u.security ? h("span", { class: "pill " + (quiet ? "" : "bad") }, "security") : ""))))) : null,
        p.pending > (p.updates || []).length ? h("p", { class: "mute" }, `Showing the first ${(p.updates || []).length} of ${p.pending}.`) : null,
        ignoreBox));
    } catch (e) { box.replaceChildren(errBox(e)); }
  }
  function checkBtn() {
    return h("button", { disabled: !m.online, onclick: async () => { err.textContent = ""; try { await api(`api/machines/${m.id}/patches/check`, {}); out.hidden = false; out.textContent = "Checking…" + (/windows/i.test(m.os || "") ? " (Windows can take a minute or two)" : ""); await new Promise(ok => setTimeout(ok, 5000)); out.hidden = true; load(); } catch (e) { err.textContent = e.message; } } }, "Check now");
  }
  await load();
  return h("div", { class: "card" }, box, err, out);
}

const TABS = [
  { id: "overview", label: "Overview", icon: "overview", about: "Live CPU, memory and disks.", live: true, render(m) {
    const s = m.stats, hello = m.hello || {}, c = h("div", { class: "card" });
    c.append(h("div", { class: "mute" }, m.online ? `${hello.os || m.os} ${hello.arch || ""} · up ${uptime(s.uptime)}` : "Offline · last seen " + (m.lastSeen ? when(m.lastSeen) : "never")));
    if (m.online) {
      c.append(meter("CPU", s.cpu, s.cpu.toFixed(0) + "%", "cpu"), meter("Memory", s.memTotal ? s.memUsed / s.memTotal * 100 : 0, `${gb(s.memUsed)} / ${gb(s.memTotal)}`, "memory"));
      for (const d of s.disks || []) c.append(meter("Disk " + d.mount, d.used / d.total * 100, `${gb(d.used)} / ${gb(d.total)}`, "disk"));
    }
    c.append(h("div", { style: "margin-top:14px;text-align:right" }, h("button", { class: "link", onclick: async () => { if (confirm(`Revoke ${m.name}? Its key stops working.`)) { await api(`api/machines/${m.id}/revoke`, {}); go("machines"); } } }, "Revoke this machine")));
    return c;
  } },
  { id: "history", label: "History", icon: "history", about: "Uptime and CPU, memory and disk charts for up to 30 days.", render: historyTab },
  { id: "inventory", label: "Inventory", icon: "inventory", about: "Operating system, processor, memory, IP address and disks.", render: inventoryTab },
  { id: "commands", label: "Commands", icon: "commands", about: "Run a command on this machine (asks first, is logged) and see recent runs.", render: commandsTab },
  { id: "scripts", label: "Scripts", icon: "terminal", about: "Run a saved script on this machine (asks first, is logged).", render: scriptsTab },
  { id: "kb", label: "Knowledge", icon: "inventory", about: "How-to notes for this machine: search, add, mark reviewed.", render: kbTab },
  { id: "alerts", label: "Alerts", icon: "alerts", about: "Rules for offline, full disk and old backups, and the messages sent.", live: true, render: alertsTab },
  { id: "patching", label: "Patching", icon: "inventory", about: "Updates waiting on this machine (security ones marked), install them, see if a restart is needed.", render: patchingTab },
  { id: "backups", label: "Backups", icon: "backup", about: "Watch a backup folder and get told when its newest file gets old.", render: backupsTab },
];
