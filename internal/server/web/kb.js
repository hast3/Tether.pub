"use strict";
// Knowledge: how-to notes, global or linked to one machine. Search matches title, tags and text. Plain text, no secret values.

const STALE_S = 365 * 86400;
const kbStale = e => now_s() - e.reviewed > STALE_S;
const now_s = () => Math.floor(Date.now() / 1000);

const KB_CATS = ["VM", "App", "Network", "Backup", "Credentials", "How-to"]; // plus any category already in use
// Same questions as kbInfoQ in kb.go.
const KB_INFO = ["What it is", "Where it runs (host, IP, how to reach it)", "Connects to / depended on by", "Human/admin login for this VM (user name, how to get in)",
  "Credentials entry where that sign-in is kept (never the value)", "Default or first account changed or secured? (yes / no / unknown)", "Backup coverage", "Owner", "Tether agent installed? (Y/N) If yes, it runs as `tether`", "Last reviewed"]
  .map(q => "**" + q + ":** \n\n").join("");

// One list: search box, entries (open to read), Edit / Mark reviewed / Delete, and a form to add. machine = "" for the global page.
async function kbList(body, machine, machines) {
  const cat = h("select", { "aria-label": "Category" }), q = h("input", { type: "search", placeholder: "Search title, tags and text", "aria-label": "Search", style: "margin:0" }), box = h("div"), form = h("div"), top = h("div");
  let all;
  const name = id => (machines.find(m => m.id === id) || {}).name || id;
  const cats = () => [...new Set([...KB_CATS, ...all.map(e => e.category)])];
  const paint = () => {
    const keep = cat.value;
    cat.replaceChildren(h("option", { value: "" }, "All categories"), ...cats().map(c => h("option", { value: c }, c)));
    cat.value = keep;
    const words = q.value.toLowerCase().split(/\s+/).filter(Boolean);
    const ord = c => { const i = KB_CATS.indexOf(c); return i < 0 ? 99 : i; }; // fixed order: category list, then title, so a reload never reshuffles
    const hit = all.filter(e => (!cat.value || e.category === cat.value) && words.every(w => (e.title + " " + e.tags + " " + e.body).toLowerCase().includes(w)))
      .sort((x, y) => ord(x.category) - ord(y.category) || x.category.localeCompare(y.category) || x.title.localeCompare(y.title));
    const stale = all.filter(kbStale).sort((x, y) => x.reviewed - y.reviewed);
    const entry = e => h("details", { class: "card", style: "margin-bottom:8px" },
      h("summary", { class: "lbl kbsum" }, sdot(kbStale(e) ? "bad" : "ok", kbStale(e) ? "Not reviewed for over a year" : "Reviewed within a year"), h("strong", {}, e.title), kbStale(e) ? h("span", { class: "pill bad" }, "stale") : null,
        e.machine ? h("span", { class: "pill" }, name(e.machine)) : null, e.tags ? h("span", { class: "mute" }, e.tags) : null),
      h("pre", { style: "white-space:pre-wrap" }, e.body || "(empty)"),
      h("div", { class: "mute" }, `Reviewed ${when(e.reviewed)} · by ${e.author}`),
      h("div", { class: "row kbbtn" }, h("button", { onclick: () => edit(e) }, "Edit"), reviewBtn(e),
        h("button", { class: "link lbl", onclick: async () => { if (confirm(`Delete "${e.title}"?`)) { await api(`api/kb/${e.id}/delete`, {}); load(); } } }, ic("tool-delete", 14), "Delete")));
    const reviewBtn = e => h("button", { class: "lbl", onclick: async () => { await api(`api/kb/${e.id}/reviewed`, {}); load(); } }, ic("schedules", 14), "Mark reviewed");
    const cats2 = [...new Set(hit.map(e => e.category))];
    top.replaceChildren(...(machine ? [] : [h("div", { class: "stiles", style: "margin:0 0 12px" }, tile("Notes", "inventory", String(all.length), `${new Set(all.map(e => e.category)).size} categories`), tile("Linked to a machine", "machines", String(all.filter(e => e.machine).length)),
        tile("Stale", "schedules", String(stale.length), stale.length ? "not reviewed for a year" : "all reviewed", stale.length ? "bad" : ""))]),
      ...(stale.length ? [needsLook("warn", ...stale.map(e => h("div", { class: "lbl kbrow" }, h("span", { class: "pill bad" }, "stale"), h("span", { class: "mname" }, e.title), h("span", { class: "mute" }, "reviewed " + when(e.reviewed)), reviewBtn(e))))] : []));
    box.replaceChildren(...cats2.flatMap(c => [h("h3", { class: "ghead" }, c, h("span", { class: "mute" }, " " + hit.filter(e => e.category === c).length)), ...hit.filter(e => e.category === c).map(entry)]),
      hit.length ? "" : h("p", { class: "mute" }, all.length ? "Nothing matches." : "No notes yet."));
  };
  function edit(e, isNew) {
    const x = e || { title: "", tags: "", body: "", machine, category: "How-to" };
    const f = (v, ph, tag = "input") => { const i = h(tag, { placeholder: ph }); i.value = v; return i; };
    const category = f(x.category, "Category"), title = f(x.title, "Title"), tags = f(x.tags, "Tags, separated by spaces"), text = f(x.body, "Steps. Write where a secret is kept, never the secret itself.", "textarea"), err = h("div", { class: "err" });
    text.rows = 8;
    category.setAttribute("list", "kbcats"); category.setAttribute("aria-label", "Category");
    const dl = h("datalist", { id: "kbcats" }, ...cats().map(c => h("option", { value: c })));
    const sel = h("select", { "aria-label": "Machine" }, h("option", { value: "" }, "All machines (global)"), ...machines.map(m => h("option", { value: m.id }, m.name)));
    sel.value = x.machine || "";
    const save = async confirmed => {
      err.textContent = "";
      try { await api("api/kb", { id: !isNew && e && e.id, title: title.value, tags: tags.value, category: category.value, machine: sel.value, body: text.value, confirm: confirmed }); load(); }
      catch (ex) { err.textContent = ex.message; if (ex.message.startsWith("SECRET?")) err.append(" ", h("button", { type: "button", onclick: () => save(true) }, "Save anyway")); }
    };
    form.replaceChildren(h("form", { class: "card", style: "margin-bottom:12px", onsubmit: ev => { ev.preventDefault(); save(false); } }, h("strong", {}, e && !isNew ? "Edit note" : "New note"),
      h("div", { class: "mute" }, "Every signed-in user can read notes."), category, dl, title, tags, sel, text, err,
      h("div", { class: "row" }, h("button", { class: "primary", type: "submit" }, "Save"), h("button", { type: "button", onclick: () => form.replaceChildren() }, "Cancel"))));
    title.focus();
  }
  async function load() {
    try { all = await api("api/kb" + (machine ? "?machine=" + encodeURIComponent(machine) : "")); } catch (e) { body.replaceChildren(errBox(e)); return; }
    form.replaceChildren(); paint();
  }
  q.oninput = cat.onchange = () => all && paint();
  body.replaceChildren(h("div", { class: "row kbtools", style: "margin-bottom:8px" }, q, cat, h("button", { class: "lbl", onclick: () => edit(null) }, ic("tool-duplicate", 16), "New note"), h("button", { class: "lbl", onclick: () => edit({ title: "Info: ", tags: "inventory", category: "VM", body: KB_INFO, machine, reviewed: 0 }, true) }, ic("applications", 16), "New VM / App info")), form, top, box);
  await load();
}

async function showKB() {
  setNav("kb"); clearInterval(timer);
  const body = h("div");
  app.replaceChildren(pageHead("inventory", "Knowledge"), body);
  let ms = []; try { ms = await getMachines(); } catch {}
  kbList(body, "", ms);
}

async function kbTab(m) {
  const body = h("div", { class: "card" });
  kbList(body, m.id, [m]);
  return body;
}
