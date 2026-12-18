"use strict";
// Storage page: a NAS (Synology first), read-only. Same shape as Hypervisors: a type, an address and a login saved
// encrypted on the server and never shown again. Each card shows pools, volumes and disks, asked live.

const ST_TYPES = {
  synology: { label: "Synology DSM", host: "nas.example.org (port 5001 is assumed)", user: "Read-only account, e.g. readonly-user", secret: "Password", role: "Use a dedicated DSM account in the Administrators group (DSM only gives storage data to admins), without 2-step verification." },
};
ST_TYPES.truenas = { label: "TrueNAS (CORE or SCALE)", host: "truenas.example.org (https, port 443 is assumed)", user: "Leave empty (not used)", secret: "API key", role: "Create an API key in TrueNAS (user menu > API Keys) for an admin user and paste it as the secret. Reads pools, datasets, disks, temperatures and alerts. Untested on a real box: if it fails, see docs/storage.md." };
ST_TYPES.snmp = { label: "SNMP (any device)", host: "192.0.2.20 (UDP port 161 is assumed)", user: "Leave empty for SNMPv2c; for SNMPv3 the user name", secret: "SNMPv2c community, or SNMPv3 keys as JSON", role: "Reads disk and share capacity (HOST-RESOURCES-MIB). Empty username = SNMPv2c and the secret is the community string. With a username = SNMPv3 and the secret is JSON such as {\"auth\":\"SHA256\",\"authPass\":\"...\",\"priv\":\"AES\",\"privPass\":\"...\"} ({} for no auth). It has no RAID or SMART data; the device's own SNMP service must be on and allow this server." };
ST_TYPES.agent = { label: "Linux host (Tether agent)", agent: true, role: "Pick a Linux machine that runs the Tether agent. It reports ZFS and RAID pools, filesystems and, if smartctl is installed, disk health. No login is needed; SMART needs the agent to run as root or with sudo for smartctl." };
const stTB = b => b >= 1e12 ? (b / 1e12).toFixed(1) + " TB" : b >= 1e9 ? (b / 1e9).toFixed(0) + " GB" : b ? Math.round(b / 1e6) + " MB" : "-";
const stPct = o => o.total > 0 ? Math.round(o.used * 100 / o.total) : -1;

async function showStorage() {
  setNav("storage"); clearInterval(timer);
  const list = h("div"), err = h("div", { class: "err" });
  async function load() {
    let cs; try { cs = await api("api/storage"); } catch (e) { list.replaceChildren(errBox(e)); return; }
    list.replaceChildren(...cs.map(card), ...(cs.length ? [] : [h("p", { class: "mute" }, "No storage connected yet. Add one below.")]));
  }
  function card(c) {
    const body = h("div", { class: "mute" }, "Asking…");
    const row = (o, extra) => h("tr", {}, h("td", {}, o.name), h("td", {}, hvPill(o.health), o.detail ? " " + o.detail : ""), h("td", {}, ...extra));
    async function refresh() {
      body.className = "mute"; body.textContent = "Asking…";
      try {
        const r = await api(`api/storage/${c.id}/data`);
        const used = o => o.total ? `${stTB(o.used)} of ${stTB(o.total)} (${stPct(o)}%)` : "-";
        body.className = "";
        body.replaceChildren(
          r.pools.length ? h("table", {}, h("tr", {}, ...["Pool", "Health", "Used"].map(t => h("th", {}, t))), ...r.pools.map(p => row(p, [(p.kind ? p.kind + " · " : "") + used(p)]))) : null,
          r.volumes.length ? h("table", {}, h("tr", {}, ...["Volume", "Health", "Used"].map(t => h("th", {}, t))), ...r.volumes.map(v => row(v, [(v.fs ? v.fs + " · " : "") + used(v)]))) : null,
          r.disks.length ? h("table", {}, h("tr", {}, ...["Disk", "Health", "Size"].map(t => h("th", {}, t))), ...r.disks.map(d => row(d, [[d.model, stTB(d.size), d.tempC ? d.tempC + " °C" : ""].filter(Boolean).join(" · ")]))) : null,
          r.pools.length + r.volumes.length + r.disks.length ? null : h("p", { class: "mute" }, "Nothing reported (or this login cannot see any storage)."));
      } catch (e) { body.className = "err"; body.textContent = e.message; }
    }
    refresh();
    return h("div", { class: "card", style: "margin-bottom:12px" }, h("div", { class: "bar-row" },
      h("span", {}, h("strong", {}, c.name), " ", h("span", { class: "pill" }, (ST_TYPES[c.type] || { label: c.type }).label), " ", h("span", { class: "mute" }, c.host)),
      h("span", {}, h("button", { onclick: refresh }, "Refresh"), " ", h("button", { class: "link", onclick: async () => { if (confirm(`Remove "${c.name}"? Its saved login is deleted too. Nothing on the NAS changes.`)) { await api(`api/storage/${c.id}/delete`, {}); load(); } } }, "Remove"))), body);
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
