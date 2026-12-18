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

async function showNetwork() {
  setNav("network"); clearInterval(timer);
  const list = h("div"), err = h("div", { class: "err" });
  async function load() {
    let cs; try { cs = await api("api/network"); } catch (e) { list.replaceChildren(errBox(e)); return; }
    list.replaceChildren(...cs.map(card), ...(cs.length ? [] : [h("p", { class: "mute" }, "No network connected yet. Add one below.")]));
  }
  function card(c) {
    const body = h("div", { class: "mute" }, "Asking…");
    async function refresh() {
      body.className = "mute"; body.textContent = "Asking…";
      try {
        const r = await api(`api/network/${c.id}/data`), rank = { bad: 0, warn: 1, ok: 2 };
        const ds = r.devices.slice().sort((a, b) => rank[a.health] - rank[b.health] || a.name.localeCompare(b.name));
        body.className = "";
        body.replaceChildren(h("p", {}, nwSummary(r)),
          r.wan.length ? h("table", {}, h("tr", {}, ...["Internet", "State", "Address", "Delay"].map(t => h("th", {}, t))),
            ...r.wan.map(w => h("tr", {}, h("td", {}, w.name), h("td", {}, hvPill(w.up ? "ok" : "bad"), w.detail ? " " + w.detail : ""), h("td", {}, w.ip || "-"), h("td", {}, w.latencyMs ? w.latencyMs + " ms" : "-")))) : h("p", { class: "mute" }, r.wanNote || ""),
          ds.length ? h("table", {}, h("tr", {}, ...["Device", "State", "Type", "Firmware", "Up for", "PoE"].map(t => h("th", {}, t))),
            ...ds.map(d => h("tr", {}, h("td", {}, d.name, h("div", { class: "mute" }, d.ip || "")), h("td", {}, hvPill(d.health), " ", nwWord[d.state] || d.state, d.detail && d.state === "online" ? " · " + d.detail : ""),
              h("td", {}, d.kind + (d.model ? " · " + d.model : "")), h("td", {}, d.firmware || "-", d.fwWait ? " (update waiting)" : ""), h("td", {}, d.uptime ? uptime(d.uptime) : "-"),
              h("td", {}, d.poeMax ? `${Math.round(d.poeUsed)} of ${Math.round(d.poeMax)} W` : "-")))) : h("p", { class: "mute" }, "No devices reported."));
      } catch (e) { body.className = "err"; body.textContent = e.message; }
    }
    refresh();
    // "Allow actions": off by default, locked off for untested sources. Buttons appear only while it is on and the source offers actions.
    const allow = h("input", { type: "checkbox", checked: c.actions, disabled: c.untested });
    allow.onchange = async () => { try { await api(`api/network/${c.id}/allow-actions`, { on: allow.checked }); load(); } catch (e) { allow.checked = !allow.checked; alert(e.message); } };
    const slot = h("div", {}, ...(c.actions ? c.offered : []).map(a => h("button", { title: a.risk + " risk", onclick: async () => {
      if (a.confirm && !confirm(`${a.label}?`)) return;
      try { await api(`api/network/${c.id}/action`, { action: a.name }); refresh(); } catch (e) { alert(e.message); } } }, a.label)));
    return h("div", { class: "card", style: "margin-bottom:12px" }, h("div", { class: "bar-row" },
      h("span", {}, h("strong", {}, c.name), " ", h("span", { class: "pill" }, (NW_TYPES[c.type] || { label: c.type }).label), " ", h("span", { class: "mute" }, c.host)),
      h("span", {}, h("button", { onclick: refresh }, "Refresh"), " ", h("button", { class: "link", onclick: async () => { if (confirm(`Remove "${c.name}"? Its saved key is deleted too. Nothing on the device changes.`)) { await api(`api/network/${c.id}/delete`, {}); load(); } } }, "Remove"))),
      h("label", { class: c.untested ? "mute" : "" }, allow, " Allow actions", c.untested ? " (untested, no device to try it on)" : " (off = Tether only reads)"), slot, body);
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
