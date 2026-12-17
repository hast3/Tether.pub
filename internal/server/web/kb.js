"use strict";
// Knowledge: how-to notes, global or linked to one machine. Search matches title, tags and text. Plain text, no secret values.

const STALE_S = 365 * 86400;
const kbStale = e => now_s() - e.reviewed > STALE_S;
const now_s = () => Math.floor(Date.now() / 1000);

// One list: search box, entries (open to read), Edit / Mark reviewed / Delete, and a form to add. machine = "" for the global page.
async function kbList(body, machine, machines) {
  const q = h("input", { type: "search", placeholder: "Search title, tags and text", "aria-label": "Search", style: "margin:0" }), box = h("div"), form = h("div");
  let all;
  const name = id => (machines.find(m => m.id === id) || {}).name || id;
  const paint = () => {
    const words = q.value.toLowerCase().split(/\s+/).filter(Boolean);
    const hit = all.filter(e => words.every(w => (e.title + " " + e.tags + " " + e.body).toLowerCase().includes(w)));
    box.replaceChildren(...hit.map(e => h("details", { class: "card", style: "margin-bottom:8px" },
      h("summary", {}, h("strong", {}, e.title), " ", kbStale(e) ? h("span", { class: "pill bad" }, "stale") : null, " ", e.machine ? h("span", { class: "pill" }, name(e.machine)) : null,
        e.tags ? h("span", { class: "mute" }, " " + e.tags) : null),
      h("pre", { style: "white-space:pre-wrap" }, e.body || "(empty)"),
      h("div", { class: "mute" }, `Reviewed ${when(e.reviewed)} · by ${e.author}`),
      h("div", { class: "row" }, h("button", { onclick: () => edit(e) }, "Edit"),
        h("button", { onclick: async () => { await api(`api/kb/${e.id}/reviewed`, {}); load(); } }, "Mark reviewed"),
        h("button", { class: "link", onclick: async () => { if (confirm(`Delete "${e.title}"?`)) { await api(`api/kb/${e.id}/delete`, {}); load(); } } }, "Delete")))),
      hit.length ? null : h("p", { class: "mute" }, all.length ? "Nothing matches." : "No notes yet."));
  };
  function edit(e) {
    const x = e || { title: "", tags: "", body: "", machine };
    const f = (v, ph, tag = "input") => { const i = h(tag, { placeholder: ph }); i.value = v; return i; };
    const title = f(x.title, "Title"), tags = f(x.tags, "Tags, separated by spaces"), text = f(x.body, "Steps. Write where a secret is kept, never the secret itself.", "textarea"), err = h("div", { class: "err" });
    text.rows = 8;
    const sel = h("select", { "aria-label": "Machine" }, h("option", { value: "" }, "All machines (global)"), ...machines.map(m => h("option", { value: m.id }, m.name)));
    sel.value = x.machine || "";
    const save = async confirmed => {
      err.textContent = "";
      try { await api("api/kb", { id: e && e.id, title: title.value, tags: tags.value, machine: sel.value, body: text.value, confirm: confirmed }); load(); }
      catch (ex) { err.textContent = ex.message; if (ex.message.startsWith("SECRET?")) err.append(" ", h("button", { type: "button", onclick: () => save(true) }, "Save anyway")); }
    };
    form.replaceChildren(h("form", { class: "card", style: "margin-bottom:12px", onsubmit: ev => { ev.preventDefault(); save(false); } }, h("strong", {}, e ? "Edit note" : "New note"),
      h("div", { class: "mute" }, "Every signed-in user can read notes."), title, tags, sel, text, err,
      h("div", { class: "row" }, h("button", { class: "primary", type: "submit" }, "Save"), h("button", { type: "button", onclick: () => form.replaceChildren() }, "Cancel"))));
    title.focus();
  }
  async function load() {
    try { all = await api("api/kb" + (machine ? "?machine=" + encodeURIComponent(machine) : "")); } catch (e) { body.replaceChildren(errBox(e)); return; }
    form.replaceChildren(); paint();
  }
  q.oninput = () => all && paint();
  body.replaceChildren(h("div", { class: "row", style: "margin-bottom:8px" }, q, h("button", { onclick: () => edit(null) }, "New note")), form, box);
  await load();
}

async function showKB() {
  setNav("kb"); clearInterval(timer);
  const body = h("div");
  app.replaceChildren(h("div", { class: "bar-row" }, h("strong", {}, "Knowledge")), body);
  let ms = []; try { ms = await getMachines(); } catch {}
  kbList(body, "", ms);
}

async function kbTab(m) {
  const body = h("div", { class: "card" });
  kbList(body, m.id, [m]);
  return body;
}
