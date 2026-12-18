"use strict";
// Saved scripts (page + machine tab) and the Alerts page. A script has one command per OS family, a shell choice for each,
// an optional single value ({{param}}) asked at run time, and a risky flag that gives the stronger confirmation.

const isWin = m => /windows/i.test((m.hello && m.hello.os) || m.os || "");
const scriptFor = (sc, m) => isWin(m) ? { cmd: sc.winCmd, shell: sc.winShell } : { cmd: sc.linuxCmd, shell: sc.linuxShell };

// Confirms, runs the script on the machines, and returns a box that fills in one result row per machine.
async function runScript(sc, machines, param) {
  const names = machines.map(m => m.name).join(", ");
  const risky = sc.risky || machines.some(m => CMD_RISKY.test(scriptFor(sc, m).cmd));
  if (!confirm((risky ? "RISKY: this can stop services, delete files or restart the machine.\n\n" : "") + `Run "${sc.name}"${param ? " (" + sc.param + ": " + param + ")" : ""} on ${machines.length} machine(s)?\n\n${names}\n\nIt runs as the agent's user and is recorded in the audit log.`)) return null;
  const box = h("div");
  const rows = await api(`api/scripts/${sc.id}/run`, { machines: machines.map(m => m.id), param, confirm: true });
  for (const r of rows) {
    const out = h("pre", {}, "Running…"), pill = h("span", { class: "pill" }, "running");
    box.append(h("details", { class: "run", open: "" }, h("summary", {}, pill, " ", h("strong", {}, r.name || r.machine)), out));
    if (r.error) { pill.className = "pill bad"; pill.textContent = "not run"; out.textContent = r.error; continue; }
    (async () => {
      for (let i = 0; i < 140; i++) {
        await new Promise(ok => setTimeout(ok, 1000));
        let c; try { c = await api("api/commands/" + r.id); } catch { continue; }
        if (c.state === "running") continue;
        pill.className = "pill " + (c.exit === 0 ? "ok" : "bad"); pill.textContent = "exit " + c.exit;
        out.textContent = (c.detail ? c.detail + "\n" : "") + (c.stdout ? c.stdout : "") + (c.stderr ? "--- stderr\n" + c.stderr : "") || "(no output)";
        return;
      }
      pill.className = "pill bad"; pill.textContent = "no answer"; out.textContent = "No answer from the machine.";
    })();
  }
  return box;
}

const scriptHead = sc => h("span", {}, h("strong", {}, sc.name), sc.risky ? h("span", { class: "pill bad", style: "margin-left:6px" }, "risky") : null, h("div", { class: "mute" }, sc.descr));

// Machine tab: the scripts that have a version for this machine's OS, each with a Run button.
async function scriptsTab(m) {
  if (!m.online) return h("div", { class: "card mute" }, "Machine is offline. Scripts need it online.");
  if (m.neverRun) return h("div", { class: "card mute" }, "Scripts and commands are switched off for this machine (never-run list).");
  try {
    const list = (await api("api/scripts")).filter(sc => scriptFor(sc, m).cmd.trim()), result = h("div"), err = h("div", { class: "err" });
    return h("div", { class: "card" }, h("div", { class: "mute" }, "Saved scripts for this machine's system. Create or edit them under Menu, Scripts."),
      ...list.map(sc => {
        const p = sc.param ? h("input", { placeholder: sc.param, style: "margin:0;width:12em", "aria-label": sc.param }) : null;
        return h("div", { class: "row", style: "justify-content:space-between;padding:8px 0;border-bottom:1px solid var(--line)" }, scriptHead(sc),
          h("span", { class: "row" }, p, h("button", { class: "primary lbl", onclick: async () => {
            err.textContent = "";
            try { const b = await runScript(sc, [m], p ? p.value.trim() : ""); if (b) result.replaceChildren(b); } catch (e) { err.textContent = e.message; }
          } }, ic("terminal", 16), "Run")));
      }), list.length ? null : h("p", { class: "mute" }, "No saved scripts have a version for this system."), err, result);
  } catch (e) { return errBox(e); }
}

// Scripts page: list, create/edit, and run on several machines at once.
async function showScripts() {
  setNav("scripts"); clearInterval(timer);
  const body = h("div");
  app.replaceChildren(h("div", { class: "bar-row" }, h("strong", {}, "Scripts")), body);
  async function load() {
    let list, ms, groups;
    try { [list, ms, groups] = await Promise.all([api("api/scripts"), getMachines(), api("api/groups")]); } catch (e) { body.replaceChildren(errBox(e)); return; }
    const picks = ms.map(m => ({ m, box: h("input", { type: "checkbox", style: "width:auto;display:inline", disabled: !(m.online && !m.neverRun) }) }));
    const sel = h("select", { "aria-label": "Script", style: "margin:0" }, ...list.map(sc => h("option", { value: sc.id }, sc.name)));
    const param = h("input", { placeholder: "value (if the script asks for one)", style: "margin:0" }), result = h("div"), err = h("div", { class: "err" });
    const gpicks = groups.map(g => [g, h("input", { type: "checkbox", style: "width:auto;display:inline" })]);
    const runner = h("div", { class: "card", style: "margin-bottom:12px" }, h("strong", {}, "Run on several machines"),
      h("p", { class: "mute" }, "Pick a script and the machines. Offline machines and the never-run list (Home Assistant and TETHER_ALWAYS_BLOCK, plus Settings) cannot be selected. Each machine gets its own result row."),
      h("div", { class: "row" }, sel, param),
      h("div", { style: "margin:8px 0" }, ...picks.map(({ m, box }) => h("label", { style: "display:inline-flex;gap:4px;align-items:center;margin:0 14px 6px 0", title: m.neverRun ? "never-run list" : m.online ? "" : "offline" }, box, m.name + (m.neverRun ? " (never-run)" : m.online ? "" : " (offline)")))),
      groups.length ? h("div", { style: "margin:8px 0" }, h("span", { class: "mute" }, "Or a whole group (its machines that can run it): "), ...gpicks.map(([g, box]) => h("label", { style: "display:inline-flex;gap:4px;align-items:center;margin:0 14px 6px 0" }, box, g.name + " (" + g.machines.length + ")"))) : null,
      h("button", { class: "primary", onclick: async () => {
        err.textContent = ""; const ok = new Set(picks.filter(x => x.box.checked).map(x => x.m.id)); // a group counts its machines as they are now
        for (const [g, box] of gpicks) if (box.checked) g.machines.forEach(id => ok.add(id));
        const chosen = picks.map(x => x.m).filter(m => ok.has(m.id) && m.online && !m.neverRun), sc = list.find(x => x.id === sel.value);
        if (!sc || !chosen.length) { err.textContent = "Pick a script and at least one machine."; return; }
        try { const b = await runScript(sc, chosen, param.value.trim()); if (b) result.replaceChildren(b); } catch (e) { err.textContent = e.message; }
      } }, "Run on selected"), err, result);
    body.replaceChildren(runner, ...list.map(sc => h("div", { class: "card", style: "margin-bottom:12px" }, h("div", { class: "row", style: "justify-content:space-between" }, scriptHead(sc),
      h("span", {}, h("button", { onclick: () => edit(sc) }, "Edit"), " ", h("button", { class: "link", onclick: async () => { if (confirm(`Delete script "${sc.name}"?`)) { await api(`api/scripts/${sc.id}/delete`, {}); load(); } } }, "Delete"))),
      h("details", {}, h("summary", { class: "mute" }, "Commands"), h("pre", {}, `Linux (${sc.linuxShell}):\n${sc.linuxCmd || "(none)"}\n\nWindows (${sc.winShell}):\n${sc.winCmd || "(none)"}`)))),
      h("button", { onclick: () => edit(null) }, "New script"));
  }
  function edit(sc) {
    const x = sc || { name: "", descr: "", param: "", risky: false, linuxShell: "sh", linuxCmd: "", winShell: "powershell", winCmd: "" };
    const f = (v, ph, tag = "input") => { const e = h(tag, { placeholder: ph }); e.value = v; return e; };
    const name = f(x.name, "Name"), descr = f(x.descr, "What it does"), param = f(x.param, "Ask for one value, e.g. Service name (optional)");
    const lsh = h("select", {}, h("option", { value: "sh" }, "sh"), h("option", { value: "bash" }, "bash")), wsh = h("select", {}, h("option", { value: "powershell" }, "PowerShell"), h("option", { value: "cmd" }, "cmd"));
    lsh.value = x.linuxShell; wsh.value = x.winShell;
    const lc = f(x.linuxCmd, "Linux command (leave empty for none)", "textarea"), wc = f(x.winCmd, "Windows command (leave empty for none)", "textarea");
    const risky = h("input", { type: "checkbox", style: "width:auto;display:inline" }); risky.checked = x.risky;
    const err = h("div", { class: "err" });
    const form = h("form", { class: "card", style: "margin-bottom:12px" }, h("strong", {}, sc ? "Edit script" : "New script"), h("label", {}, "Name"), name, h("label", {}, "Description"), descr,
      h("label", {}, "Value asked at run time"), param, h("div", { class: "mute", style: "margin:-8px 0 12px" }, "Write {{param}} in the command where the value goes. Letters, digits and . _ @ : - only."),
      h("label", {}, "Linux shell"), lsh, lc, h("label", {}, "Windows shell"), wsh, wc,
      h("label", { style: "display:flex;gap:6px;align-items:center" }, risky, "Risky (stops services, deletes data or restarts): stronger confirmation"), err,
      h("div", { class: "row" }, h("button", { class: "primary", type: "submit" }, "Save script"), h("button", { type: "button", onclick: load }, "Cancel")));
    form.onsubmit = async ev => {
      ev.preventDefault(); err.textContent = "";
      try { await api("api/scripts", { id: sc && sc.id, name: name.value, descr: descr.value, param: param.value, risky: risky.checked, linuxShell: lsh.value, linuxCmd: lc.value, winShell: wsh.value, winCmd: wc.value }); load(); } catch (e) { err.textContent = e.message; }
    };
    body.prepend(form); name.focus(); form.scrollIntoView();
  }
  load();
}

// Alerts page: what is firing now on any machine (and the install tokens), then the latest messages.
async function showAlerts() {
  setNav("alerts"); clearInterval(timer);
  const body = h("div");
  app.replaceChildren(h("div", { class: "bar-row" }, h("strong", {}, "Alerts")), body);
  async function load() {
    try {
      const a = await api("api/alerts"), ch = await api("api/channels");
      body.replaceChildren(
        ch.channels.length ? null : h("div", { class: "card", style: "margin-bottom:12px;border-color:var(--warn)" }, h("strong", {}, "Nobody is being told yet"), h("p", { class: "mute" }, "Alerts only show on this page because no notification channel is set up. Add one (your phone, a chat room or email) and a message arrives when something goes wrong."), h("button", { class: "primary", onclick: () => go("settings") }, "Set up notifications")),
        h("div", { class: "card", style: "margin-bottom:12px" }, h("strong", {}, "Firing now"),
          a.firing.length ? h("table", {}, ...a.firing.map(f => h("tr", {}, h("td", {}, ic("warning", 18)), h("td", {}, f.msg.replace(/^Tether: /, "")), h("td", { class: "mute" }, "since " + when(f.since)),
            h("td", {}, f.machine === "global" ? null : h("button", { class: "link", onclick: () => go(`machine/${f.machine}/alerts`) }, "Open")))))
            : h("p", { class: "mute" }, "Nothing is firing. A message goes to your notification channels (Settings) when a rule starts and when it recovers: machine offline, disk full, service down, certificate expiring, old backup, agent update rolled back, agent out of date, install token nearly used up.")),
        h("div", { class: "card" }, h("strong", {}, "Latest messages"),
          a.log.length ? h("table", {}, ...a.log.map(l => h("tr", {}, h("td", { class: "mute" }, when(l.ts)), h("td", {}, l.msg), h("td", { class: "mute" }, l.sent)))) : h("p", { class: "mute" }, "Nothing has been sent yet.")));
    } catch (e) { body.replaceChildren(errBox(e)); }
  }
  await load(); timer = setInterval(load, 10000);
}

// Automations page: a saved script run on a schedule on chosen machines. Each has an on/off switch and Run now.
const DAYS = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];
const whenText = a => a.kind === "hours" ? `every ${a.hours} h` : a.kind === "daily" ? `daily at ${a.at}` : `${DAYS[a.weekday]}s at ${a.at}`;
async function showAutomations() {
  setNav("automations"); clearInterval(timer);
  const body = h("div");
  app.replaceChildren(h("div", { class: "bar-row" }, h("strong", {}, "Automations")), body);
  async function load() {
    let list, scripts, ms, groups;
    try { [list, scripts, ms, groups] = await Promise.all([api("api/automations"), api("api/scripts"), getMachines(), api("api/groups")]); } catch (e) { body.replaceChildren(errBox(e)); return; }
    const mname = id => id.startsWith("group:") ? "group " + ((groups.find(g => "group:" + g.id === id) || {}).name || "(deleted)") : (ms.find(m => m.id === id) || {}).name || id, err = h("div", { class: "err" });
    const act = async (path, data) => { err.textContent = ""; try { await api(path, data); load(); } catch (e) { err.textContent = e.message; } };
    body.replaceChildren(err, ...list.map(a => h("div", { class: "card", style: "margin-bottom:12px" },
      h("div", { class: "row", style: "justify-content:space-between" },
        h("span", {}, h("strong", {}, a.name), " ", h("span", { class: "pill " + (a.enabled ? "ok" : "") }, a.enabled ? "on" : "off"),
          a.lastState ? h("span", { class: "pill " + (a.lastState === "failed" ? "bad" : "ok"), style: "margin-left:6px" }, "last: " + a.lastState) : null,
          h("div", { class: "mute" }, `${(scripts.find(s => s.id === a.script) || { name: "(deleted script)" }).name} on ${a.machines.map(mname).join(", ")}, ${whenText(a)}${a.nextRun ? ", next " + when(a.nextRun) : ""}`),
          a.lastRun ? h("div", { class: "mute" }, "Last run " + when(a.lastRun) + (a.lastDetail ? ": " + a.lastDetail : "")) : null),
        h("span", {}, h("button", { onclick: () => act(`api/automations/${a.id}/toggle`, { enabled: !a.enabled }) }, a.enabled ? "Turn off" : "Turn on"), " ",
          h("button", { onclick: () => confirm(`Run "${a.name}" now on ${a.machines.map(mname).join(", ")}?`) && act(`api/automations/${a.id}/run`, {}) }, "Run now"), " ",
          h("button", { onclick: () => edit(a) }, "Edit"), " ",
          h("button", { class: "link", onclick: () => confirm(`Delete "${a.name}"?`) && act(`api/automations/${a.id}/delete`, {}) }, "Delete")))),
      ), list.length ? null : h("p", { class: "mute" }, "No automations yet."), h("button", { onclick: () => edit(null) }, "New automation"));
    function edit(a) {
      const x = a || { name: "", script: scripts[0] && scripts[0].id, param: "", machines: [], kind: "daily", at: "03:00", weekday: 1, hours: 6, enabled: false };
      const f = (v, ph) => { const e = h("input", { placeholder: ph }); e.value = v; return e; };
      const sel = (opts, v) => { const e = h("select", {}, ...opts.map(([val, t]) => h("option", { value: val }, t))); e.value = v; return e; };
      const name = f(x.name, "Name"), script = sel(scripts.map(s => [s.id, s.name + (s.risky ? " (risky)" : "")]), x.script), param = f(x.param, "Value, if the script asks for one");
      const kind = sel([["daily", "Every day"], ["weekly", "Every week"], ["hours", "Every N hours"]], x.kind), at = f(x.at, "HH:MM"), day = sel(DAYS.map((d, i) => [i, d]), x.weekday), hrs = f(x.hours, "Hours");
      at.type = "time"; hrs.type = "number";
      const on = h("input", { type: "checkbox", style: "width:auto;display:inline" }); on.checked = x.enabled;
      const gboxes = groups.map(g => { const b = h("input", { type: "checkbox", style: "width:auto;display:inline" }); b.checked = x.machines.includes("group:" + g.id); return [g, b]; });
      const boxes = ms.map(m => { const b = h("input", { type: "checkbox", style: "width:auto;display:inline" }); b.checked = x.machines.includes(m.id); return [m, b]; });
      const e2 = h("div", { class: "err" });
      const form = h("form", { class: "card", style: "margin-bottom:12px" }, h("strong", {}, a ? "Edit automation" : "New automation"), h("label", {}, "Name"), name, h("label", {}, "Script"), script, param,
        h("label", {}, "Schedule (server time)"), h("div", { class: "row" }, kind, at, day, hrs),
        h("label", {}, "Machines (Home Assistant and the never-run list are always refused)"), h("div", {}, ...boxes.map(([m, b]) => h("label", { style: "display:inline-flex;gap:4px;align-items:center;margin:0 14px 6px 0" }, b, m.name))),
        gboxes.length ? h("label", {}, "Groups (the members are looked up each time it runs, so later changes count)") : null, h("div", {}, ...gboxes.map(([g, b]) => h("label", { style: "display:inline-flex;gap:4px;align-items:center;margin:0 14px 6px 0" }, b, g.name + " (" + g.machines.length + ")"))),
        h("label", { style: "display:flex;gap:6px;align-items:center" }, on, "Turned on"), e2,
        h("div", { class: "row" }, h("button", { class: "primary", type: "submit" }, "Save"), h("button", { type: "button", onclick: load }, "Cancel")));
      const sync = () => { at.style.display = kind.value === "hours" ? "none" : ""; day.style.display = kind.value === "weekly" ? "" : "none"; hrs.style.display = kind.value === "hours" ? "" : "none"; };
      kind.onchange = sync; sync();
      form.onsubmit = async ev => {
        ev.preventDefault(); e2.textContent = "";
        const sc = scripts.find(s => s.id === script.value), chosen = boxes.filter(([, b]) => b.checked).map(([m]) => m), cg = gboxes.filter(([, b]) => b.checked).map(([g]) => g);
        const risky = sc.risky || [...chosen, ...ms.filter(m => cg.some(g => g.machines.includes(m.id)))].some(m => CMD_RISKY.test(scriptFor(sc, m).cmd));
        if (risky && !confirm(`RISKY: "${sc.name}" can stop services, delete files or restart machines. It will run unattended on a schedule.\n\nSchedule it anyway?`)) return;
        try { await api("api/automations", { id: a && a.id, name: name.value, script: script.value, param: param.value, machines: [...chosen.map(m => m.id), ...cg.map(g => "group:" + g.id)], kind: kind.value, at: at.value || "00:00", weekday: +day.value, hours: +hrs.value || 0, enabled: on.checked, confirm: risky }); load(); } catch (e) { e2.textContent = e.message; }
      };
      body.prepend(form); name.focus(); form.scrollIntoView();
    }
  }
  await load(); timer = setInterval(() => { if (!body.querySelector("form")) load(); }, 15000);
}
