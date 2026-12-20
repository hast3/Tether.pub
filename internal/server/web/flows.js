"use strict";
// Automations: a list of flows, and a canvas editor (pan/zoom, palette, wires, minimap, undo, Test and Run now).
// A flow is {nodes:[{id,type,x,y,cfg}], edges:[{from,out,to}]}; the server runs it (see docs/automations-flow-spec.md).
const FDAYS = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];
const NODE_W = 190, NODE_H = 68;
const NT = {
  "trigger.schedule": { t: "Schedule", ports: ["next"], hint: "starts the flow on a timer", cfg: () => ({ kind: "daily", at: "03:00", weekday: 1, hours: 6 }) },
  "trigger.manual": { t: "Manual button", ports: ["next"], hint: "starts when you press Run now", cfg: () => ({}) },
  "action.script": { t: "Run script", ports: ["ok", "fail"], hint: "a saved script on machines", cfg: () => ({ script: "", param: "", targets: [] }) },
  "action.telegram": { t: "Notify", ports: ["ok", "fail"], hint: "sends a message", cfg: () => ({ text: "", channel: "" }) },
  "action.wait": { t: "Wait", ports: ["next"], hint: "pauses the flow", cfg: () => ({ seconds: 60 }) },
  "trigger.machine": { t: "Machine event", ports: ["next"], hint: "starts when a machine comes online, goes offline, boots or needs a restart", cfg: () => ({ event: "offline", targets: [] }) },
  "trigger.service": { t: "Service event", ports: ["next"], hint: "starts when a service, unit or container stops, starts, fails or flaps", cfg: () => ({ kind: "service", name: "", event: "stopped", every: 2, targets: [] }) },
  "trigger.disk": { t: "Disk full", ports: ["next"], hint: "starts when a disk goes over a percentage", cfg: () => ({ pct: 90, targets: [] }) },
  "trigger.alert": { t: "Alert fired", ports: ["next"], hint: "starts when a Tether alert fires", cfg: () => ({ kind: "" }) },
  "trigger.agent": { t: "New agent", ports: ["next"], hint: "starts when a new machine enrols", cfg: () => ({}) },
  "trigger.webhook": { t: "Webhook", ports: ["next"], hint: "starts when something calls a secret link", cfg: () => ({}) },
  "action.service": { t: "Service", ports: ["ok", "fail"], hint: "start, stop, restart or set the startup type of a service, unit or container", cfg: () => ({ kind: "service", name: "", op: "restart", mode: "automatic", targets: [] }) },
  "action.power": { t: "Reboot / shut down", ports: ["ok", "fail"], hint: "restart or power off machines (asks you to confirm)", cfg: () => ({ op: "reboot", targets: [], confirmed: false }) },
  "action.wake": { t: "Wake-on-LAN", ports: ["ok", "fail"], hint: "wake a machine by its MAC address, sent from an online machine on the same network", cfg: () => ({ mac: "", targets: [] }) },
  "action.updates": { t: "Updates", ports: ["ok", "fail"], hint: "check for or install updates, or pull a newer Docker image", cfg: () => ({ op: "check", name: "", targets: [] }) },
  "action.compose": { t: "Deploy stack", ports: ["ok", "fail"], hint: "deploys a Docker Compose stack on a Linux machine, checks it is healthy and rolls back if not (needs Ask first)", cfg: () => ({ template: "uptime-kuma", compose: "", name: "uptime-kuma", health: "", wait: 60, targets: [] }) },
  "action.community": { t: "Community script", ports: ["ok", "fail"], hint: "runs a Proxmox VE Community Scripts library script on a Proxmox host over SSH, as root (needs Ask first)", cfg: () => ({ host: "", slug: "" }) },
  "logic.machine": { t: "If machine", ports: ["true", "false"], hint: "chooses a path from a machine's state", cfg: () => ({ machine: "", test: "online", value: 0 }) },
  "logic.condition": { t: "If", ports: ["true", "false"], hint: "chooses a path", cfg: () => ({ node: "", test: "ok", value: "" }) },
  "logic.approval": { t: "Ask first", ports: ["next"], hint: "asks you on Telegram (Approve / Deny buttons) and waits; deny or no answer cancels the run", cfg: () => ({ channel: "", text: "", minutes: 60 }) },
};
// icon file per step type (icons/step-*.svg and tool-*.svg are tinted by a CSS mask so they follow the text colour); palette groups come from the type prefix
const STEP_ICON = { "trigger.schedule": "schedule", "trigger.manual": "manual", "trigger.machine": "machine-event", "trigger.service": "service-event", "trigger.disk": "disk-event", "trigger.alert": "alert-event", "trigger.agent": "agent-event", "trigger.webhook": "webhook", "action.script": "script", "action.telegram": "notify", "action.wait": "wait", "action.service": "service", "action.power": "power", "action.wake": "wake", "action.updates": "updates", "action.compose": "updates", "action.community": "updates", "logic.machine": "if-machine", "logic.condition": "if", "logic.approval": "approval" };
const PAL_GROUPS = [["trigger", "Triggers"], ["action", "Actions"], ["logic", "Logic"]];
const mi = name => h("i", { class: "mi", style: `--i:url(icons/${name}.svg)` });
const tbtn = (icon, text, onclick, title, cls) => h("button", { class: "tb" + (cls ? " " + cls : ""), onclick, title: title || text }, mi("tool-" + icon), h("span", {}, text));
let FCLIP = null; // copied steps, kept in page memory only (never the OS clipboard) so a chunk can move between flows
const portY = (cnt, i) => cnt === 1 ? NODE_H / 2 : 26 + i * 22;
const fwhen = c => c.kind === "hours" ? `every ${c.hours} h` : c.kind === "daily" ? `daily at ${c.at}` : `${FDAYS[c.weekday]}s at ${c.at}`;
const svg = (tag, attrs) => { const e = document.createElementNS("http://www.w3.org/2000/svg", tag); for (const [k, v] of Object.entries(attrs || {})) e.setAttribute(k, v); return e; };

async function showAutomations() {
  setNav("automations"); clearInterval(timer);
  const body = h("div");
  app.replaceChildren(body);
  const tplBox = h("div", { class: "card", style: "margin-bottom:12px", hidden: true });
  const showTpl = async () => {
    if (!tplBox.hidden) { tplBox.hidden = true; return; }
    try {
      const [tpls, chans] = await Promise.all([api("api/flow-templates"), api("api/channels").then(c => c.channels)]);
      const tg = (chans.find(c => c.type === "telegram") || {}).id || "";
      tplBox.replaceChildren(h("strong", {}, "Start from a template"), h("p", { class: "mute" }, "It opens as a new, switched-off flow. Fill in the machines, check it, then save."),
        ...tpls.map(t => h("div", { class: "row", style: "justify-content:space-between;margin-top:8px" }, h("span", {}, h("strong", {}, t.name), h("div", { class: "mute" }, t.about)),
          h("button", { onclick: () => { const doc = structuredClone(t.doc); doc.nodes.forEach(n => { if (tg && "channel" in n.cfg && !n.cfg.channel) n.cfg.channel = tg; }); openFlow(body, { name: t.name, enabled: false, version: 0, doc }, showAutomations); } }, "Use template"))));
      tplBox.hidden = false;
    } catch (e) { tplBox.replaceChildren(h("div", { class: "err" }, e.message)); tplBox.hidden = false; }
  };
  async function load() {
    let fl; try { fl = await api("api/flows"); } catch (e) { body.replaceChildren(errBox(e)); return; }
    const err = h("div", { class: "err" });
    const act = async (path, data) => { err.textContent = ""; try { await api(path, data); load(); } catch (e) { err.textContent = e.message; } };
    const dup = async f => {
      err.textContent = "";
      let name = "Copy of " + f.name, i = 2; while (fl.some(x => x.name === name.slice(0, 60))) name = `Copy of ${f.name} ${i++}`;
      const doc = structuredClone(f.doc), post = confirm => api("api/flows", { name: name.slice(0, 60), doc, enabled: false, version: 0, confirm });
      try { try { await post(false); } catch (e) { if (!/risky/.test(e.message) || !confirm("RISKY: this flow runs a script that can stop services, delete files or restart machines. Copy it anyway (the copy starts turned off)?")) throw e; await post(true); } load(); } catch (e) { err.textContent = e.message; }
    };
    body.replaceChildren(pageHead("automations", "Automations", h("button", { onclick: showTpl }, "Templates"), " ", h("button", { class: "primary", onclick: () => openFlow(body, null, showAutomations) }, "New flow")), err, tplBox,
      ...fl.map(f => h("div", { class: "card", style: "margin-bottom:12px" },
        h("div", { class: "row", style: "justify-content:space-between" },
          h("span", {}, h("strong", {}, f.name), " ", h("span", { class: "pill " + (f.enabled ? "ok" : "") }, f.enabled ? "on" : "off"),
            f.lastState ? h("span", { class: "pill " + (f.lastState === "ok" ? "ok" : "bad"), style: "margin-left:6px" }, "last: " + f.lastState) : null,
            h("div", { class: "mute" }, `${f.doc.nodes.length} steps${f.nextRun ? ", next " + when(f.nextRun) : ""}${f.lastRun ? ", last run " + when(f.lastRun) : ""}`)),
          h("span", {}, h("button", { onclick: () => openFlow(body, f, showAutomations) }, "Open"), " ", h("button", { onclick: () => dup(f), title: "Copy this flow (the copy starts turned off)" }, "Duplicate"), " ",
            h("button", { onclick: () => act(`api/flows/${f.id}/toggle`, { enabled: !f.enabled }) }, f.enabled ? "Turn off" : "Turn on"), " ",
            h("button", { onclick: () => confirm(`Run "${f.name}" now?`) && act(`api/flows/${f.id}/run`, {}) }, "Run now"), " ",
            h("button", { class: "link", onclick: () => confirm(`Delete "${f.name}" and its run history?`) && act(`api/flows/${f.id}/delete`, {}) }, "Delete"))))),
      fl.length ? null : h("p", { class: "mute" }, "No automations yet."));
  }
  await load(); timer = setInterval(load, 15000);
}

async function openFlow(host, f, back) {
  clearInterval(timer);
  let scripts, ms, groups, chans, pves, lib;
  try { [scripts, ms, groups, chans, pves, lib] = await Promise.all([api("api/scripts"), getMachines(), api("api/groups"), api("api/channels").then(c => c.channels), api("api/hypervisors").then(l => l.filter(x => x.type === "proxmox")).catch(() => []), api("api/community/scripts").then(x => x.scripts).catch(() => [])]); } catch (e) { host.replaceChildren(errBox(e)); return; }
  const E = { id: f && f.id, version: f ? f.version : 0, name: f ? f.name : "New flow", enabled: f ? f.enabled : false,
    nodes: f ? structuredClone(f.doc.nodes) : [{ id: "n1", type: "trigger.manual", x: 60, y: 60, cfg: {} }], edges: f ? structuredClone(f.doc.edges) : [],
    sel: null, multi: new Set(), undo: [], redo: [], mode: "select", dirty: !f || !f.id, view: { x: 30, y: 30, k: 1 }, res: null, runState: "" };
  let drag = null, wireTmp = null;
  const byId = id => E.nodes.find(n => n.id === id);
  const status = h("span", { class: "mute" }), err = h("div", { class: "err" });
  const say = (m, bad) => { status.textContent = bad ? "" : m || ""; err.textContent = bad ? m : ""; };
  const snap = () => { E.redo = []; E.undo.push(JSON.stringify([E.nodes, E.edges])); if (E.undo.length > 50) E.undo.shift(); E.dirty = true; };

  // ---- canvas
  const world = h("div", { class: "fl-world" }), vp = h("div", { class: "fl-vp" }, world), mini = h("div", { class: "fl-mini", title: "Click to jump" });
  const applyView = () => { world.style.transform = `translate(${E.view.x}px,${E.view.y}px) scale(${E.view.k})`; vp.style.backgroundPosition = `${E.view.x}px ${E.view.y}px`; drawMini(); };
  const toWorld = ev => { const r = vp.getBoundingClientRect(); return { x: (ev.clientX - r.left - E.view.x) / E.view.k, y: (ev.clientY - r.top - E.view.y) / E.view.k }; };
  const outPos = (n, p) => { const ports = NT[n.type].ports; return { x: n.x + NODE_W, y: n.y + portY(ports.length, ports.indexOf(p)) }; };
  const curve = (a, b) => {
    if (b.x >= a.x + 60) { const d = Math.max(40, (b.x - a.x) / 2); return `M${a.x},${a.y} C${a.x + d},${a.y} ${b.x - d},${b.y} ${b.x},${b.y}`; }
    // target is left of (or right under) the source: go out, run level between the two rows, come in from the left
    const m = Math.abs(b.y - a.y) > NODE_H + 20 ? (a.y + b.y) / 2 : Math.max(a.y, b.y) + NODE_H / 2 + 24;
    return `M${a.x},${a.y} H${a.x + 24} V${m} H${b.x - 24} V${b.y} H${b.x}`;
  };
  const isSel = (t, id) => t === "n" ? E.multi.has(id) : E.sel && E.sel.t === t && E.sel.id === id;
  // nodes live in E.multi; E.sel is the one chosen step (shows its settings) or a chosen wire
  const setSel = ids => { E.multi = new Set(ids); E.sel = ids.length === 1 ? { t: "n", id: ids[0] } : null; };
  const paintSel = () => world.querySelectorAll(".fnode").forEach(e => e.classList.toggle("sel", E.multi.has(e.dataset.id)));
  let wires = svg("svg");
  function drawWires() {
    const s = svg("svg");
    E.edges.forEach((e, i) => {
      const a = byId(e.from), b = byId(e.to); if (!a || !b) return;
      const d = curve(outPos(a, e.out), { x: b.x, y: b.y + NODE_H / 2 });
      s.append(svg("path", { d, class: `w ${e.out}${isSel("e", i) ? " sel" : ""}` }), svg("path", { d, class: "hit", "data-edge": i }));
    });
    if (wireTmp) s.append(wireTmp);
    wires.replaceWith(s); wires = s;
  }
  function summary(n) {
    const c = n.cfg;
    switch (n.type) {
      case "trigger.schedule": return fwhen(c);
      case "trigger.manual": return "Run now button";
      case "action.script": { const s = scripts.find(x => x.id === c.script); return (s ? s.name : "(pick a script)") + ` on ${(c.targets || []).length}`; }
      case "action.community": { const x = lib.find(y => y.s === c.slug), p = pves.find(y => y.id === c.host); return (x ? x.n : "(pick a script)") + " on " + (p ? p.name : "(pick a Proxmox host)"); }
      case "action.telegram": return c.text || "(write a message)";
      case "action.wait": return `${c.seconds} seconds`;
      case "trigger.machine": return `${(c.targets || []).length} machine(s): ${c.event}`;
      case "trigger.disk": return `over ${c.pct}% on ${(c.targets || []).length} machine(s)`;
      case "trigger.alert": return c.kind ? c.kind + " alert" : "any alert";
      case "trigger.agent": return "a new agent enrols";
      case "trigger.webhook": return "secret link";
      case "trigger.service": return `${c.name || "(name)"}: ${c.event}`;
      case "action.service": return `${c.op === "startup" ? "startup " + c.mode : c.op} ${c.name || "(name)"}`;
      case "action.power": return `${c.op} on ${(c.targets || []).length}${c.confirmed ? "" : " (not confirmed)"}`;
      case "action.wake": return c.mac || "(MAC address)";
      case "action.updates": return `${c.op.replace("_", " ")} on ${(c.targets || []).length}`;
      case "logic.approval": return `waits up to ${c.minutes} min${(chans.find(x => x.id === c.channel) || {}).name ? " on " + chans.find(x => x.id === c.channel).name : " (pick a channel)"}`;
      case "logic.machine": return c.machine ? `${(ms.find(m => m.id === c.machine) || {}).name}: ${c.test}` : "(pick a machine)";
      case "logic.condition": return c.node ? `${c.node}: ${({ ok: "worked", failed: "failed", exit_is: "exit is " + c.value, exit_not: "exit is not " + c.value, contains: "output has " + c.value })[c.test] || ""}` : "(pick a step)";
    }
  }
  function drawCanvas() {
    const els = E.nodes.map(n => {
      const T = NT[n.type], r = E.res && E.res[n.id], np = T.ports.length;
      return h("div", { class: `fnode${isSel("n", n.id) ? " sel" : ""}${n.cfg.disabled ? " off" : ""}${r ? " r-" + r.state : ""}`, "data-id": n.id, style: `left:${n.x}px;top:${n.y}px` },
        h("div", { class: "fn-h" }, mi("step-" + STEP_ICON[n.type]), h("span", { class: "fn-t" }, T.t), h("span", { class: "mute" }, n.id), r ? h("span", { class: "fn-s" }, r.state) : null),
        h("div", { class: "fn-b" }, r && r.out && r.out.text ? r.out.text : (n.cfg.disabled ? "(off) " : "") + summary(n)),
        n.type.startsWith("trigger.") ? null : h("i", { class: "fport in", "data-in": n.id, style: `top:${NODE_H / 2 - 6}px` }),
        ...T.ports.map((p, i) => [h("i", { class: "fport out p-" + p, title: p, "data-out": n.id, "data-port": p, style: `top:${portY(np, i) - 6}px` }), np > 1 ? h("span", { class: "plab", style: `top:${portY(np, i) - 7}px` }, p) : null]));
    });
    world.replaceChildren(wires, ...els); drawWires(); drawMini();
  }
  function drawMini() {
    if (!E.nodes.length || !vp.clientWidth) { mini.replaceChildren(); return; }
    const k = E.view.k, vw = vp.clientWidth / k, vh = vp.clientHeight / k, vx = -E.view.x / k, vy = -E.view.y / k;
    const x0 = Math.min(vx, ...E.nodes.map(n => n.x)), y0 = Math.min(vy, ...E.nodes.map(n => n.y)), x1 = Math.max(vx + vw, ...E.nodes.map(n => n.x + NODE_W)), y1 = Math.max(vy + vh, ...E.nodes.map(n => n.y + NODE_H));
    const s = Math.min(150 / (x1 - x0), 100 / (y1 - y0)); mini._m = { x0, y0, s };
    const box = (x, y, w, hh) => `left:${(x - x0) * s}px;top:${(y - y0) * s}px;width:${w * s}px;height:${hh * s}px`;
    mini.replaceChildren(...E.nodes.map(n => h("i", { style: box(n.x, n.y, NODE_W, NODE_H) })), h("b", { style: box(vx, vy, vw, vh) }));
  }
  mini.onpointerdown = ev => {
    const m = mini._m; if (!m) return; const r = mini.getBoundingClientRect();
    E.view.x = vp.clientWidth / 2 - ((ev.clientX - r.left) / m.s + m.x0) * E.view.k; E.view.y = vp.clientHeight / 2 - ((ev.clientY - r.top) / m.s + m.y0) * E.view.k; applyView();
  };
  function zoom(f, cx, cy) {
    const k = Math.min(2, Math.max(0.3, E.view.k * f)), g = k / E.view.k; cx = cx ?? vp.clientWidth / 2; cy = cy ?? vp.clientHeight / 2;
    E.view.x = cx - (cx - E.view.x) * g; E.view.y = cy - (cy - E.view.y) * g; E.view.k = k; applyView();
  }
  vp.addEventListener("wheel", ev => { ev.preventDefault(); const r = vp.getBoundingClientRect(); zoom(ev.deltaY < 0 ? 1.1 : 1 / 1.1, ev.clientX - r.left, ev.clientY - r.top); }, { passive: false });
  const boxEl = h("div", { class: "fl-box" });
  vp.onpointerdown = ev => {
    if (ev.button !== 0 && ev.button !== 1) return;
    const t = ev.target, out = t.closest("[data-out]"), nd = t.closest(".fnode"), ed = t.closest("[data-edge]");
    vp.setPointerCapture(ev.pointerId);
    drag = { p0: { x: ev.clientX, y: ev.clientY }, moved: false, shift: ev.shiftKey || ev.ctrlKey || ev.metaKey };
    if (ev.button === 1) { ev.preventDefault(); drag.k = "pan"; drag.vx = E.view.x; drag.vy = E.view.y; }
    else if (out) { drag.k = "wire"; drag.from = out.dataset.out; drag.port = out.dataset.port; wireTmp = svg("path", { class: "w tmp" }); }
    else if (nd) {
      const n = byId(nd.dataset.id);
      if (drag.shift) { const ids = new Set(E.multi); ids.has(n.id) ? ids.delete(n.id) : ids.add(n.id); setSel([...ids]); drawCanvas(); drawSide(); drag = null; return; }
      if (!E.multi.has(n.id)) { setSel([n.id]); drawCanvas(); drawSide(); }
      drag.k = "node"; drag.n = n; drag.orig = E.nodes.filter(x => E.multi.has(x.id)).map(x => [x, x.x, x.y]);
    }
    else if (ed) { E.multi = new Set(); E.sel = { t: "e", id: +ed.dataset.edge }; drawCanvas(); drawSide(); drag = null; }
    else if (E.mode === "pan" || ev.altKey) { drag.k = "pan"; drag.vx = E.view.x; drag.vy = E.view.y; }
    else { drag.k = "box"; drag.base = drag.shift ? new Set(E.multi) : new Set(); vp.append(boxEl); }
  };
  vp.onpointermove = ev => {
    if (!drag) return;
    const dx = ev.clientX - drag.p0.x, dy = ev.clientY - drag.p0.y;
    if (!drag.moved && Math.hypot(dx, dy) < 3) return;
    if (drag.k === "node" && !drag.moved) snap();
    drag.moved = true;
    if (drag.k === "pan") { E.view.x = drag.vx + dx; E.view.y = drag.vy + dy; applyView(); }
    else if (drag.k === "node") {
      for (const [n, x, y] of drag.orig) { n.x = Math.round(x + dx / E.view.k); n.y = Math.round(y + dy / E.view.k); const el = world.querySelector(`[data-id="${n.id}"]`); el.style.left = n.x + "px"; el.style.top = n.y + "px"; }
      drawWires(); drawMini();
    }
    else if (drag.k === "box") {
      const r = vp.getBoundingClientRect(), x0 = Math.min(drag.p0.x, ev.clientX), y0 = Math.min(drag.p0.y, ev.clientY);
      boxEl.style.cssText = `left:${x0 - r.left}px;top:${y0 - r.top}px;width:${Math.abs(dx)}px;height:${Math.abs(dy)}px`;
      const a = toWorld({ clientX: x0, clientY: y0 }), b = toWorld({ clientX: x0 + Math.abs(dx), clientY: y0 + Math.abs(dy) });
      setSel([...new Set([...drag.base, ...E.nodes.filter(n => n.x < b.x && n.x + NODE_W > a.x && n.y < b.y && n.y + NODE_H > a.y).map(n => n.id)])]); paintSel();
    }
    else if (drag.k === "wire") { wireTmp.setAttribute("d", curve(outPos(byId(drag.from), drag.port), toWorld(ev))); }
  };
  vp.onpointerup = ev => {
    const d = drag; drag = null; if (!d) return;
    if (d.k === "box") { boxEl.remove(); if (!d.moved && !d.shift && (E.sel || E.multi.size)) { setSel([]); drawCanvas(); } drawSide(); }
    if (d.k === "pan" && !d.moved && (E.sel || E.multi.size)) { setSel([]); drawCanvas(); drawSide(); }
    if (d.k === "wire") {
      wireTmp = null;
      const nd = document.elementFromPoint(ev.clientX, ev.clientY)?.closest(".fnode"), to = nd && byId(nd.dataset.id);
      if (to && to.id !== d.from && !to.type.startsWith("trigger.") && !E.edges.some(e => e.from === d.from && e.out === d.port && e.to === to.id)) { snap(); E.edges.push({ from: d.from, out: d.port, to: to.id }); }
      else if (to) say("A wire cannot go there (a trigger has no input, and a step cannot join itself).");
      drawCanvas();
    }
    if (d.k === "node") { if (!d.moved && E.multi.size > 1) { setSel([d.n.id]); drawSide(); } drawCanvas(); }
  };
  vp.ondragover = ev => ev.preventDefault();
  vp.ondrop = ev => { ev.preventDefault(); const t = ev.dataTransfer.getData("text/plain"), p = toWorld(ev); if (NT[t]) addNode(t, p.x - NODE_W / 2, p.y - NODE_H / 2); };
  function addNode(type, x, y) {
    snap(); let i = 1; while (byId("n" + i)) i++;
    const n = { id: "n" + i, type, x: Math.round(x), y: Math.round(y), cfg: NT[type].cfg() };
    if (type === "action.script" && scripts[0]) n.cfg.script = scripts[0].id;
    E.nodes.push(n); setSel([n.id]); drawCanvas(); drawSide();
  }
  const newId = used => { let i = 1; while (byId("n" + i) || used.has("n" + i)) i++; return "n" + i; };
  const chosen = () => E.nodes.filter(n => E.multi.has(n.id));
  function removeSel() {
    if (E.sel && E.sel.t === "e") { snap(); E.edges.splice(E.sel.id, 1); E.sel = null; drawCanvas(); drawSide(); return; }
    if (!E.multi.size) return; snap();
    E.nodes = E.nodes.filter(n => !E.multi.has(n.id)); E.edges = E.edges.filter(e => !E.multi.has(e.from) && !E.multi.has(e.to));
    setSel([]); drawCanvas(); drawSide();
  }
  // delete the chosen steps but join each wire coming in to the wire(s) leaving by the step's first port, so the flow still runs through the gap
  function removeKeep() {
    const ids = chosen().filter(n => !n.type.startsWith("trigger.")).map(n => n.id); if (!ids.length) return say("Choose a step (not a trigger) first.", true);
    snap();
    for (const id of ids) {
      const n = byId(id), first = NT[n.type].ports[0], ins = E.edges.filter(e => e.to === id), outs = E.edges.filter(e => e.from === id && e.out === first);
      E.edges = E.edges.filter(e => e.from !== id && e.to !== id);
      for (const i of ins) for (const o of outs) if (i.from !== o.to && !E.edges.some(e => e.from === i.from && e.out === i.out && e.to === o.to)) E.edges.push({ from: i.from, out: i.out, to: o.to });
      E.nodes = E.nodes.filter(x => x.id !== id);
    }
    setSel([]); drawCanvas(); drawSide();
  }
  function toggleOff() {
    const ns = chosen().filter(n => !n.type.startsWith("trigger.")); if (!ns.length) return say("Choose a step (not a trigger) first.", true);
    snap(); const off = !ns.every(n => n.cfg.disabled); ns.forEach(n => n.cfg.disabled = off); drawCanvas(); drawSide();
  }
  // copy keeps wires between the chosen steps only; paste gives fresh ids and an offset, and every pasted step is checked again when you Save
  const clipOf = () => ({ nodes: structuredClone(chosen()), edges: structuredClone(E.edges.filter(e => E.multi.has(e.from) && E.multi.has(e.to))) });
  function copySel() {
    if (!E.multi.size) return say("Choose some steps first.", true);
    FCLIP = { ...clipOf(), n: 0 }; say(`Copied ${FCLIP.nodes.length} step(s).`);
  }
  function pasteClip(clip, step) {
    if (!clip) return say("Nothing copied yet.", true);
    const src = clip.nodes;
    if (E.nodes.length + src.length > 60) return say("A flow can have at most 60 steps.", true);
    snap(); const used = new Set(), map = {}, off = 40 * step;
    for (const n of src) { map[n.id] = newId(used); used.add(map[n.id]); }
    const added = src.map(n => {
      const c = structuredClone(n.cfg), x = { id: map[n.id], type: n.type, x: Math.round(n.x + off), y: Math.round(n.y + off), cfg: c };
      if (n.type === "logic.condition") c.node = map[c.node] || ""; // an If that looked at a step left behind must be pointed again
      if (typeof c.text === "string") c.text = c.text.replace(/\{(\w+)\.(exit|ok|state|stdout)\}/g, (m, id, f) => map[id] ? `{${map[id]}.${f}}` : m);
      if (isDanger(x)) c.confirmed = false; // reboot, shut down and disable ask again on Save
      return x;
    });
    E.nodes.push(...added); E.edges.push(...clip.edges.filter(e => map[e.from] && map[e.to]).map(e => ({ from: map[e.from], out: e.out, to: map[e.to] })));
    setSel(added.map(n => n.id)); drawCanvas(); drawSide();
    say(`Pasted ${added.length} step(s).`);
  }
  const paste = () => FCLIP ? pasteClip(FCLIP, ++FCLIP.n) : say("Nothing copied yet.", true);
  const dupSel = () => E.multi.size ? pasteClip(clipOf(), 1) : say("Choose some steps first.", true);
  function cutSel() { if (!E.multi.size) return say("Choose some steps first.", true); copySel(); removeSel(); }
  function nudge(dx, dy) { if (!E.multi.size) return; snap(); chosen().forEach(n => { n.x += dx; n.y += dy; }); drawCanvas(); }
  const restore = (from, to) => { const u = from.pop(); if (!u) return; to.push(JSON.stringify([E.nodes, E.edges])); [E.nodes, E.edges] = JSON.parse(u); setSel([]); E.dirty = true; drawCanvas(); drawSide(); };
  const undo = () => restore(E.undo, E.redo), redo = () => restore(E.redo, E.undo);
  const kh = ev => {
    if (!vp.isConnected) return document.removeEventListener("keydown", kh);
    if (/INPUT|TEXTAREA|SELECT/.test(ev.target.tagName)) return;
    const k = ev.key.toLowerCase(), mod = ev.ctrlKey || ev.metaKey, arrows = { arrowleft: [-1, 0], arrowright: [1, 0], arrowup: [0, -1], arrowdown: [0, 1] };
    if (ev.key === "Delete" || ev.key === "Backspace") { ev.preventDefault(); removeSel(); }
    else if (mod && k === "z" && !ev.shiftKey) { ev.preventDefault(); undo(); }
    else if (mod && (k === "y" || (k === "z" && ev.shiftKey))) { ev.preventDefault(); redo(); }
    else if (mod && k === "a") { ev.preventDefault(); setSel(E.nodes.map(n => n.id)); drawCanvas(); drawSide(); }
    else if (mod && k === "c") { ev.preventDefault(); copySel(); }
    else if (mod && k === "x") { ev.preventDefault(); cutSel(); }
    else if (mod && k === "v") { ev.preventDefault(); paste(); }
    else if (mod && k === "d") { ev.preventDefault(); dupSel(); }
    else if (arrows[k] && E.multi.size) { ev.preventDefault(); const m = ev.shiftKey ? 40 : 8; nudge(arrows[k][0] * m, arrows[k][1] * m); }
  };
  document.addEventListener("keydown", kh);

  // ---- side panel: settings of the chosen step, and what it did in the shown run
  const form = h("div"), resBox = h("div");
  const field = (label, input) => [h("label", {}, label), input];
  const inp = (v, on, type) => { const e = h("input", { type: type || "text" }); e.value = v ?? ""; e.onchange = () => { snap(); on(type === "number" ? +e.value : e.value); drawCanvas(); drawSide(); }; return e; };
  // Notify step: tick channels. None or "All channels" = every channel; one = old `channel` string; several = `channels` array.
  const chanPicker = c => {
    const on = new Set(c.channels && c.channels.length ? c.channels : c.channel ? [c.channel] : []);
    const row = (id, name, icon) => { const cb = h("input", { type: "checkbox" }); cb.checked = id ? on.has(id) : !on.size; cb.dataset.id = id; return h("label", { class: "chan-row" }, cb, icon ? mi("chan-" + icon) : null, h("span", {}, name)); };
    const box = h("div", { class: "chan-pick" }, row("", "All channels"), ...chans.map(x => row(x.id, x.name, x.type)));
    box.onchange = ev => {
      snap();
      const all = box.querySelector("input[data-id='']");
      if (ev.target === all) box.querySelectorAll("input[data-id]:not([data-id=''])").forEach(i => i.checked = false);
      const ids = [...box.querySelectorAll("input:checked")].map(i => i.dataset.id).filter(Boolean);
      all.checked = !ids.length;
      delete c.channels; c.channel = ids.length === 1 ? ids[0] : "";
      if (ids.length > 1) c.channels = ids;
    };
    return box;
  };
  const sel = (opts, v, on) => { const e = h("select", {}, ...opts.map(([val, t]) => h("option", { value: val }, t))); e.value = v; e.onchange = () => { snap(); on(e.value); drawCanvas(); drawSide(); }; return e; };
  const targetBoxes = (c, label) => {
    const box = (id, text) => { const b = h("input", { type: "checkbox", style: "width:auto;display:inline" }); b.checked = c.targets.includes(id); b.onchange = () => { snap(); c.targets = b.checked ? [...c.targets, id] : c.targets.filter(x => x !== id); drawCanvas(); }; return h("label", { style: "display:flex;gap:4px;align-items:center" }, b, text); };
    return [h("label", {}, label || "Machines (Home Assistant and the never-run list are always refused)"), ...ms.map(m => box(m.id, m.name)), ...groups.map(g => box("group:" + g.id, "Group " + g.name))];
  };
  const svcName = (c, kids) => kids.push(...field("Kind", sel([["service", "Windows service / systemd unit"], ["docker", "Docker container"]], c.kind, v => c.kind = v)), ...field("Name (the service, unit or container name)", inp(c.name, v => c.name = v)));
  const isDanger = n => (n.type === "action.power" && ["reboot", "shutdown"].includes(n.cfg.op)) || (n.type === "action.service" && n.cfg.op === "startup" && n.cfg.mode === "disabled");
  const isDestr = n => n.type === "action.power" || n.type === "action.compose" || n.type === "action.community" || (n.type === "action.service" && (["stop", "restart"].includes(n.cfg.op) || isDanger(n))) || (n.type === "action.updates" && ["install_all", "install_security"].includes(n.cfg.op)); // mirrors destructive() on the server
  const dangerText = n => n.type === "action.power" ? `${n.cfg.op === "reboot" ? "REBOOT" : "SHUT DOWN"} the chosen machines when this flow runs, with no one asking first.` : "DISABLE the service on the chosen machines when this flow runs.";
  function drawSide() {
    const s = E.sel;
    if (!s) { form.replaceChildren(h("p", { class: "mute" }, E.multi.size > 1 ? `${E.multi.size} steps chosen. Drag to move them together, arrow keys nudge, Delete removes them.` : "Click a step to change it (Shift-click or drag a box to choose several). Drag from a round dot on its right edge to another step to wire them. Click a wire, then Delete, to remove it.")); drawRes(); return; }
    if (s.t === "e") { form.replaceChildren(h("p", { class: "mute" }, "Wire selected."), h("button", { onclick: removeSel }, "Delete wire")); drawRes(); return; }
    const n = byId(s.id), c = n.cfg, kids = [h("strong", { class: "fl-sh" }, mi("step-" + STEP_ICON[n.type]), NT[n.type].t + " (" + n.id + ")")];
    if (n.type === "trigger.schedule") {
      kids.push(field("Repeat", sel([["daily", "Every day"], ["weekly", "Every week"], ["hours", "Every N hours"]], c.kind, v => c.kind = v)));
      if (c.kind !== "hours") kids.push(field("At (server time)", inp(c.at, v => c.at = v || "00:00", "time")));
      if (c.kind === "weekly") kids.push(field("Day", sel(FDAYS.map((d, i) => [i, d]), c.weekday, v => c.weekday = +v)));
      if (c.kind === "hours") kids.push(field("Hours", inp(c.hours, v => c.hours = v, "number")));
    } else if (n.type === "trigger.manual") kids.push(h("p", { class: "mute" }, "Starts the flow when you press Run now."));
    else if (n.type === "action.script") {
      kids.push(field("Script", sel(scripts.map(x => [x.id, x.name + (x.risky ? " (risky)" : "")]), c.script, v => c.script = v)), field("Value, if the script asks for one", inp(c.param, v => c.param = v)));
      kids.push(...targetBoxes(c));
    } else if (n.type === "action.community") {
      kids.push(...field("Proxmox host (save its SSH login on Hosts, Proxmox, Community Scripts first)", sel([["", "(pick)"], ...pves.map(x => [x.id, x.name])], c.host, v => c.host = v)),
        ...field("Script (from the Proxmox VE Community Scripts library)", sel([["", "(pick)"], ...lib.map(x => [x.s, x.n + " (" + x.t + ")"])], c.slug, v => c.slug = v)),
        h("p", { class: "mute" }, "Third-party code that runs as root on the host, unattended, with the script's defaults. Every run is in the audit log. Put an Ask first step before it."));
    } else if (n.type === "action.telegram") {
      const t = h("textarea", { rows: 3 }); t.value = c.text; t.onchange = () => { snap(); c.text = t.value; drawCanvas(); };
      kids.push(field("Message (use {n2.exit} for a step's exit code, {machines}, {flow}, {event} from a machine or service trigger)", t), field("Send to", chanPicker(c)));
    } else if (n.type === "action.wait") kids.push(field("Seconds (1 to 86400)", inp(c.seconds, v => c.seconds = v, "number")));
    else if (n.type === "trigger.machine") kids.push(...field("Fires when", sel([["offline", "it goes offline"], ["online", "it comes online"], ["booted", "it has booted (new boot time)"], ["reboot_pending", "it needs a restart"]], c.event, v => c.event = v)), ...targetBoxes(c));
    else if (n.type === "trigger.disk") kids.push(...field("Fires when a disk is over (%)", inp(c.pct, v => c.pct = v, "number")), ...targetBoxes(c));
    else if (n.type === "trigger.alert") kids.push(...field("Fires when", sel([["", "any alert"], ["offline", "a machine is offline"], ["disk", "a disk is full"], ["rollback", "an agent update was rolled back"], ["outofdate", "an agent is out of date"]], c.kind, v => c.kind = v)), h("p", { class: "mute" }, "Alerts raised by flows themselves never start a flow."));
    else if (n.type === "trigger.agent") kids.push(h("p", { class: "mute" }, "Fires once for each new machine that enrols after the flow is turned on."));
    else if (n.type === "trigger.webhook") {
      const out = h("p", { class: "mute" }, "Save the flow and turn it on first. The link is shown once; making a new one replaces the old. Up to 10 calls a minute, POST only.");
      const call = async op => { if (!E.id || E.dirty) return say("Save the flow first.", true); try { const r = await api(`api/flows/${E.id}/webhook/${n.id}${op ? "?op=revoke" : ""}`, {}); out.textContent = op ? "Link revoked." : "Your link (copy it now, it is not shown again): " + location.origin + r.path; } catch (e) { say(e.message, true); } };
      kids.push(out, tbtn("webhook", "Make a new link", () => call(""), "Make a new secret link"), tbtn("delete", "Revoke the link", () => call("revoke"), "Stop the link working"));
    } else if (n.type === "trigger.service") {
      svcName(c, kids);
      kids.push(...field("Fires when", sel([["stopped", "it stops"], ["started", "it starts"], ["failed", "it fails"], ["flapping", "it keeps changing (3 times in 30 minutes)"]], c.event, v => c.event = v)),
        ...field("Check every (minutes, 1 to 60)", inp(c.every, v => c.every = v, "number")), ...targetBoxes(c));
    } else if (n.type === "action.service") {
      svcName(c, kids);
      kids.push(...field("Do", sel([["start", "Start"], ["stop", "Stop"], ["restart", "Restart"], ["startup", "Set startup type"]], c.op, v => { c.op = v; c.confirmed = false; })));
      if (c.op === "startup") kids.push(...field("Startup type (Linux and Docker have no delayed)", sel([["automatic", "Automatic"], ["delayed", "Automatic, delayed (Windows)"], ["manual", "Manual"], ["disabled", "Disabled (asks you to confirm)"]], c.mode, v => { c.mode = v; c.confirmed = false; })));
      kids.push(...targetBoxes(c));
    } else if (n.type === "action.power") kids.push(...field("Do", sel([["reboot", "Reboot (asks you to confirm)"], ["shutdown", "Shut down (asks you to confirm)"]], c.op, v => { c.op = v; c.confirmed = false; })), h("p", { class: "mute" }, "The machine goes down about 20 seconds after the command reaches it."), ...targetBoxes(c));
    else if (n.type === "action.wake") kids.push(...field("MAC address to wake", inp(c.mac, v => c.mac = v)), ...targetBoxes(c, "Send the magic packet from (an online machine on the same network)"));
    else if (n.type === "action.updates") {
      kids.push(...field("Do", sel([["check", "Check for updates"], ["install_security", "Install security updates"], ["install_all", "Install all updates"], ["docker_pull", "Pull the newest Docker image of a container"]], c.op, v => c.op = v)));
      if (c.op === "docker_pull") kids.push(...field("Container name", inp(c.name, v => c.name = v)));
      kids.push(...targetBoxes(c));
    } else if (n.type === "action.compose") {
      const t = h("textarea", { rows: 6, placeholder: "Paste a Compose file here to use it instead of the template. Do not put passwords in it." }); t.value = c.compose; t.onchange = () => { snap(); c.compose = t.value; };
      kids.push(...field("Stack template (used when nothing is pasted)", sel([["uptime-kuma", "Uptime Kuma"], ["pihole", "Pi-hole"], ["jellyfin", "Jellyfin"], ["home-assistant", "Home Assistant"]], c.template, v => c.template = v)), field("Or your own Compose file", t),
        ...field("Stack name (lowercase letters, digits, - _)", inp(c.name, v => c.name = v)), ...field("Health check link (optional, like http://localhost:3001; empty = every container running)", inp(c.health, v => c.health = v)),
        ...field("Wait for healthy (seconds, 10 to 600)", inp(c.wait, v => c.wait = v, "number")), h("p", { class: "mute" }, "Linux machines with Docker Compose. If the check fails the previous version is put back (a first deploy is stopped). Put an Ask first step before it."), ...targetBoxes(c));
    } else if (n.type === "logic.machine") {
      kids.push(...field("Machine", sel([["", "(pick)"], ...ms.map(m => [m.id, m.name])], c.machine, v => c.machine = v)),
        ...field("Test", sel([["online", "is online"], ["offline", "is offline"], ["reboot_pending", "needs a restart"], ["updates_over", "has more pending updates than"], ["uptime_over", "has been up more hours than"]], c.test, v => c.test = v)));
      if (/_over/.test(c.test)) kids.push(...field("Number", inp(c.value, v => c.value = v, "number")));
    } else if (n.type === "logic.approval") {
      kids.push(...field("Ask on (a Telegram channel)", sel([["", "(pick)"], ...chans.filter(x => x.type === "telegram").map(x => [x.id, x.name])], c.channel, v => c.channel = v)),
        ...field("Message (optional)", inp(c.text, v => c.text = v)), ...field("Wait up to (minutes, 1 to 1440); no answer cancels the run", inp(c.minutes, v => c.minutes = v, "number")),
        h("p", { class: "mute" }, "Put this before any Reboot, Service stop/restart or Install updates step. The message shows what comes next, with Approve and Deny buttons. Only the Tether chat can answer. Test runs never ask."));
    } else if (n.type === "logic.condition") {
      kids.push(field("Look at step", sel([["", "(pick)"], ...E.nodes.filter(x => x.id !== n.id).map(x => [x.id, NT[x.type].t + " (" + x.id + ")"])], c.node, v => c.node = v)),
        field("Test", sel([["ok", "it worked"], ["failed", "it failed"], ["exit_is", "exit code is"], ["exit_not", "exit code is not"], ["contains", "output contains"]], c.test, v => c.test = v)));
      if (/exit|contains/.test(c.test)) kids.push(field("Value", inp(c.value, v => c.value = v)));
    }
    if (isDestr(n)) { const a = h("input", { type: "checkbox", style: "width:auto;display:inline" }); a.checked = !!c.noAsk; a.onchange = () => { snap(); c.noAsk = a.checked; drawCanvas(); }; kids.push(h("label", { style: "display:flex;gap:4px;align-items:center" }, a, "Run without asking (this step only, logged; you confirm on Save)")); }
    if (!n.type.startsWith("trigger.")) { const o =h("input", { type: "checkbox", style: "width:auto;display:inline" }); o.checked = !!c.disabled; o.onchange = toggleOff; kids.push(h("label", { style: "display:flex;gap:4px;align-items:center" }, o, "Switched off (skipped; the wire passes straight through)")); }
    kids.push(h("div", { class: "fl-acts" }, tbtn("delete", "Delete step", removeSel), n.type.startsWith("trigger.") ? null : tbtn("delete-keep-wire", "Delete, keep the wire", removeKeep)));
    form.replaceChildren(...kids.flat()); drawRes();
  }
  function drawRes() {
    const r = E.sel && E.sel.t === "n" && E.res && E.res[E.sel.id];
    resBox.replaceChildren(...(r ? [h("hr"), h("strong", {}, "Result: " + r.state), h("div", {}, r.out.text || ""),
      ...(r.out.machines || []).map(m => h("div", { class: "mute" }, `${m.name}: ${m.state}${m.state === "running" || m.state === "would run" ? "" : ", exit " + m.exit}${m.detail ? " (" + m.detail + ")" : ""}`)),
      r.out.stdout ? h("pre", { class: "fl-out" }, r.out.stdout) : null,
      r.state === "waiting" && r.out.ref ? h("div", { class: "fl-acts" }, ...[["approve", "Approve"], ["deny", "Deny"]].map(([a, t]) => h("button", { onclick: guard(async () => { await api(`api/flow-runs/${E.run}/answer`, { node: E.sel.id, answer: a }); follow(E.run); }) }, t))) : null] : []));
  }

  // ---- saving, running, history
  async function save() {
    const risky = E.nodes.some(n => n.type === "action.script" && (scripts.find(x => x.id === n.cfg.script) || {}).risky);
    if (risky && !confirm("RISKY: a step runs a script that can stop services, delete files or restart machines, unattended.\n\nSave it anyway?")) return false;
    for (const n of E.nodes) if (isDanger(n) && !n.cfg.confirmed) {
      if (!confirm(`CONFIRM: this step will ${dangerText(n)}\n\nSave it anyway?`)) return false;
      n.cfg.confirmed = true;
    }
    const noAsk = E.nodes.some(n => isDestr(n) && n.cfg.noAsk);
    if (noAsk && !confirm("CONFIRM: a step is set to run WITHOUT asking you first (no Ask first step). It will act on its machines every time this flow runs, and the choice is logged.\n\nSave it anyway?")) return false;
    const r = await api("api/flows", { id: E.id, name: E.name, doc: { nodes: E.nodes, edges: E.edges }, enabled: E.enabled, version: E.version, confirm: risky || noAsk });
    E.id = r.id; E.version = r.version; E.dirty = false; return true;
  }
  const guard = fn => async () => { say(""); try { await fn(); } catch (e) { say(e.message, true); } };
  async function runIt(kind) {
    if (kind === "run" && !confirm(`Run "${E.name}" now? It will really run on the machines.`)) return;
    if (kind === "run" && (E.dirty || !E.id) && !(await save())) return;
    const trig = E.sel && E.sel.t === "n" && byId(E.sel.id).type.startsWith("trigger.") ? E.sel.id : "";
    follow((await api(`api/flows/${kind === "test" ? E.id || "draft" : E.id}/${kind}`, { trigger: trig, doc: kind === "test" ? { nodes: E.nodes, edges: E.edges } : undefined })).run);
  }
  async function follow(run) {
    clearInterval(timer);
    const tick = async () => {
      try {
        const r = await api("api/flow-runs/" + run); E.res = r.nodes; E.runState = r.state; E.run = run;
        say(`${r.test ? "Test run" : "Run"}: ${r.state}`); if (!drag) drawCanvas(); drawRes();
        if (r.state !== "running" && r.state !== "waiting") { clearInterval(timer); loadHist(); }
      } catch (e) { clearInterval(timer); say(e.message, true); }
    };
    await tick(); if (E.runState === "running" || E.runState === "waiting") timer = setInterval(tick, 1500);
  }
  const hist = h("div");
  async function loadHist() {
    if (!E.id) { hist.replaceChildren(); return; }
    try {
      const rs = await api(`api/flows/${E.id}/runs`);
      hist.replaceChildren(h("strong", {}, "Run history"), rs.length ? null : h("p", { class: "mute" }, "No runs yet."), ...rs.map(r => h("div", { class: "fl-run", onclick: guard(() => follow(r.id)) },
        h("span", { class: "mute" }, when(r.started)), " ", r.test ? h("span", { class: "pill" }, "test") : null, " ", h("span", { class: "pill " + (r.state === "ok" ? "ok" : r.state === "failed" ? "bad" : "warn") }, r.state), " ", h("span", { class: "mute" }, r.actor))));
    } catch (e) { hist.replaceChildren(errBox(e)); }
  }

  // ---- page
  const nameIn = h("input", { value: E.name, style: "max-width:260px", "aria-label": "Flow name" }); nameIn.oninput = () => { E.name = nameIn.value; E.dirty = true; };
  const on = h("input", { type: "checkbox", style: "width:20px;height:20px;min-width:0;flex:none;margin:0" }); on.checked = E.enabled; on.onchange = () => { E.enabled = on.checked; E.dirty = true; };
  const addFromPal = type => { const i = E.nodes.length; addNode(type, 60 + 230 * (i % 3), 60 + 110 * Math.floor(i / 3)); };
  const palSearch = h("input", { type: "search", placeholder: "Search steps", "aria-label": "Search steps" });
  const palGroups = PAL_GROUPS.map(([pre, title]) => {
    const rows = Object.entries(NT).filter(([t]) => t.startsWith(pre + ".")).map(([type, T]) => [T, h("button", { class: "fl-pi", draggable: true, title: T.hint + " (drag it onto the canvas, or click)",
      ondragstart: ev => ev.dataTransfer.setData("text/plain", type), onclick: () => addFromPal(type) }, mi("step-" + STEP_ICON[type]), h("span", {}, T.t))]);
    return { d: h("details", { class: "fl-grp", open: true }, h("summary", {}, title, h("span", { class: "mute" }, ` ${rows.length}`)), ...rows.map(r => r[1])), rows };
  });
  palSearch.oninput = () => {
    const q = palSearch.value.trim().toLowerCase();
    for (const g of palGroups) { let n = 0; for (const [T, b] of g.rows) { const hit = !q || (T.t + " " + T.hint).toLowerCase().includes(q); b.hidden = !hit; n += hit; } g.d.hidden = !n; if (q) g.d.open = true; }
  };
  const pal = h("div", { class: "fl-pal" }, palSearch, ...palGroups.map(g => g.d));
  const zoomBar = h("div", { class: "fl-zoom" }, h("button", { class: "tb", onclick: () => zoom(1.2), "aria-label": "Zoom in", title: "Zoom in" }, mi("tool-zoom-in")), h("button", { class: "tb", onclick: () => zoom(1 / 1.2), "aria-label": "Zoom out", title: "Zoom out" }, mi("tool-zoom-out")), h("button", { class: "tb", onclick: () => { E.view = { x: 30, y: 30, k: 1 }; applyView(); }, title: "Reset view" }, mi("tool-reset-view")),
    h("button", { class: "tb", title: "Drag on empty canvas to choose steps, or to move the canvas (Alt-drag or middle button always moves it)", onclick: ev => { E.mode = E.mode === "pan" ? "select" : "pan"; ev.currentTarget.replaceChildren(mi(E.mode === "pan" ? "tool-mode-move" : "tool-mode-choose"), h("span", {}, E.mode === "pan" ? "Move canvas" : "Choose")); } }, mi("tool-mode-choose"), h("span", {}, "Choose")));
  const sep = () => h("i", { class: "tsep" });
  host.replaceChildren(
    h("div", { class: "bar-row fl-bar" }, h("span", { class: "row" }, tbtn("back", "Back", () => (!E.dirty || confirm("Leave without saving?")) && back()), nameIn, h("label", { style: "display:flex;gap:6px;align-items:center;white-space:nowrap" }, on, "Turned on")),
      h("span", { class: "row" }, tbtn("save", "Save", guard(async () => { if (await save()) { say("Saved."); loadHist(); } }), "Save", "primary"), tbtn("test", "Test", guard(() => runIt("test")), "Shows what each step would do. Scripts are not run."),
        tbtn("run", "Run now", guard(() => runIt("run"))), tbtn("stop", "Stop", guard(async () => { if (E.id) { await api(`api/flows/${E.id}/stop`, {}); say("Stopped."); } })))),
    h("div", { class: "fl-tools" }, tbtn("undo", "Undo", undo, "Ctrl+Z"), tbtn("redo", "Redo", redo, "Ctrl+Y or Shift+Ctrl+Z"), sep(),
      tbtn("copy", "Copy", copySel, "Ctrl+C"), tbtn("cut", "Cut", cutSel, "Ctrl+X"), tbtn("paste", "Paste", paste, "Ctrl+V (works in another flow too)"), tbtn("duplicate", "Duplicate", dupSel, "Ctrl+D"), sep(),
      tbtn("switch-off", "Switch off / on", toggleOff, "Skip the chosen steps; wires pass straight through"), tbtn("delete-keep-wire", "Delete, keep wire", removeKeep, "Delete the chosen steps and join the wire across the gap"), tbtn("delete", "Delete", removeSel, "Delete the chosen steps (Delete key)")),
    h("div", {}, status, err),
    h("div", { class: "fl-wrap" }, pal, h("div", { class: "fl-canvas" }, vp, zoomBar, mini), h("div", { class: "fl-side card" }, form, resBox)),
    h("div", { class: "card", style: "margin-top:12px" }, hist));
  drawCanvas(); drawSide(); applyView(); loadHist();
}
