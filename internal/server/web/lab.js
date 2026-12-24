"use strict";
// "Lab Outbreak", a virus-spread game on a canvas. Own heading ("Lab") in the nav, route #lab. Three levels: your real lab's names, then two invented ones.
// Strictly on screen: it only READS lists Tether already serves (machines, hypervisors, storage, network, vm-map) for names and links, and never sends a command to anything.
// The shipped code holds only an invented demo lab; real names come from the logged-in server at run time (and the demo lab is used when there are fewer than 6 nodes).

const LAB_DEMO = {
  nodes: [
    { id: "r", name: "Bramble Router", type: "router", os: "linux" }, { id: "h", name: "Nimbus Host", type: "host", os: "linux" }, { id: "sw", name: "Core Switch", type: "switch", os: "linux" }, { id: "lp", name: "Studio Laptop", type: "laptop", os: "win" },
    { id: "v1", name: "mailroom", type: "vm", os: "win" }, { id: "v2", name: "ledger-db", type: "vm", os: "linux" }, { id: "v3", name: "beacon-web", type: "vm", os: "linux" },
    { id: "d1", name: "Vault NAS", type: "drive", os: "linux" }, { id: "i1", name: "Toaster Cam", type: "device", os: "iot" },
  ],
  edges: [["r", "v1"], ["r", "v2"], ["r", "v3"], ["r", "d1"], ["r", "i1"], ["r", "sw"], ["sw", "lp"], ["h", "v1"], ["h", "v2"], ["h", "v3"], ["h", "d1"]],
};
const nd = (id, name, type, os) => ({ id, name, type, os });
const LAB_BRANCH = { // level 2, invented: a small office behind one router
  nodes: [nd("r", "Branch Router", "router", "linux"), nd("h", "Branch Host", "host", "linux"), nd("sw", "Floor Switch", "switch", "linux"), nd("l1", "Reception PC", "laptop", "win"), nd("l2", "Finance Laptop", "laptop", "win"),
    nd("v1", "file-share", "vm", "win"), nd("v2", "print-queue", "vm", "linux"), nd("d1", "Backup Disk", "drive", "linux"), nd("i1", "Smart Printer", "device", "iot")],
  edges: [["r", "sw"], ["r", "i1"], ["sw", "l1"], ["sw", "l2"], ["sw", "v1"], ["h", "v1"], ["h", "v2"], ["h", "d1"], ["r", "v2"], ["r", "d1"]],
};
const LAB_DC = { // level 3, invented: a data center with two switch tiers and a tougher boss
  nodes: [nd("r", "Edge Firewall", "router", "linux"), nd("h", "Hypervisor Prime", "host", "linux"), nd("s1", "Core Switch", "switch", "linux"), nd("s2", "Rack Switch", "switch", "linux"), nd("l1", "NOC Laptop", "laptop", "win"),
    nd("i1", "Badge Reader", "device", "iot"), nd("i2", "HVAC Controller", "device", "iot"), nd("v1", "auth-svc", "vm", "linux"), nd("v2", "billing", "vm", "win"), nd("v3", "queue", "vm", "linux"), nd("v4", "ledger", "vm", "win"), nd("d1", "SAN One", "drive", "linux"), nd("d2", "SAN Two", "drive", "linux")],
  edges: [["r", "s1"], ["r", "s2"], ["s1", "l1"], ["s1", "i1"], ["s1", "i2"], ["s2", "v1"], ["s2", "v2"], ["s2", "v3"], ["s2", "v4"], ["s2", "d1"], ["s2", "d2"], ["h", "v1"], ["h", "v2"], ["h", "v3"], ["h", "v4"], ["h", "d1"], ["h", "d2"]],
};
// speed: how fast the defenders patch; boss: boss health multiplier
const LAB_LEVELS = [{ name: "Your lab", note: "your real machine names", speed: 1, boss: 1 }, { name: "Branch office", note: "9 nodes, faster patching", g: LAB_BRANCH, speed: 1.25, boss: 1.2 }, { name: "Data center", note: "13 nodes, tougher boss", g: LAB_DC, speed: 1.5, boss: 1.6 }];
const LAB_CLEAR = "tether-lab-cleared";
const LAB_RES ={ win: 1.1, linux: 1.3, iot: 0.8 }, LAB_OS = { win: "Windows", linux: "Linux", iot: "IoT" };
const LAB_HARD = n => n.type === "drive" || /nas|san|vault|backup/i.test(n.name); // storage is hardened: slow passive spread, must be cracked by hand
// per difficulty (Easy, Normal, Hard): defender speed, machines each patch wave cures, rings and seconds in the link puzzle (the hypervisor boss always gets 5 rings)
const LAB_DIFF = [{ name: "Easy", def: 0.75, cure: 1, rings: 2, lt: 20 }, { name: "Normal", def: 1.3, cure: 1, rings: 3, lt: 22 }, { name: "Hard", def: 1.9, cure: 2, rings: 4, lt: 24 }];
const LAB_TAG = { router: "RT", switch: "SW", laptop: "LT", vm: "VM", drive: "HD", device: "DEV", host: "HOST" };
const LAB_ICON = { router: "router", switch: "switch", laptop: "laptop", vm: "vm", drive: "drive", device: "iot", host: "host" };
const LAB_TRAIT = { spread: "trait_fast_spread", stealth: "trait_stealth", win: "trait_os_target", linux: "trait_os_target", iot: "trait_os_target" };
// Art lives in icons/lab/ (drawn, not generated). A picture that fails to load falls back to the plain circle.
const LI = {}, limg = n => LI[n] || (LI[n] = Object.assign(new Image(), { src: `icons/lab/${n}_128.png` })), lok = i => i.complete && i.naturalWidth > 0;
// Evolve tree: three tabs in the side panel (Transmit, Abilities, Counter). tab 0 and 1 hold upgrades; each has a cost, an optional prerequisite, one upside and one downside.
// br = branch: your first purchase in a branch locks the other two (pick stealth, speed or resilience and commit). grp "os" = at most two OS exploits. Every upgrade you own makes the next one cost 1 more.
const LAB_TABS = ["Transmit", "Abilities", "Counter"], LAB_SAVE = "tether-lab-strain";
const LAB_BR = { s: "Stealth", f: "Speed", r: "Resilience" };
const LAB_UP = {
  lateral: { tab: 0, name: "Lateral movement", icon: "plan-lateral-movement", cost: 2, up: "Taking a machine leaves every linked clean one half infected.", dn: "Each take adds 2 detection." },
  priv: { tab: 0, name: "Privilege escalation", icon: "plan-privilege-escalation", cost: 3, req: "lateral", up: "Attack any machine, not only ones next to what you hold.", dn: "Costs 3 and needs Lateral movement." },
  win: { tab: 0, grp: "os", name: "Windows exploit", icon: "mut-windows-exploit", cost: 2, up: "Windows 40% faster, spreads to linked Windows on its own.", dn: "Only two of the three OS exploits fit in a run." },
  linux: { tab: 0, grp: "os", name: "Linux exploit", icon: "mut-linux-exploit", cost: 2, up: "Linux 40% faster, spreads to linked Linux on its own.", dn: "Only two of the three OS exploits fit in a run." },
  iot: { tab: 0, grp: "os", name: "IoT exploit", icon: "mut-iot-exploit", cost: 2, up: "IoT 40% faster, spreads on its own, botnet earns 1 point per 8 s.", dn: "Only two of the three OS exploits fit in a run." },
  zeroday: { tab: 0, name: "Hypervisor 0-day", icon: "plan-zero-day", cost: 4, req: "lateral", up: "The hypervisor opens when 2 machines are left, and falls 35% faster.", dn: "4 points that buy no speed anywhere else." },
  stealth: { tab: 1, br: "s", name: "Stealth", icon: "mut-stealth", cost: 3, up: "Your attacks add detection 35% slower.", dn: "Commits you to the stealth branch." },
  logwipe: { tab: 1, br: "s", name: "Log wipe", icon: "mut-stealth", cost: 2, req: "stealth", up: "Detection drains twice as fast, plus a Log wipe button (-25 detection).", dn: "Slow play: stealth wins late, not fast." },
  lotl: { tab: 1, br: "s", name: "Living off the land", icon: "trait_stealth", cost: 3, req: "stealth", up: "AV signature updates only block 20% instead of 40%.", dn: "Costly, and does nothing to speed your attacks." },
  spread: { tab: 1, br: "f", name: "Fast spread", icon: "mut-fast-spread", cost: 2, up: "All attacks 40% faster, break-in puzzles 20% longer.", dn: "Attacks are 30% louder." },
  burst: { tab: 1, br: "f", name: "Overclock", icon: "trait_fast_spread", cost: 2, req: "spread", up: "Bursts push 60% not 40%, half the cooldown.", dn: "Each burst still adds 4 detection." },
  parallel: { tab: 1, br: "f", name: "Parallel attacks", icon: "plan-lateral-movement", cost: 3, req: "spread", up: "Run 3 attacks at once instead of 2.", dn: "More attacks at once means more noise." },
  patchres: { tab: 1, br: "r", name: "Patch resistance", icon: "mut-patch-resistance", cost: 2, up: "40% of patch cures fail to clean a machine.", dn: "Does nothing about isolation or AV." },
  persist: { tab: 1, br: "r", name: "Persistence", icon: "mut-patch-resistance", cost: 2, req: "patchres", up: "A machine the defender patches is reinfected 20 s later if a neighbour is still yours.", dn: "Needs a neighbour to survive." },
  rootkit: { tab: 1, br: "r", name: "Rootkit", icon: "plan-privilege-escalation", cost: 3, req: "persist", up: "Isolation fails half the time, backup restores fail 40%.", dn: "Slow: nothing here finds new machines." },
};
// One-shot events (Abilities tab): points per use and a long cooldown in game seconds
const LAB_EV = {
  phishwave: { name: "Mass phish", cost: 3, cd: 120, up: "Every open Windows machine jumps +35% toward infection.", dn: "+10 detection, and the AV counts it as two phishing uses." },
  strike: { name: "Zero-day strike", cost: 4, cd: 200, up: "The next attack you launch lands instantly.", dn: "+8 detection, once per 200 s." },
};
// Strain types: tm = attack time multiplier, nz = noise multiplier, mult = per machine type, ss = self-spread time, dec = detection drain.
// Each type has its own rule on the map: worm = jumps on a timer, lock = ransom countdown, hide = trojan stays hidden, bot = nodes send points, burn = wiper burns.
const LAB_TYPES = {
  worm: { name: "Worm", ic: "🐛", col: "#ff5c8a", icon: "mut-fast-spread", pts: 3, tm: 0.85, nz: 1.3, mult: { laptop: 0.85 }, ss: 0.6, dec: 1, worm: 1, line: "Jumps on its own",
    how: "Every 20 s it jumps into a linked machine by itself (+60%, up to 90%); a delivery method finishes it. A ring on the map counts down to the next jump.", good: "Spreads while you plan; attacks 15% faster.", bad: "Loud: 30% more noise and +4 detection per jump." },
  ransom: { name: "Ransomware", ic: "🔒", col: "#ffb020", icon: "plan-ransomware", pts: 4, tm: 1.25, nz: 1, mult: { drive: 0.8 }, ss: 1, dec: 1, lock: 30, line: "Locks, then cashes in",
    how: "Each machine it takes shows a lock and a 30 s countdown. At zero it is encrypted for good: +3 points, patch set back 7%.", good: "The biggest payouts in the game.", bad: "No point up front; a cure before zero loses it. 25% slower." },
  trojan: { name: "Trojan", ic: "👁", col: "#94a3b8", icon: "mut-stealth", pts: 3, tm: 1.1, nz: 0.45, mult: { laptop: 0.8, vm: 1.25 }, ss: 1.2, dec: 2, hide: 1, line: "Hides until triggered",
    how: "Machines it takes turn grey and hidden: the defender cannot patch, isolate or restore them until you press Trigger.", good: "Half the noise; Trigger pays +2 points per hidden machine.", bad: "Hidden machines earn nothing; Trigger adds 4 detection each." },
  botnet: { name: "Botnet", ic: "📡", col: "#38bdf8", icon: "mut-iot-exploit", pts: 3, tm: 1, nz: 1, mult: { vm: 0.75, host: 0.8, drive: 0.8, laptop: 1.3 }, ss: 1, dec: 1, bot: 1, line: "Nodes feed you points",
    how: "Every server, storage box and IoT device you hold sends +1 point every 20 s, drawn as gold threads on the map.", good: "Servers and storage 20-25% faster.", bad: "Laptops 30% slower; each point sent adds 1 detection." },
  wiper: { name: "Wiper", ic: "🔥", col: "#ff7a45", icon: "plan-zero-day", pts: 3, tm: 0.9, nz: 1, mult: {}, ss: 1, dec: 1, burn: 1, line: "Burns what it takes",
    how: "Burned machines can never be patched or restored, and the fire scorches every linked machine (+30% foothold).", good: "Permanent ground, +2 points per burn.", bad: "+6 detection per burn." },
};
const LAB_NEUTRAL = { tm: 1, nz: 1, mult: {}, ss: 1, dec: 1 };
const LAB_TNAME = { laptop: "laptops", vm: "VMs", router: "routers", switch: "switches", drive: "storage", device: "IoT", host: "the hypervisor" };
const labMatch = m => { const f = o => Object.keys(m).filter(t => o(m[t])).map(t => LAB_TNAME[t]).join(", "); return [f(v => v < 1) && `strong vs ${f(v => v < 1)}`, f(v => v > 1) && `weak vs ${f(v => v > 1)}`].filter(Boolean).join("; "); };
// Delivery vectors the player picks per machine: cost in points, base seconds to infect (scaled by armor, OS and matchup)
// noise = detection points per second while the attack runs; match = rock-paper-scissors: time multiplier per machine type (under 1 is strong, over 1 is weak)
// Each one plays differently: game = the quick skill check before it launches (its result speeds the attack up or slows it down); USB has none but needs no route.
const LAB_VEC = {
  phish: { name: "Phishing email", ic: "✉", col: "#ffd166", game: "pick the bait", cost: 1, time: 50, noise: 0.25, loud: "quiet", ok: n => n.os === "win", match: { laptop: 0.6, vm: 1.2 },
    how: "Read the user and pick the email they would open: right bait runs 2x faster, wrong bait is slow and reported.", do: "Read the user, then pick the email they would open." },
  creds: { name: "Default password", ic: "🔑", col: "#c084fc", game: "lockpick", cost: 0, time: 70, noise: 1.0, loud: "very loud", ok: n => ["router", "switch", "device"].includes(n.type), match: { router: 0.7, switch: 0.8, device: 0.6 },
    how: "Lockpick: stop the swinging needle in the green zone. A first-try hit runs 2.5x faster; three misses are slow and loud.", do: "Press TRY (or Space) while the needle is in the green zone. 3 tries." },
  exploit: { name: "Remote exploit", ic: "⚡", col: "#ff7a45", game: "charge & release", cost: 2, time: 30, noise: 0.7, loud: "loud", ok: () => true, match: { vm: 0.85, host: 0.9, laptop: 1.5, drive: 1.3 },
    how: "Charge the payload and release it in the sweet spot for 2.5x speed. Overcharge and it crashes: slow and loud.", do: "Press CHARGE, then RELEASE (or Space) inside the green zone. Don't let it fill." },
  usb: { name: "Dropped USB stick", ic: "💾", col: "#34d399", game: "drop & wait", cost: 1, time: 60, noise: 0.3, loud: "quiet", ok: n => ["laptop", "device", "drive"].includes(n.type), match: { drive: 0.6, laptop: 0.9, device: 0.8 },
    how: "No route and no game: someone plugs it in. Slow, but when it lands it spreads to linked laptops, IoT and storage (+30%)." },
};
const LAB_BAIT = [{ b: "Invoice #4471 is overdue", h: "pays the team's invoices" }, { b: "Your parcel could not be delivered", h: "orders parcels to the office" }, { b: "Security alert: reset your password", h: "a careful admin who changes passwords often" }];
const LAB_HELP = [["Create your strain", "Pick a malware type (each spreads its own way), your first delivery method and patient zero."],
  ["Take machines", "Click a glowing machine next to one you hold and pick a delivery method (each plays its own quick game), or break in by hand: rotate the rings until every node connects."],
  ["Win the race", "Take every machine, then the gold hypervisor, before PATCH reaches 100%. Noise raises DETECTION and the defender fights back."]];
const LAB_HELPED = "tether-lab-helped";
// Defender stages: each one opens when detection crosses its mark (and closes again if you lie low long enough)
const LAB_THR = [20, 40, 55, 70, 88];
const LAB_STAGE = ["SOC alerted: patching speeds up", "AV signature updates: your most-used delivery method gets blocked", "Isolation: infected machines are cut off", "Backup restores: machines are cured clean", "EMERGENCY RESPONSE: attacks slowed, patching surges"];
const LAB_HANDCD = 45, LAB_HANDS = 5; // attacks at once; seconds between by-hand bursts; bursts per run
const lshort = s => s.length > 16 ? s.slice(0, 15) + "…" : s;

// Nodes and links from the snapshot lists the other pages already load. The router links to everything; VMs also link to the host; the first drive is the host's datastore.
async function labGraph() {
  try {
    const [ms, hvs, sts, nws, vm] = await Promise.all([getMachines(), api("api/hypervisors"), api("api/storage"), api("api/network"), api("api/vm-map").catch(() => ({}))]);
    const osOf = m => { const o = (m.hello || {}).os || m.os || ""; return /windows/i.test(o) ? "win" : /linux/i.test(o) ? "linux" : "iot"; };
    const hosted = m => vm[m.name.toLowerCase().split(".")[0]];
    const vms = ms.filter(m => hosted(m) || m.kind === "vm"), rest = ms.filter(m => !vms.includes(m));
    if (!hvs.length) return LAB_DEMO;
    const nodes = [{ id: "r", name: nws.length ? nws[0].name : "Router", type: "router", os: "linux" }, { id: "h", name: hvs[0].name, type: "host", os: "linux" },
      ...vms.slice(0, 3).map(m => ({ id: "m" + m.id, name: m.name, type: "vm", os: osOf(m) })),
      ...sts.slice(0, 2).map(s => ({ id: "s" + s.id, name: s.name, type: "drive", os: "linux" })),
      ...nws.slice(1, 2).map(s => ({ id: "n" + s.id, name: s.name, type: "switch", os: "linux" })),
      ...rest.slice(0, 3).map(m => ({ id: "m" + m.id, name: m.name, type: osOf(m) === "win" ? "laptop" : "device", os: osOf(m) }))].slice(0, 9);
    if (nodes.length < 6) return LAB_DEMO;
    const edges = []; let dr = true;
    for (const n of nodes.slice(2)) { edges.push(["r", n.id]); if (n.type === "vm") edges.push(["h", n.id]); if (n.type === "drive" && dr) { edges.push(["h", n.id]); dr = false; } }
    if (!edges.some(e => e.includes("h"))) edges.push(["r", "h"]);
    return { nodes, edges };
  } catch { return LAB_DEMO; }
}

function showLab() {
  setNav("lab"); clearInterval(timer);
  const cv = h("canvas", { width: 960, height: 560, style: "width:100%;display:block;border:1px solid var(--line);border-radius:10px;background:#060a12;touch-action:manipulation" });
  const panel = h("div", { class: "labside" });
  const ov = h("div", { style: "position:absolute;inset:0;display:none;overflow:auto;background:#050a14ee;border-radius:10px" });
  app.replaceChildren(h("div", { class: "labrow" }, h("div", { class: "labview" }, h("div", { class: "labin" }, cv, ov)), panel)); // viewport fills the width; the panel matches its height and scrolls
  labPlay(cv, panel, ov);
}

// World view: each site is a dotted "continent" on a dark map, machines glow inside it, infection travels along the links as packets.
const LAB_ZONES = { edge: { cx: 140, cy: 300, rx: 110, ry: 150, label: "Edge network" }, end: { cx: 430, cy: 178, rx: 175, ry: 92, label: "Endpoints & IoT" }, store: { cx: 430, cy: 420, rx: 175, ry: 82, label: "Storage" },
  comp: { cx: 715, cy: 300, rx: 105, ry: 190, label: "Compute cluster" }, core: { cx: 885, cy: 300, rx: 60, ry: 90, label: "Hypervisor" } };
const LAB_ZONE_OF = { router: "edge", switch: "edge", laptop: "end", device: "end", drive: "store", vm: "comp", host: "core" };
const LAB_FILLER = [n => `Helpdesk: users say ${n} feels slow today`, n => `SOC analyst opens a ticket about odd traffic near ${n}`, n => `${n} rebooted for updates`, n => `Vendor bulletin mentions a bug that affects ${n}`, n => `Night shift notices ${n} fans spinning loudly`];
const LAB_TIPS = ["Pick a level and a difficulty, press Play, then create your strain", "Click a glowing machine next to one you hold, then pick how to deliver your strain", "Phishing is quiet, exploits are fast, default passwords are free but loud: noise speeds up the patch",
  "Routers are gateways: take one and its whole subnet opens up", "Evolve an OS exploit and your strain spreads to that OS on its own", "Tap the gold bubbles for points", "The hypervisor is the boss: it opens when the rest of the lab is yours"];

async function labPlay(cv, panel, ov) {
  const g = cv.getContext("2d"), W = 960, H = 560, css = getComputedStyle(document.body), col = (n, d) => css.getPropertyValue(n).trim() || d;
  const C = { bg: col("--bg", "#14161a"), card: col("--card", "#1c1f26"), line: col("--line", "#444"), text: col("--text", "#eee"), ok: col("--ok", "#3fb950"), bad: col("--bad", "#e5484d"), warn: col("--warn", "#e5c322"), accent: col("--accent", "#4c8dff") };
  const RED = "#ff3b5c", CYAN = "#38bdf8", ICE = "#bfe9ff", GOLD = "#ffb020", BG = "#060a12";
  const live = await labGraph();
  let N = [], E = [], DOTS = [];
  const byId = id => N.find(n => n.id === id);
  function setup(lv) { // place each machine inside its site's continent and scatter the continent's dots
    const lab = lv.g || live; N = lab.nodes.map(n => ({ ...n, z: LAB_ZONE_OF[n.type], exp: 0, armor: LAB_HARD(n) ? 2.5 : n.type === "vm" ? 1.4 : 1 })); E = lab.edges; DOTS = [];
    for (const [k, z] of Object.entries(LAB_ZONES)) {
      const ns = N.filter(n => n.z === k); if (!ns.length) continue;
      const c = Math.max(1, Math.min(Math.ceil(Math.sqrt(ns.length * z.rx / z.ry)), Math.floor(1.5 * z.rx / 100))), r = Math.ceil(ns.length / c); // columns at least 100 px apart so names don't collide
      ns.forEach((n, i) => { n.x = z.cx - z.rx * 0.75 + z.rx * 1.5 * (i % c + 0.5) / c; n.y = z.cy - z.ry * 0.7 + z.ry * 1.4 * (Math.floor(i / c) + 0.5) / r; });
      for (let y = z.cy - z.ry; y < z.cy + z.ry; y += 9) for (let x = z.cx - z.rx; x < z.cx + z.rx; x += 9) {
        const j = Math.abs(Math.sin(x * 12.9898 + y * 78.233) * 43758.5453 % 1); // fixed noise: ragged coastline, same every load
        if (((x - z.cx) / z.rx) ** 2 + ((y - z.cy) / z.ry) ** 2 < 1 - 0.3 * j) DOTS.push({ x, y, k, p: j * 6 });
      }
    }
  }
  setup(LAB_LEVELS[0]);
  for (const k in LAB_ICON) for (const st of ["clean", "infected", "destroyed"]) limg(`node_${LAB_ICON[k]}_${st}`);
  for (const k of ["virus", "anim_vm_crumble", ...Object.values(LAB_TRAIT)]) limg(k);
  const nb = id => E.filter(e => e.includes(id)).map(e => e[0] === id ? e[1] : e[0]);
  const rnd = (a, b) => a + Math.random() * (b - a), pick = a => a[Math.floor(Math.random() * a.length)];
  let cfg = {}; try { cfg = JSON.parse(localStorage.getItem(LAB_SAVE) || "{}"); } catch { /* no saved strain */ }
  let cleared = []; try { cleared = JSON.parse(localStorage.getItem(LAB_CLEAR) || "[]"); } catch { /* none cleared */ }
  const PL = { type: LAB_TYPES[cfg.type] ? cfg.type : "worm", vec: LAB_VEC[cfg.vec] ? cfg.vec : "phish", entry: cfg.entry || null, name: cfg.name || "", lvl: 0, diff: 1 };
  const upCost = (st, k) => LAB_UP[k].cost + st.own.size; // every upgrade you own makes the next one dearer: you cannot buy the whole tree
    const mkS = (phase, diff, inf, pts, own) => ({ phase, inf: new Set(inf), dead: new Set(), fx: {}, pts, own: new Set(own), lv: LAB_LEVELS[PL.lvl], def: 0, cureAt: 20, bot: 0, diff, msg: "", msgT: 0, M: null, end: "",
    pk: [], cd: {}, bub: [], bt: phase === "title" ? 0 : 4, fl: [], day: 0, spd: 1, news: [], tk: null, wave: null, shake: 0, flash: null, ring: {}, cool: {}, hostHint: false, atk: {}, sel: null, hand: 0,
    evAt: {}, wipeAt: 0, strike: false, re: [], sv: null, ty: null, name: "", det: 0, stage: 0, sigLvl: {}, use: {}, iso: {}, t: 0, tAv: 0, tIso: 0, tBk: 0, low: 0, lowCd: 0, hands: LAB_HANDS, paid: {}, q: {}, pre: null, lock: {}, hid: new Set(), wormT: 20, wormTo: null, thr: [] });
  let S = mkS("title", 0, [], 0, []), last = performance.now(), tab = 0, btns = [], lastPK = "", help = false;
  const curable = id => !S.hid.has(id) && !(T().burn && S.dead.has(id)); // hidden trojans and burned machines are out of the defender's reach
  const T = () => S.ty || LAB_NEUTRAL;
  const motes = Array.from({ length: 45 }, () => ({ x: rnd(0, W), y: rnd(0, H), vx: rnd(-6, 6), vy: rnd(-4, 4), r: rnd(0.5, 1.8) }));
  const has = k => S.own.has(k);
  const power = n => (has("spread") ? 1.4 : 1) * (has(n.os) ? 1.4 : 1) / LAB_RES[n.os] / T().tm / (T().mult[n.type] || 1);
  const noise = () => (has("stealth") ? 0.65 : 1) * (has("spread") ? 1.3 : 1) * T().nz * (has("parallel") ? 1.15 : 1), maxAtk = () => has("parallel") ? 3 : 2;
  // seconds to take a machine: base x armor x matchup x AV signatures (each update +40%) x emergency slow-down; the hypervisor boss is tougher on harder levels
  const atkTime = (n, k) => LAB_VEC[k].time * (S.q[n.id] || 1) * n.armor * (LAB_VEC[k].match[n.type] || 1) * (S.sv === k ? 0.75 : 1) * (1 + 0.4 * (S.sigLvl[k] || 0)) / power(n) * (S.stage >= 5 ? 1 / 0.6 : 1) * (n.type === "host" ? 2.2 * S.lv.boss : 1);
  const immune = n => performance.now() - (S.cool[n.id] || -1e9) < 10000; // freshly patched machines are immune for 10 s
  const isol = id => (S.iso[id] || 0) > S.t, src = id => S.inf.has(id) && !isol(id); // an isolated machine cannot launch or spread anything
  const say = t => { S.msg = t; S.msgT = 4; };
  const news = t => { S.news.push(t); if (S.news.length > 6) S.news.shift(); };
  const gain = v => { S.pts += v; renderPanel(); };
  const boom = (c, t = 0.35, sh = 0) => { S.flash = { c, t }; S.shake = Math.max(S.shake, sh); };
  const left = () => N.filter(x => x.type !== "host" && !S.inf.has(x.id)).length;
  const locked = n => n.type === "host" && left() > (has("zeroday") ? 2 : 0);
  const open = n => !S.inf.has(n.id) && ((has("priv") && [...S.inf].some(src)) || nb(n.id).some(src));
  const buy = (st, k) => { const u = LAB_UP[k], c = upCost(st, k); if (st.pts >= c && !st.own.has(k) && (!u.req || st.own.has(u.req)) && !brLock(st, k) && !grpFull(st, k)) { st.own.add(k); st.pts -= c; st.paid[k] = c; } };
  const sell = (st, k) => { if (![...st.own].some(o => LAB_UP[o].req === k)) { st.own.delete(k); st.pts += st.paid[k] || LAB_UP[k].cost; } }; // refund, unless another upgrade needs it

  const brLock = (st, k) => { const b = LAB_UP[k].br; return !!b && [...st.own].some(o => LAB_UP[o].br && LAB_UP[o].br !== b); };
  const grpFull = (st, k) => !!LAB_UP[k].grp && [...st.own].filter(o => LAB_UP[o].grp === LAB_UP[k].grp).length >= 2;
  const avail = k => !S.own.has(k) && (!LAB_UP[k].req || S.own.has(LAB_UP[k].req)) && !brLock(S, k) && !grpFull(S, k);
  const evReady = k => (S.evAt[k] || 0) <= S.t;
  function fireEvent(k) {
    const e = LAB_EV[k]; if (S.pts < e.cost || !evReady(k) || S.phase !== "map") return; S.pts -= e.cost; S.evAt[k] = S.t + e.cd;
    if (k === "phishwave") { for (const n of N) if (open(n) && n.os === "win" && !locked(n)) n.exp = Math.min(90, n.exp + 35); S.use.phish = (S.use.phish || 0) + 2; S.det += 10; boom(RED, 0.3, 0.2); news("Mass phish: every reachable Windows machine is partly compromised."); }
    else { S.strike = true; S.det += 8; news("Zero-day armed: your next attack lands instantly."); }
    renderPanel();
  }
  function logWipe() { if (S.pts < 1 || S.wipeAt > S.t) return; S.pts -= 1; S.wipeAt = S.t + 60; S.det = Math.max(0, S.det - 25); news("Logs wiped: detection down 25."); renderPanel(); }
  const mk = (st, ...kids) => h("div", { style: st }, ...kids);
  // One card layout for every option in the game (side panel, create screen, help): .labk in a .labg grid, same padding, fonts and button height everywhere.
  const kcard = (o, ...kids) => h(o.fn ? "button" : "div", { class: "labk" + (o.on ? " on" : ""), style: o.col ? `--k:${o.col}` : "", onclick: o.fn }, ...kids);
  const khead = (pic, name, right) => h("div", { class: "hd" }, !pic ? "" : typeof pic === "string" ? h("span", { class: "ic" }, pic) : h("img", { src: limg(pic.i).src, width: 28, height: 28, alt: "" }), h("b", {}, name), ...(right ? [right] : []));
  const kline = (cls, t) => h("div", { class: cls }, t);
  function upCard(k) { // one option: cost, one upside, one downside
    const u = LAB_UP[k], c = upCost(S, k), ok = S.pts >= c;
    return kcard({ on: ok, col: C.accent }, khead({ i: u.icon }, u.name, h("button", { class: "primary", disabled: !ok, onclick: () => { buy(S, k); renderPanel(); } }, `${c} ◆`)), kline("ok", "+ " + u.up), kline("bad", "− " + u.dn));
  }
  function upList(tab) { // only what you can buy now or soon; the rest is counted, not listed
    const keys = Object.keys(LAB_UP).filter(k => LAB_UP[k].tab === tab), own = keys.filter(k => S.own.has(k)), av = keys.filter(avail), show = av.filter(k => S.pts >= upCost(S, k) - 2), locked = keys.filter(k => !S.own.has(k) && brLock(S, k)).length;
    const br = [...S.own].map(k => LAB_UP[k].br).find(Boolean);
    return [...(tab === 1 ? [kline("mu", br ? `Branch: ${LAB_BR[br]} (the others are locked for this run).` : "Pick one branch: your first purchase locks the other two.")] : []),
      ...(own.length ? [h("div", { class: "labbar" }, ...own.map(k => h("button", { disabled: [...S.own].some(o => LAB_UP[o].req === k), title: "Refund", onclick: () => { sell(S, k); renderPanel(); } }, `${LAB_UP[k].name} ✕`)))] : []),
      ...show.map(upCard), kline("mu", `${av.length - show.length} more need points${locked ? `, ${locked} locked by your branch` : ""}.`)];
  }
  const vecCard = (k, o = {}) => { const v = LAB_VEC[k], sg = S.sigLvl[k] ? Math.round(S.sigLvl[k] * 40) : 0;
    return kcard({ col: v.col, ...o }, khead(v.ic, v.name, h("span", { class: "mu" }, `${v.cost} ◆`)), kline("tag", `${v.game} · ${v.loud}`), ...(o.short ? [] : [kline("", v.how)]), kline("mu", labMatch(v.match)), ...(sg ? [kline("bad", `AV has blocked it: ${sg}% slower`)] : [])); };
  const typeCard = (k, o = {}) => { const t = LAB_TYPES[k];
    return kcard({ col: t.col, ...o }, khead(t.ic, t.name, h("span", { class: "mu" }, `${t.pts} ◆`)), kline("tag", t.line), kline("", t.how), kline("ok", "+ " + t.good), kline("bad", "− " + t.bad)); };
  function sidePanel() {
    const ty = S.ty || LAB_NEUTRAL, tabs = h("div", { class: "labbar tabs" }, ...LAB_TABS.map((t, i) => h("button", { class: i === tab ? "primary" : "", onclick: () => { tab = i; renderPanel(); } }, t)));
    let body = [];
    if (tab === 0) body = [kline("mu", "Click a glowing machine, then pick a delivery method. The defender learns whatever you lean on."), ...Object.keys(LAB_VEC).map(k => vecCard(k, { short: 1 })), ...upList(0)];
    else if (tab === 1) body = [...upList(1), kline("sub", "One-shot events"), ...Object.keys(LAB_EV).map(k => { const e = LAB_EV[k], ok = S.pts >= e.cost && evReady(k);
      return kcard({ on: ok, col: C.accent }, khead("", e.name, h("button", { class: "primary", disabled: !ok, onclick: () => fireEvent(k) }, evReady(k) ? `${e.cost} ◆` : "cooling")), kline("ok", "+ " + e.up), kline("bad", "− " + e.dn)); })];
    else body = [kline("sub", `Detection ${Math.round(S.det / 5) * 5}%`), kline("mu", S.stage < 5 ? `Next: stage ${S.stage + 1} at ${LAB_THR[S.stage]}% — ${LAB_STAGE[S.stage]}` : "The defender is at full emergency response."),
      ...LAB_STAGE.map((t, i) => kline(i < S.stage ? "bad" : "mu", `${i < S.stage ? "●" : "○"} ${i + 1} (${LAB_THR[i]}%) ${t}`)),
      kline("", "Signatures: " + (Object.keys(S.sigLvl).filter(k => S.sigLvl[k]).map(k => `${LAB_VEC[k].name} −${Math.round(S.sigLvl[k] * 40)}%`).join(", ") || "none yet")),
      kline("", "Isolated: " + (N.filter(n => isol(n.id)).map(n => n.name).join(", ") || "none")),
      h("div", { class: "labbar" }, h("button", { disabled: S.low > 0 || S.lowCd > 0, onclick: lieLow, title: "Attacks pause 20 s, detection drains fast" }, S.low > 0 ? "Quiet now" : S.lowCd > 0 ? "Lie low (cooling)" : "Lie low (free)"),
        ...(has("logwipe") ? [h("button", { disabled: S.pts < 1 || S.wipeAt > S.t, onclick: logWipe }, S.wipeAt > S.t ? "Log wipe (cooling)" : "Log wipe (1 ◆)")] : []))];
    return mk("", h("div", { class: "hd labtop" }, h("b", {}, S.name), h("span", { style: `color:${GOLD};font-weight:bold` }, `◆ ${S.pts}`)),
      kline("mu", `${ty.ic || ""} ${ty.name}: ${ty.line}`), tabs, ...body);
  }
  function createView() { // Plague Inc style: pick the type, the first delivery method and the entry machine, then name it
    const sec = t => h("div", { class: "labh" }, t), es = N.filter(n => !["router", "host", "drive"].includes(n.type));
    if (!es.some(n => n.id === PL.entry)) PL.entry = es[0].id;
    const save = () => { localStorage.setItem(LAB_SAVE, JSON.stringify({ type: PL.type, vec: PL.vec, entry: PL.entry, name: PL.name })); renderPanel(); };
    const nm = h("input", { value: PL.name, maxlength: 24, placeholder: "Name your strain", oninput: e => { PL.name = e.target.value; } });
    return mk("", h("div", { class: "hd labtop" }, h("h2", {}, "Create your strain"), h("button", { onclick: () => showHelp(true) }, "? How to play")),
      sec("1 · Malware type: how it spreads"), h("div", { class: "labg g5" }, ...Object.keys(LAB_TYPES).map(k => typeCard(k, { on: PL.type === k, fn: () => { PL.type = k; save(); } }))),
      sec("2 · First delivery method (25% faster all run)"), h("div", { class: "labg g4" }, ...Object.keys(LAB_VEC).map(k => vecCard(k, { on: PL.vec === k, fn: () => { PL.vec = k; save(); } }))),
      sec("3 · Patient zero (where you start)"), h("div", { class: "labg" }, ...es.map(n => kcard({ on: PL.entry === n.id, col: GOLD, fn: () => { PL.entry = n.id; save(); } }, khead("", n.name), kline("mu", `${LAB_OS[n.os]} ${LAB_TNAME[n.type] || n.type}${nb(n.id).length > 2 ? " · well connected" : ""}`)))),
      sec("4 · Name it and release it"), h("div", { class: "labbar" }, nm, h("button", { class: "primary", onclick: () => { PL.name = nm.value.trim() || "Unnamed strain"; save(); begin(); } }, "▶ Release it"), h("button", { onclick: () => { S.phase = "title"; renderPanel(); } }, "Back")));
  }
  function helpView() { // three steps, then what makes each delivery method different
    return mk("", h("div", { class: "hd labtop" }, h("h2", {}, "How to play")),
      h("div", { class: "labg g3" }, ...LAB_HELP.map(([t, d], i) => kcard({ col: RED, on: true }, khead(String(i + 1), t), kline("", d)))),
      h("div", { class: "labh" }, "Delivery methods each play differently"),
      h("div", { class: "labg g4" }, ...Object.keys(LAB_VEC).map(k => { const v = LAB_VEC[k]; return kcard({ col: v.col }, khead(v.ic, v.name), kline("tag", v.game), kline("", v.how)); })),
      h("div", { class: "labbar end" }, h("button", { class: "primary", onclick: () => { localStorage.setItem(LAB_HELPED, "1"); showHelp(false); } }, S.phase === "help" ? "Got it: create my strain" : "Got it")));
  }
  function showHelp(on) { help = on; if (!on && S.phase === "help") S.phase = "create"; renderPanel(); }
  function renderPanel() {
    const cr = S.phase === "create" || S.phase === "help" || help, inGame = S.phase === "map" || S.phase === "end" || S.phase === "zin" || S.phase === "zout" || S.phase === "mini";
    cv.parentNode.classList.toggle("form", cr && !inGame); // forms outside a game flow on the page; help during a game sits over the paused map
    ov.style.display = cr ? "block" : "none"; ov.replaceChildren(...(cr ? [help || S.phase === "help" ? helpView() : createView()] : [])); panel.style.display = inGame ? "block" : "none"; panel.replaceChildren(...(inGame ? [sidePanel()] : []));
  }
  function pickLevel(i) { PL.lvl = i; PL.entry = null; setup(LAB_LEVELS[i]); S.pk = []; }
  function begin() { // the strain you created sets points, speed and noise; patient zero is the entry machine you picked
    setup(LAB_LEVELS[PL.lvl]); const es = N.filter(n => !["router", "host", "drive"].includes(n.type)), z = es.find(n => n.id === PL.entry) || es[0], ty = LAB_TYPES[PL.type];
    S = mkS("map", PL.diff, [z.id], ty.pts, []); S.ty = ty; S.sv = PL.vec; S.name = PL.name || "Unnamed strain"; tab = 0; S.hostHint = false;
    news(`Day 1: ${S.name}, a ${ty.name.toLowerCase()}, gets a foothold on ${z.name}.`); boom(RED, 0.4, 0.3); renderPanel();
  }
  function trigger() { const k = S.hid.size; if (!k) return; S.hid.clear(); S.det += 4 * k; gain(2 * k); boom(RED, 0.4, 0.3); news(`Trojan triggered: ${k} hidden machine${k > 1 ? "s" : ""} wake up. +${2 * k} points, +${4 * k} detection.`); }
  function lieLow() { S.low = 20; S.lowCd = 60; news("Lying low for 20 s: your attacks pause and detection drains fast."); }
  function lose(t) { S.phase = "end"; S.end = t; boom(CYAN, 0.6, 0.4); renderPanel(); }
  function infect(n, how) { // a machine falls: +1 point (ransomware destroys it for +3 and sets the patch back); the hypervisor ends the run
    S.inf.add(n.id); delete S.atk[n.id]; n.exp = 0; S.ring[n.id] = performance.now(); S.det += 3 + (has("lateral") ? 2 : 0); boom(RED, 0.18);
    if (n.type === "host") { for (const x of N) { S.inf.add(x.id); S.dead.add(x.id); } S.phase = "end"; S.end = `Hypervisor down. ${S.lv.name} is ransomed (on screen only). Outbreak complete.`; boom(RED, 0.9, 1);
      if (!cleared.includes(PL.lvl)) { cleared.push(PL.lvl); localStorage.setItem(LAB_CLEAR, JSON.stringify(cleared)); } return renderPanel(); }
    delete S.q[n.id]; const ty = T();
    if (ty.burn) { S.dead.add(n.id); if (n.type === "vm") S.fx[n.id] = performance.now(); S.pts += 2; S.det += 6; for (const x of nb(n.id).map(byId)) if (!S.inf.has(x.id) && x.type !== "host") x.exp = Math.min(90, x.exp + 30);
      news(`${n.name} burned ${how}: +2 points, +6 detection, the fire scorches its neighbours.`); }
    else if (ty.lock) { S.lock[n.id] = S.t + ty.lock; news(`${n.name} locked ${how}: it pays +3 points in ${ty.lock} s unless the defender cures it first.`); }
    else if (ty.hide) { S.hid.add(n.id); news(`${n.name} taken quietly ${how}. It is hidden until you Trigger.`); }
    else { S.pts += 1; news(`${n.name} infected ${how}. +1 point.`); }
    spreadFrom(n);
    if (!S.hostHint) { const hv = N.find(x => x.type === "host"); if (hv && !locked(hv)) { S.hostHint = true; news(`ALERT: ${hv.name} is exposed. Attack it to start the boss fight.`); } }
    renderPanel();
  }
  function spreadFrom(n) { // Lateral movement: linked clean nodes start half infected
    if (has("lateral")) for (const x of nb(n.id).map(byId)) if (!S.inf.has(x.id) && x.type !== "host") x.exp = Math.max(x.exp, 50);
  }
  function cure(x, by) { if (has("persist") && by.includes("patched")) S.re.push({ id: x.id, at: S.t + 20 });
    if (S.lock[x.id]) { delete S.lock[x.id]; news(`Ransom payout on ${x.name} lost.`); }
    S.inf.delete(x.id); S.dead.delete(x.id); delete S.fx[x.id]; delete S.atk[x.id]; S.cool[x.id] = performance.now(); news(`${by} ${x.name}: it is clean and immune for a while.`);
    if (!S.inf.size) lose("Wiped out: the defenders cured every machine your strain held."); }
  function patchWave() { // every 20% of patch progress a patch sweeps the map: half-infected machines lose half their progress and some infected machines are cured
    S.wave = 0; boom(CYAN, 0.3, 0.3);
    for (const n of N) if (!S.inf.has(n.id)) n.exp /= 2;
    for (let k = LAB_DIFF[S.diff].cure + (S.stage >= 5 ? 1 : 0); k-- && S.phase !== "end";) {
      const c = [...S.inf].filter(curable); if (!c.length) break;
      if (has("patchres") && Math.random() < 0.4) { news("Defender pushed a patch, but your strain resisted it."); continue; }
      cure(byId(pick(c)), "Defender patched");
    }
    renderPanel();
  }
  function defend(sd) { // the defender reacts to what you do: stages open as detection rises, and each one adds a counter
    while (S.stage < 5 && S.det >= LAB_THR[S.stage]) { S.stage++; news(`DEFENDER STAGE ${S.stage}: ${LAB_STAGE[S.stage - 1]}`); boom(CYAN, 0.4, 0.3); renderPanel(); }
    while (S.stage > 0 && S.det < LAB_THR[S.stage - 1] - 15) { S.stage--; news(`Detection fell to ${Math.round(S.det)}%: the defender stands down to stage ${S.stage}.`); renderPanel(); }
    if (S.stage >= 2 && (S.tAv += sd) >= 40) { // sign the most-used delivery method since the last update
      S.tAv = 0; const k = Object.keys(S.use).sort((a, b) => S.use[b] - S.use[a])[0];
      if (k) { S.sigLvl[k] = (S.sigLvl[k] || 0) + (has("lotl") ? 0.5 : 1); news(`AV signature update: ${LAB_VEC[k].name} is now ${Math.round(S.sigLvl[k] * 40)}% slower.`); renderPanel(); } S.use = {};
    }
    if (S.stage >= 3 && (S.tIso += sd) >= 35) { S.tIso = 0; const c = [...S.inf].filter(x => !isol(x) && curable(x)); if (c.length) { const x = byId(pick(c)); if (has("rootkit") && Math.random() < 0.5) news(`${x.name} was about to be isolated, but your rootkit kept the link alive.`); else { S.iso[x.id] = S.t + 25; news(`Defender isolated ${x.name} from the network for 25 s.`); } } }
    if (S.stage >= 4 && (S.tBk += sd) >= 30) { S.tBk = 0; const c = [...S.inf].filter(curable), d = c.filter(x => S.dead.has(x)); if (c.length) { if (has("rootkit") && Math.random() < 0.4) news("A backup restore failed: your rootkit survived it."); else cure(byId(pick(d.length ? d : c)), "Backup restore cleaned"); } }
  }
  function endBurst(M) { // the break-in puzzle is a short burst with a capped payoff: a push toward the machine, never a takeover
    cv.style.touchAction = "manipulation"; const n = M.n, push = Math.round(40 * Math.max(0, prog(M)) * (has("burst") ? 1.5 : 1)); n.exp = Math.min(90, n.exp + push); S.det += 4; S.hands--;
    news(push ? `Break-in burst on ${n.name}: +${push}% foothold. Finish it with a delivery method.` : `Burst on ${n.name} got nowhere. Detection up.`); zoomOut(n, push > 0, push ? `+${push}% FOOTHOLD` : "REPELLED"); renderPanel();
  }
  const zoomOut = (n, ok, label) => { S.phase = "zout"; S.Z = { n, t: 0, ok, label }; };
  function start(n) {
    S.phase = "zin"; S.Z = { n, t: 0 }; S.sel = null; S.hand = LAB_HANDCD * (has("burst") ? 0.5 : 1); S.mic = micInit(n); renderPanel(); const tm = has("spread") ? 1.2 : 1;
    if (n.armor > 2) { // fill-it-up: tapping a tank flips it and its neighbours; scrambled from solved, so always solvable
      const cells = Array(16).fill(true), flip = i => { for (const j of [i, i % 4 ? i - 1 : -1, i % 4 < 3 ? i + 1 : -1, i - 4, i + 4]) if (j >= 0 && j < 16) cells[j] = !cells[j]; };
      do { cells.fill(true); for (let k = Math.max(2, Math.min(8, Math.round(7 / power(n)))); k--;) flip(Math.floor(Math.random() * 16)); } while (cells.every(Boolean));
      S.M = { n, kind: "fill", cells, flip, c0: cells.filter(Boolean).length, t: 18 * tm, tmax: 18 * tm };
    } else { // link: turn data rings until one lit path runs from the core to the target port. Built as a solved chain, then scrambled, so it always has a solution.
      const R = [], boss = n.type === "host", t = (boss ? 30 : LAB_DIFF[S.diff].lt) * tm; let at = 0; // at: the slot the signal leaves on
      for (let i = boss ? 5 : LAB_DIFF[S.diff].rings; i--;) {
        const p = Math.floor(Math.random() * 8), d = pick([-3, -2, -1, 1, 2, 3]), s = (at - p + 8) % 8, dec = [1, 2, 3, 4, 5, 6, 7].map(k => (p + k) % 8).sort(() => Math.random() - 0.5).slice(0, 2);
        R.push({ p, d, s, dec, rot: (s + 1 + Math.floor(Math.random() * 7)) % 8 }); at = (at + d + 8) % 8; // rot never starts on its answer
      }
      for (const r of R) r.vis = r.rot;
      console.assert(linked({ R: R.map(r => ({ ...r, rot: r.s })) }) === R.length, "link puzzle generated without a solution");
      S.M = { n, kind: "link", R, e: at, sel: 0, t, tmax: t }; cv.style.touchAction = "none"; // drags turn rings instead of scrolling the page
    }
  }
  // Link puzzle: ring i's inner port sits at slot p+rot, its outer port d slots round; ring i is linked when its inner port meets the signal coming out of ring i-1 (the core sends on slot 0).
  const LK = { x: W / 2, y: 330, r0: 46, r1: 192 }, slotA = s => -Math.PI / 2 + s * Math.PI / 4, mod8 = v => (v % 8 + 8) % 8;
  const linked = M => { let at = 0, c = 0; for (const r of M.R) { if (mod8(r.p + r.rot) !== at) break; at = mod8(r.p + r.d + r.rot); c++; } return c; };
  const ringOf = (M, x, y) => { const d = Math.hypot(x - LK.x, y - LK.y); return d < LK.r0 - 10 || d > LK.r1 + 24 ? -1 : Math.min(M.R.length - 1, Math.max(0, Math.floor((d - LK.r0) / ((LK.r1 - LK.r0) / M.R.length)))); };
  function turn(M, i, k) { // k steps clockwise; once the selected ring links, the selection moves out to the next unlinked ring
    if (M.won || i < 0) return; M.R[i].rot += k; M.sel = i; const c = linked(M);
    if (c === M.R.length) { M.won = 1.2; boom(RED, 0.3, 0.25); } else if (c > i) M.sel = c;
  }
  // Micron view: the machine under a microscope. Process cells drift, your strain particles swarm and turn them red, defender antibodies hunt the particles.
  const LAB_PROC = { router: ["dnsmasq", "iptables", "sshd", "ntpd"], switch: ["stp", "lldpd", "snmpd", "vlan"], laptop: ["explorer.exe", "outlook.exe", "svchost.exe", "chrome.exe"], vm: ["sshd", "nginx", "postgres", "cron"],
    drive: ["zfs", "smbd", "nfsd", "iscsid"], device: ["busybox", "telnetd", "mqtt", "httpd"], host: ["qemu-kvm", "libvirtd", "vmx", "ksmd"] };
  const LAB_FLUID = { win: "#0a2240", linux: "#08332b", iot: "#33260a" };
  const micInit = n => ({ n, cells: Array.from({ length: 9 }, (_, i) => ({ x: rnd(90, W - 90), y: rnd(130, H - 90), r: rnd(30, 56), vx: rnd(-14, 14), vy: rnd(-10, 10), p: rnd(0, 6), s: LAB_PROC[n.type][i % 4], inf: 0 })), str: [], ab: [], pop: [] });
  const prog = M => !M ? 0 : M.kind === "link" ? linked(M) / M.R.length : (M.cells.filter(Boolean).length - M.c0) / (16 - M.c0);
  const edge = () => Math.random() < 0.5 ? { x: Math.random() < 0.5 ? -10 : W + 10, y: rnd(60, H - 30) } : { x: rnd(0, W), y: Math.random() < 0.5 ? 50 : H + 10 };
  function micUpdate(dt) {
    const m = S.mic; if (!m) return;
    for (const c of m.cells) { c.x += c.vx * dt; c.y += c.vy * dt; if (c.x < c.r || c.x > W - c.r) c.vx *= -1; if (c.y < 60 + c.r || c.y > H - 30 - c.r) c.vy *= -1; }
    const pr = S.phase === "zout" && S.Z.ok ? 1 : prog(S.M);
    if (m.str.length < 8 + 40 * pr && Math.random() < dt * 25) m.str.push({ ...edge(), c: pick(m.cells), w: rnd(0, 6) });
    if (m.ab.length < 2 + S.def / 10 && Math.random() < dt * 3) m.ab.push({ ...edge(), a: 0 });
    for (const p of m.str) { // swim to a cell, then cling to its membrane and infect it
      const dx = p.c.x - p.x, dy = p.c.y - p.y, d = Math.hypot(dx, dy) || 1, sp = d > p.c.r ? 95 : 25;
      p.x += (dx / d * sp + 40 * Math.sin(performance.now() / 200 + p.w)) * dt; p.y += (dy / d * sp + 40 * Math.cos(performance.now() / 230 + p.w)) * dt;
      if (d < p.c.r + 4) p.c.inf = Math.min(1, p.c.inf + dt * 0.04);
    }
    for (const a of m.ab) { // chase the nearest particle; on contact it pops
      let t = null, bd = 1e9; for (const p of m.str) { const d = Math.hypot(p.x - a.x, p.y - a.y); if (d < bd) { bd = d; t = p; } }
      if (!t) continue; a.a = Math.atan2(t.y - a.y, t.x - a.x); a.x += Math.cos(a.a) * 70 * dt; a.y += Math.sin(a.a) * 70 * dt;
      if (bd < 10) { m.str.splice(m.str.indexOf(t), 1); m.pop.push({ x: t.x, y: t.y, l: 0.4 }); }
    }
    for (const q of m.pop) q.l -= dt; m.pop = m.pop.filter(q => q.l > 0);
  }
  function tap(x, y) {
    const M = S.M, n = M.n;
    if (M.kind === "fill") {
      const i = Math.floor((y - 110) / 70) * 4 + Math.floor((x - (W / 2 - 140)) / 70);
      if (x >= W / 2 - 140 && x < W / 2 + 140 && y >= 110 && y < 390) { M.flip(i); if (M.cells.every(Boolean)) endBurst(M); }
      return;
    }
    const i = ringOf(M, x, y); if (i >= 0 && !M.won) M.drag = { i, a: Math.atan2(y - LK.y, x - LK.x), tot: 0, v: M.R[i].vis };
  }
  const onKey = e => {
    if (!cv.isConnected) return removeEventListener("keydown", onKey);
    if (S.pre && e.key === " " && !help) { e.preventDefault(); return preAct(); }
    const M = S.phase === "mini" && S.M.kind === "link" && S.M, k = { ArrowLeft: -1, ArrowRight: 1 }[e.key], j = { ArrowUp: 1, ArrowDown: -1 }[e.key];
    if (M && (k || j)) { e.preventDefault(); if (k) turn(M, M.sel, k); else M.sel = Math.max(0, Math.min(M.R.length - 1, M.sel + j)); }
  };
  addEventListener("keydown", onKey);
  const at = e => { const r = cv.getBoundingClientRect(); return [(e.clientX - r.left) * W / r.width, (e.clientY - r.top) * H / r.height]; };
  cv.onpointermove = e => { // drag a ring round; it follows the finger and snaps to the nearest slot on release
    const D = S.phase === "mini" && S.M.drag; if (!D) return; const [x, y] = at(e), a = Math.atan2(y - LK.y, x - LK.x);
    D.tot += (a - D.a + 3 * Math.PI) % (2 * Math.PI) - Math.PI; D.a = a; S.M.R[D.i].vis = D.v + D.tot / (Math.PI / 4); S.M.sel = D.i;
  };
  cv.onpointerup = cv.onpointercancel = () => { // a drag under ~7 degrees counts as a tap: one step clockwise
    const M = S.phase === "mini" && S.M, D = M && M.drag; if (!D) return; M.drag = null; const r = M.R[D.i];
    turn(M, D.i, Math.abs(D.tot) < 0.12 ? 1 : Math.round(r.vis) - r.rot);
  };
  cv.onpointerdown = e => {
    const [x, y] = at(e);
    const b = btns.find(q => x >= q.x && x <= q.x + q.w && y >= q.y && y <= q.y + q.h); if (b) return b.fn();
    if (S.phase === "mini") { if (e.pointerId !== undefined) cv.setPointerCapture?.(e.pointerId); return tap(x, y); }
    if (S.phase !== "map" || S.pre) return;
    const bi = S.bub.findIndex(q => Math.hypot(q.x - x, q.y - y) < 22);
    if (bi >= 0) { const q = S.bub.splice(bi, 1)[0]; gain(q.v); S.fl.push({ x: q.x, y: q.y, s: `+${q.v} point${q.v > 1 ? "s" : ""}`, l: 1 }); return; }
    const n = N.find(q => Math.hypot(q.x - x, q.y - y) < 30); S.sel = null;
    if (!n || S.inf.has(n.id)) return;
    if (!open(n) && !LAB_VEC.usb.ok(n)) return say("No route yet: you need a foothold on a linked node (or Privilege escalation, or a USB stick on a laptop, IoT or storage).");
    if (locked(n)) return say(`The hypervisor stays patched until ${has("zeroday") ? "only 2 nodes are" : "every other node is"} left.`);
    if (S.atk[n.id]) return say(`${LAB_VEC[S.atk[n.id]].name} on ${n.name} is ${Math.floor(n.exp)}% done.`);
    S.sel = n.id; // opens the attack menu: pick a vector or break in by hand
  };

  function sim(dt) { // world view tick (scaled by the speed buttons): chosen attacks travel link by link, owned OS exploits self-spread slowly, point bubbles
    S.day += dt / 2; S.hand = Math.max(0, S.hand - dt); S.t += dt; S.low = Math.max(0, S.low - dt); S.lowCd = Math.max(0, S.lowCd - dt);
    const shot = (k, a, b, c) => { if ((S.cd[k] = (S.cd[k] ?? 0) - dt) <= 0) { S.cd[k] = 1.6; S.pk.push({ a, b, t: 0, c }); } };
    for (const id of Object.keys(S.atk)) {
      const n = byId(id), k = S.atk[id], v = LAB_VEC[k], s = nb(id).find(src) || (has("priv") && [...S.inf].find(src));
      if (!s && k !== "usb") { delete S.atk[id]; delete S.q[id]; news(`Lost the route to ${n.name}: the ${v.name.toLowerCase()} was dropped.`); continue; }
      if (immune(n) || S.low > 0) continue;
      S.det += dt * v.noise * noise(); if (s) shot(id, s, id, v.col);
      if ((n.exp += dt * 100 / atkTime(n, k)) >= 100) { infect(n, `by ${v.name.toLowerCase()}`);
        if (k === "usb") for (const x of nb(id).map(byId)) if (!S.inf.has(x.id) && v.ok(x)) { x.exp = Math.min(90, x.exp + 30); S.pk.push({ a: id, b: x.id, t: 0, c: v.col }); } } // the stick gets passed on
    }
    for (const n of N) { // worm: an owned OS exploit spreads on its own, slowly, to linked machines of that OS
      if (S.inf.has(n.id) || S.atk[n.id] || n.type === "host" || !has(n.os) || immune(n)) continue;
      const s = nb(n.id).find(src); if (!s || S.low > 0) continue;
      shot("w" + n.id, s, n.id, "#ff8da0"); if ((n.exp += dt * 100 / (90 * T().ss * n.armor / power(n))) >= 100) infect(n, `by self-spread from ${byId(s).name}`);
    }
    for (const q of S.re.filter(q => q.at <= S.t)) { const x = byId(q.id); if (!S.inf.has(x.id) && nb(x.id).some(src)) { S.inf.add(x.id); S.ring[x.id] = performance.now(); news(`Persistence: ${x.name} was reinfected after the patch.`); } }
    S.re = S.re.filter(q => q.at > S.t);
    for (const id of Object.keys(S.lock)) if (S.lock[id] <= S.t) { // ransom countdown hit zero: encrypted for good, pays out
      const x = byId(id); delete S.lock[id]; S.dead.add(id); if (x.type === "vm") S.fx[id] = performance.now(); S.def = Math.max(0, S.def - 7); gain(3); S.fl.push({ x: x.x, y: x.y - 30, s: "+3 ◆ ransom paid", l: 1.5 }); news(`${x.name} encrypted: ransom paid, +3 points, patch set back 7%.`);
    }
    if (T().worm && S.low <= 0) { // worm: picks its next target in advance (ring on the map) and jumps in on a timer
      const ok = n => n && n.type !== "host" && !S.inf.has(n.id) && open(n) && !locked(n) && !immune(n) && (n.exp < 90 || S.atk[n.id]);
      if (!ok(byId(S.wormTo))) { const c = N.filter(ok); S.wormTo = c.length ? pick(c).id : null; S.wormT = Math.max(S.wormT, 8); }
      if (S.wormTo && (S.wormT -= dt) <= 0) { const n = byId(S.wormTo), s = nb(n.id).find(src); S.wormT = 20; S.wormTo = null; S.det += 4; if (s) S.pk.push({ a: s, b: n.id, t: 0, c: T().col });
        n.exp = S.atk[n.id] ? n.exp + 60 : Math.min(90, n.exp + 60); news(`The worm jumped into ${n.name} (${Math.floor(n.exp)}%)${n.exp < 100 && !S.atk[n.id] ? ": send a delivery method to finish it" : ""}.`); if (n.exp >= 100) infect(n, "by a worm jump"); } // alone it only primes machines, so an idle worm can't take the lab
    }
    for (const q of S.thr) q.l -= dt; S.thr = S.thr.filter(q => q.l > 0);
    for (const p of S.pk) p.t += dt * 0.5; S.pk = S.pk.filter(p => p.t < 1);
    for (const q of S.bub) q.l -= dt;
    S.bub = S.bub.filter(q => q.l > 0);
    if ((S.bt -= dt) <= 0) { S.bt = rnd(25, 40); const n = byId(pick([...S.inf])); S.bub.push({ x: Math.min(W - 20, Math.max(20, n.x + rnd(-34, 34))), y: Math.max(64, n.y - rnd(30, 50)), v: Math.random() < 0.15 ? 2 : 1, l: 7, p: rnd(0, 6) }); }
  }
  function update(dt) {
    S.msgT = Math.max(0, S.msgT - dt); S.shake = Math.max(0, S.shake - dt); if (S.flash && (S.flash.t -= dt) <= 0) S.flash = null;
    if (S.wave !== null && (S.wave += dt / 1.6) > 1.2) S.wave = null;
    for (const f of S.fl) { f.y -= 30 * dt; f.l -= dt; } S.fl = S.fl.filter(f => f.l > 0);
    for (const m of motes) { m.x = (m.x + m.vx * dt + W) % W; m.y = (m.y + m.vy * dt + H) % H; }
    if (S.phase === "title") { // attract mode: calm packets wander the map behind the menu
      if ((S.bt -= dt) <= 0 && E.length) { S.bt = 0.3; const e = pick(E), f = Math.random() < 0.5; S.pk.push({ a: e[f ? 0 : 1], b: e[f ? 1 : 0], t: 0, c: CYAN }); }
      for (const p of S.pk) p.t += dt * 0.6; S.pk = S.pk.filter(p => p.t < 1); return;
    }
    if (S.phase === "zin" || S.phase === "zout") { // smooth zoom between map and micron view; the world waits
      micUpdate(dt); if ((S.Z.t += dt / 0.8) < 1) return;
      if (S.phase === "zin") S.phase = "mini";
      else { S.phase = "map"; if (S.Z.ok) S.ring[S.Z.n.id] = performance.now(); S.M = S.mic = null; renderPanel(); }
      return;
    }
    if (S.phase === "mini") micUpdate(dt);
    const M = S.M; if (S.phase !== "mini" && S.phase !== "map" || help) return; // help pauses the game
    if (S.pre) return preTick(dt);
    const sd = S.phase === "map" ? dt * S.spd : dt; // the speed buttons scale the world view; mini games always run in real time
    // Defender patch progress: louder (more machines held, or mid-attack) is faster, Stealth is slower; always ticking, so dawdling loses.
    S.def += sd * 0.075 * (1 + 0.08 * (S.inf.size - S.hid.size)) * (1 + S.det / 60) * (S.stage >= 5 ? 1.6 : 1) * LAB_DIFF[S.diff].def * S.lv.speed;
    S.det = Math.min(100, Math.max(0, S.det + sd * 0.03 * S.own.size - (S.low > 0 ? 2.5 : Object.keys(S.atk).length ? 0 : 0.6 * T().dec * (has("logwipe") ? 2 : 1)) * sd)); defend(sd); if (S.phase === "end") return;
    if ((S.bot += sd) >= (T().bot ? 20 : 8)) { // botnet: every held server, storage box and IoT device sends a point along a gold thread (the IoT exploit does the same for IoT alone)
      S.bot = 0; const ns = N.filter(x => S.inf.has(x.id) && !S.hid.has(x.id) && (T().bot ? ["vm", "drive", "device"].includes(x.type) : has("iot") && x.os === "iot"));
      if (ns.length) { for (const x of ns) { S.thr.push({ x: x.x, y: x.y, l: 1.2 }); S.fl.push({ x: x.x, y: x.y - 30, s: "+1 ◆", l: 1.2 }); } if (T().bot) S.det += ns.length; gain(ns.length); }
    }
    if (S.def >= S.cureAt && S.cureAt < 100) { S.cureAt += 20; patchWave(); if (S.phase === "end") return; }
    if (S.def >= 100) return lose("Patched: the defenders finished their rollout and locked the lab down before you took it all.");
    if (S.phase === "map") return sim(sd);
    if (M.kind === "link") for (const [i, r] of M.R.entries()) if (M.drag?.i !== i) r.vis += (r.rot - r.vis) * Math.min(1, dt * 14);
    if (M.won) { if ((M.won -= dt) <= 0) endBurst(M); return; } // the breach plays out; the clock has stopped
    if ((M.t -= dt) <= 0) return endBurst(M);
  }

  const txt = (s, x, y, size = 13, color = C.text, al = "center", bold = false) => { g.font = `${bold ? "bold " : ""}${size}px sans-serif`; g.fillStyle = color; g.textAlign = al; g.fillText(s, x, y); };
  const lbl = (s, x, y, size, color) => { g.font = `${size}px sans-serif`; g.textAlign = "center"; g.lineJoin = "round"; g.lineWidth = 3; g.strokeStyle = BG; g.strokeText(s, x, y); g.fillStyle = color; g.fillText(s, x, y); };
  function button(x, y, w, hh, label, fn, on = false, accent = CYAN, size = 13) { // canvas button; clicks are matched against the last frame's list
    if (!fn) g.globalAlpha = 0.45; // no action = shown but disabled
    g.beginPath(); g.roundRect(x, y, w, hh, 8); g.fillStyle = on ? accent + "40" : "#0b1220d0"; g.fill(); g.lineWidth = on ? 2 : 1; g.strokeStyle = on ? accent : "#2a3a55"; g.stroke();
    txt(label, x + w / 2, y + hh / 2 + size * 0.36, size, on ? "#fff" : "#c9d6ea", "center", on); g.globalAlpha = 1; if (fn) btns.push({ x, y, w, h: hh, fn });
  }
  function launch(n, k, q = 1) { const v = LAB_VEC[k]; if (S.pts < v.cost && !S.strike) return say(`Not enough points for ${v.name}.`); if (S.strike) { S.strike = false; S.pts -= v.cost; S.sel = null; infect(n, "with a zero-day"); return; } S.pts -= v.cost; S.atk[n.id] = k; S.q[n.id] = q; S.use[k] = (S.use[k] || 0) + 1; S.sel = null; news(`${v.name} launched at ${n.name}.`); renderPanel(); }
  // The skill check before a launch: phishing = pick the bait, default password = lockpick timing, remote exploit = charge and release. The world waits while you play it.
  function prep(n, k) { S.sel = null; if (S.pts < LAB_VEC[k].cost && !S.strike) return say(`Not enough points for ${LAB_VEC[k].name}.`); if (S.strike || !LAB_VEC[k].do) return launch(n, k);
    S.pre = { n, k, t: 0, tries: 3, c: 0, ch: false, z: rnd(0.12, 0.7), miss: 0, ans: [...n.name].reduce((a, c) => a + c.charCodeAt(0), 0) % 3 }; }
  function preDone(q, msg, det = 0) { const p = S.pre; S.pre = null; S.det += det; launch(p.n, p.k, q); say(msg); S.fl.push({ x: p.n.x, y: p.n.y - 40, s: q < 1 ? `${Math.round(1 / q * 10) / 10}x faster` : "slow attack", l: 1.4 }); }
  const needle = p => 0.5 - 0.5 * Math.cos(p.t * (2.6 + 0.5 * S.diff));
  function preAct() { // Space or the big button
    const p = S.pre; if (!p) return;
    if (p.k === "creds") { const x = needle(p); if (x >= p.z && x <= p.z + 0.16) return preDone([0.4, 0.6, 0.8][3 - p.tries], "Lock picked: the default password works.");
      S.det += 2; p.miss = 0.5; if (--p.tries <= 0) preDone(1.4, "Locked out: brute forcing it the slow, loud way.", 6); }
    else if (p.k === "exploit") { if (!p.ch) { p.ch = true; return; } if (p.c >= 0.72 && p.c <= 0.9) preDone(0.4, "Clean hit: the payload lands in the sweet spot."); else preDone(1.15, "Released too early: a weak payload."); }
  }
  function preTick(dt) { const p = S.pre; p.t += dt; p.miss = Math.max(0, p.miss - dt); if (p.k === "exploit" && p.ch && (p.c += dt / 1.3) >= 1) preDone(1.6, "Overcharged: the exploit crashed the service. Slow and loud.", 8); }
  function drawPre() {
    const p = S.pre, v = LAB_VEC[p.k], w = 500, hh = 260, x = W / 2 - w / 2, y = 130;
    g.fillStyle = "#050b16f6"; g.beginPath(); g.roundRect(x, y, w, hh, 10); g.fill(); g.strokeStyle = v.col; g.lineWidth = 2; g.stroke();
    txt(`${v.ic}  ${v.name.toUpperCase()} → ${lshort(p.n.name)}`, x + 18, y + 30, 16, "#fff", "left", true); txt(v.do, x + 18, y + 54, 13, v.col, "left");
    if (p.k === "phish") { txt(`The user on ${lshort(p.n.name)} ${LAB_BAIT[p.ans].h}.`, x + 18, y + 84, 14, "#dbe7ff", "left");
      LAB_BAIT.forEach((b, i) => button(x + 18, y + 100 + i * 44, w - 36, 38, `✉  "${b.b}"`, () => i === p.ans ? preDone(0.5, "They opened it: the attack runs twice as fast.") : preDone(1.5, "Wrong bait: the user reported it. Slow, +5 detection.", 5), false, v.col, 14)); }
    else { const bx = x + 40, bw = w - 80, by = y + 96;
      g.fillStyle = "#1a2438"; g.fillRect(bx, by, bw, 26);
      if (p.k === "creds") { g.fillStyle = C.ok; g.fillRect(bx + bw * p.z, by, bw * 0.16, 26); const nx = bx + bw * needle(p); g.fillStyle = p.miss ? RED : "#fff"; g.fillRect(nx - 2, by - 8, 4, 42);
        txt(`${p.tries} ${p.tries === 1 ? "try" : "tries"} left`, W / 2, by + 60, 14, p.miss ? RED : "#9fb2d0"); }
      else { g.fillStyle = C.ok; g.fillRect(bx + bw * 0.72, by, bw * 0.18, 26); g.fillStyle = RED; g.fillRect(bx + bw * 0.97, by, bw * 0.03, 26); g.fillStyle = v.col; g.globalAlpha = 0.85; g.fillRect(bx, by + 6, bw * p.c, 14); g.globalAlpha = 1;
        txt(p.ch ? `${Math.round(p.c * 100)}% charged` : "Ready", W / 2, by + 60, 14, "#9fb2d0"); }
      button(W / 2 - 110, y + 186, 220, 50, p.k === "creds" ? "TRY  (Space)" : p.ch ? "RELEASE  (Space)" : "CHARGE  (Space)", preAct, true, v.col, 16); }
    button(x + w - 86, y + 12, 70, 30, "Back", () => { S.pre = null; }, false, CYAN, 12);
  }
  function vecMenu() { // attack menu for the selected machine: each method's game, cost, time and noise, plus the by-hand mini game
    const n = byId(S.sel); if (!n || S.inf.has(n.id)) return void (S.sel = null);
    const rows = Object.keys(LAB_VEC).filter(k => LAB_VEC[k].ok(n) && (k === "usb" || open(n))), busy = Object.keys(S.atk).length >= maxAtk(), w = 400, hh = 108 + 44 * rows.length;
    const x = Math.max(8, Math.min(W - w - 8, n.x + 40)), y = Math.max(76, Math.min(H - 34 - hh, n.y - hh / 2)); // 76: below the goal strip
    g.fillStyle = "#050b16f2"; g.beginPath(); g.roundRect(x, y, w, hh, 10); g.fill(); g.strokeStyle = CYAN; g.lineWidth = 1.5; g.stroke();
    txt(`Attack ${lshort(n.name)}`, x + 14, y + 24, 15, "#fff", "left", true);
    txt(busy ? `${maxAtk()} attacks already running: wait for one to land` : `${LAB_OS[n.os]}${n.armor > 2 ? " · hardened" : ""}${n.type === "router" ? " · gateway: opens its subnet" : ""}${open(n) ? "" : " · no route: USB only"}`, x + 14, y + 42, 12, busy ? C.warn : "#9fb2d0", "left");
    rows.forEach((k, i) => { const v = LAB_VEC[k], ok = !busy && S.pts >= v.cost, by = y + 54 + i * 44;
      button(x + 10, by, w - 20, 38, `${v.ic} ${v.name} · ${v.cost}◆ · ~${Math.round(atkTime(n, k))}s · ${v.game}${S.sigLvl[k] ? ` · AV −${Math.round(S.sigLvl[k] * 40)}%` : ""}`, ok ? () => prep(n, k) : null, false, v.col, 13);
      g.fillStyle = v.col; g.fillRect(x + 10, by + 4, 4, 30); });
    button(x + 10, y + 54 + rows.length * 44, w - 20, 38, S.hands <= 0 ? "By hand: no bursts left" : S.hand > 0 ? `By hand: ready in ${Math.ceil(S.hand)}s` : `◎ Quick burst: ${n.armor > 2 ? "fill the tanks" : "link the rings"} (+40% at most) · ${S.hands} left`, S.hand > 0 || S.hands <= 0 || !open(n) ? null : () => start(n), false, RED, 13);
  }
  const mix = (a, b, t) => { const p = s => [1, 3, 5].map(i => parseInt(s.slice(i, i + 2), 16)), A = p(a), Bc = p(b); return `rgb(${A.map((v, i) => Math.round(v + (Bc[i] - v) * t)).join(",")})`; };
  const ctl = (p, q) => { if (p.id > q.id) [p, q] = [q, p]; return { x: (p.x + q.x) / 2 - (q.y - p.y) * 0.18, y: (p.y + q.y) / 2 + (q.x - p.x) * 0.18 }; }; // same arc whichever way a packet runs
  const bez = (p, c, q, t) => ({ x: (1 - t) ** 2 * p.x + 2 * (1 - t) * t * c.x + t * t * q.x, y: (1 - t) ** 2 * p.y + 2 * (1 - t) * t * c.y + t * t * q.y });
  function drawWorld(now) {
    g.fillStyle = BG; g.fillRect(0, 0, W, H);
    const o = (now / 90) % 40; g.strokeStyle = "#16233a55"; g.lineWidth = 1; g.beginPath(); // drifting map grid
    for (let x = -40 + o; x < W; x += 40) { g.moveTo(x, 0); g.lineTo(x, H); } for (let y = -40 + o * 0.5; y < H; y += 40) { g.moveTo(0, y); g.lineTo(W, y); } g.stroke();
    g.fillStyle = "#8fb8ff"; for (const m of motes) { g.globalAlpha = 0.25 + 0.2 * Math.sin(now / 900 + m.x); g.fillRect(m.x, m.y, m.r, m.r); } g.globalAlpha = 1;
    const zf = {}; for (const k in LAB_ZONES) { const ns = N.filter(n => n.z === k); zf[k] = ns.length ? ns.filter(n => S.inf.has(n.id)).length / ns.length : 0; }
    for (const d of DOTS) { g.globalAlpha = 0.35 + 0.25 * Math.sin(now / 700 + d.p); g.fillStyle = mix("#2b6cb0", RED, zf[d.k]); g.fillRect(d.x - 1.5, d.y - 1.5, 3, 3); } g.globalAlpha = 1;
    for (const k in LAB_ZONES) if (N.some(n => n.z === k)) { const z = LAB_ZONES[k]; lbl(z.label.toUpperCase(), z.cx, z.cy - z.ry - 4, 11, zf[k] > 0 ? "#ff8da0" : "#6f8fbf"); }
    for (const [a, b] of E) {
      const p = byId(a), q = byId(b), c = ctl(p, q), ia = S.inf.has(a), ib = S.inf.has(b);
      g.beginPath(); g.moveTo(p.x, p.y); g.quadraticCurveTo(c.x, c.y, q.x, q.y); g.lineWidth = ia && ib ? 2 : 1.2;
      g.strokeStyle = ia && ib ? "#ff3b5c88" : ia || ib ? "#ff3b5c44" : "#3a5a8a66"; if (ia !== ib) { g.setLineDash([6, 6]); g.lineDashOffset = -now / 40; } g.stroke(); g.setLineDash([]);
    }
    for (const pk of S.pk) { // packets with a short fading trail
      const p = byId(pk.a), q = byId(pk.b), c = ctl(p, q);
      for (let i = 4; i >= 0; i--) { const s = bez(p, c, q, Math.max(0, pk.t - i * 0.03)); g.globalAlpha = 1 - i * 0.2; g.fillStyle = pk.c; g.beginPath(); g.arc(s.x, s.y, 3.2 - i * 0.5, 0, 7); g.fill(); }
    } g.globalAlpha = 1;
    const beat = 0.5 + 0.5 * Math.sin(now / 260);
    for (const n of N) {
      const hid = S.hid.has(n.id); if (hid) g.globalAlpha = 0.45; // trojan: hidden machines look clean and grey
      const inf = S.inf.has(n.id) && !hid, dead = S.dead.has(n.id), can = S.phase === "map" && open(n) && !locked(n), sz = n.type === "host" ? 58 : 44;
      const cool = S.cool[n.id] && now - S.cool[n.id] < 2500, R = sz * (inf ? 1 + 0.25 * beat : 0.9), gr = g.createRadialGradient(n.x, n.y, sz * 0.2, n.x, n.y, R);
      gr.addColorStop(0, inf ? "#ff3b5c70" : cool ? "#bfe9ff90" : "#38bdf840"); gr.addColorStop(1, "#0000"); g.fillStyle = gr; g.beginPath(); g.arc(n.x, n.y, R, 0, 7); g.fill();
      const fx = S.fx[n.id], cr = fx && now - fx < 900 ? limg("anim_vm_crumble") : null, im = limg(`node_${LAB_ICON[n.type]}_${dead ? "destroyed" : inf ? "infected" : "clean"}`);
      if (cr && lok(cr)) g.drawImage(cr, Math.floor((now - fx) / 150) * 128, 0, 128, 128, n.x - sz / 2, n.y - sz / 2, sz, sz);
      else if (lok(im)) g.drawImage(im, n.x - sz / 2, n.y - sz / 2, sz, sz);
      else { g.beginPath(); g.arc(n.x, n.y, sz / 2 - 4, 0, 7); g.fillStyle = dead ? C.line : inf ? RED : "#0f1a2c"; g.fill(); g.lineWidth = 2; g.strokeStyle = n.type === "host" ? GOLD : CYAN; g.stroke(); txt(LAB_TAG[n.type], n.x, n.y + 4, 12, "#fff"); }
      if (hid) { g.globalAlpha = 1; g.setLineDash([3, 5]); g.lineWidth = 2; g.strokeStyle = T().col; g.beginPath(); g.arc(n.x, n.y, sz / 2 + 4, 0, 7); g.stroke(); g.setLineDash([]); lbl("👁 hidden", n.x, n.y - sz / 2 - 8, 11, "#cbd5e1"); }
      if (!S.inf.has(n.id) && n.exp > 0) { g.beginPath(); g.arc(n.x, n.y, sz / 2 + 5, -Math.PI / 2, -Math.PI / 2 + 2 * Math.PI * Math.min(1, n.exp / 100)); g.lineWidth = 3; g.strokeStyle = S.atk[n.id] ? LAB_VEC[S.atk[n.id]].col : RED; g.stroke(); }
      if (S.atk[n.id] === "usb") lbl("💾", n.x - sz / 2 - 6, n.y - sz / 2 + 4 * Math.sin(now / 250), 16, "#fff"); // the stick waiting to be plugged in
      if (S.lock[n.id]) { lbl(`🔒 ${Math.ceil(S.lock[n.id] - S.t)}s`, n.x, n.y - sz / 2 - 8, 13, GOLD); g.beginPath(); g.arc(n.x, n.y, sz / 2 + 7, -Math.PI / 2, -Math.PI / 2 + 2 * Math.PI * (S.lock[n.id] - S.t) / T().lock); g.lineWidth = 3; g.strokeStyle = GOLD; g.stroke(); }
      if (dead && T().burn) { const fl = 0.5 + 0.5 * Math.sin(now / 90 + n.x); g.fillStyle = `rgba(255,122,69,${0.15 + 0.2 * fl})`; g.beginPath(); g.arc(n.x, n.y, sz * 0.7, 0, 7); g.fill(); lbl("🔥", n.x, n.y - sz / 2 - 4 - 3 * fl, 16, "#fff"); }
      if (S.wormTo === n.id) { const f = Math.max(0, S.wormT) / 20; g.setLineDash([5, 4]); g.lineWidth = 3; g.strokeStyle = T().col; g.beginPath(); g.arc(n.x, n.y, sz / 2 + 12, -Math.PI / 2, -Math.PI / 2 + 2 * Math.PI * f); g.stroke(); g.setLineDash([]); lbl(`🐛 jumps in ${Math.ceil(S.wormT)}s`, n.x, n.y - sz / 2 - 18, 12, T().col); }
      if (locked(n) && S.phase !== "title") { g.setLineDash([4, 4]); g.lineWidth = 2; g.strokeStyle = GOLD; g.beginPath(); g.arc(n.x, n.y, sz / 2 + 9, 0, 7); g.stroke(); g.setLineDash([]); }
      if (can) { g.beginPath(); g.arc(n.x, n.y, sz / 2 + 8 + 3 * beat, 0, 7); g.lineWidth = 2; g.strokeStyle = C.accent; g.stroke(); }
      const rg = S.ring[n.id] && (now - S.ring[n.id]) / 800; if (rg < 1) { g.globalAlpha = 1 - rg; g.beginPath(); g.arc(n.x, n.y, sz / 2 + 50 * rg, 0, 7); g.lineWidth = 3; g.strokeStyle = RED; g.stroke(); g.globalAlpha = 1; }
      if (cool) { g.beginPath(); g.arc(n.x, n.y, sz / 2 + 6, 0, 7); g.lineWidth = 2; g.strokeStyle = ICE; g.stroke(); }
      const vi = limg("virus"); if (inf && !dead && lok(vi)) g.drawImage(vi, n.x + sz / 2 - 12, n.y - sz / 2 - 6, 20, 20);
      lbl(lshort(n.name), n.x, n.y + sz / 2 + 13, 12, inf ? "#ffc2cc" : "#dbe7ff");
      const a = S.atk[n.id], tag = a ? [`${LAB_VEC[a].ic} ${LAB_VEC[a].name} ${Math.floor(n.exp)}%`, LAB_VEC[a].col] : inf ? null : n.armor > 2 ? ["⛨ HARDENED", GOLD] : n.type === "router" ? ["★ gateway", GOLD] : n.armor > 1 ? ["⛨ guarded", GOLD] : null;
      if (tag) lbl(tag[0], n.x, n.y + sz / 2 + 26, 9, tag[1]);
    }
    if (S.wave !== null) { const x = S.wave * (W + 200) - 100, gw = g.createLinearGradient(x - 90, 0, x + 20, 0); gw.addColorStop(0, "#38bdf800"); gw.addColorStop(0.85, "#7dd3fc55"); gw.addColorStop(1, "#bfe9ff00"); g.fillStyle = gw; g.fillRect(x - 90, 44, 110, H - 70); }
    for (const q of S.bub) { // evolve-point bubbles: bob, glow, fade out at the end of their life
      const y = q.y + 4 * Math.sin(now / 300 + q.p); g.globalAlpha = Math.min(1, q.l); const gb = g.createRadialGradient(q.x, y, 2, q.x, y, 22); gb.addColorStop(0, "#ffd27a"); gb.addColorStop(0.6, GOLD); gb.addColorStop(1, "#ffb02000");
      g.fillStyle = gb; g.beginPath(); g.arc(q.x, y, 22, 0, 7); g.fill(); txt(`+${q.v}`, q.x, y + 5, 14, "#3a2200", "center", true); g.globalAlpha = 1;
    }
    for (const q of S.thr) { g.globalAlpha = Math.min(1, q.l); g.strokeStyle = GOLD; g.lineWidth = 2; g.setLineDash([2, 6]); g.lineDashOffset = -now / 20; g.beginPath(); g.moveTo(q.x, q.y); g.lineTo(500, 30); g.stroke(); g.setLineDash([]); } g.globalAlpha = 1; // botnet points flowing to your total
    for (const f of S.fl) { g.globalAlpha = f.l; lbl(f.s, f.x, f.y, 14, GOLD); g.globalAlpha = 1; }
  }
  function topBar() {
    g.fillStyle = "#03060cdd"; g.fillRect(0, 0, W, 44); g.fillStyle = "#1d2c47"; g.fillRect(0, 44, W, 1);
    txt(`DAY ${Math.floor(S.day) + 1}`, 12, 28, 16, "#fff", "left", true);
    const bar = (x, label, v, c, w, marks) => { txt(label, x, 17, 13, "#9fb2d0", "left"); txt(`${Math.round(v)}%`, x + w, 17, 13, "#fff", "right", true); g.fillStyle = "#1a2438"; g.fillRect(x, 23, w, 9); g.fillStyle = c; g.fillRect(x, 23, w * Math.min(100, v) / 100, 9);
      g.fillStyle = "#03060c"; for (const m of marks || []) g.fillRect(x + w * m / 100 - 1, 23, 2, 9); };
    bar(78, "INFECTED", 100 * S.inf.size / N.length, RED, 100); bar(196, "PATCH", S.def, S.def > 70 ? "#e0f2ff" : CYAN, 120, [20, 40, 60, 80]); bar(334, "DETECTION", S.det, S.det > 70 ? RED : S.det > 40 ? GOLD : C.ok, 140, LAB_THR);
    txt(`◆ ${S.pts}`, 492, 29, 17, GOLD, "left", true);
    if (S.phase !== "map") return;
    g.fillStyle = "#03060cb0"; g.fillRect(0, 45, W, 26);
    txt(left() ? `GOAL: take every machine (${left()} left), then the gold hypervisor, before PATCH hits 100%.` : "GOAL: attack the gold hypervisor now, before PATCH hits 100%.", 12, 63, 13, "#e6eefc", "left", true);
    txt(S.stage ? `Defender stage ${S.stage}/5` : "Defender: unaware", W - 12, 63, 13, S.stage > 2 ? RED : S.stage ? GOLD : "#9fb2d0", "right", true);
    if (T().hide && S.hid.size) button(W - 330, 76, 180, 30, `👁 Trigger ${S.hid.size} hidden (+${2 * S.hid.size}◆)`, trigger, true, T().col, 13);
    button(560, 8, 84, 28, S.low > 0 ? `Quiet ${Math.ceil(S.low)}s` : S.lowCd > 0 ? `Quiet ${Math.ceil(S.lowCd)}s` : "Lie low", S.low > 0 || S.lowCd > 0 ? null : lieLow, S.low > 0, C.ok);
    button(652, 8, 80, 28, "? Help", () => showHelp(true), false, CYAN);
    ["II", "1x", "2x", "3x"].forEach((t, i) => button(742 + i * 54, 8, 48, 28, t, () => { S.spd = i; }, S.spd === i));
  }
  function ticker(dt) {
    g.fillStyle = "#03060ce6"; g.fillRect(0, H - 26, W, 26); g.fillStyle = RED; g.fillRect(0, H - 26, 66, 26); txt(S.phase === "title" ? "TIPS" : "NEWS", 33, H - 8, 12, "#fff", "center", true);
    if (!S.tk || S.tk.x + S.tk.w < 76) {
      const s = S.news.shift() || (S.phase === "title" ? pick(LAB_TIPS) : pick(LAB_FILLER)(pick(N).name)); g.font = "13px sans-serif"; S.tk = { s, x: W, w: g.measureText(s).width };
    }
    S.tk.x -= dt * 150 * (1 + S.news.length * 0.6);
    g.save(); g.beginPath(); g.rect(72, H - 26, W - 72, 26); g.clip(); txt(S.tk.s, S.tk.x, H - 8, 13, "#e6eefc", "left"); g.restore();
  }
  function title(now) {
    g.fillStyle = "#04081099"; g.fillRect(0, 0, W, H - 26);
    const v = limg("virus"), bob = 4 * Math.sin(now / 500); if (lok(v)) g.drawImage(v, W / 2 - 40, 26 + bob, 80, 80);
    g.save(); g.shadowColor = RED; g.shadowBlur = 18 + 8 * Math.sin(now / 300); txt("LAB OUTBREAK", W / 2, 150, 44, "#fff", "center", true); g.restore();
    txt("Infect every machine in the lab before the defenders finish patching.", W / 2, 178, 14, "#c9d6ea");
    txt("LEVEL", W / 2, 212, 11, "#9fb2d0", "center", true);
    LAB_LEVELS.forEach((l, i) => { const x = W / 2 - 330 + i * 225; button(x, 220, 210, 50, "", () => pickLevel(i), PL.lvl === i); txt((cleared.includes(i) ? "✓ " : "") + l.name, x + 105, 241, 15, "#fff", "center", true); txt(l.note, x + 105, 260, 11, "#9fb2d0"); });
    txt("DIFFICULTY", W / 2, 296, 11, "#9fb2d0", "center", true);
    ["Easy", "Normal", "Hard"].forEach((s, i) => { const x = W / 2 - 330 + i * 225; button(x, 304, 210, 50, "", () => { PL.diff = i; }, PL.diff === i, [C.ok, GOLD, RED][i]); txt(s, x + 105, 325, 15, "#fff", "center", true); txt(["slow patching", "the real fight", "fast patching, cures 2"][i], x + 105, 344, 11, "#9fb2d0"); });
    g.save(); g.shadowColor = RED; g.shadowBlur = 20 + 14 * Math.sin(now / 250); button(W / 2 - 105, 376, 210, 56, "▶  PLAY", () => { S.phase = localStorage.getItem(LAB_HELPED) ? "create" : "help"; renderPanel(); }, true, RED, 22); g.restore();
    button(W / 2 - 105, 444, 210, 40, "? How to play", () => showHelp(true), false, CYAN, 14);
  }
  function endScreen() {
    g.fillStyle = "#020408b0"; g.fillRect(0, 45, W, H - 71);
    const win = S.end.startsWith("Hypervisor"); g.save(); g.shadowColor = win ? RED : CYAN; g.shadowBlur = 20; txt(win ? "OUTBREAK COMPLETE" : "GAME OVER", W / 2, 210, 40, "#fff", "center", true); g.restore();
    txt(S.end, W / 2, 250, 15, "#c9d6ea"); txt(`${LAB_DIFF[S.diff].name} · Day ${Math.floor(S.day) + 1} · ${S.inf.size} of ${N.length} machines infected · patch ${Math.min(100, Math.round(S.def))}%`, W / 2, 278, 13, "#9fb2d0");
    if (!win) txt("Tip: AV learns what you lean on: mix delivery methods, lie low when detection nears a stage, commit to one branch.", W / 2, 300, 12, GOLD);
    button(W / 2 - 330, 320, 210, 50, win ? "Play again" : "Retry", begin, true, RED, 16);
    button(W / 2 - 105, 320, 210, 50, "New strain", () => { S = mkS("create", 0, [], 0, []); renderPanel(); }, false, GOLD, 16);
    button(W / 2 + 120, 320, 210, 50, "Back to Tether", () => go("overview"), false, CYAN, 16);
  }
  function micron(now) { // the microscope scene the mini games are played on
    const m = S.mic, fl = LAB_FLUID[m.n.os] || LAB_FLUID.linux, bg = g.createRadialGradient(W / 2, H / 2, 40, W / 2, H / 2, W * 0.6);
    bg.addColorStop(0, fl); bg.addColorStop(1, "#02060a"); g.fillStyle = bg; g.fillRect(0, 0, W, H);
    g.fillStyle = "#cfeee6"; for (const q of motes) { g.globalAlpha = 0.12 + 0.1 * Math.sin(now / 700 + q.x); g.beginPath(); g.arc(q.x, q.y, q.r * 3, 0, 7); g.fill(); } g.globalAlpha = 1;
    for (const c of m.cells) {
      g.beginPath(); for (let a = 0; a <= 6.3; a += 0.3) { const r = c.r * (1 + 0.06 * Math.sin(a * 5 + now / 400 + c.p)); g.lineTo(c.x + r * Math.cos(a), c.y + r * Math.sin(a)); }
      g.fillStyle = mix("#3fbfa0", RED, c.inf); g.globalAlpha = 0.28; g.fill(); g.globalAlpha = 0.8; g.lineWidth = 2; g.strokeStyle = mix("#7ff0d0", RED, c.inf); g.stroke();
      g.globalAlpha = 0.5; g.fillStyle = mix("#1d7a66", "#8a1028", c.inf); g.beginPath(); g.arc(c.x + c.r * 0.15, c.y - c.r * 0.1, c.r * 0.35, 0, 7); g.fill(); g.globalAlpha = 1;
      txt(c.s, c.x, c.y + c.r + 13, 11, c.inf > 0.5 ? "#ffb3c0" : "#a8e8d8");
    }
    for (const p of m.str) { g.fillStyle = RED; g.beginPath(); g.arc(p.x, p.y, 3.5, 0, 7); g.fill(); g.strokeStyle = "#ff8da0"; g.lineWidth = 1; g.beginPath(); for (let k = 0; k < 4; k++) { const a = k * 1.57 + now / 300; g.moveTo(p.x, p.y); g.lineTo(p.x + 7 * Math.cos(a), p.y + 7 * Math.sin(a)); } g.stroke(); }
    g.strokeStyle = ICE; g.lineWidth = 2.5; g.lineCap = "round";
    for (const a of m.ab) { g.save(); g.translate(a.x, a.y); g.rotate(a.a + Math.PI / 2); g.beginPath(); g.moveTo(0, 12); g.lineTo(0, 0); g.lineTo(-7, -9); g.moveTo(0, 0); g.lineTo(7, -9); g.stroke(); g.restore(); } // Y-shaped antibody
    g.lineCap = "butt"; for (const q of m.pop) { g.globalAlpha = q.l / 0.4; g.strokeStyle = ICE; g.beginPath(); g.arc(q.x, q.y, 16 - 30 * q.l, 0, 7); g.stroke(); } g.globalAlpha = 1;
    const vg = g.createRadialGradient(W / 2, H / 2, H * 0.38, W / 2, H / 2, W * 0.62); vg.addColorStop(0, "#0000"); vg.addColorStop(1, "#000000f0"); g.fillStyle = vg; g.fillRect(0, 0, W, H); // lens vignette
    g.strokeStyle = "#9ff3e222"; g.lineWidth = 1; g.beginPath(); g.moveTo(W / 2, 50); g.lineTo(W / 2, H - 30); g.moveTo(0, H / 2); g.lineTo(W, H / 2); for (let i = -8; i <= 8; i++) { g.moveTo(W / 2 + i * 50, H / 2 - 5); g.lineTo(W / 2 + i * 50, H / 2 + 5); } g.stroke();
    g.fillStyle = "#9ff3e2"; g.fillRect(16, H - 44, 60, 3); txt("2 µm", 16, H - 50, 11, "#9ff3e2", "left"); txt(`MICRON VIEW · ${m.n.name} · ${LAB_OS[m.n.os]}`, 90, H - 38, 11, "#9ff3e2", "left", true);
  }
  function zoomed(now) { // map scales up around the node while a microscope iris opens over it (and the reverse on the way out)
    const n = S.Z.n, t = Math.min(1, S.Z.t), e0 = t * t * (3 - 2 * t), e = S.phase === "zin" ? e0 : 1 - e0, s = 1 + 7 * e;
    g.save(); g.translate(n.x + (W / 2 - n.x) * e, n.y + (H / 2 - n.y) * e); g.scale(s, s); g.translate(-n.x, -n.y); drawWorld(now); g.restore();
    const r = Math.max(0, (e - 0.2) / 0.8) * Math.hypot(W, H) * 0.55;
    if (r > 0) { g.save(); g.beginPath(); g.arc(W / 2, H / 2, r, 0, 7); g.clip(); micron(now); g.restore(); g.beginPath(); g.arc(W / 2, H / 2, r, 0, 7); g.lineWidth = 8; g.strokeStyle = "#9ff3e2aa"; g.stroke(); }
    if (S.phase === "zout") { g.save(); g.globalAlpha = Math.min(1, e * 1.5); g.shadowColor = S.Z.ok ? RED : CYAN; g.shadowBlur = 20; txt(S.Z.label || n.name, W / 2, H / 2, 34, "#fff", "center", true); g.restore(); }
  }
  function drawLink(M, now) { // rings of data nodes round a core; the lit path shows how far the signal gets, the clock runs round the core
    const n = M.R.length, c = linked(M), bw = (LK.r1 - LK.r0) / n, { x: cx, y: cy } = LK, P = (r, a) => [cx + r * Math.cos(a), cy + r * Math.sin(a)];
    lbl("ROTATE THE RINGS UNTIL EVERY NODE CONNECTS", W / 2, 72, 22, "#fff");
    lbl(`Tap a ring to turn it (or drag it). Link the core to the ${M.n.type === "host" ? "hypervisor" : "target"} port for +40% foothold on ${M.n.type === "host" ? "the hypervisor" : lshort(M.n.name)}.`, W / 2, 92, 14, "#c9d6ea");
    g.lineCap = "round"; g.beginPath(); g.arc(cx, cy, LK.r1 + 4, 0, 7); g.fillStyle = "#050a14ee"; g.fill(); // a dark lens so the drifting cells don't hide the nodes
    M.R.forEach((r, i) => {
      const ri = LK.r0 + i * bw, ro = ri + bw, mid = ri + bw / 2, off = r.vis * Math.PI / 4, lit = i < c || M.won, ai = slotA(r.p) + off, ao = slotA(r.p + r.d) + off;
      g.beginPath(); g.arc(cx, cy, mid, 0, 7); g.lineWidth = bw - 3; g.strokeStyle = i === M.sel && !M.won ? "#1c2f50e0" : "#0b1424d0"; g.stroke();
      g.lineWidth = 1; g.strokeStyle = i === M.sel && !M.won ? CYAN : "#2a3a55"; g.beginPath(); g.arc(cx, cy, ro, 0, 7); g.stroke();
      g.strokeStyle = "#3b4c68"; g.lineWidth = 3; for (const s of r.dec) { const a = slotA(s) + off; g.beginPath(); g.moveTo(...P(ri, a)); g.lineTo(...P(ri + bw * 0.3, a)); g.stroke(); g.fillStyle = "#3b4c68"; g.beginPath(); g.arc(...P(ri, a), 4, 0, 7); g.fill(); } // dead ends
      g.save(); if (lit) { g.shadowColor = RED; g.shadowBlur = 12; }
      g.beginPath(); g.moveTo(...P(ri, ai)); g.lineTo(...P(mid, ai)); g.arc(cx, cy, mid, ai, ao, r.d < 0); g.lineTo(...P(ro, ao)); g.lineWidth = 5; g.strokeStyle = lit ? RED : "#5f86b8"; g.stroke();
      for (const [rr, a] of [[ri, ai], [ro, ao]]) { g.beginPath(); g.arc(...P(rr, a), 6.5, 0, 7); g.fillStyle = lit ? "#ffd0d8" : CYAN; g.fill(); }
      g.restore();
    });
    const done = c === n || M.won, [gx, gy] = P(LK.r1 + 12, slotA(M.e)); // the target port, fixed on the outside
    g.save(); g.translate(gx, gy); g.rotate(slotA(M.e) + Math.PI / 2); g.fillStyle = done ? RED : GOLD; g.fillRect(-9, -8, 18, 16); g.restore();
    lbl("TARGET", ...P(LK.r1 + 32, slotA(M.e)), 11, done ? "#ffb3c0" : GOLD);
    g.beginPath(); g.arc(cx, cy, LK.r0 - 10, 0, 7); g.fillStyle = "#0b1220"; g.fill(); g.lineWidth = 2; g.strokeStyle = RED; g.stroke();
    const tl = Math.max(0, M.t) / M.tmax; g.beginPath(); g.arc(cx, cy, LK.r0 - 4, -Math.PI / 2, -Math.PI / 2 + 2 * Math.PI * tl); g.lineWidth = 4; g.strokeStyle = tl < 0.3 ? RED : GOLD; g.stroke();
    txt(`${Math.ceil(Math.max(0, M.t))}s`, cx, cy + 6, 16, "#fff", "center", true); g.fillStyle = RED; g.beginPath(); g.arc(...P(LK.r0, slotA(0)), 6.5, 0, 7); g.fill(); g.lineCap = "butt";
    if (M.won) { // breach: a shock ring runs out along the path and the lens flashes red
      const t = 1 - M.won / 1.2; g.globalAlpha = Math.max(0, 1 - t); g.lineWidth = 10; g.strokeStyle = RED; g.beginPath(); g.arc(cx, cy, LK.r0 + (LK.r1 + 60 - LK.r0) * t, 0, 7); g.stroke();
      g.globalAlpha = 1; g.save(); g.shadowColor = RED; g.shadowBlur = 24; lbl("BREACH", cx, cy - LK.r1 * 0.5 * t - 4, 30 + 16 * t, "#fff"); g.restore(); return;
    }
    button(70, 280, 130, 90, "↺", () => turn(M, M.sel, -1), false, CYAN, 40); button(W - 200, 280, 130, 90, "↻", () => turn(M, M.sel, 1), false, CYAN, 40);
    txt(`Ring ${M.sel + 1} selected`, 135, 392, 13, CYAN, "center", true); txt(`${c} of ${n} rings linked`, W - 135, 392, 13, c ? C.ok : "#9fb2d0", "center", true);
  }
  function drawFill(M) {
    lbl("TAP THE TANKS TO FILL THE DATASTORE", W / 2, 72, 22, "#fff");
    lbl(`A tap flips a tank and its neighbours. All 16 green = +40% foothold on ${lshort(M.n.name)}.`, W / 2, 92, 14, "#c9d6ea");
    g.fillStyle = C.line; g.fillRect(W / 2 - 100, 100, 200, 8); g.fillStyle = C.accent; g.fillRect(W / 2 - 100, 100, 200 * M.t / M.tmax, 8);
    M.cells.forEach((on, i) => { const x = W / 2 - 140 + (i % 4) * 70, y = 110 + Math.floor(i / 4) * 70; g.strokeStyle = C.line; g.lineWidth = 2; g.strokeRect(x + 4, y + 4, 62, 62); if (on) { g.fillStyle = C.ok; g.fillRect(x + 6, y + 6, 58, 58); } });
    txt(`${M.cells.filter(Boolean).length}/16 filled`, W / 2, 415, 13);
  }
  function frame(now) {
    if (!cv.isConnected) return;
    const dt = Math.min(0.05, (now - last) / 1000); last = now; update(dt); btns = [];
    g.save(); if (S.shake) g.translate(rnd(-1, 1) * 14 * S.shake, rnd(-1, 1) * 14 * S.shake);
    if (S.phase === "mini") { micron(now); S.M.kind === "fill" ? drawFill(S.M) : drawLink(S.M, now); }
    else if (S.phase === "zin" || S.phase === "zout") zoomed(now);
    else drawWorld(now);
    if (S.phase === "map" && S.sel) vecMenu();
    if (S.phase === "map" && S.pre) drawPre();
    if (S.phase === "title") title(now); else if (S.phase === "create" || S.phase === "help") { /* these are page forms, the canvas is hidden */ } else { topBar(); if (S.phase === "end") endScreen(); }
    g.restore();
    if (S.flash) { g.globalAlpha = Math.min(0.35, S.flash.t); g.fillStyle = S.flash.c; g.fillRect(0, 0, W, H); g.globalAlpha = 1; }
    if (S.msgT > 0 && S.phase === "map") { g.font = "14px sans-serif"; const tw = g.measureText(S.msg).width + 24; g.fillStyle = "#000c"; g.fillRect(W / 2 - tw / 2, H - 62, tw, 28); txt(S.msg, W / 2, H - 43, 14, C.warn); }
    const pk = S.phase + tab + S.pts + S.stage + S.hands + (S.hand > 0) + (S.low > 0) + (S.lowCd > 0) + (S.wipeAt > S.t) + Object.keys(LAB_EV).map(k => evReady(k)).join(); if (pk !== lastPK) { lastPK = pk; renderPanel(); }
    ticker(dt);
    requestAnimationFrame(frame);
  }
  cv.lab = { S: () => S, N: () => N, nb, open, locked, atkTime, buy, sell, upCost, launch, prep, trigger, start, turn, linked, begin, lieLow, PL, vecOk: (n, k) => LAB_VEC[k].ok(n), bub: () => S.bub, click: (x, y) => cv.onpointerdown({ clientX: x * cv.getBoundingClientRect().width / W + cv.getBoundingClientRect().left, clientY: y * cv.getBoundingClientRect().height / H + cv.getBoundingClientRect().top }) }; // test hook for the play-test bots
  renderPanel(); requestAnimationFrame(frame);
}
