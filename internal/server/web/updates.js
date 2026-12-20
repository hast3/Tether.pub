"use strict";
// Updates page: every machine's waiting updates in one table, install on ticked machines (confirmed, audited by the
// server like the per-machine Patching tab). Restart is always a separate, manual button; nothing here is automatic.

const upLinux = m => !/windows/i.test(m.os || "");
const upBlock = m => m.neverRun ? (/home.?assistant|hassio|haos/i.test(m.name) ? "Home Assistant, patching off" : "blocked in Settings, patching off") : m.ignoreWarn ? "updates ignored for this machine" : "";
const upFilter = { sec: false, reboot: false, os: "all" };
let upSel = new Set();

async function showUpdates() {
  setNav("updates"); clearInterval(timer);
  const band = h("div", { class: "card upband" }), look = h("div"), strip = h("div", { style: "margin-bottom:12px" }), table = h("div", { class: "card" }), bar = h("div", { class: "upbar", hidden: "" }), out = h("pre", { hidden: "" }), err = h("div", { class: "err" });
  let ms = [], sch = { windows: [], last: {}, now: 0 };
  const DAYS = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];
  const when = w => `${DAYS[w.weekday].slice(0, 3)} ${w.at}`;
  const timeOf = t => new Date(t * 1000).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hour12: false });
  const pt = m => m.patches && !m.patches.err ? m.patches : null;
  const rows = () => ms.filter(m => (!upFilter.sec || (pt(m) || {}).security) && (!upFilter.reboot || (pt(m) || {}).reboot) && (upFilter.os === "all" || (upFilter.os === "linux") === upLinux(m)));
  const sorted = l => [...l].sort((a, b) => a.name.localeCompare(b.name)); // fixed default order (by name) until a heading is clicked
  const SORT_COLS = ["Machine", "Waiting", "Security", "Checked"], SORT_GET = [m => m.name.toLowerCase(), m => pt(m) ? pt(m).pending : -1, m => pt(m) ? pt(m).security || 0 : -1, m => m.patches ? m.patches.updated || 0 : 0];
  const tickable = m => !upBlock(m) && m.online && pt(m);

  async function load() {
    try { [ms, sch] = await Promise.all([getMachines(), api("api/updates/schedule")]); } catch (e) { table.replaceChildren(errBox(e)); return; }
    upSel = new Set([...upSel].filter(id => ms.some(m => m.id === id && tickable(m))));
    draw();
  }
  const autoOf = m => sch.windows.find(w => w.enabled && !w.once && w.members.includes(m.id));
  async function cancelTonight() {
    if (!confirm("Cancel tonight? Windows starting in the next 24 hours are skipped this once, and tonight's one-time restarts are dropped. Later weeks are unchanged.")) return;
    try { await api("api/updates/cancel-tonight", {}); } catch (e) { err.textContent = e.message; }
    load();
  }
  function drawBand() {
    const nm = id => (ms.find(m => m.id === id) || { name: id }).name, on = sch.windows.filter(w => w.enabled && w.nextRun), once = on.filter(w => w.once), reg = on.filter(w => !w.once).sort((a, b) => a.nextRun - b.nextRun)[0];
    const soon = reg && reg.nextRun - sch.now <= 86400, lines = [];
    if (reg) lines.push(h("div", {}, h("b", {}, soon ? "Tonight " : "Next "), `${soon ? reg.at : when(reg)}: ${reg.members.length} machine(s) will ${reg.install ? "install security updates" : "be checked"}${reg.restart ? ", then restart if needed" : ", no restart"}. `, h("button", { class: "link", onclick: () => settings(reg.id) }, "Change")));
    for (const w of once) lines.push(h("div", {}, h("b", {}, "Restart tonight "), `${timeOf(w.nextRun)}: ${w.members.map(nm).join(", ")} (restart only; skipped if someone is logged in)`));
    if (!lines.length) lines.push(h("div", {}, h("b", {}, "Nothing scheduled. "), h("button", { onclick: () => settings() }, "Set up automatic updates")));
    else if (soon || once.length) lines.push(h("div", {}, h("button", { class: "link", onclick: cancelTonight }, "Cancel tonight")));
    const l = sch.last && sch.last.items;
    if (l && l.length) {
      const inst = l.filter(i => i.kind === "install"), done = inst.filter(i => i.ok && /^installed/.test(i.result)).length, rest = l.filter(i => /^restarted/.test(i.result)).length, bad = l.filter(i => !i.ok);
      lines.push(h("div", { class: "uplast" }, h("b", {}, "Last run "), `${sch.last.label} (${ago(sch.last.started)} ago): ${inst.length ? `${done} of ${inst.length} installed, ` : ""}${rest} restarted${bad.length ? `, ${bad.length} problem(s)` : ", all fine"}`),
        ...bad.map(i => h("div", { style: "color:var(--bad)" }, h("a", { href: `#machine/${i.machine}/patching` }, i.name), ": " + i.result)));
    }
    band.replaceChildren(h("h2", { class: "lbl" }, ic("schedules"), "Schedule"), ...lines);
  }
  function draw() {
    drawBand();
    const live = ms.filter(m => !upBlock(m) && pt(m)), P = live.map(pt);
    const oldest = live.length ? Math.min(...live.map(m => m.patches.updated)) : 0, sec = P.reduce((a, p) => a + (p.security || 0), 0), old = P.filter(p => p.pending).length, rb = P.filter(p => p.reboot).length;
    strip.replaceChildren(h("div", { class: "stiles", style: "margin:0" }, tile("Out of date", "update", String(old), "machines", sec ? "bad" : old ? "warn" : "ok"), tile("Security", "warning", String(sec), "updates waiting", sec ? "bad" : ""),
      tile("Restart needed", "restart", String(rb), "machines", rb ? "warn" : ""), tile("Oldest check", "schedules", oldest ? ago(oldest) : "-", "each machine's is below")));
    const bad = ms.filter(m => !upBlock(m) && m.online && (m.patches ? m.patches.err : false)), looks = [
      ...live.filter(m => m.online && pt(m).security).map(m => ["bad", m, `${pt(m).security} security update${pt(m).security > 1 ? "s" : ""} waiting`]),
      ...bad.map(m => ["warn", m, "the last update check failed"]), ...live.filter(m => m.online && pt(m).reboot).map(m => ["warn", m, "needs a restart"])];
    look.replaceChildren(...(looks.length ? [needsLook(looks.some(l => l[0] === "bad") ? "bad" : "warn", ...looks.map(([lv, m, t]) => h("div", { class: "lbl kbrow" }, h("span", { class: "pill " + lv }, lv === "bad" ? "security" : /restart/.test(t) ? "restart" : "check"), h("a", { href: `#machine/${m.id}/patching` }, m.name), h("span", { class: "mute" }, t))))] : []));
    const rs = rows(), sel = rs.filter(tickable);
    const all = h("input", { type: "checkbox", "aria-label": "Select all", checked: sel.length > 0 && sel.every(m => upSel.has(m.id)), onchange: e => { sel.forEach(m => e.target.checked ? upSel.add(m.id) : upSel.delete(m.id)); draw(); } });
    const chip = (k, l) => h("button", { class: upFilter[k] ? "on" : "", onclick: () => { upFilter[k] = !upFilter[k]; draw(); } }, l);
    const os = (v, l) => h("button", { class: upFilter.os === v ? "on" : "", onclick: () => { upFilter.os = v; draw(); } }, l);
    table.replaceChildren(h("div", {}, h("div", { class: "rng" }, h("label", { class: "upall" }, all, " Select all"), chip("sec", "Has security updates"), chip("reboot", "Needs restart"), os("all", "Any system"), os("linux", "Linux"), os("win", "Windows")),
      sortBar("up", SORT_COLS, draw),
      h("table", { class: "uptbl" }, h("tr", {}, h("th", {}), ...SORT_COLS.map((t, i) => sortTh("up", t, i, draw)), h("th", {})),
        ...sortRows("up", sorted(rs), SORT_GET).map(m => {
          const p = pt(m), why = upBlock(m), dim = why || !m.online ? "opacity:.55" : "";
          return h("tr", { style: dim }, h("td", { class: "upck" }, h("input", { type: "checkbox", disabled: !tickable(m), "aria-label": "Select " + m.name, checked: upSel.has(m.id), onchange: e => { e.target.checked ? upSel.add(m.id) : upSel.delete(m.id); drawBar(); } })),
            h("td", { class: "upname" }, sdot(why || !m.online ? "" : !p ? "warn" : p.security ? "bad" : p.pending ? "warn" : "ok", why ? "patching off" : !m.online ? "offline" : !p ? "no check yet" : p.security ? "security updates waiting" : p.pending ? "updates waiting" : "up to date"), " ", h("a", { href: `#machine/${m.id}/patching` }, m.name), why ? h("div", { class: "mute" }, why) : !m.online ? h("div", { class: "mute" }, "offline") : null, autoOf(m) ? h("div", { class: "mute" }, "auto: " + when(autoOf(m))) : null),
            h("td", { "data-l": "Waiting" }, p ? String(p.pending) : "-"), h("td", { "data-l": "Security" }, p ? (p.security ? h("span", { class: "pill bad" }, String(p.security)) : "0") : "-"),
            h("td", { class: "mute upchk" }, p ? "checked " + ago(m.patches.updated) + " ago" : m.patches ? "check failed" : "not checked yet"),
            h("td", { class: "upflag" }, p && p.reboot && !why ? h("span", { class: "pill warn" }, "restart needed") : null));
        })),
      rs.length ? null : h("p", { class: "mute" }, "No machines match.")));
    drawBar();
  }
  const picked = () => ms.filter(m => upSel.has(m.id));
  async function describe(scope, list = picked()) { // from each agent's last check, not a live dry run
    let t = "Preview (from each machine's last check, not a live dry run)\n";
    for (const m of list) {
      const { patches: p } = await api(`api/machines/${m.id}/patches`), u = ((p && p.updates) || []).filter(x => scope === "all" || x.security), total = p ? (scope === "security" ? p.security : p.pending) : 0;
      t += `\n${m.name}: ${total} to install\n` + u.map(x => `  ${x.name} ${x.version || ""}${x.security ? "  [security]" : ""}`).join("\n") + (total > u.length ? `\n  ...and ${total - u.length} more not listed by the agent` : "") + "\n";
    }
    return t;
  }
  async function preview(scope) {
    err.textContent = ""; out.hidden = false; out.textContent = "Reading the last check…";
    try { out.textContent = await describe(scope); } catch (e) { out.hidden = true; err.textContent = e.message; }
  }
  async function install(scope, list = picked(), confirmed = false) {
    err.textContent = ""; let text;
    if (!confirmed) {
      try { text = await describe(scope); } catch (e) { err.textContent = e.message; return; }
      if (!confirm(`Install ${scope === "security" ? "security updates only" : "ALL updates"} on ${list.length} machine(s)?\n\n${text}\nEach runs as the agent's account, can take up to 10 minutes, and is recorded in the audit log. Nothing is restarted.`)) return;
    }
    bar.querySelectorAll("button").forEach(b => b.disabled = true); allBtn.disabled = true; out.hidden = false; out.textContent = "";
    out.scrollIntoView({ block: "nearest" });
    for (const m of list) {
      out.textContent += `${m.name}: installing…\n`;
      try {
        const { id } = await api(`api/machines/${m.id}/patches/install`, { scope, confirm: true });
        for (let r; ;) { await new Promise(ok => setTimeout(ok, 3000)); r = await api("api/commands/" + id); if (r.state !== "running") { out.textContent += `${m.name}: exit ${r.exit}${r.detail ? " (" + r.detail + ")" : ""}\n`; break; } }
      } catch (e) { out.textContent += `${m.name}: ${e.message}\n`; }
    }
    out.textContent += "Done. Counts refresh as each agent re-checks. Nothing was restarted: tick machines that say \"restart needed\" and use Restart now or Restart tonight.";
    allBtn.disabled = false; setTimeout(load, 8000); load();
  }
  // "Update all machines": pick security or all, see the preview, one Install button. Restart stays separate.
  function updateAll() {
    let scope = "security", n = 0;
    const dlg = h("dialog", { class: "updlg" }), pick = h("div", { class: "seg", role: "radiogroup", "aria-label": "What to install" }), who = h("p", {}), pv = h("pre", { class: "uppv" }), msg = h("div", { class: "err" });
    const ok = h("button", { class: "primary" }, "Install");
    const list = () => ms.filter(m => tickable(m) && (scope === "security" ? pt(m).security : pt(m).pending));
    async function draw() {
      pick.replaceChildren(...[["security", "Security updates only"], ["all", "All updates"]].map(([v, l]) => h("button", { role: "radio", "aria-checked": String(scope === v), class: scope === v ? "on" : "", onclick: () => { scope = v; draw(); } }, l)));
      const l = list(), skip = ms.filter(m => !tickable(m)).length, n0 = ++n;
      who.textContent = l.length ? `${l.length} machine(s) have ${scope === "security" ? "security updates" : "updates"} waiting: ${l.map(m => m.name).join(", ")}.` + (skip ? ` ${skip} skipped (offline, not checked yet, or patching off).` : "") : `No machine has ${scope === "security" ? "security updates" : "updates"} waiting.`;
      ok.textContent = l.length ? `Install on ${l.length} machine(s)` : "Nothing to install"; ok.disabled = !l.length;
      pv.textContent = l.length ? "Reading the last check…" : "";
      if (l.length) try { const t = await describe(scope, l); if (n0 === n) pv.textContent = t; } catch (e) { msg.textContent = e.message; }
    }
    ok.onclick = () => { const l = list(); dlg.close(); install(scope, l, true); };
    dlg.replaceChildren(h("div", { class: "bar-row" }, h("strong", {}, "Update all machines"), h("button", { class: "link", onclick: () => dlg.close() }, "Close")),
      h("p", { class: "mute" }, "What to install:"), pick, who, pv,
      h("p", { class: "mute" }, "Each install runs on the machine, can take up to 10 minutes and is recorded in the audit log. Nothing restarts; restarting is a separate step on this page."),
      msg, h("div", { class: "row" }, ok, h("button", { onclick: () => dlg.close() }, "Cancel")));
    dlg.onclose = () => dlg.remove(); document.body.append(dlg); dlg.showModal(); draw();
  }
  const allBtn = h("button", { class: "primary lbl", onclick: updateAll }, ic("update", 16), "Update all machines");
  async function restart() {
    const need = picked().filter(m => pt(m) && pt(m).reboot);
    if (!need.length) { err.textContent = "None of the ticked machines say they need a restart."; return; }
    if (!confirm(`Restart now: ${need.map(m => m.name).join(", ")}?\n\nEach restarts about a minute from now. Anyone logged in loses unsaved work. Recorded in the audit log.`)) return;
    out.hidden = false;
    for (const m of need) { try { await api(`api/machines/${m.id}/exec`, { cmd: upLinux(m) ? "shutdown -r +1" : "shutdown /r /t 60", timeout: 30, confirm: true }); out.textContent += `${m.name}: restart in 1 minute\n`; } catch (e) { out.textContent += `${m.name}: ${e.message}\n`; } }
  }
  async function restartTonight() {
    const need = picked().filter(m => pt(m) && pt(m).reboot);
    if (!need.length) { err.textContent = "None of the ticked machines say they need a restart."; return; }
    if (!confirm(`Restart tonight at ${timeOf(sch.restartAt)} (server time): ${need.map(m => m.name).join(", ")}?\n\nAnyone logged in gets a warning and the restart waits 15 minutes; if they are still there it is skipped. Recorded in the audit log. "Cancel tonight" undoes it.`)) return;
    try { await api("api/updates/tonight", { machines: need.map(m => m.id) }); err.textContent = ""; } catch (e) { err.textContent = e.message; }
    load();
  }
  function drawBar() {
    const n = upSel.size; bar.hidden = !n; if (!n) return;
    bar.replaceChildren(h("strong", {}, `${n} ticked`), h("button", { onclick: () => preview("security") }, "List security updates"), h("button", { onclick: () => preview("all") }, "List all updates"),
      h("button", { class: "primary", onclick: () => install("security") }, "Install security updates"), h("button", { class: "primary", onclick: () => install("all") }, "Install all updates"),
      h("button", { onclick: restart, title: "Only the ticked machines that say they need a restart" }, "Restart now"), h("button", { onclick: restartTonight, title: "Only the ticked machines that say they need a restart" }, "Restart tonight"));
  }
  // The one settings card: pick machines or groups, day, time, length, two switches. Save turns the window on.
  async function settings(editId) {
    let groups = [], st = {};
    try { [groups, st] = await Promise.all([api("api/groups"), api("api/settings")]); } catch (e) { err.textContent = e.message; return; }
    let cur = sch.windows.find(w => w.id === editId && !w.once) || null;
    const dlg = h("dialog", { class: "updlg" }), ok = ms.filter(m => !upBlock(m));
    const list = v => (v || "").split(",").map(x => x.trim()).filter(Boolean);
    const sel = (opts, val) => h("select", {}, ...opts.map(([v, l]) => h("option", { value: v, selected: String(v) === String(val) }, l)));
    const times = []; for (let i = 0; i < 48; i++) { const t = `${String(i >> 1).padStart(2, "0")}:${i % 2 ? "30" : "00"}`; times.push([t, t]); }
    const post = async (path, body) => { try { await api(path, body); dlg.close(); load(); } catch (e) { msg.textContent = e.message; } };
    const msg = h("div", { class: "err" });
    function render() {
      const w = cur || { id: "", machines: [], weekday: 0, at: "03:00", length: 120, install: true, restart: false, anyway: false }, picked = new Set(w.machines);
      const boxes = [...groups.map(g => ({ v: "group:" + g.id, l: g.name + " (group)" })), ...ok.map(m => ({ v: m.id, l: m.name }))].map(o => h("label", { class: "upopt" }, h("input", { type: "checkbox", "data-v": o.v, checked: picked.has(o.v), onchange: prev }), " " + o.l));
      const day = sel(DAYS.map((d, i) => [i, d]), w.weekday), at = sel(times, w.at), len = sel([[60, "1 hour"], [120, "2 hours"], [180, "3 hours"], [240, "4 hours"], [360, "6 hours"], [480, "8 hours"]], w.length);
      const tick = (l, on) => h("label", { class: "upopt" }, h("input", { type: "checkbox", checked: on, onchange: prev }), " " + l);
      const ins = tick("Install security updates", w.install), rst = tick("Restart if needed", w.restart), any = tick("Restart even if someone is still logged in after the 15 minute warning", w.anyway);
      const chosen = () => boxes.map(l => l.firstChild).filter(b => b.checked).map(b => b.dataset.v);
      const prevP = h("p", { class: "mute" });
      function prev() {
        const ids = new Set(chosen().flatMap(v => v.startsWith("group:") ? (groups.find(g => g.id === v.slice(6)) || { machines: [] }).machines.filter(id => ok.some(m => m.id === id)) : [v]));
        const i = ins.firstChild.checked, r = rst.firstChild.checked;
        prevP.textContent = `Will run ${DAYS[day.value]}s at ${at.value} (server time) on ${ids.size} machine(s): ${i ? "install security updates" : "no install"}${r ? ", then restart if needed. Anyone logged in is warned, then " + (any.firstChild.checked ? "restarted anyway after 15 minutes." : "that machine is skipped and says so.") : ", no restart."}`;
      }
      day.onchange = at.onchange = len.onchange = prev; prev();
      dlg.replaceChildren(h("div", { class: "bar-row" }, h("strong", {}, "Automatic updates"), h("button", { class: "link", onclick: () => dlg.close() }, "Close")),
        h("p", { class: "mute" }, sch.windows.some(x => !x.once && x.enabled) ? "Windows that are on:" : "Nothing is on. Nothing installs or restarts by itself until you save a window."),
        ...sch.windows.filter(x => !x.once).map(x => h("div", { class: "row" }, `${x.enabled ? "" : "(off) "}${when(x)}, ${x.length / 60}h, ${x.members.length} machine(s)`, " ", h("button", { onclick: () => { cur = x; render(); } }, "Edit"), h("button", { class: "link", onclick: () => confirm("Delete this window?") && post(`api/updates/windows/${x.id}/delete`, {}) }, "Delete"))),
        h("p", {}, h("strong", {}, cur ? "Edit window" : "New window"), " ", cur ? h("button", { class: "link", onclick: () => { cur = null; render(); } }, "New instead") : null),
        h("div", { class: "upmach" }, ...boxes), h("div", { class: "uprow" }, day, at, len), ins, rst, any, prevP, msg,
        h("div", { class: "row" }, h("button", { class: "primary", onclick: () => post("api/updates/windows", { id: w.id, machines: chosen(), weekday: +day.value, at: at.value, length: +len.value, install: ins.firstChild.checked, restart: rst.firstChild.checked, anyway: any.firstChild.checked, enabled: true }) }, "Save"),
          h("button", { class: "link", onclick: () => confirm("Turn off every window and drop tonight's restarts?") && post("api/updates/off", {}) }, "Turn off everything")),
        h("p", { class: "mute" }, "Never included: Home Assistant (always), the blocked list (" + (list(st.exec_block).join(", ") || "none") + ") and machines with updates ignored (" + (list(st.patch_ignore).map(id => (ms.find(m => m.id === id) || { name: id }).name).join(", ") || "none") + "). A machine is in one window; picking it again moves it. Restarts are skipped, not forced, if someone is logged in or the agent cannot tell."));
    }
    dlg.onclose = () => dlg.remove(); render(); document.body.append(dlg); dlg.showModal();
  }
  app.replaceChildren(pageHead("update", "Updates", allBtn, h("button", { class: "lbl", onclick: () => settings() }, ic("schedules", 16), "Automatic updates"), h("button", { class: "lbl", onclick: load, title: "Reload this page's numbers" }, ic("restart", 16), "Refresh")),
    look, strip, band, h("p", { class: "mute", style: "margin:12px 0 4px" }, "Or pick machines yourself: tick them below to install, list updates or restart."), table, err, out, bar);
  load();
}
