"use strict";
// Hypervisors page: Proxmox, ESXi/vCenter and Hyper-V, read-only. A connection is a type, an address and a login
// (saved encrypted on the server, never shown again). Each shows host health and its VMs, asked live.

const HV_TYPES = {
  proxmox: { label: "Proxmox VE", host: "pve.example.org (port 8006 is assumed)", user: "API token id, e.g. tether@pve!ro", secret: "API token secret", role: "Create an API token for a user with the PVEAuditor role." },
  esxi: { label: "VMware ESXi / vCenter", host: "esx.example.org", user: "Read-only account, e.g. readonly-user", secret: "Password", role: "Use an account with the built-in Read-only role." },
  kvm: { label: "KVM (libvirt)", host: "kvm.example.org (SSH, port 22 unless you add :port)", user: "SSH user allowed to run virsh (libvirt group or root)", secret: "SSH password or private key", role: "An SSH login that can run virsh -c qemu:///system. The host key is pinned on the first connection." },
  hyperv: { label: "Microsoft Hyper-V", host: "hv.example.org (WinRM over HTTPS, port 5986 is assumed)", user: "Windows account, e.g. HV\\readonly-user", secret: "Password", role: "Windows account in the local Hyper-V Administrators group; WinRM over HTTPS must be on." },
  snmp: { label: "SNMP (NAS, UPS, switch, server)", host: "192.0.2.20 (UDP port 161 is assumed)", user: "Empty for SNMPv2c; SNMPv3 user name", secret: "SNMPv2c community, or SNMPv3 keys as JSON", role: "Shows the device as a host: CPU, memory, UPS battery and port counts, no VMs. Empty username = SNMPv2c with the community as the secret. With a username = SNMPv3 and the secret is JSON such as {\"auth\":\"SHA256\",\"authPass\":\"...\",\"priv\":\"AES\",\"privPass\":\"...\"}." },
};
const hvOpsType = c => c.type === "esxi" || c.type === "proxmox" || c.type === "hyperv" || c.type === "kvm"; // platforms that can have a VM actions login
const hvPill = hl => h("span", { class: "pill " + (hl === "ok" ? "ok" : hl === "bad" ? "bad" : ""), style: hl === "warn" ? "background:#b45309;color:#fff" : "" }, hl);
const hvGB = mb => mb >= 1024 ? (mb / 1024).toFixed(1) + " GB" : mb + " MB";
const hvPct = p => p < 0 ? "-" : Math.round(p) + "%";

// VM actions panel for one VM of an ESXi connection c (with a saved tether-ops login), shown in the element panel.
// Every button needs the VM's name typed first. Used by the Hypervisors page and the Machines cards.
// only = one of power/restart/cpu/memory/disk shows just that action; empty shows everything (snapshots included).
async function vmPanelFor(c, vm, panel, refresh, only) {
  const msg = h("div", { class: "mute" }), confirm = h("input", { placeholder: "type " + vm + " to confirm", autocomplete: "off" });
  let d;
  try { d = await api(`api/hypervisors/${c.id}/vm-info`, { vm }); } catch (e) { panel.replaceChildren(h("div", { class: "card err" }, e.message)); return; }
  const i = d.info;
  const go = (action, extra, ask) => async () => {
    if (confirm.value !== vm) { msg.className = "err"; msg.textContent = "Type the VM's name in the box first."; return; }
    if (ask && !window.confirm(ask)) return;
    msg.className = "mute"; msg.textContent = "Working... (a memory change can take a few minutes)";
    try { const x = await api(`api/hypervisors/${c.id}/vm-action`, { vm, action, confirm: confirm.value, ...extra }); msg.textContent = x.result; setTimeout(() => { refresh(); vmPanelFor(c, vm, panel, refresh, only); }, 1500); }
    catch (e) { msg.className = "err"; msg.textContent = e.message; }
  };
  const add = h("input", { type: "number", min: "1", max: "4096", value: "20", style: "width:6em" });
  const cpu = h("input", { type: "number", value: i.cpus || 1, min: "1", max: "128", style: "width:5em" }),
    mem = h("input", { type: "number", value: i.memMB, min: "512", step: "4", style: "width:7em" }), snap = h("input", { placeholder: "snapshot name", maxlength: "80" }), sdesc = h("input", { placeholder: "description (optional)", maxlength: "200" }), smem = h("input", { type: "checkbox" }), squi = h("input", { type: "checkbox" }),
    disk = h("select", {}, ...i.disks.map((k, n) => h("option", { value: n }, `${k.label} (${k.gb} GB)`))), gb = h("input", { type: "number", min: "1", value: (i.disks[0]?.gb || 0) + 10, style: "width:6em" });
  const nm = h("input", { value: vm, maxlength: "80" }), nt = h("textarea", { rows: "3", style: "width:100%;max-width:30em", maxlength: "2000" }, i.notes || ""), cps = h("input", { type: "number", min: "1", value: i.coresPerSocket || 1, style: "width:5em" }),
    hm = h("input", { type: "checkbox", checked: !!i.hotAdd }), hc = h("input", { type: "checkbox", checked: !!i.hotAddCPU }), dsel = h("select", {}, ...i.disks.map((k, n) => h("option", { value: n }, `${k.label} (${k.gb} GB)`)));
  const isoSel = h("select", { style: "max-width:22em" }), show = k => !only || only === k, on = i.power === "on", has = k => (i.caps || []).includes(k), shot = h("div", {});
  panel.replaceChildren(h("div", { class: "card", style: "margin-top:8px" },
    h("div", { class: "bar-row" }, h("strong", {}, vm + " (" + i.power + ", " + hvGB(i.memMB) + ", " + (i.cpus || "?") + " vCPU)"),
      h("span", {}, only ? h("button", { onclick: () => vmPanelFor(c, vm, panel, refresh) }, "All actions") : null, h("button", { onclick: () => panel.replaceChildren() }, "Close"))),
    d.gated ? h("p", { class: "mute" }, "Player-gated VM (TETHER_PLAYER_GATE): restart, shut down, memory and disk are refused while players are connected; a safety snapshot is taken first (not for disk).") : null,
    h("div", { class: "row", style: "gap:6px;flex-wrap:wrap;margin:6px 0" }, confirm,
      show("restart") && has("restart") ? h("button", { onclick: go("restart", {}, `Restart ${vm}?`) }, "Restart") : null,
      show("power") && (!only || !on) ? h("button", { onclick: go("poweron", {}) }, "Power on") : null,
      show("power") && (!only || on) ? h("button", { onclick: go("shutdown", {}, `Shut down ${vm}?`) }, "Shut down") : null,
      show("power") && on && has("suspend") ? h("button", { title: "Saves the memory to disk and stops the VM; Power on resumes it", onclick: go("suspend", {}, `Suspend ${vm}? Its memory is saved to disk and it stops; Power on resumes it where it was.`) }, "Suspend") : null,
      show("power") && on && has("reset") ? h("button", { title: "For a frozen guest: resets it like the reset button on the box", onclick: go("reset", {}, `HARD RESET ${vm}? The guest is not told: unsaved data and open files can be lost. Use it only when Restart does not work.`) }, "Hard reset") : null,
      show("power") && on && has("poweroff") ? h("button", { class: "danger", title: "For a frozen guest: cuts the power, like pulling the plug", onclick: go("poweroff", {}, `POWER OFF ${vm} NOW? The guest is not shut down: unsaved data and open files can be lost, and the disk may need a check. Use it only when Shut down does not work.`) }, "Power off now") : null),
    show("power") && (has("link") || has("screen")) ? h("div", { class: "row", style: "gap:6px;flex-wrap:wrap;margin:6px 0" }, "Console: ",
      has("screen") && on ? h("button", { onclick: () => showScreen(c, vm, shot) }, "Show screen") : null,
      has("link") ? h("a", { href: i.link, target: "_blank", rel: "noopener" }, "Open in the host's own page") : null,
      shot) : null,
    show("cpu") ? h("div", { class: "row", style: "gap:6px;flex-wrap:wrap;margin:6px 0" }, "CPUs: ", cpu,
      h("button", { onclick: go("cpu", { cpus: +cpu.value }, `CPUs: ${i.cpus} -> ${+cpu.value}.` + (+cpu.value < i.cpus ? " WARNING: this LOWERS the CPU count." : "") + (i.power === "on" ? ` ${vm} will be shut down (guest shut down), changed and powered on again.` : "") + " Go?") }, "Change CPUs")) : null,
    show("memory") ? h("div", { class: "row", style: "gap:6px;flex-wrap:wrap;margin:6px 0" }, "Memory (MB): ", mem,
      h("button", { onclick: () => { mem.value = i.memMB + 1024; } }, "+1 GB"), h("button", { onclick: () => { mem.value = i.memMB + 4096; } }, "+4 GB"),
      h("button", { onclick: go("memory", { mb: +mem.value }, `Memory: ${hvGB(i.memMB)} -> ${hvGB(+mem.value)}.` + (+mem.value < i.memMB ? " WARNING: this LOWERS memory." : "") +
        (i.power === "on" && (!i.hotAdd || +mem.value < i.memMB) ? ` ${vm} will be shut down (guest shut down), changed and powered on again.` : "") + " Go?") }, "Change memory"),
      i.power === "on" && !i.hotAdd ? h("span", { class: "mute" }, "Hot-add is off for this VM: a change needs a shut down and power on (done for you after the confirm).") : null) : null,
    show("disk") && i.disks.length ? h("div", { class: "row", style: "gap:6px;flex-wrap:wrap;margin:6px 0" }, "Grow disk to (GB): ", disk, gb,
      h("button", { onclick: go("disk-grow", { disk: +disk.value, gb: +gb.value }, `Disk ${disk.selectedOptions[0].text}: ${i.disks[+disk.value].gb} GB -> ${gb.value} GB. It cannot be shrunk again. Go?`) }, "Grow disk"),
      h("span", { class: "mute" }, "Larger only. The partition inside the guest OS still has to be extended.")) : null,
    show("disk") && has("disk-add") ? h("div", { class: "row", style: "gap:6px;flex-wrap:wrap;margin:6px 0" }, "Add a new disk (GB): ", add,
      h("button", { onclick: go("disk-add", { gb: +add.value }, `Add a new ${add.value} GB virtual disk to ${vm}. Disks now: ${i.disks.map(k => k.gb + " GB").join(", ") || "none"}. Go?`) }, "Add disk"),
      h("span", { class: "mute" }, "The guest still has to initialise and format the new disk.")) : null,
    show("net") && has("net") ? h("div", { style: "margin:6px 0" }, i.nets.length ? null : h("span", { class: "mute" }, "No network cards."), ...i.nets.map((n, k) => {
      const sel = h("select", {}, ...(i.networks.includes(n.network) ? [] : [h("option", { value: "" }, n.network || "(none)")]), ...i.networks.map(x => h("option", { value: x, selected: x === n.network }, x)));
      return h("div", { class: "row", style: "gap:6px;flex-wrap:wrap;margin:4px 0" }, `Network card ${k + 1}: `, sel, h("span", { class: "mute" }, n.mac + (n.connected ? "" : " (not connected)")),
        h("button", { onclick: () => sel.value ? go("net-set", { disk: k, net: sel.value }, `Move network card ${k + 1} of ${vm} from ${n.network || "(none)"} to ${sel.value}? ${vm} loses its network until the new port group works for it.`)() : null }, "Move"),
        h("button", { onclick: go("net-connect", { disk: k, flag: !n.connected }, n.connected ? `Disconnect network card ${k + 1} of ${vm}? It loses that network at once.` : null) }, n.connected ? "Disconnect" : "Connect"));
    }), i.nets.length ? h("span", { class: "mute" }, "A VM cloned from a template keeps the template's network: if it has none, move its card here.") : null,
      has("net-add") ? (() => { const sel = h("select", {}, ...i.networks.map(x => h("option", { value: x }, x))); return h("div", { class: "row", style: "gap:6px;flex-wrap:wrap;margin:4px 0" }, "Add a network card on: ", sel, h("button", { onclick: () => sel.value ? go("net-add", { net: sel.value }, `Add a new network card to ${vm} on ${sel.value}?`)() : null }, "Add card")); })() : null) : null,
    only || !has("iso") ? null : h("div", { class: "row", style: "gap:6px;flex-wrap:wrap;margin:6px 0" }, "CD drive: ", h("span", { class: i.cd ? "" : "mute" }, i.hasCD ? (i.cd || "empty") : "none yet"), isoSel,
      h("button", { onclick: async () => { try { const x = await api(`api/hypervisors/${c.id}/view`, { kind: "isos" }); isoSel.replaceChildren(...x.files.map(f => h("option", { value: f.path }, `${f.path} (${f.mb} MB)`))); if (!x.files.length) isoSel.append(h("option", { value: "" }, "no ISO files found")); } catch (e) { msg.className = "err"; msg.textContent = e.message; } } }, "Find ISOs"),
      h("button", { onclick: () => isoSel.value ? go("iso-attach", { arg: isoSel.value }, `Put ${isoSel.value} in the CD drive of ${vm}?`)() : null }, "Insert"),
      i.cd ? h("button", { onclick: go("iso-detach", {}, `Empty the CD drive of ${vm}?`) }, "Eject") : null),
    only || !has("template") || on ? null : h("div", { class: "row", style: "gap:6px;flex-wrap:wrap;margin:6px 0" },
      h("button", { onclick: go("to-template", {}, `Turn ${vm} into a template? It can no longer be powered on until you turn it back into a VM; it stays here as a source for New VM from template.`) }, "Turn into a template")),
    only || !has("edit") ? null : h("details", { style: "margin:6px 0" }, h("summary", {}, "Edit this VM (name, notes, CPU layout, disks, remove)"),
      h("div", { class: "row", style: "gap:6px;flex-wrap:wrap;margin:6px 0" }, "Name: ", nm, h("button", { onclick: go("rename", { arg: nm.value }, `Rename ${vm} to ${nm.value}?`) }, "Rename")),
      h("div", { style: "margin:6px 0" }, h("div", {}, "Notes:"), nt, h("div", {}, h("button", { onclick: go("notes", { arg: nt.value }) }, "Save notes"))),
      h("div", { class: "row", style: "gap:6px;flex-wrap:wrap;margin:6px 0" }, "Cores per socket: ", cps, h("button", { disabled: on, onclick: go("cores-per-socket", { num: +cps.value }, `${i.cpus} CPUs as ${cps.value} cores per socket?`) }, "Set"),
        h("label", {}, hm, " hot-add memory"), h("label", {}, hc, " hot-add CPU"), h("button", { disabled: on, onclick: go("hotadd", { flag: hm.checked, flag2: hc.checked }) }, "Set hot-add"), on ? h("span", { class: "mute" }, "These need the VM powered off.") : null),
      i.disks.length > 1 && !on ? h("div", { class: "row", style: "gap:6px;flex-wrap:wrap;margin:6px 0" }, "Detach disk: ", dsel, h("button", { class: "danger", onclick: go("disk-remove", { disk: +dsel.value }, `Detach ${dsel.selectedOptions[0].text} from ${vm}? The file stays on the datastore.`) }, "Detach disk")) : null,
      on ? null : h("div", { class: "row", style: "gap:6px;flex-wrap:wrap;margin:6px 0" },
        h("button", { class: "danger", onclick: go("unregister", {}, `Remove ${vm} from the host's list? Its files stay on the datastore.`) }, "Remove from host (keep files)"),
        h("button", { class: "danger", onclick: go("vm-delete", {}, `DELETE ${vm} AND ITS FILES? This cannot be undone.`) }, "Delete VM and files"))),
    only || !has("snap") ? null : h("div", { style: "margin:6px 0" }, h("div", { class: "row", style: "gap:6px;flex-wrap:wrap" }, "Snapshots: ", snap, h("button", { onclick: go("snap-create", { name: snap.value, arg: sdesc.value, flag: smem.checked, flag2: squi.checked }) }, "Create"),
      i.snaps.length ? null : h("span", { class: "mute" }, "none")),
      has("suspend") ? h("div", { class: "row", style: "gap:10px;flex-wrap:wrap;margin:4px 0" }, sdesc, h("label", {}, smem, " with memory"), h("label", {}, squi, " quiesce disk (needs VMware Tools)"), on ? null : h("span", { class: "mute" }, "memory and quiesce need the VM running")) : null,
      i.snaps.length > 1 && has("suspend") ? h("div", { style: "margin:4px 0" }, h("button", { class: "danger", onclick: go("snap-delete-all", {}, `Delete ALL ${i.snaps.length} snapshots of ${vm}? You cannot revert to them afterwards.`) }, "Delete all snapshots")) : null,
      i.snaps.length ? h("table", { class: "vmtbl" }, h("tr", {}, ...["Snapshot", "Taken", "Size", ""].map(t => h("th", {}, t))), ...i.snaps.map(n => {
        const days = (Date.now() / 1000 - n.created) / 86400;
        return h("tr", {}, h("td", {}, n.name, n.desc ? h("div", { class: "mute" }, n.desc) : null),
          h("td", { style: days > 7 ? "color:var(--warn,#b45309)" : "", title: new Date(n.created * 1000).toLocaleString() }, days < 1 ? "today" : Math.floor(days) + " d ago", days > 7 ? " (old)" : ""),
          h("td", {}, n.sizeMB ? hvGB(n.sizeMB) : "?"),
          h("td", {}, h("button", { onclick: go("snap-revert", { name: n.name }, `REVERT ${vm} to snapshot "${n.name}" (taken ${new Date(n.created * 1000).toLocaleString()})? Everything changed since then is lost.` + (i.power === "on" ? " A running VM without a memory snapshot is powered off by the revert." : "")) }, "Revert"), " ",
            h("button", { class: "link", onclick: go("snap-delete", { name: n.name }, `Delete snapshot ${n.name}?`) }, "delete")));
      })) : null),
    msg));
}

// Console picture: fetched with the page's own headers (it is a POST), shown as one still image. ESXi host only, LAN only.
// Read-only host picture from the connection's read login: draws kind's answer with fill(data) into a card in the host panel.
async function hvViewFor(c, kind, title, panel, fill, arg) {
  panel.replaceChildren(h("div", { class: "card", style: "margin-top:8px" }, h("div", { class: "bar-row" }, h("strong", {}, title), h("button", { onclick: () => panel.replaceChildren() }, "Close")), h("p", { class: "mute" }, "Asking the host...")));
  try {
    const d = await api(`api/hypervisors/${c.id}/view`, { kind, arg: arg || "" });
    panel.replaceChildren(h("div", { class: "card", style: "margin-top:8px" }, h("div", { class: "bar-row" }, h("strong", {}, title), h("span", {}, h("button", { onclick: () => hvViewFor(c, kind, title, panel, fill, arg) }, "Refresh"), h("button", { onclick: () => panel.replaceChildren() }, "Close"))), fill(d)));
  } catch (e) { panel.replaceChildren(h("div", { class: "card err" }, e.message, " ", h("button", { onclick: () => panel.replaceChildren() }, "Close"))); }
}
const hvTable = (heads, rows) => h("div", { class: "scroll" }, h("table", { class: "vmtbl" }, h("tr", {}, ...heads.map(t => h("th", {}, t))), ...rows.map(r => h("tr", {}, ...r.map(x => h("td", {}, x == null ? "" : x))))));

// Read-only networking picture: per host, its vSwitches, port groups with VLAN, physical NICs with link state, VMkernel adapters. Nothing here edits the host's network.
const hvNetworkFill = d => h("div", {}, ...d.map(x => h("div", {}, h("h3", {}, x.host),
  h("div", { class: "mute" }, "Virtual switches"), hvTable(["Switch", "MTU", "Uplinks"], x.switches.map(v => [v.name, v.mtu, v.uplinks.join(", ") || "none (internal only)"])),
  h("div", { class: "mute" }, "Port groups"), hvTable(["Port group", "Switch", "VLAN", "Connected"], x.groups.map(g => [g.name, g.switch, g.vlan ? g.vlan : "none", g.ports])),
  h("div", { class: "mute" }, "Physical network cards"), hvTable(["Card", "MAC", "Link"], x.nics.map(n => [n.device, n.mac, h("span", { class: n.mbit ? "" : "err" }, n.mbit ? n.mbit + " Mbit" : "DOWN")])),
  x.vmk.length ? [h("div", { class: "mute" }, "VMkernel adapters (host's own addresses)"), hvTable(["Adapter", "Port group", "Address"], x.vmk.map(v => [v.device, v.group, v.ip]))] : null)),
  h("p", { class: "mute" }, "Read only: Tether never changes a vSwitch or port group."));

// Health: hosts (version, uptime, maintenance, alarms), datastores (free space, overcommit), VMs that need a look, recent warnings and errors.
const hvHealthFill = d => {
  const bad = d.vms.length || d.datastores.some(x => !x.accessible || x.freeGB * 10 < x.capGB) || d.hosts.some(x => x.status === "red" || x.status === "yellow");
  return h("div", {}, h("p", { class: bad ? "err" : "mute" }, bad ? "Something needs a look: see the lines in red." : "Nothing needs a look."),
    h("div", { class: "mute" }, "Hosts"), hvTable(["Host", "Version", "Up (days)", "Status", "Alarms"], d.hosts.map(x => [x.name + (x.maintenance ? " (maintenance mode)" : ""), x.version, x.uptimeDays, h("span", { class: x.status === "green" ? "" : "err" }, x.status), x.alarms || ""])),
    h("div", { class: "mute" }, "Datastores"), hvTable(["Datastore", "Free", "Size", "Promised"], d.datastores.map(x => [x.name, h("span", { class: !x.accessible || x.freeGB * 10 < x.capGB ? "err" : "" }, x.accessible ? x.freeGB + " GB" : "NOT ACCESSIBLE"), x.capGB + " GB", x.provGB > x.capGB ? h("span", { class: "err" }, x.provGB + " GB (overcommitted)") : x.provGB + " GB"])),
    d.vms.length ? [h("div", { class: "mute" }, "VMs that need a look"), hvTable(["VM", "Problem"], d.vms.map(x => [x.name, x.problems.join("; ")]))] : null,
    d.events.length ? [h("div", { class: "mute" }, "Recent warnings and errors (including changes made in the host's own page)"), hvTable(["When", "", "What"], d.events.slice(0, 30).map(e => [new Date(e.time * 1000).toLocaleString(), e.kind, e.text]))] : null);
};

// Proxmox pictures (read only): node status with cluster quorum, network interfaces, last tasks.
const hvPveStatusFill = d => {
  const q = (d.cluster || []).find(x => x.type === "cluster"), lost = q && !q.quorate;
  return h("div", {}, q ? h("p", { class: lost ? "err" : "mute" }, "Cluster " + q.name + ": " + (lost ? "NO QUORUM (changes are blocked until enough nodes are back)" : "quorum OK") + ", " + q.nodes + " node(s)") : h("p", { class: "mute" }, "Single node (no cluster)."),
    hvTable(["Node", "Up (days)", "Version", "Load", "Swap used"], d.nodes.map(n => { const s = n.status || {}; return [n.node, s.uptime ? Math.floor(s.uptime / 86400) : "", s.pveversion || "", (s.loadavg || []).join(" "), s.swap ? hvGB((s.swap.used || 0) / 1048576) + " of " + hvGB((s.swap.total || 0) / 1048576) : ""]; })));
};
const hvPveNetFill = d => h("div", {}, ...d.nodes.map(n => h("div", {}, h("h3", {}, n.node), hvTable(["Interface", "Type", "Address", "Ports", "VLAN aware", "Active"], (n.interfaces || []).map(i => [i.iface, i.type, i.cidr || i.address || "", i.bridge_ports || i.slaves || "", i.bridge_vlan_aware ? "yes" : "", i.active ? "" : h("span", { class: "err" }, "down")])))), h("p", { class: "mute" }, "Read only: Tether never changes a node's network."));
const hvHvStorageFill = d => h("div", {}, hvTable(["Volume", "Label", "Size", "Free", "Health"], (d.volumes || []).map(v => [v.drive + ":", v.label, v.sizeGB + " GB", h("span", { class: v.sizeGB && v.freeGB / v.sizeGB < 0.1 ? "err" : "" }, v.freeGB + " GB"), v.health])),
  h("h3", {}, "Virtual disks"), hvTable(["VM", "File", "Size", "Used"], (d.vhds || []).map(v => [v.vm, v.path, v.sizeGB + " GB", v.usedGB + " GB"])));
const hvHvNetFill = d => h("div", {}, hvTable(["Switch", "Type", "Uplink"], (d.switches || []).map(x => [x.name, x.type, x.nic || ""])),
  h("h3", {}, "VM adapters"), hvTable(["VM", "Switch", "MAC", "VLAN", "Connected"], (d.adapters || []).map(a => [a.vm, a.switch || "", a.mac, a.vlan || "", a.connected ? "" : h("span", { class: "err" }, "no")])), h("p", { class: "mute" }, "Read only."));
const hvPveTasksFill = d => h("div", {}, ...d.nodes.map(n => h("div", {}, h("h3", {}, n.node), hvTable(["When", "What", "VM", "By", "Result"], (n.tasks || []).map(t => [new Date(t.starttime * 1000).toLocaleString(), t.type, t.id || "", t.user, h("span", { class: t.status === "OK" ? "" : "err" }, t.status || "running")])))));

// ISO files on the host's datastores, plus an upload box (the file is streamed through Tether to the datastore's ISO folder; never overwrites).
const hvIsoFill = (c, panel) => d => {
  const ds = h("select", {}, ...d.datastores.map(x => h("option", { value: x }, x))), file = h("input", { type: "file", accept: ".iso" }), name = h("input", { placeholder: "type the file name again", autocomplete: "off" }), msg = h("div", { class: "mute" });
  return h("div", {}, hvTable(["ISO file", "Size"], d.files.map(f => [f.path, hvGB(f.mb)])), d.files.length ? null : h("p", { class: "mute" }, "No .iso files found (or the login cannot browse the datastores)."),
    h("div", { class: "row", style: "gap:6px;flex-wrap:wrap;margin:6px 0" }, "Upload to datastore: ", ds, file, name, h("button", { onclick: async () => {
      const f = file.files[0]; if (!f || name.value !== f.name) { msg.className = "err"; msg.textContent = "Choose a file and type its name again."; return; }
      if (!window.confirm(`Upload ${f.name} (${hvGB(Math.round(f.size / 1048576))}) to ${ds.value}/ISO/ ? It can take a long time; keep this page open.`)) return;
      msg.className = "mute"; msg.textContent = "Uploading...";
      try { const r = await fetch(`api/hypervisors/${c.id}/iso-upload?datastore=${encodeURIComponent(ds.value)}&name=${encodeURIComponent(f.name)}&confirm=${encodeURIComponent(name.value)}`, { method: "POST", headers: { "X-Tether": "1" }, body: f });
        if (!r.ok) throw new Error((await r.text()).trim() || r.statusText); msg.textContent = (await r.json()).result; } catch (e) { msg.className = "err"; msg.textContent = e.message; }
    } }, "Upload")), msg);
};

async function showScreen(c, vm, into) {
  into.replaceChildren(h("span", { class: "mute" }, "Asking the host for the screen..."));
  try {
    const r = await fetch(`api/hypervisors/${c.id}/vm-screen`, { method: "POST", headers: { "X-Tether": "1", "Content-Type": "application/json" }, body: JSON.stringify({ vm }) });
    if (!r.ok) throw new Error((await r.text()).trim() || r.statusText);
    into.replaceChildren(h("img", { src: URL.createObjectURL(await r.blob()), alt: "Console picture of " + vm, style: "max-width:100%;border:1px solid var(--line,#444)" }), h("div", { class: "mute" }, "Still picture taken " + new Date().toLocaleTimeString()));
  } catch (e) { into.replaceChildren(h("span", { class: "err" }, e.message)); }
}

// "New VM from template" form (ESXi with the tether-ops login): pick a template, name the new VM, optional memory/CPUs/datastore.
async function vmCloneFor(c, panel, refresh) {
  const msg = h("div", { class: "mute" });
  let t;
  try { t = (await api(`api/hypervisors/${c.id}/vm-templates`, {})).templates; } catch (e) { panel.replaceChildren(h("div", { class: "card err" }, e.message)); return; }
  if (!t.length) { panel.replaceChildren(h("div", { class: "card" }, h("p", {}, "No templates found on this host. In ESXi/vCenter turn a powered-off VM into a template first."), h("button", { onclick: () => panel.replaceChildren() }, "Close"))); return; }
  const tpl = h("select", {}, ...t.map(n => h("option", { value: n }, n))), name = h("input", { placeholder: "new VM name", maxlength: "80", autocomplete: "off" }), confirm = h("input", { placeholder: "type the new name again", autocomplete: "off" }),
    mem = h("input", { type: "number", min: "512", step: "4", placeholder: "same", style: "width:7em" }), cpu = h("input", { type: "number", min: "1", max: "128", placeholder: "same", style: "width:5em" }),
    ds = h("input", { placeholder: "same as template" }), on = h("input", { type: "checkbox" }),
    live = h("input", { type: "checkbox" }), src = h("input", { placeholder: "name of the VM to copy", style: "display:none" }),
    hn = h("input", { placeholder: "hostname (Linux)", maxlength: "63" }), ip = h("input", { placeholder: "IP, empty = DHCP", style: "width:9em" }), nm = h("input", { placeholder: "netmask", value: "255.255.255.0", style: "width:9em" }),
    gw = h("input", { placeholder: "gateway", style: "width:9em" }), dns = h("input", { placeholder: "DNS", style: "width:9em" });
  live.onchange = () => { src.style.display = live.checked ? "" : "none"; tpl.style.display = live.checked ? "none" : ""; };
  const go = h("button", { class: "primary", onclick: async () => {
    if (!name.value || confirm.value !== name.value) { msg.className = "err"; msg.textContent = "Type the new VM's name in both boxes."; return; }
    if (!window.confirm(`Create VM "${name.value}" from ${live.checked ? "the VM" : "template"} "${live.checked ? src.value : tpl.value}"${on.checked ? " and power it on" : ""}?`)) return;
    msg.className = "mute"; msg.textContent = "Cloning... (can take several minutes)"; go.disabled = true;
    try { const x = await api(`api/hypervisors/${c.id}/vm-clone`, { template: live.checked ? src.value : tpl.value, live: live.checked, hostname: hn.value, ip: ip.value, netmask: nm.value, gateway: gw.value, dns: dns.value, name: name.value, confirm: confirm.value, mb: +mem.value || 0, cpus: +cpu.value || 0, datastore: ds.value, powerOn: on.checked }); msg.textContent = x.result; refresh(); }
    catch (e) { msg.className = "err"; msg.textContent = e.message; }
    go.disabled = false;
  } }, "Create VM");
  panel.replaceChildren(h("div", { class: "card", style: "margin-top:8px" }, h("div", { class: "bar-row" }, h("strong", {}, "New VM from template"), h("button", { onclick: () => panel.replaceChildren() }, "Close")),
    h("div", { class: "row", style: "gap:6px;flex-wrap:wrap;margin:6px 0" }, "Template: ", tpl, src, h("label", {}, live, " copy a normal VM instead"), name, confirm),
    c.type === "proxmox" ? null : h("div", { class: "row", style: "gap:6px;flex-wrap:wrap;margin:6px 0" }, "Set on first boot (Linux with VMware Tools only): ", hn, ip, nm, gw, dns),
    c.type === "proxmox" ? null : h("div", { class: "row", style: "gap:6px;flex-wrap:wrap;margin:6px 0" }, h("button", { onclick: async () => {
      const n = window.prompt(`Turn template "${tpl.value}" back into a normal VM? Type its name to confirm.`); if (n !== tpl.value) return;
      try { const x = await api(`api/hypervisors/${c.id}/vm-action`, { vm: tpl.value, action: "from-template", confirm: n }); msg.className = "mute"; msg.textContent = x.result; refresh(); } catch (e) { msg.className = "err"; msg.textContent = e.message; }
    } }, "Turn the chosen template back into a VM")),
    h("div", { class: "row", style: "gap:6px;flex-wrap:wrap;margin:6px 0" }, "Memory MB: ", mem, "CPUs: ", cpu, "Datastore: ", ds, h("label", {}, on, " Power on after")),
    h("p", { class: "mute" }, "Leave memory, CPUs and datastore empty to keep the template's. Needs a vCenter or a host that allows cloning, and the clone privileges on the tether-ops role (docs/hypervisors.md)."), go, msg));
}

const HV_ICON = { proxmox: "host-proxmox", esxi: "host-esxi", hyperv: "host-hyperv", kvm: "server", snmp: "host-snmp" };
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

// One tile per datastore (keyed by name and host), updated in place: a "used" bar, free space, and a pill when it is not ok.
function hvStoreTile(d) {
  const pill = h("span", { class: "pill" }), detail = h("div", { class: "mute" }), use = hvBar("Used", "disk");
  const el = h("div", { class: "bay hosttile" }, h("div", {}, ic("disk", 18), h("b", { class: "nwname" }, d.name), pill), detail, use.el);
  return { el, set(x) {
    el.className = "bay hosttile " + x.health; pill.className = "pill " + x.health; hvSet(pill, x.health === "ok" ? "ok" : x.health === "warn" ? "filling up" : "failing");
    const over = x.provMB > x.capMB && x.capMB > 0 ? ` · thin disks could grow to ${Math.round(x.provMB * 100 / x.capMB)}%` : "";
    hvSet(detail, x.accessible ? (x.type || "") + (x.hosts?.length ? " on " + x.hosts.join(", ") : "") + over : "not accessible");
    use.set(x.capMB ? 100 - x.freeMB * 100 / x.capMB : 0, x.capMB ? `${hvGB(x.freeMB)} free of ${hvGB(x.capMB)}` : "-");
  } };
}

async function showHypervisors() {
  setNav("hypervisors"); clearInterval(timer);
  const list = h("div"), err = h("div", { class: "err" }), cards = [], tabs = h("div"), body = h("div");
  // Second-level tabs: one per hypervisor type that has a connection, then that type's tool pages. Only tools the type supports appear.
  const TOOLS = [["vms", "VMs", c => true], ["template", "New VM from template", c => (c.type === "esxi" || c.type === "proxmox") && c.ops], ["isos", "ISO files", c => c.type === "esxi" && c.ops], ["network", "Networking", c => c.type === "esxi"], ["health", "Health", c => c.type === "esxi"], ["pve-status", "Node status", c => c.type === "proxmox"], ["pve-network", "Networks", c => c.type === "proxmox"], ["pve-tasks", "Task log", c => c.type === "proxmox"], ["hv-storage", "Storage", c => c.type === "hyperv"], ["hv-network", "Networks", c => c.type === "hyperv"], ["community", "Community Scripts", c => c.type === "proxmox"]];
  const sel = { type: "", tool: "vms" };
  function draw() {
    const types = Object.keys(HV_TYPES).filter(t => cards.some(x => x.c.type === t));
    if (!types.includes(sel.type)) sel.type = types[0] || "";
    const mine = cards.filter(x => x.c.type === sel.type), tools = TOOLS.filter(t => t[2]({ type: sel.type, ops: mine.some(x => x.c.ops) }));
    if (!tools.some(t => t[0] === sel.tool)) sel.tool = "vms";
    const TAB_ICON = { vms: "esx-vms", template: "esx-template", isos: "esx-isos", network: "esx-network", health: "esx-health", "pve-status": "host-proxmox", "pve-network": "host-proxmox", "pve-tasks": "host-proxmox", "hv-storage": "host-hyperv", "hv-network": "host-hyperv", community: "esx-community", esxi: "host-esxi", proxmox: "host-proxmox", hyperv: "host-hyperv", kvm: "esx-libvirt", snmp: "host-snmp" };
    const tab = (label, on, fn, key) => h("button", { class: "hvtab" + (on ? " on" : ""), onclick: fn }, TAB_ICON[key] ? ic(TAB_ICON[key], 16) : null, label);
    tabs.replaceChildren(h("div", { class: "hvtabs" }, ...types.map(t => tab(HV_TYPES[t].label.split(" ")[0] === "VMware" ? "ESXi" : HV_TYPES[t].label.split(" ")[0], t === sel.type, () => { sel.type = t; draw(); }, t))),
      tools.length > 1 ? h("div", { class: "hvtabs sub" }, ...tools.map(t => tab(t[1], t[0] === sel.tool, () => { sel.tool = t[0]; draw(); }, t[0]))) : null);
    body.replaceChildren(...mine.map(x => sel.tool === "vms" ? x.el : x.page(sel.tool)));
  }
  async function load() {
    let cs; try { cs = await api("api/hypervisors"); } catch (e) { list.replaceChildren(errBox(e)); return; }
    cards.length = 0; cards.push(...cs.map(card));
    list.replaceChildren(...(cs.length ? [h("p", { class: "mute" }, "Asking your hosts…")] : [h("p", { class: "mute" }, "No connections yet. Add one below.")]));
    // The order is set once, here: needs-attention first, then by name. Refreshes update cards in place and never move them.
    await Promise.race([Promise.all(cards.map(x => x.first)), new Promise(r => setTimeout(r, 10000))]);
    if (list.isConnected && cards.length) { cards.sort((a, b) => HV_RANK[b.level()] - HV_RANK[a.level()] || a.name.localeCompare(b.name)); list.replaceChildren(tabs, body); draw(); }
  }
  function card(c) {
    const K = "hv" + c.id, cols = ["VM", "Power", "CPU", "RAM", "Host"], get = [v => v.name.toLowerCase(), v => v.power, v => v.power === "on" ? v.cpuPct || 0 : -1, v => v.memUsedMB || 0, v => v.host || ""];
    let last = null, ts = 0, level = "ok", sig = "", alertSig = "", busy = false;
    const tiles = new Map(), stores = new Map(), rows = new Map();
    const dot = h("i", { class: "hdot ok" }), pill = h("span", { class: "pill" }), ageEl = h("span", { class: "mute hago" }), alerts = h("div"),
      sum = h("div", { class: "stiles" }), hostBox = h("div", { class: "bays nwwide" }), storeBox = h("div", { class: "bays nwwide" }), vmBox = h("div"), msg = h("div", { class: "mute" }, "Asking…"), panel = h("div");
    const tile = (label, icon) => { const v = h("b"), s = h("div", { class: "mute" }); return { el: h("div", { class: "stt" }, h("div", { class: "mute" }, ic(icon), label), v, s), v, s }; };
    const tHosts = tile("Hosts", "server"), tVms = tile("VMs", "vm"), tCpu = tile("CPU", "cpu");
    sum.append(tHosts.el, tVms.el, tCpu.el); sum.style.display = "none";
    const status = (lvl, text) => { level = lvl; dot.className = "hdot " + lvl; pill.className = "pill " + lvl; hvSet(pill, text); };
    const tick = () => { if (ts) ageEl.textContent = "updated " + ago(ts) + " ago"; };

    function paint() { // draws the VM table; rebuilds rows only when the list, order or a power state changed, otherwise updates cells
      const r = last, vms = sortRows(K, [...r.vms].sort((a, b) => a.name.localeCompare(b.name)), get), s = sortSt[K], nsig = JSON.stringify([vms.map(v => v.name + v.power + (v.oldSnaps || 0)), s, c.ops]);
      if (nsig !== sig) {
        sig = nsig; rows.clear();
        const body = vms.map(v => {
          const d = h("i", { class: "vdot " + (v.power === "on" ? "ok" : "off") }), pw = h("span", { class: "pill" }), cpu = h("td", { "data-l": "CPU" }), ram = h("td", { "data-l": "RAM" });
          const tr = h("tr", {}, h("td", { class: "vmname" }, d, h("span", { class: "nwname" }, v.name), v.oldSnaps ? h("span", { class: "pill warn", title: "Snapshots older than 7 days grow and slow the VM: delete them in its Snapshots" }, v.oldSnaps + " old snapshot" + (v.oldSnaps > 1 ? "s" : "")) : null, ...(hvOpsType(c) ? [vmBtnRow(c.ops ? { power: v.power, vm: v.name, type: c.type } : null, c.ops ? k => vmPanelFor(c, v.name, panel, refresh, k) : opsLogin)] : [])),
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
      const dk = new Set(r.datastores.map(x => x.name + "@" + (x.hosts || []).join()));
      for (const [n, t] of stores) if (!dk.has(n)) { t.el.remove(); stores.delete(n); }
      for (const x of r.datastores) { const k = x.name + "@" + (x.hosts || []).join(); let t = stores.get(k); if (!t) { t = hvStoreTile(x); stores.set(k, t); } t.set(x); if (!t.el.parentNode) storeBox.append(t.el); }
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
        const px = c.type === "proxmox", u = prompt(px ? "VM actions login (an API token id such as tether-ops@pve!ops, see docs/hypervisors.md). Token id:" : "VM actions login (the tether-ops user, see docs/hypervisors.md). Username:", px ? "" : "tether-ops"); if (!u) return;
        const pw = prompt((px ? "Token secret for " : "Password for ") + u + " (saved encrypted, never shown again):"); if (!pw) return;
        await api(`api/hypervisors/${c.id}/ops-login`, { username: u, secret: pw }); load();
      } catch (e) { alert(e.message); }
    }
    const menu = h("details", { class: "hmenu" }, h("summary", { class: "hmore", title: "More", "aria-label": "More actions" }, "⋯"), h("div", { class: "hpop", onclick: () => { menu.open = false; } },
      ...(hvOpsType(c) ? [h("button", { onclick: opsLogin }, c.ops ? "Turn off VM actions" : "Turn on VM actions")] : []),
      h("button", { class: "danger", onclick: async () => { if (confirm(`Remove "${c.name}"? Its saved login is deleted too. Nothing on the hypervisor changes.`)) { await api(`api/hypervisors/${c.id}/delete`, {}); load(); } } }, "Remove host")));
    const ico = h("span", { class: "hico" }, ic(HV_ICON[c.type] || "server", 28), dot);
    const el = h("div", { class: "hostcard" }, alerts, h("div", { class: "card", style: "margin-bottom:12px" }, h("div", { class: "hhead" },
      h("div", { class: "hid" }, ico, h("div", { style: "min-width:0" }, h("h2", { class: "lbl", style: "margin:0" }, c.name, " ", pill), h("div", { class: "mute nwname" }, HV_TYPES[c.type].label + " · " + c.host))),
      h("div", { class: "hbtns" }, ageEl, h("button", { class: "hrefresh", title: "Ask this host again now", onclick: refresh }, ic("restart", 16), " Refresh"), menu)), sum, msg, hostBox, storeBox), vmBox, panel);
    const first = refresh();
    // A tool page for this host (opened from the Hosts page tabs): heading plus the tool's own panel.
    const page = kind => { if (kind === "community") return hvCommunityPage(c); const p = h("div"); if (kind === "template") vmCloneFor(c, p, refresh); else hvViewFor(c, kind, ({ isos: "ISO files: ", health: "Health: ", "pve-status": "Node status: ", "pve-network": "Networks: ", "pve-tasks": "Task log: ", "hv-storage": "Storage: ", "hv-network": "Networks: " }[kind] || "Networking: ") + c.name, p, kind === "isos" ? hvIsoFill(c, p) : kind === "health" ? hvHealthFill : kind === "pve-status" ? hvPveStatusFill : kind === "pve-network" ? hvPveNetFill : kind === "pve-tasks" ? hvPveTasksFill : kind === "hv-storage" ? hvHvStorageFill : kind === "hv-network" ? hvHvNetFill : hvNetworkFill); return h("div", {}, h("h3", {}, c.name), p); };
    return { el, c, page, first, name: c.name, level: () => level, refresh, tick };
  }
  // One page timer: ages tick every second, every host is asked quietly again every 30 s. Leaving the page clears it (setNav).
  let n = 0; timer = setInterval(() => { n++; for (const x of cards) { x.tick(); if (n % 30 === 0) x.refresh(); } }, 1000);
  const type = h("select", {}, ...Object.entries(HV_TYPES).map(([k, t]) => h("option", { value: k }, t.label)));
  const name = h("input", { placeholder: "A name you will recognise", maxlength: "60" }), host = h("input", {}), user = h("input", { autocomplete: "off" }),
    secret = h("input", { type: "password", autocomplete: "new-password" }), insecure = h("input", { type: "checkbox" }), hint = h("p", { class: "mute" });
  const sync = () => { const t = HV_TYPES[type.value]; host.placeholder = t.host; user.placeholder = t.user; secret.placeholder = t.secret; hint.textContent = t.role + " Tether only reads until you add a VM actions login (the ... menu on the host)."; };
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
// Each button opens only its own action in the confirmed panel (vmPanelFor, "All actions" shows the rest); the panel asks for the VM's name before anything runs.
const SB_ICONS = {
  power: '<path d="M12 3v8"/><path d="M6.3 6.8a8 8 0 1 0 11.4 0"/>', restart: '<path d="M20 12a8 8 0 1 1-2.6-5.9"/><path d="M20 4v5h-5"/>',
  cpu: '<rect x="6" y="6" width="12" height="12" rx="1"/><rect x="9.5" y="9.5" width="5" height="5"/><path d="M9 2v4M15 2v4M9 18v4M15 18v4M2 9h4M2 15h4M18 9h4M18 15h4"/>',
  memory: '<rect x="3" y="7" width="18" height="9" rx="1"/><path d="M7 16v3M11 16v3M15 16v3M7 7V4M12 7V4M17 7V4"/>', net: '<rect x="9" y="3" width="6" height="5" rx="1"/><rect x="3" y="16" width="6" height="5" rx="1"/><rect x="15" y="16" width="6" height="5" rx="1"/><path d="M12 8v4M6 16v-4h12v4"/>', drive: '<ellipse cx="12" cy="6" rx="8" ry="3"/><path d="M4 6v12c0 1.7 3.6 3 8 3s8-1.3 8-3V6"/><path d="M4 12c0 1.7 3.6 3 8 3s8-1.3 8-3"/>' };
// One row of icon buttons. ref null = VM actions are off for this hypervisor: every button then runs open (enable the login).
function vmBtnRow(ref, open) {
  const on = ref?.power === "on", off = !ref, name = ref?.vm || "this VM";
  const btn = (icon, text, tip, dis) => {
    const key = icon === "drive" ? "disk" : icon; // the panel section this button opens
    const b = h("button", { class: "sbtn", title: text + ": " + (off ? "VM actions are OFF. Click to turn them on" : dis ? tip + " (not available: " + name + " is " + ref.power + ")" : tip), "aria-label": text + ": " + tip, onclick: () => open(key) }, h("span", { class: "sbico" }));
    b.firstChild.innerHTML = `<svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${SB_ICONS[icon]}</svg>`;
    b.disabled = !off && !!dis; return b;
  };
  return h("span", { class: "sbrow", style: "display:inline-flex", onclick: e => e.stopPropagation() },
    btn("power", on ? "Power off" : "Power on", on ? "Shut down this VM (asks you to type its name first)" : "Start this VM (asks you to type its name first)"),
    btn("restart", "Restart", "Restart the guest, or hard reset if it does not answer", !on),
    btn("cpu", "Change CPUs", "Change how many CPUs this VM has"),
    btn("memory", "Add memory", "Change how much RAM this VM has"), btn("drive", "Add or grow disk", "Grow a disk or add a new one (larger only)"), ref?.type === "proxmox" ? null : btn("net", "Network", "See the network cards and move one to another port group"));
}
function vmButtons(ref, panel, refresh) {
  if (!ref.ops) return h("div", { class: "mute sbstat", onclick: e => e.stopPropagation() }, ref.type === "proxmox" ? `Proxmox VM · ${ref.power}` : "Enable VM actions on the Hypervisor"); // VM matches, actions are off
  return h("div", { onclick: e => e.stopPropagation() }, vmBtnRow(ref, k => vmPanelFor({ id: ref.hv }, ref.vm, panel, refresh, k)), panel);
}

// Proxmox VE Community Scripts (the tteck-style helper scripts): search the library, read what a script does, run it on the host
// over SSH after a confirm that shows the exact command. Third-party code, runs as root; the server only fetches from the official repo.
let hvCommunityList = null;
function hvCommunityPage(c) {
  const KIND = { lxc: "Container", vm: "VM", pve: "Host tool", addon: "Add-on" };
  const q = h("input", { type: "search", placeholder: "Search scripts (name or what it does)", "aria-label": "Search scripts", style: "width:100%;min-height:44px" });
  const cat = h("select", { style: "min-height:44px", "aria-label": "Category" }), kind = h("select", { style: "min-height:44px", "aria-label": "Kind" });
  const list = h("div"), sshBox = h("div"), runBox = h("div"), src = h("span", { class: "mute" }), err = h("div", { class: "err" });
  const post = (action, x) => api(`api/hypervisors/${c.id}/community`, { action, ...x });
  let shown = 40, all = [];
  async function ssh() {
    try {
      const st = await post("status");
      if (st.ssh) { sshBox.replaceChildren(h("p", { class: "mute" }, `SSH login saved${st.pinned ? "; host key pinned (" + st.fingerprint + ")" : "; the host key is pinned on the first run"}. `, h("button", { onclick: async () => { if (confirm("Remove the saved SSH login for " + c.name + "?")) { await post("ssh-clear"); ssh(); } } }, "Remove SSH login"))); return; }
      const u = h("input", { value: "root", "aria-label": "SSH user", style: "min-height:44px" }), p = h("textarea", { rows: 2, placeholder: "Password, or paste a private key", "aria-label": "SSH password or key", style: "width:100%" });
      sshBox.replaceChildren(h("div", { class: "card", style: "margin-bottom:10px" }, h("strong", {}, "A root SSH login is needed for " + c.name + " (one per Proxmox host)"),
        h("p", { class: "mute" }, "Running a script needs a shell on the host, and the Proxmox API token cannot give one. Use root (the scripts need it). It is saved encrypted and never shown again."), u, p,
        h("button", { onclick: async () => { try { await post("ssh-save", { username: u.value, secret: p.value }); ssh(); } catch (e) { err.textContent = e.message; } } }, "Save SSH login")));
    } catch (e) { err.textContent = e.message; }
  }
  function draw() {
    const t = q.value.trim().toLowerCase();
    const m = all.filter(x => (!cat.value || x.c.includes(cat.value)) && (!kind.value || x.t === kind.value) && (!t || (x.n + " " + x.d).toLowerCase().includes(t)));
    list.replaceChildren(h("p", { class: "mute" }, `${m.length} script(s)`), ...m.slice(0, shown).map(item),
      m.length > shown ? h("button", { style: "min-height:44px", onclick: () => { shown += 40; draw(); } }, "Show more") : null);
  }
  function item(x) {
    const det = h("div");
    const more = h("button", { style: "min-height:44px", onclick: async () => {
      if (det.firstChild) { det.replaceChildren(); return; }
      try {
        const d = await api("api/community/script?slug=" + encodeURIComponent(x.s)), r = ((d.install_methods || [])[0] || {}).resources || {};
        det.replaceChildren(h("p", { class: "mute" }, d.install_methods ? `Defaults: ${r.cpu || "?"} CPU, ${r.ram || "?"} MB RAM, ${r.hdd || "?"} GB disk${r.os ? ", " + r.os + " " + (r.version || "") : ""}${d.port ? ", port " + d.port : ""}${d.privileged ? ", privileged container" : ""}.` : d.unavailable),
          d.default_user || d.default_passwd ? h("p", { class: "mute" }, `Default login: ${d.default_user || "-"} / ${d.default_passwd || "-"}`) : null,
          ...(d.notes || []).map(n => h("p", { class: "mute" }, "Note: " + (n.text || n.content || (typeof n === "string" ? n : JSON.stringify(n))))),
          h("p", { class: "mute" }, h("a", { href: d.page, target: "_blank", rel: "noopener" }, "Open on the library site")));
      } catch (e) { det.replaceChildren(h("p", { class: "err" }, e.message)); }
    } }, "Details");
    const run = h("button", { style: "min-height:44px", onclick: async () => {
      try {
        const k = await post("command", { slug: x.s });
        const go = h("button", { class: "danger", style: "min-height:44px", onclick: async () => { try { const j = await post("run", { slug: x.s, confirm: k.command }); follow(j.job, x, 0); } catch (e) { runBox.replaceChildren(h("p", { class: "err" }, e.message)); } } }, `Yes, run it on ${c.name}`);
        runBox.replaceChildren(h("div", { class: "card", style: "margin:10px 0" }, h("strong", {}, `Run "${k.script}" on ${c.name}?`),
          h("p", { class: "mute" }, "This is third-party code from the library. It runs as root on the Proxmox host and can create containers and VMs and change the host. It runs unattended with the script's defaults. The exact command:"),
          h("pre", { class: "fl-out", style: "white-space:pre-wrap;word-break:break-all" }, k.command), go, " ", h("button", { style: "min-height:44px", onclick: () => runBox.replaceChildren() }, "Cancel")));
        runBox.scrollIntoView({ block: "center" });
      } catch (e) { runBox.replaceChildren(h("p", { class: "err" }, e.message)); }
    } }, "Run…");
    return h("div", { class: "card", style: "margin-bottom:8px" }, h("strong", {}, x.n), " ", h("span", { class: "pill" }, KIND[x.t] || x.t), h("div", { class: "mute" }, x.c.join(", ")), h("p", {}, x.d), h("div", { class: "hbtns" }, more, run), det);
  }
  async function follow(job, x, from) {
    const pre = h("pre", { class: "fl-out", style: "max-height:50vh;overflow:auto;white-space:pre-wrap;word-break:break-all" }), head = h("strong", {}, `Running "${x.n}" on ${c.name}…`);
    const stop = h("button", { class: "danger", style: "min-height:44px", onclick: () => post("cancel", { job }).catch(() => 0) }, "Stop");
    runBox.replaceChildren(h("div", { class: "card", style: "margin:10px 0" }, head, pre, stop));
    while (runBox.isConnected) {
      let r; try { r = await post("job", { job, from }); } catch (e) { head.textContent = "Lost track of the run: " + e.message; stop.remove(); return; }
      if (r.out) { const end = pre.scrollTop + pre.clientHeight >= pre.scrollHeight - 20; pre.append(r.out); if (end) pre.scrollTop = pre.scrollHeight; }
      from = r.next;
      if (r.done) { head.textContent = r.exit === 0 && !r.err ? `Finished "${x.n}" on ${c.name}.` : `"${x.n}" ended with exit ${r.exit}${r.err ? ": " + r.err : ""}.`; stop.remove(); return; }
      await new Promise(z => setTimeout(z, 1500));
    }
  }
  const refresh = h("button", { style: "min-height:44px", onclick: async () => { try { hvCommunityList = await api("api/community/scripts?refresh=1"); start(); } catch (e) { err.textContent = e.message; } } }, "Update list from the library site");
  async function start() {
    try { hvCommunityList = hvCommunityList || await api("api/community/scripts"); } catch (e) { err.textContent = e.message; return; }
    all = hvCommunityList.scripts; src.textContent = `List: ${hvCommunityList.source}. `;
    const cats = [...new Set(all.flatMap(x => x.c))].sort();
    cat.replaceChildren(h("option", { value: "" }, "All categories"), ...cats.map(x => h("option", {}, x)));
    kind.replaceChildren(h("option", { value: "" }, "All kinds"), ...Object.entries(KIND).map(([k, v]) => h("option", { value: k }, v)));
    draw();
  }
  q.oninput = cat.onchange = kind.onchange = () => { shown = 40; draw(); };
  start(); ssh();
  return h("div", {}, h("h3", {}, c.name + ": Community Scripts"),
    h("p", { class: "mute" }, "The Proxmox VE Community Scripts library (the tteck-style helper scripts). Tether only fetches from github.com/community-scripts/ProxmoxVE. Every run is confirmed with the exact command and logged in the audit log. ", src, refresh),
    err, sshBox, runBox, h("div", { style: "display:flex;gap:6px;flex-wrap:wrap;margin:8px 0" }, q, cat, kind), list);
}
