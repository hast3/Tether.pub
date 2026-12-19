"use strict";
// Storage page: a NAS (Synology first), read-only. Same shape as Hypervisors: a type, an address and a login saved
// encrypted on the server and never shown again. Each NAS is a header card plus cards for load, space, disks, shared folders, packages and containers, asked live; parts the NAS does not answer are left out.

const ST_TYPES = {
  synology: { label: "Synology DSM", host: "nas.example.org (port 5001 is assumed)", user: "Read-only account, e.g. readonly-user", secret: "Password", role: "Use a dedicated DSM account in the Administrators group (DSM only gives storage data to admins), without 2-step verification." },
};
ST_TYPES.truenas = { label: "TrueNAS (CORE or SCALE)", host: "truenas.example.org (https, port 443 is assumed)", user: "Leave empty (not used)", secret: "API key", role: "Create an API key in TrueNAS (user menu > API Keys) for an admin user and paste it as the secret. Reads pools, datasets, disks, temperatures and alerts. Untested on a real box: if it fails, see docs/storage.md." };
ST_TYPES.snmp = { label: "SNMP (any device)", host: "192.0.2.20 (UDP port 161 is assumed)", user: "Leave empty for SNMPv2c; for SNMPv3 the user name", secret: "SNMPv2c community, or SNMPv3 keys as JSON", role: "Reads disk and share capacity (HOST-RESOURCES-MIB). Empty username = SNMPv2c and the secret is the community string. With a username = SNMPv3 and the secret is JSON such as {\"auth\":\"SHA256\",\"authPass\":\"...\",\"priv\":\"AES\",\"privPass\":\"...\"} ({} for no auth). It has no RAID or SMART data; the device's own SNMP service must be on and allow this server." };
ST_TYPES.agent = { label: "Linux host (Tether agent)", agent: true, role: "Pick a Linux machine that runs the Tether agent. It reports ZFS and RAID pools, filesystems and, if smartctl is installed, disk health. No login is needed; SMART needs the agent to run as root or with sudo for smartctl." };
const stTB = b => b >= 1e12 ? (b / 1e12).toFixed(1) + " TB" : b >= 1e9 ? (b / 1e9).toFixed(0) + " GB" : b ? Math.round(b / 1e6) + " MB" : "-";
const stPct = o => o.total > 0 ? Math.round(o.used * 100 / o.total) : -1;

const stUp = s => { const d = Math.floor(s / 86400), hr = Math.floor(s % 86400 / 3600); return d ? `${d}d ${hr}h` : `${hr}h ${Math.floor(s % 3600 / 60)}m`; };
const stRate = b => b >= 1048576 ? (b / 1048576).toFixed(1) + " MB/s" : Math.round(b / 1024) + " KB/s";
const stPill = (hl, text) => h("span", { class: "pill " + hl }, text || hl);

// Turns one answer from the server into cards: {level: ok|warn|bad, parts: [elements]}. A part with no data is left out, never shown as an error.
function stRender(r) {
  const sy = r.system, shares = r.shares || [], svc = r.services || [], issues = [];
  for (const [kind, arr] of [["Pool", r.pools], ["Volume", r.volumes], ["Disk", r.disks]]) for (const o of arr) if (o.health !== "ok") issues.push([o.health, `${kind} ${o.name}: ${o.detail || o.status || o.health}`]);
  for (const v of svc) if (!v.running) issues.push(["warn", `${v.kind === "package" ? "Package" : "Container"} ${v.name} is stopped`]);
  if (sy && sy.updateWaiting) issues.push(["warn", "A DSM update is waiting"]);
  if (sy && sy.ups && sy.ups.onBattery) issues.push(["bad", "The UPS is running on battery"]);
  const level = issues.some(i => i[0] === "bad") ? "bad" : issues.length ? "warn" : "ok";
  const card = (title, icon, ...kids) => h("div", { class: "card" }, h("h2", { class: "lbl" }, ic(icon), title), ...kids);
  const space = (label, o) => o.total ? meter(label + (o.health !== "ok" ? " (" + (o.detail || o.status) + ")" : ""), stPct(o), `${stTB(o.used)} of ${stTB(o.total)} (${stPct(o)}%)`, "disk") : null;
  const tile = (label, icon, val, sub) => h("div", { class: "stt" }, h("div", { class: "mute" }, ic(icon), label), h("b", {}, val), sub ? h("div", { class: "mute" }, sub) : null);
  const cards = [], tiles = [];
  if (sy) {
    if (sy.model) tiles.push(tile("Model", "nas", sy.model));
    if (sy.version) tiles.push(tile("DSM", "update", sy.version, sy.updateWaiting ? stPill("warn", "update waiting") : stPill("ok", "up to date")));
    if (sy.uptimeSec) tiles.push(tile("Uptime", "history", stUp(sy.uptimeSec)));
    tiles.push(tile("CPU", "cpu", sy.cpuPct + "%", sy.tempC ? sy.tempC + " °C" : ""), tile("Memory", "memory", sy.memPct + "%"), tile("Network", "remote", "↓ " + stRate(sy.netRx), "↑ " + stRate(sy.netTx)));
    if (sy.connections) tiles.push(tile("Signed in", "tokens", String(sy.connections)));
    if (sy.ups) tiles.push(tile("UPS", "ups", sy.ups.chargePct + "%", stPill(sy.ups.onBattery ? "bad" : "ok", sy.ups.onBattery ? "on battery" : "mains")));
  }
  if (r.disks.length) cards.push(card(`Drive bays (${r.disks.length})`, "hdd", h("div", { class: "bays" }, ...r.disks.map(d => h("div", { class: "bay " + d.health, title: d.detail || "" },
    h("div", {}, ic("hdd", 18), h("b", {}, d.name)), stPill(d.health, d.health === "ok" ? "healthy" : d.health === "warn" ? "check" : "failing"),
    h("div", { class: "mute" }, [stTB(d.size), d.tempC ? d.tempC + " °C" : ""].filter(x => x && x !== "-").join(" · ")), h("div", { class: "mute" }, d.detail || d.model || ""))))));
  const spaceRows = (r.volumes.length ? r.volumes : r.pools).map(o => space(o.name + (o.kind || o.fs ? " · " + (o.kind || o.fs) : ""), o)).filter(Boolean);
  if (spaceRows.length) cards.push(card("Volumes", "disk", ...spaceRows));
  if (shares.length) cards.push(card(`Shared folders (${shares.length})`, "folder", h("div", { class: "scroll" }, h("table", {}, h("tr", {}, ...["Folder", "Volume", "Used", "Recycle bin", "Encrypted"].map(t => h("th", {}, t))),
    ...shares.map(x => h("tr", {}, h("td", {}, x.name), h("td", { class: "mute" }, x.volume), h("td", {}, x.used ? stTB(x.used) : "-"), h("td", {}, x.recycle ? "on" : "off"), h("td", {}, x.encrypted ? "yes" : "no")))))));
  for (const [kind, title, icon] of [["package", "Packages", "package"], ["container", "Containers", "docker"]]) {
    const l = svc.filter(v => v.kind === kind).sort((a, b) => a.running - b.running || a.name.localeCompare(b.name));
    if (l.length) cards.push(card(`${title} (${l.filter(v => v.running).length} of ${l.length} running)`, icon, h("div", { class: "chips" },
      ...l.map(v => h("span", { class: "chip", title: v.version || "" }, h("span", {}, v.name), stPill(v.running ? "ok" : "warn", v.running ? "running" : "stopped"))))));
  }
  const alerts = issues.length ? h("div", { class: "card", style: "margin-bottom:12px;border-color:var(--" + level + ")" }, h("h2", { class: "lbl" }, ic("warning"), "Needs a look"), ...issues.map(i => h("div", {}, stPill(i[0]), " " + i[1]))) : null;
  const body = cards.length ? h("div", { class: "stack" }, ...cards) : h("p", { class: "mute" }, "Nothing reported (or this login cannot see any storage).");
  return { level, alerts, tiles: tiles.length ? h("div", { class: "stiles" }, ...tiles) : null, body };
}

async function showStorage() {
  setNav("storage"); clearInterval(timer);
  const list = h("div"), err = h("div", { class: "err" });
  async function load() {
    let cs; try { cs = await api("api/storage"); } catch (e) { list.replaceChildren(errBox(e)); return; }
    list.replaceChildren(...cs.map(card), ...(cs.length ? [] : [h("p", { class: "mute" }, "No storage connected yet. Add one below.")]));
  }
  function card(c) {
    const body = h("div", { class: "mute" }, "Asking…"), pill = h("span", { class: "pill" }), alerts = h("div"), tiles = h("div");
    async function refresh() {
      body.className = "mute"; body.textContent = "Asking…";
      try {
        const r = await api(`api/storage/${c.id}/data`), x = stRender(r);
        body.className = ""; body.replaceChildren(x.body); alerts.replaceChildren(...(x.alerts ? [x.alerts] : [])); tiles.replaceChildren(...(x.tiles ? [x.tiles] : []));
        pill.className = "pill " + x.level; pill.textContent = { ok: "OK", warn: "Warning", bad: "Problem" }[x.level];
      } catch (e) { body.className = "err"; body.textContent = e.message; alerts.replaceChildren(); tiles.replaceChildren(); pill.className = "pill bad"; pill.textContent = "Unreachable"; }
    }
    refresh();
    return h("div", { style: "margin-bottom:24px" }, alerts, h("div", { class: "card", style: "margin-bottom:12px" }, h("div", { class: "bar-row", style: "margin-bottom:2px" },
      h("h2", { class: "lbl", style: "margin:0" }, ic("nas", 20), c.name, " ", pill),
      h("span", {}, h("button", { onclick: refresh }, "Refresh"), " ", h("button", { class: "link", onclick: async () => { if (confirm(`Remove "${c.name}"? Its saved login is deleted too. Nothing on the NAS changes.`)) { await api(`api/storage/${c.id}/delete`, {}); load(); } } }, "Remove"))),
      h("div", { class: "mute" }, (ST_TYPES[c.type] || { label: c.type }).label + " · " + c.host), tiles), body);
  }
  const type = h("select", {}, ...Object.entries(ST_TYPES).map(([k, t]) => h("option", { value: k }, t.label)));
  const name = h("input", { placeholder: "A name you will recognise", maxlength: "60" }), host = h("input", {}), user = h("input", { autocomplete: "off" }),
    secret = h("input", { type: "password", autocomplete: "new-password" }), insecure = h("input", { type: "checkbox" }), hint = h("p", { class: "mute" });
  const sync = () => { const t = ST_TYPES[type.value]; host.placeholder = t.host; user.placeholder = t.user; secret.placeholder = t.secret; hint.textContent = t.role + " Tether only reads: it cannot change anything."; };
  const mach = h("select", {}), hostRow = h("div", {}, h("label", {}, "Address"), host), machRow = h("div", {}, h("label", {}, "Machine"), mach),
    loginRows = h("div", {}, h("label", {}, "Username"), user, h("label", {}, "Secret"), secret, h("label", {}, insecure, " Accept a self-signed certificate (typical for a NAS)"));
  getMachines().then(ms => mach.replaceChildren(...ms.filter(m => m.os === "linux").map(m => h("option", { value: m.id }, m.name + (m.online ? "" : " (offline)"))))).catch(() => {});
  const sync2 = () => { const a = !!ST_TYPES[type.value].agent; hostRow.hidden = loginRows.hidden = a; machRow.hidden = !a; if (!a) sync(); else hint.textContent = ST_TYPES.agent.role + " Tether only reads: it cannot change anything."; };
  type.onchange = sync2; sync(); sync2();
  const form = h("form", { class: "card" }, h("strong", {}, "Add a storage connection"),
    h("p", { class: "mute" }, "The login is saved encrypted on the server and never shown again. Setup steps are in docs/storage.md."),
    h("label", {}, "Type"), type, hint, h("label", {}, "Name"), name, hostRow, machRow, loginRows, err, h("button", { class: "primary", type: "submit" }, "Save"));
  form.onsubmit = async ev => {
    ev.preventDefault(); err.textContent = "";
    try { await api("api/storage", { name: name.value, type: type.value, host: ST_TYPES[type.value].agent ? mach.value : host.value, username: user.value, secret: secret.value, insecure: insecure.checked }); name.value = host.value = user.value = secret.value = ""; load(); }
    catch (e) { err.textContent = e.message; }
  };
  app.replaceChildren(h("div", { class: "bar-row" }, h("strong", {}, NAV.storage)), list, form);
  load();
}
