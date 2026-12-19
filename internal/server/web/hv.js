"use strict";
// Hypervisors page: Proxmox, ESXi/vCenter and Hyper-V, read-only. A connection is a type, an address and a login
// (saved encrypted on the server, never shown again). Each shows host health and its VMs, asked live.

const HV_TYPES = {
  proxmox: { label: "Proxmox VE", host: "pve.example.org (port 8006 is assumed)", user: "API token id, e.g. tether@pve!ro", secret: "API token secret", role: "Create an API token for a user with the PVEAuditor role." },
  esxi: { label: "VMware ESXi / vCenter", host: "esx.example.org", user: "Read-only account, e.g. readonly-user", secret: "Password", role: "Use an account with the built-in Read-only role." },
  hyperv: { label: "Microsoft Hyper-V", host: "hv.example.org (WinRM over HTTPS, port 5986 is assumed)", user: "Windows account, e.g. HV\\readonly-user", secret: "Password", role: "Windows account in the local Hyper-V Administrators group; WinRM over HTTPS must be on." },
  snmp: { label: "SNMP (NAS, UPS, switch, server)", host: "192.0.2.20 (UDP port 161 is assumed)", user: "Empty for SNMPv2c; SNMPv3 user name", secret: "SNMPv2c community, or SNMPv3 keys as JSON", role: "Shows the device as a host: CPU, memory, UPS battery and port counts, no VMs. Empty username = SNMPv2c with the community as the secret. With a username = SNMPv3 and the secret is JSON such as {\"auth\":\"SHA256\",\"authPass\":\"...\",\"priv\":\"AES\",\"privPass\":\"...\"}." },
};
const hvPill = hl => h("span", { class: "pill " + (hl === "ok" ? "ok" : hl === "bad" ? "bad" : ""), style: hl === "warn" ? "background:#b45309;color:#fff" : "" }, hl);
const hvGB = mb => mb >= 1024 ? (mb / 1024).toFixed(1) + " GB" : mb + " MB";
const hvPct = p => p < 0 ? "-" : Math.round(p) + "%";

// VM actions panel for one VM of an ESXi connection c (with a saved tether-ops login), shown in the element panel.
// Every button needs the VM's name typed first. Used by the Hypervisors page and the Machines cards.
async function vmPanelFor(c, vm, panel, refresh) {
  const msg = h("div", { class: "mute" }), confirm = h("input", { placeholder: "type " + vm + " to confirm", autocomplete: "off" });
  let d;
  try { d = await api(`api/hypervisors/${c.id}/vm-info`, { vm }); } catch (e) { panel.replaceChildren(h("div", { class: "card err" }, e.message)); return; }
  const i = d.info;
  const go = (action, extra, ask) => async () => {
    if (confirm.value !== vm) { msg.className = "err"; msg.textContent = "Type the VM's name in the box first."; return; }
    if (ask && !window.confirm(ask)) return;
    msg.className = "mute"; msg.textContent = "Working... (a memory change can take a few minutes)";
    try { const x = await api(`api/hypervisors/${c.id}/vm-action`, { vm, action, confirm: confirm.value, ...extra }); msg.textContent = x.result; setTimeout(() => { refresh(); vmPanelFor(c, vm, panel, refresh); }, 1500); }
    catch (e) { msg.className = "err"; msg.textContent = e.message; }
  };
  const add = h("input", { type: "number", min: "1", max: "4096", value: "20", style: "width:6em" });
  const cpu = h("input", { type: "number", value: i.cpus || 1, min: "1", max: "128", style: "width:5em" }),
    mem = h("input", { type: "number", value: i.memMB, min: "512", step: "4", style: "width:7em" }), snap = h("input", { placeholder: "snapshot name", maxlength: "80" }),
    disk = h("select", {}, ...i.disks.map((k, n) => h("option", { value: n }, `${k.label} (${k.gb} GB)`))), gb = h("input", { type: "number", min: "1", value: (i.disks[0]?.gb || 0) + 10, style: "width:6em" });
  panel.replaceChildren(h("div", { class: "card", style: "margin-top:8px" },
    h("div", { class: "bar-row" }, h("strong", {}, vm + " (" + i.power + ", " + hvGB(i.memMB) + ", " + (i.cpus || "?") + " vCPU)"), h("button", { onclick: () => panel.replaceChildren() }, "Close")),
    d.gated ? h("p", { class: "mute" }, "Player-gated VM (TETHER_PLAYER_GATE): restart, shut down, memory and disk are refused while players are connected; a safety snapshot is taken first (not for disk).") : null,
    h("div", { class: "row", style: "gap:6px;flex-wrap:wrap;margin:6px 0" }, confirm,
      h("button", { onclick: go("restart", {}, `Restart ${vm}?`) }, "Restart"), h("button", { onclick: go("poweron", {}) }, "Power on"), h("button", { onclick: go("shutdown", {}, `Shut down ${vm}?`) }, "Shut down")),
    h("div", { class: "row", style: "gap:6px;flex-wrap:wrap;margin:6px 0" }, "CPUs: ", cpu,
      h("button", { onclick: go("cpu", { cpus: +cpu.value }, `CPUs: ${i.cpus} -> ${+cpu.value}.` + (+cpu.value < i.cpus ? " WARNING: this LOWERS the CPU count." : "") + (i.power === "on" ? ` ${vm} will be shut down (guest shut down), changed and powered on again.` : "") + " Go?") }, "Change CPUs")),
    h("div", { class: "row", style: "gap:6px;flex-wrap:wrap;margin:6px 0" }, "Memory (MB): ", mem,
      h("button", { onclick: () => { mem.value = i.memMB + 1024; } }, "+1 GB"), h("button", { onclick: () => { mem.value = i.memMB + 4096; } }, "+4 GB"),
      h("button", { onclick: go("memory", { mb: +mem.value }, `Memory: ${hvGB(i.memMB)} -> ${hvGB(+mem.value)}.` + (+mem.value < i.memMB ? " WARNING: this LOWERS memory." : "") +
        (i.power === "on" && (!i.hotAdd || +mem.value < i.memMB) ? ` ${vm} will be shut down (guest shut down), changed and powered on again.` : "") + " Go?") }, "Change memory"),
      i.power === "on" && !i.hotAdd ? h("span", { class: "mute" }, "Hot-add is off for this VM: a change needs a shut down and power on (done for you after the confirm).") : null),
    i.disks.length ? h("div", { class: "row", style: "gap:6px;flex-wrap:wrap;margin:6px 0" }, "Grow disk to (GB): ", disk, gb,
      h("button", { onclick: go("disk-grow", { disk: +disk.value, gb: +gb.value }, `Disk ${disk.selectedOptions[0].text}: ${i.disks[+disk.value].gb} GB -> ${gb.value} GB. It cannot be shrunk again. Go?`) }, "Grow disk"),
      h("span", { class: "mute" }, "Larger only. The partition inside the guest OS still has to be extended.")) : null,
    h("div", { class: "row", style: "gap:6px;flex-wrap:wrap;margin:6px 0" }, "Add a new disk (GB): ", add,
      h("button", { onclick: go("disk-add", { gb: +add.value }, `Add a new ${add.value} GB virtual disk to ${vm}. Disks now: ${i.disks.map(k => k.gb + " GB").join(", ") || "none"}. Go?`) }, "Add disk"),
      h("span", { class: "mute" }, "The guest still has to initialise and format the new disk.")),
    h("div", { class: "row", style: "gap:6px;flex-wrap:wrap;margin:6px 0" }, "Snapshots: ", snap, h("button", { onclick: go("snap-create", { name: snap.value }) }, "Create"),
      ...(i.snapshots.length ? i.snapshots.map(n => h("span", { class: "pill" }, n, " ", h("button", { class: "link", onclick: go("snap-delete", { name: n }, `Delete snapshot ${n}?`) }, "delete"))) : [h("span", { class: "mute" }, "none")])),
    msg));
}

const HV_ICON = { proxmox: "host-proxmox", esxi: "host-esxi", hyperv: "host-hyperv", snmp: "host-snmp" };
const HV_RANK = { ok: 0, warn: 1, bad: 2 }, HV_WORD = { ok: "OK", warn: "Warning", bad: "Problem" };
// Sets an element's text only when it changed, and flashes it once (never on the first fill), so a refresh with the same numbers is silent.
function hvSet(el, text) {
  if (el.textContent === text) return;
  const first = !el.dataset.i; el.dataset.i = 1; el.textContent = text;
  if (!first) { el.classList.remove("chg"); void el.offsetWidth; el.classList.add("chg"); }
}
// A meter that is built once and then only moves (the bar slides, the text changes in place).
function hvBar(label, icon) {
  const fill = h("i"), val = h("span", { class: "mute" });
  return { el: h("div", { class: "meter" }, h("div", {}, h("span", { class: "lbl" }, ic(icon), label), val), h("div", { class: "bar" }, fill)),
    set(pct, text) { fill.className = pct > 90 ? "bad" : pct > 75 ? "warn" : ""; fill.style.width = Math.max(0, Math.min(100, pct)) + "%"; hvSet(val, text); } };
}
// One tile per hypervisor host, keyed by name, updated in place.
function hvHostTile(name) {
  const pill = h("span", { class: "pill" }), detail = h("div", { class: "mute" }), cpu = hvBar("CPU", "cpu"), mem = hvBar("RAM", "memory");
  const el = h("div", { class: "bay hosttile" }, h("div", {}, ic("server", 18), h("b", { class: "nwname" }, name), pill), detail, cpu.el, mem.el);
  return { el, set(x) {
    el.className = "bay hosttile " + x.health; pill.className = "pill " + x.health; hvSet(pill, x.health === "ok" ? "healthy" : x.health === "warn" ? "check" : "failing");
    hvSet(detail, x.detail || "no problems reported");
    cpu.set(x.cpuPct, hvPct(x.cpuPct)); mem.set(x.memTotalMB ? x.memUsedMB * 100 / x.memTotalMB : 0, x.memTotalMB ? `${hvGB(x.memUsedMB)} of ${hvGB(x.memTotalMB)}` : "-");
  } };
}

async function showHypervisors() {
  setNav("hypervisors"); clearInterval(timer);
  const list = h("div"), err = h("div", { class: "err" }), cards = [];
  async function load() {
    let cs; try { cs = await api("api/hypervisors"); } catch (e) { list.replaceChildren(errBox(e)); return; }
    cards.length = 0; cards.push(...cs.map(card));
    list.replaceChildren(...(cs.length ? [h("p", { class: "mute" }, "Asking your hosts…")] : [h("p", { class: "mute" }, "No connections yet. Add one below.")]));
    // The order is set once, here: needs-attention first, then by name. Refreshes update cards in place and never move them.
    await Promise.race([Promise.all(cards.map(x => x.first)), new Promise(r => setTimeout(r, 10000))]);
    if (list.isConnected && cards.length) list.replaceChildren(...[...cards].sort((a, b) => HV_RANK[b.level()] - HV_RANK[a.level()] || a.name.localeCompare(b.name)).map(x => x.el));
  }
  function card(c) {
    const K = "hv" + c.id, cols = ["VM", "Power", "CPU", "RAM", "Host"], get = [v => v.name.toLowerCase(), v => v.power, v => v.power === "on" ? v.cpuPct || 0 : -1, v => v.memUsedMB || 0, v => v.host || ""];
    let last = null, ts = 0, level = "ok", sig = "", alertSig = "", busy = false;
    const tiles = new Map(), rows = new Map();
    const dot = h("i", { class: "hdot ok" }), pill = h("span", { class: "pill" }), ageEl = h("span", { class: "mute hago" }), alerts = h("div"),
      sum = h("div", { class: "stiles" }), hostBox = h("div", { class: "bays nwwide" }), vmBox = h("div"), msg = h("div", { class: "mute" }, "Asking…"), panel = h("div");
    const tile = (label, icon) => { const v = h("b"), s = h("div", { class: "mute" }); return { el: h("div", { class: "stt" }, h("div", { class: "mute" }, ic(icon), label), v, s), v, s }; };
    const tHosts = tile("Hosts", "server"), tVms = tile("VMs", "vm"), tCpu = tile("CPU", "cpu");
    sum.append(tHosts.el, tVms.el, tCpu.el); sum.style.display = "none";
    const status = (lvl, text) => { level = lvl; dot.className = "hdot " + lvl; pill.className = "pill " + lvl; hvSet(pill, text); };
    const tick = () => { if (ts) ageEl.textContent = "updated " + ago(ts) + " ago"; };

    function paint() { // draws the VM table; rebuilds rows only when the list, order or a power state changed, otherwise updates cells
      const r = last, vms = sortRows(K, [...r.vms].sort((a, b) => a.name.localeCompare(b.name)), get), s = sortSt[K], nsig = JSON.stringify([vms.map(v => v.name + v.power), s, c.ops]);
      if (nsig !== sig) {
        sig = nsig; rows.clear();
        const body = vms.map(v => {
          const d = h("i", { class: "vdot " + (v.power === "on" ? "ok" : "off") }), pw = h("span", { class: "pill" }), cpu = h("td", { "data-l": "CPU" }), ram = h("td", { "data-l": "RAM" });
          const tr = h("tr", {}, h("td", { class: "vmname" }, d, h("span", { class: "nwname" }, v.name), ...(c.type === "esxi" ? [vmBtnRow(c.ops ? { power: v.power, vm: v.name } : null, c.ops ? () => vmPanelFor(c, v.name, panel, refresh) : opsLogin)] : [])),
            h("td", { "data-l": "Power" }, pw), cpu, ram, h("td", { class: "mute", "data-l": "Host" }, v.host || ""));
          rows.set(v.name, { pw, cpu, ram }); return tr;
        });
        vmBox.replaceChildren(h("div", { class: "card" }, h("h2", { class: "lbl" }, ic("vm"), `Virtual machines`), sortBar(K, cols, paint),
          h("div", { class: "scroll" }, h("table", { class: "vmtbl" }, h("tr", {}, ...cols.map((t, i) => sortTh(K, t, i, paint))), ...body)),
          vms.length ? null : h("p", { class: "mute" }, "No VMs found (or this login cannot see any).")));
      }
      for (const v of r.vms) { const x = rows.get(v.name); if (!x) continue;
        x.pw.className = "pill " + (v.power === "on" ? "ok" : ""); hvSet(x.pw, v.power);
        hvSet(x.cpu, v.power === "on" ? `${hvPct(v.cpuPct)} of ${v.cpus}` : `${v.cpus} vCPU`); hvSet(x.ram, v.power === "on" && v.memUsedMB ? `${hvGB(v.memUsedMB)} of ${hvGB(v.memTotalMB)}` : hvGB(v.memTotalMB)); }
    }
    function apply(r) {
      last = r; ts = Date.now() / 1000; sum.style.display = ""; el.classList.remove("stale");
      const names = new Set(r.hosts.map(x => x.name)), issues = [];
      for (const [n, t] of tiles) if (!names.has(n)) { t.el.remove(); tiles.delete(n); }
      for (const x of r.hosts) { let t = tiles.get(x.name); if (!t) { t = hvHostTile(x.name); tiles.set(x.name, t); } t.set(x); if (!t.el.parentNode) hostBox.append(t.el); if (x.health !== "ok") issues.push([x.health, `${x.name}: ${x.detail || x.health}`]); }
      const lvl = issues.some(i => i[0] === "bad") ? "bad" : issues.length ? "warn" : "ok", on = r.vms.filter(v => v.power === "on").length;
      status(lvl, HV_WORD[lvl]);
      hvSet(tHosts.v, String(r.hosts.length)); hvSet(tHosts.s, r.hosts.every(x => x.health === "ok") ? "all healthy" : r.hosts.filter(x => x.health !== "ok").length + " need a look");
      hvSet(tVms.v, c.type === "snmp" && !r.vms.length ? "-" : `${on} of ${r.vms.length}`); hvSet(tVms.s, c.type === "snmp" && !r.vms.length ? "no VMs on this kind of host" : "running");
      const cpus = r.hosts.filter(x => x.cpuPct >= 0); hvSet(tCpu.v, cpus.length ? hvPct(cpus.reduce((t, x) => t + x.cpuPct, 0) / cpus.length) : "-"); hvSet(tCpu.s, cpus.length > 1 ? "average of hosts" : "");
      const asig = JSON.stringify(issues);
      if (asig !== alertSig) { alertSig = asig; alerts.replaceChildren(...(issues.length ? [h("div", { class: "card", style: "margin-bottom:12px;border-color:var(--" + lvl + ")" }, h("h2", { class: "lbl" }, ic("warning"), "Needs a look"), ...issues.map(i => h("div", {}, h("span", { class: "pill " + i[0] }, i[0]), " " + i[1])))] : [])); }
      msg.hidden = true; tick();
      if (c.type === "snmp" && !r.vms.length) vmBox.replaceChildren(); else paint();
    }
    // Quiet refreshes (every 30 s) keep what is on screen; only the first ask shows "Asking…".
    async function refresh() {
      if (busy) return; busy = true;
      try { apply(await api(`api/hypervisors/${c.id}/vms`)); }
      catch (e) { status("bad", "Unreachable"); if (last) { el.classList.add("stale"); hvSet(ageEl, "last answer " + ago(ts) + " ago: " + e.message); } else { msg.hidden = false; msg.className = "err"; msg.textContent = e.message; } }
      finally { busy = false; }
    }
    async function opsLogin() {
      if (c.ops) { if (confirm(`Remove the VM actions login? Tether becomes read-only for "${c.name}".`)) { await api(`api/hypervisors/${c.id}/ops-login`, { clear: true }); load(); } return; }
      // Enable: reuse this connection's own login (no retyping); Cancel offers a separate login.
      try {
        if (confirm(`Enable VM actions on "${c.name}" using this connection's own login (${c.host})? Cancel to enter a different login.`)) { await api(`api/hypervisors/${c.id}/ops-login`, { reuse: true }); load(); return; }
        const u = prompt("VM actions login (the tether-ops user, see docs/hypervisors.md). Username:", "tether-ops"); if (!u) return;
        const pw = prompt("Password for " + u + " (saved encrypted, never shown again):"); if (!pw) return;
        await api(`api/hypervisors/${c.id}/ops-login`, { username: u, secret: pw }); load();
      } catch (e) { alert(e.message); }
    }
    const menu = h("details", { class: "hmenu" }, h("summary", { class: "hmore", title: "More", "aria-label": "More actions" }, "⋯"), h("div", { class: "hpop", onclick: () => { menu.open = false; } },
      ...(c.type === "esxi" ? [h("button", { onclick: opsLogin }, c.ops ? "VM actions: ON (turn off)" : "VM actions: OFF (turn on)")] : []),
      h("button", { class: "danger", onclick: async () => { if (confirm(`Remove "${c.name}"? Its saved login is deleted too. Nothing on the hypervisor changes.`)) { await api(`api/hypervisors/${c.id}/delete`, {}); load(); } } }, "Remove")));
    const ico = h("span", { class: "hico" }, ic(HV_ICON[c.type] || "server", 28), dot);
    const el = h("div", { class: "hostcard" }, alerts, h("div", { class: "card", style: "margin-bottom:12px" }, h("div", { class: "hhead" },
      h("div", { class: "hid" }, ico, h("div", { style: "min-width:0" }, h("h2", { class: "lbl", style: "margin:0" }, c.name, " ", pill), h("div", { class: "mute nwname" }, HV_TYPES[c.type].label + " · " + c.host))),
      h("div", { class: "hbtns" }, ageEl, h("button", { class: "hrefresh", title: "Ask this host again now", onclick: refresh }, ic("restart", 16), " Refresh"), menu)), sum, msg, hostBox), vmBox, panel);
    const first = refresh();
    return { el, first, name: c.name, level: () => level, refresh, tick };
  }
  // One page timer: ages tick every second, every host is asked quietly again every 30 s. Leaving the page clears it (setNav).
  let n = 0; timer = setInterval(() => { n++; for (const x of cards) { x.tick(); if (n % 30 === 0) x.refresh(); } }, 1000);
  const type = h("select", {}, ...Object.entries(HV_TYPES).map(([k, t]) => h("option", { value: k }, t.label)));
  const name = h("input", { placeholder: "A name you will recognise", maxlength: "60" }), host = h("input", {}), user = h("input", { autocomplete: "off" }),
    secret = h("input", { type: "password", autocomplete: "new-password" }), insecure = h("input", { type: "checkbox" }), hint = h("p", { class: "mute" });
  const sync = () => { const t = HV_TYPES[type.value]; host.placeholder = t.host; user.placeholder = t.user; secret.placeholder = t.secret; hint.textContent = t.role + " Tether only reads: it cannot start, stop or change anything."; };
  type.onchange = sync; sync();
  const form = h("form", { class: "card" }, h("strong", {}, "Add a connection"),
    h("p", { class: "mute" }, "The login is saved encrypted on the server and never shown again. Setup steps for each platform are in docs/hypervisors.md."),
    h("label", {}, "Type"), type, hint, h("label", {}, "Name"), name, h("label", {}, "Address"), host, h("label", {}, "Username"), user, h("label", {}, "Secret"), secret,
    h("label", {}, insecure, " Accept a self-signed certificate (typical for a home lab)"), err, h("button", { class: "primary", type: "submit" }, "Save"));
  form.onsubmit = async ev => {
    ev.preventDefault(); err.textContent = "";
    try { await api("api/hypervisors", { name: name.value, type: type.value, host: host.value, username: user.value, secret: secret.value, insecure: insecure.checked }); name.value = host.value = user.value = secret.value = ""; load(); }
    catch (e) { err.textContent = e.message; }
  };
  app.replaceChildren(h("div", { class: "bar-row" }, h("strong", {}, NAV.hosts)), list, form);
  load();
}

// VM action buttons: icon-only, styled like Tether's other buttons, inline SVG. Used on the Machines cards and the machine page.
// Every button opens the same confirmed panel (vmPanelFor); the panel asks for the VM's name before anything runs.
const SB_ICONS = {
  power: '<path d="M12 3v8"/><path d="M6.3 6.8a8 8 0 1 0 11.4 0"/>', restart: '<path d="M20 12a8 8 0 1 1-2.6-5.9"/><path d="M20 4v5h-5"/>',
  cpu: '<rect x="6" y="6" width="12" height="12" rx="1"/><rect x="9.5" y="9.5" width="5" height="5"/><path d="M9 2v4M15 2v4M9 18v4M15 18v4M2 9h4M2 15h4M18 9h4M18 15h4"/>',
  memory: '<rect x="3" y="7" width="18" height="9" rx="1"/><path d="M7 16v3M11 16v3M15 16v3M7 7V4M12 7V4M17 7V4"/>', drive: '<ellipse cx="12" cy="6" rx="8" ry="3"/><path d="M4 6v12c0 1.7 3.6 3 8 3s8-1.3 8-3V6"/><path d="M4 12c0 1.7 3.6 3 8 3s8-1.3 8-3"/>' };
// One row of icon buttons. ref null = VM actions are off for this hypervisor: every button then runs open (enable the login).
function vmBtnRow(ref, open) {
  const on = ref?.power === "on", off = !ref, name = ref?.vm || "this VM";
  const btn = (icon, text, tip, dis) => {
    const b = h("button", { class: "sbtn", title: text + ": " + (off ? "VM actions are OFF. Click to turn them on" : dis ? tip + " (not available: " + name + " is " + ref.power + ")" : tip), "aria-label": text + ": " + tip, onclick: open }, h("span", { class: "sbico" }));
    b.firstChild.innerHTML = `<svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${SB_ICONS[icon]}</svg>`;
    b.disabled = !off && !!dis; return b;
  };
  return h("span", { class: "sbrow", style: "display:inline-flex", onclick: e => e.stopPropagation() },
    btn("power", on ? "Power off" : "Power on", on ? "Shut down this VM (asks you to type its name first)" : "Start this VM (asks you to type its name first)"),
    btn("restart", "Restart", "Restart the guest, or hard reset if it does not answer", !on),
    btn("cpu", "Change CPUs", "Change how many CPUs this VM has"),
    btn("memory", "Add memory", "Change how much RAM this VM has"), btn("drive", "Add or grow disk", "Grow a disk or add a new one (larger only)"));
}
function vmButtons(ref, panel, refresh) {
  if (ref.type === "proxmox") return h("div", { class: "mute sbstat", onclick: e => e.stopPropagation() }, `Proxmox VM · ${ref.power}`); // read-only: no Proxmox VM actions yet
  if (!ref.ops) return h("div", { class: "mute sbstat", onclick: e => e.stopPropagation() }, "Enable VM actions on the Hypervisor"); // VM matches, actions are off
  return h("div", { onclick: e => e.stopPropagation() }, vmBtnRow(ref, () => vmPanelFor({ id: ref.hv }, ref.vm, panel, refresh)), panel);
}
