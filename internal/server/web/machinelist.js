"use strict";
// Machines list: name search, OS filter and sort. Pure function so it can be tested (machinelist_test.go runs it in node).

const pend = m => m.neverRun || m.ignoreWarn ? 0 : (m.patches || {}).pending || 0; // blocked or ignored machines never rank as needing updates
const machineOS = m => /windows/i.test((m.hello || {}).os || m.os || "") ? "windows" : /linux/i.test((m.hello || {}).os || m.os || "") ? "linux" : "other";
// Age in seconds of the oldest "newest backup file" among a machine's watched folders; none watched = -1 (sorts last).
const backupAge = m => { const a = (m.backups || []).filter(w => w.checked).map(w => w.newest ? Date.now() / 1000 - w.newest : 1e12); return a.length ? Math.max(...a) : -1; };
const MACHINE_SORTS = {
  name: (a, b) => a.name.localeCompare(b.name),
  os: (a, b) => machineOS(a).localeCompare(machineOS(b)) || a.name.localeCompare(b.name),
  status: (a, b) => (b.online - a.online) || a.name.localeCompare(b.name), // online first
  seen: (a, b) => (b.lastSeen || 0) - (a.lastSeen || 0), // newest first
  backup: (a, b) => backupAge(b) - backupAge(a), // oldest backup (worst) first
  updates: (a, b) => pend(b) - pend(a), // most updates waiting first
};
// isVirtual: the caller says whether an ESXi VM has this machine's name (vm); otherwise the agent's own reported platform decides.
const isVirtual = (m, vm) => !!(vm && vm(m)) || !!(m.hello || {}).virt;
function listMachines(list, { q = "", os = "", sort = "name", kind = "", group = "", type = "" } = {}, vm) {
  q = q.trim().toLowerCase();
  return list.filter(m => (!q || m.name.toLowerCase().includes(q)) && (!os || machineOS(m) === os) && (!type || (m.kind || "none") === type) && (!group || (m.groups || []).includes(group)) && (!kind || (kind === "virtual") === isVirtual(m, vm))).sort(MACHINE_SORTS[sort] || MACHINE_SORTS.name);
}
if (typeof module !== "undefined") module.exports = { listMachines, isVirtual };
