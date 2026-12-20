// Export / import the whole server: Settings card, and the "Restore from an export" panel on a brand-new server's sign-in page.

const COUNT_LABELS = [["machines", "machines"], ["users", "users"], ["flows", "flows"], ["automations", "automations"], ["credentials", "saved credentials"], ["channels", "notification channels"], ["scripts", "scripts"], ["hypervisors", "hypervisors"], ["storages", "storage systems"], ["networks", "network controllers"], ["links", "links"], ["kb", "knowledge notes"]];

// The import steps: pick file + password, read the summary, Apply. `signedIn` = running server (warns, takes a restore point first).
function importPanel(signedIn) {
  const err = h("div", { class: "err" }), out = h("div", {});
  const file = h("input", { type: "file", accept: ".tether" }), pw = h("input", { type: "password", autocomplete: "off" });
  const go = h("button", { class: "primary", type: "submit" }, "Check the file");
  const form = h("form", {}, h("label", {}, "Export file"), file, h("label", {}, "Its password"), pw, err, go);
  form.onsubmit = async ev => {
    ev.preventDefault(); err.textContent = ""; out.replaceChildren();
    if (!file.files[0]) { err.textContent = "Choose the export file first."; return; }
    const fd = new FormData(); fd.append("file", file.files[0]); fd.append("password", pw.value);
    go.disabled = true; go.textContent = "Reading";
    try {
      const r = await fetch("api/import/preview", { method: "POST", headers: { "X-Tether": "1" }, body: fd });
      if (!r.ok) throw new Error((await r.text()).trim() || r.statusText);
      summary(await r.json());
    } catch (e) { err.textContent = e.message; }
    go.disabled = false; go.textContent = "Check the file";
  };
  function summary(p) {
    const boxes = [], apply = h("button", { class: "primary" }, signedIn ? "Replace everything with this export" : "Restore");
    const e2 = h("div", { class: "err" });
    const list = COUNT_LABELS.filter(([k]) => p.counts[k] > 0).map(([k, l]) => h("li", {}, p.counts[k] + " " + l));
    const envRows = p.env.map(it => {
      const cb = h("input", { type: "checkbox" }); cb.checked = it.apply; boxes.push([it.name, cb]);
      const txt = it.secret ? "(secret, not shown)" : it.value + (it.current ? "   (this server: " + it.current + ")" : "");
      return h("label", { class: "row", style: "gap:8px;align-items:center" }, cb, h("span", {}, h("strong", {}, it.name), " ", h("span", { class: "mute" }, txt), it.specific ? h("span", { class: "mute" }, "  - tied to the old server's address or folders; keep this server's unless you know it is the same") : ""));
    });
    apply.onclick = async () => {
      if (signedIn && !confirm("This replaces everything on this server with the export, including users and sign-ins. A copy of the current state is saved first. Continue?")) return;
      apply.disabled = true; e2.textContent = "";
      try {
        const r = await api("api/import/apply", { id: p.id, apply: boxes.filter(([, c]) => c.checked).map(([n]) => n) });
        out.replaceChildren(h("p", {}, "Done. " + (r.savedAs ? "The previous state was saved in the data folder as " + r.savedAs + ". " : "") + "Sign in with the old server's user name, password and phone."),
          h("p", { class: "mute" }, "Agents reconnect on their own if this server has the old server's address. If the address changed, set \"server\" in each agent's tether-agent.json to the new address and restart it (docs/configuration.md, section 3). Do that before shutting the old server off."),
          h("button", { class: "primary", onclick: () => location.reload() }, "Go to sign-in"));
      } catch (e) { e2.textContent = e.message; apply.disabled = false; }
    };
    out.replaceChildren(h("div", { class: "card", style: "margin-top:12px" },
      h("strong", {}, "This export"), h("p", { class: "mute" }, "From Tether " + p.version + " on " + p.os + ", made " + new Date(p.created * 1000).toLocaleString() + "."),
      h("ul", {}, list), ...p.notes.map(n => h("p", { class: "mute" }, "Note: " + n)),
      envRows.length ? [h("strong", {}, "Settings from the old server's .env"), h("div", { class: "mute" }, "Tick the ones to bring across."), ...envRows] : [],
      h("p", { class: "mute" }, "The key that opens saved credentials comes across with it."),
      e2, apply));
  }
  return h("div", {}, signedIn ? h("p", { class: "mute" }, "Replaces everything on this server with the contents of an export. A restore point of the current state is saved first.") : [], form, out);
}

// Settings card: export (asks for a password) and import.
async function transferCard() {
  if ((await api("api/me")).role === "viewer") return h("div", {}); // read-only logins cannot export
  const err = h("div", { class: "err" }), ok = h("div", { class: "mute" });
  const pw = h("input", { type: "password", autocomplete: "new-password", placeholder: "Password for the file (8+ characters)" });
  const btn = h("button", { class: "primary", type: "submit" }, "Export server");
  const form = h("form", {}, pw, err, ok, btn);
  form.onsubmit = async ev => {
    ev.preventDefault(); err.textContent = ok.textContent = ""; btn.disabled = true;
    try {
      const r = await fetch("api/export", { method: "POST", headers: { "X-Tether": "1", "Content-Type": "application/json" }, body: JSON.stringify({ password: pw.value }) });
      if (!r.ok) throw new Error((await r.text()).trim() || r.statusText);
      const a = h("a", { href: URL.createObjectURL(await r.blob()), download: "tether-export-" + new Date().toISOString().slice(0, 10) + ".tether" });
      document.body.append(a); a.click(); a.remove();
      ok.textContent = "Downloaded. Keep the file and its password safe: together they open everything this server holds.";
    } catch (e) { err.textContent = e.message; }
    btn.disabled = false;
  };
  return h("div", { class: "card", style: "margin-top:12px" }, h("strong", {}, "Move or back up this server"),
    h("div", { class: "mute", style: "margin:4px 0 12px" }, "One file with everything: users, machines, flows, saved credentials, settings and the key that opens them. Works across Windows, Linux and Docker. Before moving, point your agents at the new address (docs/configuration.md, section 3) while this server is still on."),
    form, h("details", { style: "margin-top:12px" }, h("summary", {}, "Import an export"), importPanel(true)));
}

// Sign-in page, brand-new server only: a link that swaps the form for the restore panel.
async function restoreLink(back) {
  try { if (!(await api("api/fresh")).fresh) return null; } catch { return null; }
  return h("p", {}, h("a", { href: "#", onclick: e => { e.preventDefault(); app.replaceChildren(brandLoop(), h("div", { class: "card login" }, h("h2", {}, "Restore from an export"), importPanel(false), h("p", {}, h("a", { href: "#", onclick: e2 => { e2.preventDefault(); back(); } }, "Back to sign in")))); } }, "Restore from an export"));
}
