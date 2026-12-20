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

// Run history of one script (any way it ran: by hand, on several machines, or from a flow), loaded when opened, grouped by machine.
function scriptHistory(sc) {
  const box = h("div"), d = h("details", {}, h("summary", { class: "mute" }, "Run history"), box);
  d.addEventListener("toggle", async () => {
    if (!d.open) return;
    try {
      const runs = await api(`api/scripts/${sc.id}/runs`), by = {};
      runs.forEach(r => (by[r.name] = by[r.name] || []).push(r));
      box.replaceChildren(...(runs.length ? Object.keys(by).sort().map(n => h("div", {}, h("strong", {}, n), ...by[n].slice(0, 10).map(r => h("div", { class: "lbl kbrow" },
        h("span", { class: "pill " + (r.state === "running" ? "" : r.exit === 0 ? "ok" : "bad") }, r.state === "running" ? "running" : "exit " + r.exit), h("span", { class: "mute" }, when(r.created) + " by " + r.actor))))) : [h("p", { class: "mute" }, "Not run yet.")]));
    } catch (e) { box.replaceChildren(errBox(e)); }
  });
  return d;
}

// Scripts page: list, create/edit, and run on several machines at once.
async function showScripts() {
  setNav("scripts"); clearInterval(timer);
  const body = h("div");
  app.replaceChildren(pageHead("commands", "Scripts"), body);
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
      h("div", { style: "margin:8px 0" }, ...picks.map(({ m, box }) => h("label", { style: "display:inline-flex;gap:4px;align-items:center;margin:0 14px 6px 0", title: m.neverRun ? "never-run list" : m.online ? "" : "offline" }, box, sdot(m.neverRun ? "warn" : m.online ? "ok" : "", m.online ? "online" : "offline"), m.name + (m.neverRun ? " (never-run)" : m.online ? "" : " (offline)")))),
      groups.length ? h("div", { style: "margin:8px 0" }, h("span", { class: "mute" }, "Or a whole group (its machines that can run it): "), ...gpicks.map(([g, box]) => h("label", { style: "display:inline-flex;gap:4px;align-items:center;margin:0 14px 6px 0" }, box, g.name + " (" + g.machines.length + ")"))) : null,
      h("button", { class: "primary lbl", onclick: async () => {
        err.textContent = ""; const ok = new Set(picks.filter(x => x.box.checked).map(x => x.m.id)); // a group counts its machines as they are now
        for (const [g, box] of gpicks) if (box.checked) g.machines.forEach(id => ok.add(id));
        const chosen = picks.map(x => x.m).filter(m => ok.has(m.id) && m.online && !m.neverRun), sc = list.find(x => x.id === sel.value);
        if (!sc || !chosen.length) { err.textContent = "Pick a script and at least one machine."; return; }
        try { const b = await runScript(sc, chosen, param.value.trim()); if (b) result.replaceChildren(b); } catch (e) { err.textContent = e.message; }
      } }, ic("tool-run", 16), "Run on selected"), err, result);
    const osP = (on, icon, t) => h("span", { class: "pill ospill" + (on ? "" : " off") }, ic(icon, 12), t);
    const none = list.filter(sc => !sc.linuxCmd.trim() && !sc.winCmd.trim()), risky = list.filter(sc => sc.risky).length;
    const tiles = h("div", { class: "stiles", style: "margin:0 0 12px" }, tile("Scripts", "commands", String(list.length), `${risky} risky`), tile("Machines that can run", "machines", String(ms.filter(m => m.online && !m.neverRun).length), `of ${ms.length}`),
      tile("Without a command", "warning", String(none.length), none.length ? "cannot run anywhere" : "all runnable", none.length ? "warn" : ""));
    body.replaceChildren(tiles, needsLook("warn", ...none.map(sc => h("div", { class: "lbl kbrow" }, h("span", { class: "pill warn" }, "empty"), h("span", { class: "mname" }, sc.name + " has no Linux or Windows command"), h("button", { onclick: () => edit(sc) }, "Edit")))), runner,
      ...[...list].sort((a, b) => a.name.localeCompare(b.name)).map(sc => h("div", { class: "card", style: "margin-bottom:12px" }, h("div", { class: "row", style: "justify-content:space-between;margin:0" },
        h("span", {}, h("h2", { class: "lbl", style: "margin:0" }, sdot(sc.linuxCmd.trim() || sc.winCmd.trim() ? (sc.risky ? "warn" : "ok") : "bad", sc.risky ? "risky" : "ready"), sc.name, sc.risky ? h("span", { class: "pill bad" }, "risky") : null), h("div", { class: "mute" }, sc.descr), h("div", { class: "row", style: "margin:6px 0 0" }, osP(sc.linuxCmd.trim(), "linux", "Linux " + sc.linuxShell), osP(sc.winCmd.trim(), "windows", "Windows " + sc.winShell), sc.param ? h("span", { class: "pill" }, "asks: " + sc.param) : null)),
        h("span", { class: "row scbtn", style: "margin:0" }, h("button", { onclick: () => edit(sc) }, "Edit"), h("button", { class: "link lbl", onclick: async () => { if (confirm(`Delete script "${sc.name}"?`)) { await api(`api/scripts/${sc.id}/delete`, {}); load(); } } }, ic("tool-delete", 14), "Delete"))),
        scriptHistory(sc),
        h("details", {}, h("summary", { class: "mute" }, "Commands"), h("pre", {}, `Linux (${sc.linuxShell}):
${sc.linuxCmd || "(none)"}

Windows (${sc.winShell}):
${sc.winCmd || "(none)"}`)))),
      h("button", { class: "lbl", onclick: () => edit(null) }, ic("tool-duplicate", 16), "New script"));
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
  app.replaceChildren(pageHead("alerts", "Alerts"), body);
  async function load() {
    try {
      const a = await api("api/alerts"), ch = await api("api/channels");
      const muted = a.firing.filter(f => f.mute), live = a.firing.filter(f => !f.dismissed && !f.mute).sort((x, y) => x.since - y.since), hid = a.firing.filter(f => f.dismissed && !f.mute).sort((x, y) => x.since - y.since); // oldest first: a refresh never reshuffles
      const set = (f, dismiss) => api("api/alerts/dismiss", { machine: f.machine, kind: f.kind, dismiss }).then(load).catch(e => alert(e.message));
      const row = (f, label, dismiss) => h("div", { class: "arow" }, sdot(dismiss ? "bad" : "", dismiss ? "firing" : "dismissed"), h("span", { class: "amsg" }, f.msg.replace(/^Tether: /, ""), h("div", { class: "mute" }, "since " + when(f.since))),
        h("span", { class: "row" }, f.machine === "global" || f.machine.includes(":") ? null : h("button", { class: "link lbl", onclick: () => go(`machine/${f.machine}/alerts`) }, ic("open", 14), "Open"), dismiss ? alertBtns(f, load) : h("button", { class: "link", onclick: () => set(f, dismiss) }, label)));
      const last = a.log.reduce((x, l) => !x || l.ts > x.ts ? l : x, null);
      body.replaceChildren(
        h("div", { class: "stiles", style: "margin:0 0 12px" }, tile("Firing now", "alerts", String(live.length), live.length ? "needs a look" : "all quiet", live.length ? "bad" : "ok"), tile("Dismissed", "alerts", String(hid.length), "hidden until it clears"),
          tile("Channels", "bell", String(ch.channels.length), ch.channels.length ? "notified" : "nobody is told", ch.channels.length ? "" : "warn"), tile("Last message", "schedules", last ? ago(last.ts) : "-", last ? "ago" : "none sent")),
        ch.channels.length ? null : h("div", { class: "card", style: "margin-bottom:12px;border-color:var(--warn)" }, h("h2", { class: "lbl" }, ic("warning"), "Nobody is being told yet"), h("p", { class: "mute" }, "Alerts only show on this page because no notification channel is set up. Add one (your phone, a chat room or email) and a message arrives when something goes wrong."), h("button", { class: "primary", onclick: () => go("settings") }, "Set up notifications")),
        live.length ? needsLook("bad", ...live.map(f => row(f, "Dismiss", true)))
          : h("div", { class: "card", style: "margin-bottom:12px" }, h("h2", { class: "lbl" }, ic("alerts"), "Firing now"), h("p", { class: "mute" }, a.firing.length ? "Nothing new. Everything firing is dismissed or muted (below)." : "Nothing is firing. A message goes to your notification channels (Settings) when a rule starts and when it recovers: machine offline, disk full, service down, certificate expiring, old backup, agent update rolled back, agent out of date, install token nearly used up.")),
        hid.length ? h("div", { class: "card", style: "margin-bottom:12px" }, h("h2", { class: "lbl" }, ic("alerts"), "Dismissed"), h("p", { class: "mute" }, "Hidden until the problem clears and comes back."), ...hid.map(f => row(f, "Bring back", false))) : null,
        mutedList(muted, load),
        h("div", { class: "card" }, h("h2", { class: "lbl" }, ic("logs"), "Latest messages"),
          a.log.length ? h("div", {}, ...a.log.map(l => h("div", { class: "arow" }, h("span", { class: "mute" }, when(l.ts)), h("span", { class: "amsg" }, l.msg), h("span", { class: "mute" }, l.sent)))) : h("p", { class: "mute" }, "Nothing has been sent yet.")));
    } catch (e) { body.replaceChildren(errBox(e)); }
  }
  await load(); timer = setInterval(load, 10000);
}
