"use strict";
// Backups page: one card per backup source. Veeam is read through its agent (docs/veeam.md); the Proxmox source reuses the
// Hosts connection (docs/proxmox-backup-spec.md). Nothing here holds a secret: Veeam has no login, Proxmox is set up on the Hosts page.

const BK_STEPS = {
  veeam: { title: "Veeam Backup & Replication", icon: "veeam", steps: [
    "Install the Tether agent on the Veeam server (Endpoints page, add a machine). Its machine name must contain \"veeam\".",
    "The agent account (Windows service, normally SYSTEM) must be allowed to read Veeam. Local administrators are by default. No separate Veeam login, no REST service and no port 9419 is needed.",
    "Tether runs read-only Veeam PowerShell (Get-VBRJob, Get-VBRBackupSession, Get-VBRRestorePoint) every 15 minutes, every minute while a job runs. It never starts, stops or changes a job.",
    "The first answer arrives within 15 minutes. Until then, and if a read fails, the reason shows here."], button: ["Open Endpoints", "machines"] },
  proxmox: { title: "Proxmox backups", icon: "proxmox-backup", steps: [
    "In Proxmox, Datacenter, Permissions, API Tokens: create a token for a user, e.g. tether@pve with token id ro. Tick Privilege Separation.",
    "Give the token the PVEAuditor role on path / with Propagate ticked (Permissions, Add, API Token Permission). That reads VMs, backup tasks and backup storage, and writes nothing.",
    "On Tether's Hosts page add a connection of type Proxmox VE: address, token id (tether@pve!ro) and token secret. The secret is saved encrypted on the server and never shown again.",
    "A Proxmox Backup Server added as a storage in Proxmox is covered by the same token. A direct PBS login (port 8007, role DatastoreAudit) is only needed later for verify state."], button: ["Open Hosts to connect", "hypervisors"] },
};
// Status icons: neutral shields (OK, stale or warning, failed, none); not real brand art.
const bkIcon = l => ic("backup-" + ({ ok: "ok", warn: "stale", bad: "failed" }[l] || "none"), 14);
const BK_RANK = { bad: 0, warn: 1, ok: 2, "": 3 };

// The setup box: open card while the source is not connected, folded under "Setup steps" once it is.
const bkSteps = (k, connected, reason) => {
  const s = BK_STEPS[k], body = [h("ol", {}, ...s.steps.map(t => h("li", {}, t))), h("button", { class: "primary", onclick: () => go(s.button[1]) }, s.button[0])];
  return connected
    ? h("details", { class: "card", style: "margin-bottom:12px" }, h("summary", { class: "lbl" }, ic("logs", 16), "Setup steps for " + s.title), ...body)
    : h("div", { class: "card", style: "margin-bottom:12px" }, h("h2", { class: "lbl" }, ic(s.icon, 20), "Connect " + s.title), h("p", { class: "mute" }, (reason || "Not connected yet.") + " Read-only: Tether never changes a backup job."), ...body);
};

// Pure: machines and hypervisors from the server in, what to draw out. Problems first, then by name.
function bkModel(ms, hvs) {
  const rows = ms.filter(m => m.veeam).map(m => ({ id: m.id, name: m.name, v: m.veeam })).sort((a, b) => BK_RANK[a.v.level || ""] - BK_RANK[b.v.level || ""] || a.name.localeCompare(b.name));
  const err = rows.find(r => r.v.err), jobs = rows.filter(r => !r.v.err && !r.v.none), issues = [];
  if (err) issues.push(["bad", `Veeam cannot be asked for backup status: ${err.v.err}`]);
  for (const r of jobs) if (r.v.level !== "ok") issues.push([r.v.level, `${r.name}: ${r.v.result === "Failed" ? "last run failed" : r.v.result === "Warning" ? "last run had a warning" : "newest backup is " + (r.v.newest ? ago(r.v.newest) + " old" : "missing")}`]);
  const level = issues.some(i => i[0] === "bad") ? "bad" : issues.length ? "warn" : "ok";
  return { veeam: rows.length ? { rows, err: !!err, jobs, issues, level } : null, pve: (hvs || []).filter(x => x.type === "proxmox") };
}
// One Proxmox connection: tiles, Needs a look, and a tile per VM (problems first). Pure apart from the h/ic helpers.
function pveCard(p, pill, tile) {
  const rows = p.items.slice().sort((a, b) => BK_RANK[a.level] - BK_RANK[b.level] || a.name.localeCompare(b.name)), okN = rows.filter(r => r.level === "ok").length;
  const issues = rows.filter(r => r.level !== "ok").map(r => [r.level, `${r.name}: ${r.result === "Failed" ? "last run failed" : r.result === "Warning" ? "last run had a warning" : r.newest ? "newest backup is " + ago(r.newest) + " old" : "no backup found"}`]);
  p.notes.forEach(n => issues.push(["warn", n]));
  const level = p.err ? "bad" : issues.some(i => i[0] === "bad") ? "bad" : issues.length ? "warn" : "ok", old = Math.min(...rows.filter(r => r.newest).map(r => r.newest));
  const out = [];
  if (p.err) out.push(h("div", { class: "card", style: "margin-bottom:12px;border-color:var(--bad)" }, h("h2", { class: "lbl" }, ic("warning"), "Needs a look"), h("div", {}, pill("bad"), " Proxmox backups cannot be read: " + p.err)));
  else if (issues.length) out.push(h("div", { class: "card", style: "margin-bottom:12px;border-color:var(--" + level + ")" }, h("h2", { class: "lbl" }, ic("warning"), "Needs a look"), ...issues.map(i => h("div", {}, pill(i[0]), " " + i[1]))));
  out.push(h("div", { class: "card", style: "margin-bottom:12px" }, h("div", { class: "hhead" }, h("div", { class: "hid" }, h("span", { class: "hico" }, ic("proxmox-backup", 28), h("i", { class: "hdot " + level })),
    h("div", {}, h("h2", { class: "lbl", style: "margin:0" }, "Proxmox backups: " + p.name + " ", pill(level, { ok: "OK", warn: "Warning", bad: "Problem" }[level])), h("div", { class: "mute" }, "Read from the Proxmox API with a read-only token"))), h("div", { class: "hbtns" })),
    p.err ? null : h("div", { class: "stiles" }, tile("VMs", "vm", String(rows.length), "and containers"), tile("Backed up OK", "online", `${okN} of ${rows.length}`, okN === rows.length ? "all good" : rows.length - okN + " need a look"),
      tile("Oldest backup", "history", isFinite(old) ? ago(old) : "-", p.maxHours ? "limit " + p.maxHours + " h" : ""), tile("Backup storages", "hdd", String(p.storages.length), p.storages.join(", ") || "none found")),
    p.err ? null : h("div", { class: "bays nwwide", style: "margin-top:10px" }, ...rows.map(r => h("div", { class: "bay " + r.level, title: r.where ? "Newest backup kept on " + r.where : "" },
      h("div", {}, ic("vm", 18), h("b", { class: "nwname" }, r.name), pill(r.level, { ok: "OK", bad: "problem", warn: "warning" }[r.level])),
      h("div", { class: "mute" }, `${r.where || "no storage"} · newest ${r.newest ? ago(r.newest) + " ago" : "never"}`), veeamDots({ days: r.days }))))));
  return out;
}
if (typeof module !== "undefined") module.exports = { bkModel };

async function showBackups() {
  setNav("backups"); clearInterval(timer);
  const box = h("div");
  app.replaceChildren(h("div", { class: "bar-row" }, h("strong", {}, NAV.backups)), h("p", { class: "mute" }, "Is every machine backed up, and is the newest backup recent enough? Read-only, from Veeam and Proxmox (including a Proxmox Backup Server added there)."), box);
  const pill = (l, t) => h("span", { class: "pill " + l }, bkIcon(l), t || l), tile = (label, icon, val, sub) => h("div", { class: "stt" }, h("div", { class: "mute" }, ic(icon), label), h("b", {}, val), sub ? h("div", { class: "mute" }, sub) : null);
  async function load() {
    let ms, hvs = [];
    try { ms = await api("api/machines"); } catch (e) { box.replaceChildren(errBox(e)); return; }
    try { hvs = await api("api/hypervisors"); } catch (e) { /* the Veeam half still works without it */ }
    let pve = [];
    try { if (hvs.some(z => z.type === "proxmox")) pve = await api("api/backups/proxmox"); } catch (e) { /* the card then says it could not be read */ }
    const x = bkModel(ms, hvs), cards = [];
    if (x.veeam) {
      const v = x.veeam, ok = v.jobs.filter(r => r.v.level === "ok").length, oldest = Math.min(...v.jobs.map(r => r.v.newest || 0)), lim = v.jobs.find(r => r.v.maxHours)?.v.maxHours;
      const repos = v.rows.find(r => r.v.repos?.length)?.v.repos || [];
      if (v.issues.length) cards.push(h("div", { class: "card", style: "margin-bottom:12px;border-color:var(--" + v.level + ")" }, h("h2", { class: "lbl" }, ic("warning"), "Needs a look"), ...v.issues.map(i => h("div", {}, pill(i[0]), " " + i[1]))));
      cards.push(h("div", { class: "card", style: "margin-bottom:12px" }, h("div", { class: "hhead" }, h("div", { class: "hid" }, h("span", { class: "hico" }, ic("veeam", 28), h("i", { class: "hdot " + v.level })),
        h("div", {}, h("h2", { class: "lbl", style: "margin:0" }, "Veeam ", pill(v.level, { ok: "OK", warn: "Warning", bad: "Problem" }[v.level])), h("div", { class: "mute" }, "Read through the Veeam machine's agent, every 15 minutes"))),
        h("div", { class: "hbtns" }, h("button", { class: "hrefresh", onclick: load }, ic("restart", 16), " Refresh"))),
        h("div", { class: "stiles" }, tile("In a job", "machines", String(v.jobs.length), `${v.rows.length - v.jobs.length - (v.err ? 1 : 0)} not in any job`), tile("Backed up OK", "online", `${ok} of ${v.jobs.length}`, ok === v.jobs.length ? "all good" : v.jobs.length - ok + " need a look"),
          tile("Oldest backup", "history", isFinite(oldest) && oldest ? ago(oldest) : "-", lim ? `limit ${lim} h` : ""), tile("Repositories", "hdd", String(repos.length), repos.map(r => r.Name).join(", ") || "none reported")),
        ...repos.map(r => h("div", { class: "mute", style: "margin-top:6px" }, `Backups kept: ${r.Name} · ${r.Host ? r.Host + ": " : ""}${r.Path}` + (r.Cap > 0 ? ` · ${gb(r.Free)} free of ${gb(r.Cap)}` : "")))));
      cards.push(h("div", { class: "card", style: "margin-bottom:12px" }, h("h2", { class: "lbl" }, ic("veeam", 18), "Machines"),
        h("div", { class: "bays nwwide" }, ...v.rows.filter(r => !r.v.err).map(r => h("div", { class: "bay " + (r.v.none ? "" : r.v.level), style: r.v.none ? "border-top-color:var(--line)" : "", title: r.v.job || "" },
          h("div", {}, ic("machines", 18), h("b", { class: "nwname" }, r.name), r.v.none ? pill("", "no job") : pill(r.v.level, { ok: "OK", bad: "problem", warn: "warning" }[r.v.level])),
          h("div", { class: "mute" }, r.v.none ? "not in any Veeam job" : `${r.v.job} · newest ${r.v.newest ? ago(r.v.newest) + " ago" : "never"}`), r.v.none ? null : veeamDots(r.v))))));
    }
    let why = "";
    if (!x.veeam) try { why = (await api("api/backups/veeam")).reason; } catch (e) { /* falls back to the plain text */ }
    cards.push(bkSteps("veeam", !!x.veeam, why));
    for (const p of pve) cards.push(...pveCard(p, pill, tile));
    if (!pve.length && x.pve.length) cards.push(h("div", { class: "card", style: "margin-bottom:12px" }, h("p", { class: "mute" }, "Connected to Proxmox, but its backups could not be asked for just now. Refresh in a moment.")));
    cards.push(bkSteps("proxmox", x.pve.length > 0));
    box.replaceChildren(...cards);
  }
  await load();
  timer = setInterval(load, 60000);
}
