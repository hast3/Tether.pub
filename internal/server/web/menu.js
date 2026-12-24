"use strict";
// Header: four sections by job (NAV_SECTIONS); the active section's pages show as a second row of tabs (#subnav),
// with one line saying what the page is for. A menu button opens a drawer from the right with the rest (MENU).
// Routes (#overview, #updates, ...) are unchanged.

// Placeholder page names, the one place to rename them. Not built yet: patching, map.
const NAV = { overview: "Overview", machines: "Endpoints", storage: "Storage", network: "Network", hosts: "Hosts", backups: "Backups", patching: "Patching", map: "Map" };
const NAV_SECTIONS = [
  ["Monitor", [["overview", NAV.overview], ["machines", NAV.machines], ["alerts", "Alerts"]]],
  ["Infrastructure", [["hypervisors", NAV.hosts], ["storage", NAV.storage], ["network", NAV.network]]],
  ["Maintain", [["updates", "Updates"], ["backups", NAV.backups], ["scripts", "Scripts"], ["automations", "Automations"]]],
  ["Reference", [["kb", "Knowledge"], ["links", "Links"]]],
  ["Lab", [["lab", "Lab Outbreak"]]],
];
const PAGE_HELP = {
  overview: "Everything at a glance: what is healthy and what needs a look.",
  machines: "Every machine with an agent: live numbers, groups, commands, updates and drives.",
  alerts: "What is wrong right now. Dismiss an alert or bring it back.",
  hypervisors: "Your Proxmox, ESXi and Hyper-V hosts and the VMs on them.",
  storage: "Your NAS and storage boxes: drives, volumes and shared folders. Read-only.",
  network: "Your UniFi or OPNsense network: devices, internet and clients. Read-only.",
  updates: "Install waiting updates on every machine, now or on a weekly schedule.",
  backups: "Veeam jobs and backup folders: did the last backups work?",
  scripts: "Saved commands you can run on one machine or many.",
  automations: "Flows that run by themselves: a trigger, then steps like run a script or send a message.",
  kb: "Your own notes about each server, app and network.",
  links: "Bookmarks to the web pages of your servers and apps.",
  lab: "A game on your lab's names. Read-only, it never touches a machine.",
  audit: "Everything anyone changed or ran, newest first.",
  tokens: "Keys that let other programs read from or write to Tether.",
  about: "Tether's version, and Update now for the server itself.",
  credentials: "Saved passwords and keys, stored encrypted. Show reveals one at a time.",
  settings: "Where alerts are sent, when they start, and moving the whole server to another machine.",
  password: "Change your sign-in password.",
};
const MENU = [
  ["ADMIN"],
  ["settings", "Settings", "settings", () => go("settings")],
  ["credentials", "Credentials", "key", () => go("credentials")],
  ["tokens", "API tokens", "tokens", () => go("tokens")],
  ["audit", "Audit log", "audit", () => go("audit")],
  ["about", "About and server update", "update", () => go("about")],
  ["YOU"],
  ["themes", "Themes", "themes", () => openThemes()],
  ["password", "Change password", "password", () => go("password")],
  ["logout", "Sign out", "logout", async () => { await api("api/logout", {}); navUser = null; showLogin(); }],
];
const menuOpen = on => document.body.classList.toggle("hmenu", on);

const WIDE_PAGES = ["storage", "hypervisors", "backups", "network", "updates", "scripts", "alerts", "automations", "kb", "links", "audit", "lab"];
function setNav(active) {
  headingAnim(active); // heading-anim.js: small animation beside the heading
  app.className = WIDE_PAGES.includes(active) ? "wide" : ""; // list and card pages use the full width; forms (settings, credentials, tokens, password) stay narrow
  const drawer = document.getElementById("hmore");
  drawer.replaceChildren(...MENU.map(([id, label, icon, fn]) => fn
    ? h("button", { class: id === active ? "on" : "", onclick: () => { menuOpen(false); fn(); } }, ic(icon, 18), label)
    : h("div", { class: "dsec" }, id)));
  const sec = NAV_SECTIONS.find(([, pages]) => pages.some(([id]) => id === active)); // menu pages (audit, settings...) belong to no section
  const tab = (on, label, fn) => h("button", { class: "tab" + (on ? " on" : ""), role: "tab", "aria-selected": String(on), onclick: fn }, label);
  nav.replaceChildren(h("div", { id: "tabs", role: "tablist", "aria-label": "Sections" }, ...NAV_SECTIONS.map(s => tab(s === sec, s[0], () => go(s[1][0][0])))),
    h("button", { id: "moreBtn", class: "link lbl", "aria-label": "Menu", "aria-expanded": "false", onclick: e => { e.stopPropagation(); menuOpen(!document.body.classList.contains("hmenu")); } }, ic("menu", 22)));
  const sub = document.getElementById("subnav");
  sub.replaceChildren(h("div", { class: "pins" }), sec && sec[1].length > 1 ? h("div", { class: "subtabs", role: "tablist", "aria-label": sec[0] }, ...sec[1].map(([id, label]) => tab(id === active, label, () => go(id)))) : null,
    PAGE_HELP[active] ? h("div", { class: "pagehelp mute" }, PAGE_HELP[active], " ", h("button", { class: "link pinbtn" })) : null);
  drawPins(active);
  sub.querySelector(".subtabs .on")?.scrollIntoView({ inline: "center", block: "nearest" });
}

// Pinned pages: a row of shortcuts above the page tabs, chosen with Pin on any page, remembered per user on this device.
let navUser = null; // set from api/me on first draw; cleared on sign-out
const PAGE_NAMES = Object.fromEntries([...NAV_SECTIONS.flatMap(s => s[1]), ...MENU.filter(m => m[3]).map(m => [m[0], m[1]])]);
const pinKey = () => "tether-pins-" + navUser;
const getPins = () => { try { return JSON.parse(localStorage.getItem(pinKey()) || "[]").filter(id => PAGE_NAMES[id]); } catch { return []; } };
const setPins = p => { try { localStorage.setItem(pinKey(), JSON.stringify(p)); } catch { /* private mode: not remembered */ } };
const PIN_SVG = '<svg viewBox="0 0 24 24" width="14" height="14" fill="currentColor" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 17v5" fill="none"/><path d="M9 10.76a2 2 0 0 1-1.11 1.79l-1.78.9A2 2 0 0 0 5 15.24V16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-.76a2 2 0 0 0-1.11-1.79l-1.78-.9A2 2 0 0 1 15 10.76V7a1 1 0 0 1 1-1 2 2 0 0 0 0-4H8a2 2 0 0 0 0 4 1 1 0 0 1 1 1z"/></svg>';
function drawPins(active) {
  if (navUser === null) { navUser = ""; api("api/me").then(m => { navUser = m.user || ""; drawPins(active); }, () => { navUser = null; }); return; }
  const sub = document.getElementById("subnav"), pins = getPins(), row = sub.querySelector(".pins"), btn = sub.querySelector(".pinbtn");
  const move = (i, d) => { const p = getPins(); [p[i], p[i + d]] = [p[i + d], p[i]]; setPins(p); drawPins(active); };
  if (row) row.replaceChildren(...(pins.length ? [h("span", { class: "mute" }, "Pinned:")] : []), ...pins.map((id, i) => h("span", { class: "pin" + (id === active ? " on" : "") },
    i ? h("button", { class: "link", title: "Move left", "aria-label": "Move " + PAGE_NAMES[id] + " left", onclick: () => move(i, -1) }, "‹") : null,
    h("button", { class: "link", onclick: () => go(id) }, PAGE_NAMES[id]))));
  // a section heading holding a pinned page opens that page (the first pinned one)
  document.querySelectorAll("#tabs .tab").forEach((b, k) => {
    const first = pins.find(id => NAV_SECTIONS[k][1].some(([p]) => p === id));
    b.onclick = () => go(first || NAV_SECTIONS[k][1][0][0]);
  });
  // the tilted pin sits on the page tab itself (lower row), not on the section heading
  const sec = NAV_SECTIONS.find(s => s[1].some(([p]) => p === active));
  sec?.[1].forEach(([id], k) => { const b = sub.querySelectorAll(".subtabs > *")[k]; if (!b) return; b.querySelector(".tpin")?.remove();
    if (pins.includes(id)) { const s = h("span", { class: "tpin", title: "Pinned page" }); s.innerHTML = PIN_SVG; b.append(s); } });
  if (btn) { const on = pins.includes(active); btn.textContent = on ? "Unpin this page" : "Pin this page";
    btn.title = on ? "Remove it from the Pinned row" : "Add it to the Pinned row at the top, one click from any page";
    btn.onclick = () => { setPins(on ? pins.filter(id => id !== active) : [...pins, active]); drawPins(active); }; }
}
document.getElementById("hscrim").onclick = () => menuOpen(false);
addEventListener("keydown", e => { if (e.key === "Escape") menuOpen(false); });

function openThemes() {
  const cur = document.documentElement.dataset.theme || "auto";
  const dlg = h("dialog", {}, h("div", { class: "bar-row" }, h("strong", {}, "Themes"), h("button", { class: "link", onclick: () => dlg.close() }, "Close")),
    h("div", { class: "mute" }, "Your choice is remembered on this device."), h("label", { class: "xmas-opt" }, h("input", { type: "checkbox", checked: xmasOn(), onchange: e => xmasSet(e.target.checked) }), " Xmas Mode"), h("div", { class: "tgrid" }));
  const grid = dlg.querySelector(".tgrid");
  const draw = () => {
    const now = document.documentElement.dataset.theme || "auto";
    grid.replaceChildren(...THEMES.map(([id, name, sub]) => {
      const b = h("button", { class: "tcard" + (id === now ? " sel" : ""), "data-theme": id === "auto" ? "" : id, onclick: () => { applyTheme(id); draw(); } },
        h("span", { class: "tprev" }, h("span", { class: "tb" }), h("span", { class: "tb y" })), h("span", {}, h("span", { class: "tn" }, name), h("br"), h("span", { class: "td" }, sub)));
      if (id === "auto") b.removeAttribute("data-theme");
      return b;
    }));
  };
  draw(); dlg.onclose = () => dlg.remove(); document.body.append(dlg); dlg.showModal();
}

// ---- Credentials: the list has names and usernames; a password is fetched one at a time by Show and never sits in the list. ----
async function showCredentials(preset) { // preset: machine id, from the Credentials button on a machine page
  setNav("credentials"); clearInterval(timer);
  const groups = h("div"), err = h("div", { class: "err" }), ok = h("div", { class: "mute" });
  const where = h("select", {}), name = h("input", { list: "credNames", placeholder: "login, ssh, remote-desktop or your own name", maxlength: "40" }),
    user = h("input", { autocomplete: "off", placeholder: "Username (optional)" }), secret = h("input", { type: "password", autocomplete: "new-password", placeholder: "Password or key" });
  const names = h("datalist", { id: "credNames" }, ...["login", "ssh", "remote-desktop", "telegram-bot-token"].map(n => h("option", { value: n })));
  async function load() {
    const gs = await api("api/credentials"), keep = where.value || preset;
    where.replaceChildren(...gs.map(g => h("option", { value: g.machine }, g.name))); if (keep) where.value = keep;
    groups.replaceChildren(...gs.map(g => h("div", { class: "card", style: "margin-bottom:12px" }, h("strong", {}, g.name),
      h("table", {}, ...g.items.map(i => { const pw = h("code", {}), sh = h("button", { class: "link" }, "Show"); let on = false;
        sh.onclick = async () => { if (on) { pw.textContent = ""; sh.textContent = "Show"; on = false; return; } // second press hides it again
          try { const r = await api("api/credentials/reveal", { machine: g.machine, name: i.name }); pw.textContent = r.secret; sh.textContent = "Hide"; on = true; } catch (e) { err.textContent = e.message; } };
        return h("tr", {}, h("td", {}, i.name), h("td", {}, i.username || ""), h("td", {}, h("span", { class: "pill " + (i.set ? "ok" : "") }, i.set ? "set" : "not set")), h("td", { class: "mute" }, i.set ? "saved " + when(i.updated) : ""),
          h("td", {}, i.set ? sh : null, " ", pw),
          h("td", {}, i.set ? h("button", { class: "link", onclick: () => { where.value = g.machine; name.value = i.name; user.value = i.username || ""; secret.value = ""; secret.focus(); } }, "Replace") : null),
          h("td", {}, i.set ? h("button", { class: "link", onclick: async () => { if (confirm(`Delete "${i.name}" for ${g.name}?`)) { await api("api/credentials/delete", { machine: g.machine, name: i.name }); load(); } } }, "Delete") : null)); })))));
  }
  const form = h("form", { class: "card", style: "margin-bottom:12px" }, h("strong", {}, "Save a credential"),
    h("p", { class: "mute" }, "Saved encrypted on the server. Use Show on a saved entry to see its password, or Replace to save a new one over it."),
    h("label", {}, "Where"), where, h("label", {}, "Name"), name, names, h("label", {}, "Username"), user, h("label", {}, "Secret"), secret, err, ok, h("button", { class: "primary", type: "submit" }, "Save"));
  form.onsubmit = async ev => {
    ev.preventDefault(); err.textContent = ok.textContent = "";
    try { await api("api/credentials", { machine: where.value, name: name.value, username: user.value, secret: secret.value }); secret.value = user.value = ""; ok.textContent = "Saved."; load(); }
    catch (e) { err.textContent = e.message; }
  };
  app.replaceChildren(h("div", { class: "bar-row" }, h("strong", {}, "Credentials")), form, groups);
  load();
}

// ---- Settings: notification channels and alerts first, then limits and history kept ----
async function showSettings() {
  setNav("settings"); clearInterval(timer);
  const s = await api("api/settings"), err = h("div", { class: "err" }), ok = h("div", { class: "mute" });
  const field = (k, label, help, type = "text") => { const i = h("input", { type, value: s[k] }); i.dataset.k = k; return [h("label", {}, label), i, h("div", { class: "mute", style: "margin:-8px 0 12px" }, help)]; };
  const form = h("form", { class: "card", style: "margin-top:12px" },
    h("strong", {}, "Alert limits and history"), h("div", { class: "mute", style: "margin:4px 0 12px" }, "When an alert starts. Where the messages go is set in the cards above."),
    ...field("offline_min", "Alert when offline for (minutes)", "Machine has not reported in for this long.", "number"),
    ...field("disk_pct", "Alert when a disk is this full (%)", "50 to 100.", "number"),
    ...field("backup_max_hours", "Alert when the newest backup file is older than (hours)", "Applies to folders on each machine's Backups tab.", "number"),
    ...field("agent_old_days", "Alert when an agent is out of date for (days)", "1 to 90. Agents update themselves; this catches one that cannot.", "number"),
    ...field("retention_days", "Keep history for (days)", "One sample a minute per machine; older ones are deleted.", "number"),
    ...field("exec_block", "Never run commands on these machines", "Machine names, comma separated (for example a game server or a router). Commands are refused there."),
    err, ok, h("div", { class: "row" }, h("button", { class: "primary", type: "submit" }, "Save settings")));
  form.onsubmit = async ev => {
    ev.preventDefault(); err.textContent = ok.textContent = "";
    const body = {}; form.querySelectorAll("input[data-k]").forEach(i => { body[i.dataset.k] = i.value; });
    try {
      await api("api/settings", body);
      ok.textContent = "Saved.";
    } catch (e) { err.textContent = e.message; }
  };
  app.replaceChildren(h("div", { class: "bar-row" }, h("strong", {}, "Settings")), await notifyCards(), form, await recoveryCard(), await transferCard());
}

// ---- About: version, and "Update now" for the Docker install (asks the updater service, see selfupdate.go) ----
// The button is lit only when the updater says a newer version is published; the page re-asks every minute.
async function showAbout() {
  setNav("about"); clearInterval(timer);
  let v = await api("api/updater"), busy = false;
  const msg = h("div", { class: "mute" }), line = h("p", {}), btn = h("button", { class: "primary" }, "Update now");
  const TEXT = { checking: "Checking for an update…", uptodate: "Up to date.", updating: "Updating… the server restarts for about a minute, then this page reloads.", done: "Updated. Reloading…" };
  const show = st => { msg.textContent = st.startsWith("failed:") ? "Update failed: " + (st.slice(7) || "see the updater log") : TEXT[st] || ""; };
  const draw = () => {
    line.textContent = v.state === "new" ? "Update available: v" + v.latest : v.state === "current" ? "Up to date (v" + v.version + ")" : "Can't check right now";
    btn.disabled = busy || v.state !== "new";
  };
  async function poll() { // the server is down for a minute during a swap, so errors just mean "keep waiting"
    for (let n = 0; n < 150; n++) {
      await new Promise(r => setTimeout(r, 2000));
      let u; try { u = await api("api/updater"); } catch { continue; }
      if (u.version !== v.version) { show("done"); setTimeout(() => location.reload(), 1000); return; }
      show(u.status); if (["uptodate", "done"].includes(u.status) || u.status.startsWith("failed:")) break;
    }
    busy = false; draw();
  }
  btn.onclick = async () => {
    if (busy) return; busy = true; draw(); show("checking");
    try { await api("api/updater/run", {}); poll(); } catch (e) { msg.textContent = e.message; busy = false; draw(); }
  };
  draw();
  timer = setInterval(async () => { if (busy) return; const was = v.updater; try { v = await api("api/updater"); } catch { v.state = "unknown"; } if (v.updater !== was) return showAbout(); draw(); }, 60000);
  app.replaceChildren(h("div", { class: "card" }, h("h2", {}, "About Tether"), h("p", {}, "Version " + v.version),
    v.updater === "no" ? h("p", { class: "mute" }, "Manual update only: this server is not running the Docker updater. See docs/install/upgrade-server.md.")
      : v.updater === "checking" ? h("p", { class: "mute" }, "Checking the updater… (no heartbeat from it yet; this page rechecks every minute)")
      : h("div", {}, line, btn, msg)));
}
