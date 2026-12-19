"use strict";
// Header: a tab bar for the main pages (NAV_TABS), plus a menu button that opens a drawer from the right with the rest (MENU).

// Placeholder page names, the one place to rename them. Not built yet: patching, map.
const NAV = { overview: "Overview", machines: "Endpoints", storage: "Storage", network: "Network", hosts: "Hosts", backups: "Backups", patching: "Patching", map: "Map" };
const NAV_TABS = [["overview", NAV.overview], ["machines", NAV.machines], ["storage", NAV.storage], ["network", NAV.network], ["updates", "Updates"], ["hypervisors", NAV.hosts], ["backups", NAV.backups], ["kb", "Knowledge"], ["links", "Links"], ["alerts", "Alerts"], ["automations", "Automations"], ["scripts", "Scripts"]];
const MENU = [
  ["MORE"],
  ["audit", "Audit log", "audit", () => go("audit")],
  ["tokens", "API tokens", "tokens", () => go("tokens")],
  ["about", "About", "update", () => go("about")],
  ["PREFERENCES"],
  ["themes", "Themes", "themes", () => openThemes()],
  ["credentials", "Credentials", "key", () => go("credentials")],
  ["settings", "Settings", "settings", () => go("settings")],
  ["password", "Change password", "password", () => go("password")],
  ["ACCOUNT"],
  ["logout", "Sign out", "logout", async () => { await api("api/logout", {}); showLogin(); }],
];
const menuOpen = on => document.body.classList.toggle("hmenu", on);

const WIDE_PAGES = ["storage", "hypervisors", "backups", "network", "updates", "scripts", "alerts", "automations", "kb", "links", "audit"];
function setNav(active) {
  headingAnim(active); // heading-anim.js: small animation beside the heading
  app.className = WIDE_PAGES.includes(active) ? "wide" : ""; // list and card pages use the full width; forms (settings, credentials, tokens, password) stay narrow
  const drawer = document.getElementById("hmore");
  drawer.replaceChildren(...MENU.map(([id, label, icon, fn]) => fn
    ? h("button", { class: id === active ? "on" : "", onclick: () => { menuOpen(false); fn(); } }, ic(icon, 18), label)
    : h("div", { class: "dsec" }, id)));
  const tabs = h("div", { id: "tabs", role: "tablist" }, ...NAV_TABS.map(([id, label]) => h("button", { class: "tab" + (id === active ? " on" : ""), role: "tab", "aria-selected": String(id === active), onclick: () => go(id) }, label)));
  nav.replaceChildren(tabs, h("button", { id: "moreBtn", class: "link lbl", "aria-label": "Menu", "aria-expanded": "false", onclick: e => { e.stopPropagation(); menuOpen(!document.body.classList.contains("hmenu")); } }, ic("menu", 22)));
  tabs.querySelector(".on")?.scrollIntoView({ inline: "center", block: "nearest" });
}
document.getElementById("hscrim").onclick = () => menuOpen(false);
addEventListener("keydown", e => { if (e.key === "Escape") menuOpen(false); });

function openThemes() {
  const cur = document.documentElement.dataset.theme || "auto";
  const dlg = h("dialog", {}, h("div", { class: "bar-row" }, h("strong", {}, "Themes"), h("button", { class: "link", onclick: () => dlg.close() }, "Close")),
    h("div", { class: "mute" }, "Your choice is remembered on this device."), h("div", { class: "tgrid" }));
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
  app.replaceChildren(h("div", { class: "bar-row" }, h("strong", {}, "Settings")), await notifyCards(), form, await recoveryCard());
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
  timer = setInterval(async () => { if (busy) return; try { v = await api("api/updater"); } catch { v.state = "unknown"; } draw(); }, 60000);
  app.replaceChildren(h("div", { class: "card" }, h("h2", {}, "About Tether"), h("p", {}, "Version " + v.version),
    v.docker ? h("div", {}, line, btn, msg)
      : h("p", { class: "mute" }, "Manual update only: this server is not running the Docker updater. See docs/install/upgrade-server.md.")));
}
