"use strict";
// Network page: a controller or firewall (UniFi, OPNsense), read-only. Same shape as Storage: the key is saved
// encrypted on the server and never shown again. Each card shows WAN, clients and every device, asked live.

const NW_TYPES = {
  unifi: { label: "UniFi (Network 9.0 or newer)", host: "192.0.2.1 (the console or controller address)", key: null, secret: "API key", site: true,
    role: "In UniFi Network open Settings, Control Plane, Integrations and create an API key just for Tether. Keep it private: UniFi keys cannot be limited to read-only, so Tether only ever sends read requests." },
  opnsense: { label: "OPNsense", host: "192.0.2.1 (the firewall address)", key: "API key", secret: "API secret",
    role: "In OPNsense open System, Access, Users, and create an API key for a dedicated user. Give that user only the pages it needs to read (Status, Firmware, Gateways). Tether only ever sends read requests." },
};
const nwWord = { online: "online", offline: "offline", updating: "updating", pending: "to be adopted" };

// One line of facts for a poll answer; the Overview card and the Network page both use it.
function nwSummary(r) {
  const n = r.devices.length, on = r.devices.filter(d => d.state === "online").length, fw = r.devices.filter(d => d.fwWait).length;
  const wan = r.wan.length ? (r.wan.every(w => w.up) ? "internet up" : "INTERNET DOWN") : "internet status not available";
  return [`${n} device${n === 1 ? "" : "s"}`, `${on} online`, fw ? `${fw} firmware waiting` : "", r.clients >= 0 ? `${r.clients} clients` : "", wan].filter(Boolean).join(" · ");
}
const nwOverall = r => r.devices.some(d => d.health === "bad") || r.wan.some(w => !w.up) ? "bad" : r.devices.some(d => d.health === "warn") ? "warn" : "ok";
if (typeof module !== "undefined") module.exports = { nwSummary, nwOverall };

const nwPill = (hl, text) => h("span", { class: "pill " + hl }, text || hl);
const NW_KINDS = [["gateway", "Gateways", "net-gateway"], ["switch", "Switches", "net-switch"], ["ap", "Access points", "net-ap"]];
const NW_ICON = { gateway: "net-gateway", switch: "net-switch", ap: "net-ap" };

// One answer from the server into pieces: level, the "Needs a look" box, header tiles and the sections. Fixed order (gateway, switch, AP, other; by name inside), so a refresh never reshuffles; problems show in the box and on the tile's top border.
// `al` = this network's firing alerts from api/alerts (machine "nw:<id>"): an acknowledged or muted one leaves the box; muted ones are listed small below it. Firmware and health warnings have no alert, so no buttons.
function nwRender(r, al = [], again = () => {}) {
  const ds = r.devices.slice().sort((a, b) => a.name.localeCompare(b.name) || a.id.localeCompare(b.id)), issues = [];
  let hid = 0;
  const push = (kind, lv, text) => {
    const f = al.find(x => x.kind === kind);
    if (f && (f.dismissed || f.mute)) hid++;
    else issues.push([lv, text, f]);
  };
  for (const w of r.wan) if (!w.up) push("wan:" + w.name, "bad", `Internet ${w.name} is down${w.detail ? ": " + w.detail : ""}`);
  for (const d of ds) {
    if (d.state !== "online" || (d.health !== "ok" && (d.detail || !d.fwWait))) push("dev:" + d.id, d.health === "ok" ? "warn" : d.health, d.state === "online" ? `${d.name} needs a look${d.detail ? ": " + d.detail : ""}` : `${d.name} is ${nwWord[d.state] || d.state}${d.detail ? ": " + d.detail : ""}`);
    if (d.fwWait) issues.push(["warn", `${d.name} has a firmware update waiting`]);
  }
  const level = hid ? (issues.some(i => i[0] === "bad") ? "bad" : issues.length ? "warn" : "ok") : nwOverall(r) === "ok" && issues.length ? "warn" : nwOverall(r);
  const card = (title, icon, ...kids) => h("div", { class: "card" }, h("h2", { class: "lbl" }, ic(icon), title), ...kids);
  const tile = (label, icon, val, sub) => h("div", { class: "stt" }, h("div", { class: "mute" }, ic(icon), label), h("b", {}, val), sub ? h("div", { class: "mute" }, sub) : null);
  const on = ds.filter(d => d.state === "online").length, fw = ds.filter(d => d.fwWait).length, poeU = ds.reduce((t, d) => t + d.poeUsed, 0), poeM = ds.reduce((t, d) => t + d.poeMax, 0);
  const tiles = [tile("Devices", "network", String(ds.length), `${on} online`), tile("Internet", "net-wan", r.wan.length ? (r.wan.every(w => w.up) ? "Up" : "DOWN") : "-", r.wan.length ? "" : r.wanNote || "not available")];
  if (r.clients >= 0) tiles.push(tile("Clients", "net-clients", String(r.clients)));
  tiles.push(tile("Firmware", "update", fw ? `${fw} waiting` : "Up to date", fw ? nwPill("warn", "update waiting") : nwPill("ok", "all current")));
  if (poeM) tiles.push(tile("PoE power", "ups", `${Math.round(poeU)} W`, `of ${Math.round(poeM)} W`));
  const devTile = d => h("div", { class: "bay nwdev " + d.health, title: d.detail || "" },
    h("div", {}, ic(NW_ICON[d.kind] || "network", 18), h("b", { class: "nwname" }, d.name), nwPill(d.health, d.state === "online" ? (d.health === "ok" ? "online" : d.health) : nwWord[d.state] || d.state)),
    h("div", { class: "mute" }, [d.model, d.ip].filter(Boolean).join(" · ")),
    h("div", { class: "mute" }, [d.firmware ? "fw " + d.firmware : "", d.uptime ? "up " + uptime(d.uptime) : "", d.poeMax ? `PoE ${Math.round(d.poeUsed)}/${Math.round(d.poeMax)} W` : ""].filter(Boolean).join(" · ")),
    d.fwWait ? h("div", {}, nwPill("warn", "update waiting")) : null, d.detail && d.state === "online" ? h("div", { class: "mute" }, d.detail) : null);
  const cards = [];
  if (r.wan.length) cards.push(card("Internet", "net-wan", h("div", { class: "bays nwwide" }, ...r.wan.map(w => h("div", { class: "bay " + (w.up ? "ok" : "bad") },
    h("div", {}, ic("net-wan", 18), h("b", {}, w.name), nwPill(w.up ? "ok" : "bad", w.up ? "up" : "down")), h("div", { class: "mute" }, [w.ip, w.latencyMs ? w.latencyMs + " ms" : ""].filter(Boolean).join(" · ") || "no details"), w.detail ? h("div", { class: "mute" }, w.detail) : null)))));
  const known = new Set(NW_KINDS.map(k => k[0]));
  for (const [kind, title, icon] of [...NW_KINDS, ["", "Other devices", "network"]]) {
    const l = ds.filter(d => kind ? d.kind === kind : !known.has(d.kind));
    if (l.length) cards.push(card(`${title} (${l.filter(d => d.state === "online").length} of ${l.length} online)`, icon, h("div", { class: "bays nwwide" }, ...l.map(devTile))));
  }
  const alerts = issues.length ? h("div", { class: "card", style: "margin-bottom:12px;border-color:var(--" + level + ")" }, h("h2", { class: "lbl" }, ic("warning"), "Needs a look"), ...issues.map(i => h("div", { class: "arow" }, h("span", { class: "amsg" }, nwPill(i[0]), " " + i[1]), i[2] ? alertBtns(i[2], again) : null))) : null;
  return { level, alerts, muted: mutedList(al.filter(f => f.mute), again), tiles: h("div", { class: "stiles" }, ...tiles), body: cards.length ? h("div", { class: "stack" }, ...cards) : h("p", { class: "mute" }, "No devices reported.") };
}

async function showNetwork() {
  setNav("network"); clearInterval(timer);
  const list = h("div"), err = h("div", { class: "err" });
  async function load() {
    let cs; try { cs = await api("api/network"); } catch (e) { list.replaceChildren(errBox(e)); return; }
    list.replaceChildren(...cs.map(card), ...(cs.length ? [] : [h("p", { class: "mute" }, "No network connected yet. Add one below.")]));
  }
  function card(c) {
    const body = h("div", { class: "mute" }, "Asking…"), pill = h("span", { class: "pill" }), alerts = h("div"), tiles = h("div");
    async function refresh() {
      body.className = "mute"; body.textContent = "Asking…";
      try {
        const al = await api("api/alerts").then(a => a.firing.filter(f => f.machine === "nw:" + c.id), () => []); // alert state is extra: the page still works without it
        const x = nwRender(await api(`api/network/${c.id}/data`), al, refresh);
        body.className = ""; body.replaceChildren(x.body); alerts.replaceChildren(...[x.alerts, x.muted].filter(Boolean)); tiles.replaceChildren(x.tiles);
        pill.className = "pill " + x.level; pill.textContent = { ok: "OK", warn: "Warning", bad: "Problem" }[x.level];
      } catch (e) { body.className = "err"; body.textContent = e.message; alerts.replaceChildren(); tiles.replaceChildren(); pill.className = "pill bad"; pill.textContent = "Unreachable"; }
    }
    refresh();
    // "Allow actions": off by default, locked off for untested sources. Buttons appear only while it is on and the source offers actions.
    const allow = h("input", { type: "checkbox", checked: c.actions, disabled: c.untested, style: "width:auto;flex:none;margin:0" });
    allow.onchange = async () => { try { await api(`api/network/${c.id}/allow-actions`, { on: allow.checked }); load(); } catch (e) { allow.checked = !allow.checked; alert(e.message); } };
    const slot = h("div", {}, ...(c.actions ? c.offered : []).map(a => h("button", { title: a.risk + " risk", onclick: async () => {
      if (a.confirm && !confirm(`${a.label}?`)) return;
      try { await api(`api/network/${c.id}/action`, { action: a.name }); refresh(); } catch (e) { alert(e.message); } } }, a.label)));
    return h("div", { style: "margin-bottom:24px" }, alerts, h("div", { class: "card", style: "margin-bottom:12px" }, h("div", { class: "bar-row", style: "margin-bottom:2px" },
      h("h2", { class: "lbl", style: "margin:0" }, ic("network", 20), c.name, " ", pill),
      h("span", {}, h("button", { onclick: refresh }, "Refresh"), " ", h("button", { class: "link", onclick: async () => { if (confirm(`Remove "${c.name}"? Its saved key is deleted too. Nothing on the device changes.`)) { await api(`api/network/${c.id}/delete`, {}); load(); } } }, "Remove"))),
      h("div", { class: "mute" }, (NW_TYPES[c.type] || { label: c.type }).label + " · " + c.host), tiles,
      h("label", { class: c.untested ? "mute" : "", style: "display:flex;align-items:center;gap:6px;margin-top:10px" }, allow, " Allow actions", c.untested ? " (untested, no device to try it on)" : " (off = Tether only reads)"), slot), body);
  }
  const type = h("select", {}, ...Object.entries(NW_TYPES).map(([k, t]) => h("option", { value: k }, t.label)));
  const name = h("input", { placeholder: "A name you will recognise", maxlength: "60" }), host = h("input", {}), site = h("input", { placeholder: "empty = the first site" }),
    key = h("input", { autocomplete: "off" }), secret = h("input", { type: "password", autocomplete: "new-password" }), insecure = h("input", { type: "checkbox" }), hint = h("p", { class: "mute" });
  const keyRow = h("div", {}, h("label", {}, "API key"), key), siteRow = h("div", {}, h("label", {}, "Site"), site), secLabel = h("label", {}, "");
  const sync = () => { const t = NW_TYPES[type.value]; host.placeholder = t.host; keyRow.hidden = !t.key; siteRow.hidden = !t.site; secLabel.textContent = t.secret; hint.textContent = t.role; };
  type.onchange = sync; sync();
  const form = h("form", { class: "card" }, h("strong", {}, "Add a network connection"),
    h("p", { class: "mute" }, "The key is saved encrypted on the server and never shown again. Tether tests it before saving. Setup steps are in docs/network.md."),
    h("label", {}, "Type"), type, hint, h("label", {}, "Name"), name, h("label", {}, "Address"), host, siteRow, keyRow, secLabel, secret,
    h("label", {}, insecure, " Accept a self-signed certificate (typical for a router)"), err, h("button", { class: "primary", type: "submit" }, "Test and save"));
  form.onsubmit = async ev => {
    ev.preventDefault(); err.textContent = "";
    try { await api("api/network", { name: name.value, type: type.value, host: host.value, site: site.value, key: key.value, secret: secret.value, insecure: insecure.checked }); name.value = host.value = key.value = secret.value = ""; load(); }
    catch (e) { err.textContent = e.message; }
  };
  app.replaceChildren(h("div", { class: "bar-row" }, h("strong", {}, NAV.network)), list, form);
  load();
}
