// Settings cards: notification channels, which alerts go where, watched services and certificates.
// Each type carries its own "how to get this" text so nobody needs the docs.
const CHTYPES = {
  telegram: { label: "Telegram", blurb: "Messages to a Telegram chat.",
    how: "1. In Telegram, open @BotFather, send /newbot and follow the steps. It gives you a bot token.\n2. Open your new bot and send it any message.\n3. In a browser open https://api.telegram.org/bot<your token>/getUpdates and copy the number after \"chat\":{\"id\":. That is the Chat ID.",
    fields: [["chat", "Chat ID", "A number such as 123456789 (a group id starts with -)."]], secret: ["Bot token", "Looks like 123456:ABC-DEF..., from @BotFather."] },
  ntfy: { label: "ntfy", blurb: "Push notifications to your phone with the free ntfy app.",
    how: "1. Install the ntfy app on your phone (or use ntfy.sh in a browser).\n2. Pick a topic name nobody will guess, for example tether-k3x9 (a topic is like a private channel name), and subscribe to it in the app.\n3. Server address is https://ntfy.sh unless you run your own server. Only a protected topic needs an access token.",
    fields: [["url", "Server address", "https://ntfy.sh"], ["topic", "Topic", "The name you subscribed to in the app."]], secret: ["Access token (optional)", "Leave empty for an open topic."] },
  discord: { label: "Discord", blurb: "Messages to a Discord channel.",
    how: "In Discord: Server Settings, Integrations, Webhooks, New Webhook, pick the channel, then Copy Webhook URL and paste it below.",
    fields: [], secret: ["Webhook address", "Starts with https://discord.com/api/webhooks/"] },
  slack: { label: "Slack", blurb: "Messages to a Slack channel.",
    how: "In Slack, create an app at api.slack.com/apps, turn on Incoming Webhooks, Add New Webhook to Workspace, pick the channel and copy the webhook URL.",
    fields: [], secret: ["Webhook address", "Starts with https://hooks.slack.com/services/"] },
  teams: { label: "Microsoft Teams", blurb: "Messages to a Teams channel.",
    how: "In Teams: channel menu (...), Workflows, \"Post to a channel when a webhook request is received\", finish the steps and copy the address it gives you.",
    fields: [], secret: ["Webhook address", "A long https:// address from the Teams workflow."] },
  webhook: { label: "Webhook (any address)", blurb: "Sends a small JSON message to any web address. Use it for SMS, Signal, Pushover or your own script.",
    how: "Paste the address your service gave you. Tether sends a POST with {\"source\":\"tether\",\"text\":\"...\",\"time\":...}.",
    fields: [], secret: ["Webhook address", "Must start with http:// or https://"] },
  email: { label: "Email", blurb: "An email for each alert, through your mail server.",
    how: "Use the SMTP details of your mail provider (search \"<provider> SMTP settings\"). Gmail: smtp.gmail.com, port 587, starttls, your address as user, and an App Password (not your normal one). Port 587 uses starttls, 465 uses ssl, 25 uses none.",
    fields: [["host", "SMTP server", "For example smtp.gmail.com"], ["port", "Port", "587, 465 or 25."], ["tls", "Connection", "Pick the one that matches the port."], ["user", "User (optional)", "Usually your full email address."], ["from", "From address", "Shown as the sender."], ["to", "To address", "Who gets the alerts. Commas for several."]], secret: ["Password (optional)", "Leave empty if the server needs no login."] },
};

// What each alert type does, one plain line. The matching limits (minutes, percent) are in the first card above.
const ALERTINFO = {
  offline: "A machine has not reported in for the offline minutes set above.",
  disk: "A drive is fuller than the percent set above.",
  service: "A watched host and port stops answering (set up under Watched services below).",
  cert: "A watched certificate has 14 or 3 days left (or has expired).",
  other: "Backups too old or failed, agent updates, storage and network problems, failed automations.",
};

// failTip says what to do next, from the reason the server gave.
function failTip(r) {
  const x = r.toLowerCase();
  if (/401|403|unauthori|forbidden|535|auth/.test(x)) return "The login or token was refused. Check it (type it again with Edit) and press Test.";
  if (/404|not found|unknown webhook/.test(x)) return "The address was not found. Copy it again from the service.";
  if (/no such host|lookup|dial|refused|timeout|deadline|unreachable|eof|tls|certificate/.test(x)) return "Tether could not reach it. Check the address and port, and that this server can get to it.";
  if (/bad address/.test(x)) return "The address does not look right. It must start with http:// or https://.";
  return "Check the details with Edit and press Test again.";
}

const note = (txt, extra) => h("div", { class: "mute", style: "margin:4px 0 10px;white-space:pre-line" + (extra || "") }, txt);

async function notifyCards() {
  const box = h("div");
  const load = async () => {
    let d;
    try { d = await api("api/channels"); } catch (e) { box.replaceChildren(h("div", { class: "err" }, e.message)); return; }
    box.replaceChildren(channelsCard(d, load), routesCard(d), watchesCard(d, load));
  };
  await load();
  return box;
}

function channelsCard(d, reload) {
  const list = h("div"), form = h("div");
  const row = c => {
    const res = h("div", { style: "flex-basis:100%" });
    const test = async () => {
      res.className = "mute"; res.style.color = ""; res.textContent = "Sending a test message...";
      let r;
      try { r = (await api(`api/channels/${c.id}/test`, {})).result; } catch (e) { r = "failed: " + e.message; }
      const ok = r === "sent";
      res.className = ok ? "" : "err"; res.style.color = ok ? "var(--ok)" : "";
      res.textContent = ok ? "Passed: the test message was sent. Check that it arrived." : "Failed: " + r.replace(/^failed: ?/, "").replace(/\.+$/, "") + ". " + failTip(r);
    };
    return h("div", { class: "row", style: "justify-content:space-between;padding:6px 0;flex-wrap:wrap;gap:6px" },
      h("span", {}, h("strong", {}, c.name), " ", h("span", { class: "mute" }, CHTYPES[c.type].label + (c.secret ? " (" + c.secret + ")" : ""))),
      h("span", {}, h("button", { onclick: test }, "Test"), " ", h("button", { onclick: () => edit(c) }, "Edit"), " ",
        h("button", { onclick: async () => { if (confirm(`Delete channel "${c.name}"?`)) { await api(`api/channels/${c.id}/delete`, {}); reload(); } } }, "Delete")), res);
  };
  function edit(c) {
    const e = h("div", { class: "err" }), name = h("input", { value: c ? c.name : "", placeholder: "For example: My phone" });
    const type = h("select", {}, ...Object.entries(CHTYPES).map(([k, v]) => h("option", { value: k, selected: !!(c && c.type === k) }, v.label)));
    if (c) type.disabled = true;
    const inner = h("div"), inputs = {};
    const secret = h("input", { type: "password", autocomplete: "new-password" });
    const draw = () => {
      const t = CHTYPES[type.value]; inner.replaceChildren();
      for (const k in inputs) delete inputs[k];
      inner.append(h("div", { style: "border-left:3px solid var(--accent);padding:2px 10px;margin:8px 0 14px" }, h("strong", {}, "How to get this"), note(t.blurb + "\n\n" + t.how)));
      for (const [k, label, help] of t.fields) {
        const i = k === "tls" ? h("select", {}, ...["starttls", "ssl", "none"].map(o => h("option", { value: o }, o))) : h("input", {});
        i.value = (c && c.cfg[k]) || (k === "tls" ? "starttls" : k === "port" ? "587" : k === "url" ? "https://ntfy.sh" : ""); inputs[k] = i;
        inner.append(h("label", {}, label), i, help ? note(help, ";margin-top:2px") : null);
      }
      secret.placeholder = c && c.secret ? "Saved. Type a new one to replace it" : "";
      inner.append(h("label", {}, t.secret[0]), secret, note("Stored encrypted and never shown again. " + t.secret[1], ";margin-top:2px"));
    };
    type.onchange = draw; draw();
    form.replaceChildren(h("div", { class: "card", style: "margin-top:10px" }, h("div", {}, h("strong", {}, c ? "Edit channel" : "New channel")),
      h("label", {}, "Name"), name, h("label", {}, "Type"), type, inner, e,
      h("div", { class: "row" },
        h("button", { class: "primary", onclick: async () => {
          e.textContent = "";
          const cfg = {}; for (const k in inputs) cfg[k] = inputs[k].value;
          try { await api("api/channels", { id: c ? c.id : "", name: name.value || CHTYPES[type.value].label, type: type.value, cfg, secret: secret.value }); reload(); } catch (x) { e.textContent = x.message; }
        } }, "Save channel"), h("button", { onclick: () => form.replaceChildren() }, "Cancel")),
      note("After saving, press Test on the channel to make sure a message arrives.")));
    form.scrollIntoView({ block: "nearest" });
  }
  const empty = h("div", { style: "padding:6px 0 10px" },
    h("p", {}, "A channel is a place Tether sends alert messages: your phone, a chat room or your email. Without one, alerts only show on the Alerts page and nobody is told."),
    h("button", { class: "primary", onclick: () => edit(null) }, "Add your first channel"));
  list.replaceChildren(...(d.channels.length ? d.channels.map(row) : [empty]));
  return h("div", { class: "card", style: "margin-top:12px" }, h("strong", {}, "Notification channels"),
    note("Where alert messages are sent. You can add several, for example a phone and an email. Press Test on each."), list,
    d.channels.length ? h("div", { class: "row" }, h("button", { onclick: () => edit(null) }, "Add a channel")) : null, form);
}

function routesCard(d) {
  if (!d.channels.length) return h("span");
  const ok = h("span", { class: "mute" }), boxes = {};
  const rows = d.classes.map(a => {
    const cur = d.routes[a.ID]; // null = every channel
    return h("tr", {}, h("td", {}, a.Label, h("div", { class: "mute" }, ALERTINFO[a.ID] || "")), ...d.channels.map(c => {
      const b = h("input", { type: "checkbox", checked: cur == null || cur.includes(c.id), "aria-label": a.Label + " to " + c.name });
      (boxes[a.ID] ||= {})[c.id] = b; return h("td", { style: "text-align:center" }, b);
    }));
  });
  const save = async () => {
    const routes = {};
    for (const a of d.classes) routes[a.ID] = d.channels.filter(c => boxes[a.ID][c.id].checked).map(c => c.id);
    try { await api("api/channels/routes", { routes }); ok.textContent = "Saved."; } catch (e) { ok.textContent = e.message; }
  };
  return h("div", { class: "card", style: "margin-top:12px" }, h("strong", {}, "Which alerts go where"),
    note("Tick the channels each alert should use. Everything starts ticked, so nothing is missed. A message is sent once when a problem starts and once when it is fixed, never repeated in between. Untick a whole row to silence that alert type."),
    h("div", { style: "overflow-x:auto" }, h("table", {}, h("tr", {}, h("th", {}, "Alert"), ...d.channels.map(c => h("th", {}, c.name))), ...rows)),
    h("div", { class: "row", style: "margin-top:8px" }, h("button", { class: "primary", onclick: save }, "Save"), ok));
}

function watchesCard(d, reload) {
  const e = h("div", { class: "err" }), form = h("div");
  const rows = d.watches.map(w => h("div", { class: "row", style: "justify-content:space-between;padding:4px 0" },
    h("span", {}, h("strong", {}, w.name), " ", h("span", { class: "mute" }, `${w.kind === "cert" ? "certificate" : "service"} ${w.host}:${w.port}, ${w.status}`)),
    h("button", { onclick: async () => { await api(`api/watches/${w.id}/delete`, {}); reload(); } }, "Remove")));
  function add(kind) {
    const cert = kind === "cert";
    const f = { name: h("input", { placeholder: cert ? "For example: Website certificate" : "For example: Plex" }), host: h("input", { placeholder: cert ? "For example: example.com" : "For example: 203.0.113.20" }), port: h("input", { type: "number", placeholder: cert ? "443" : "For example: 32400" }), days: h("input", { value: "14,3" }) };
    if (cert) f.port.value = 443;
    const go = async () => {
      e.textContent = "";
      try { await api("api/watches", { kind, name: f.name.value, host: f.host.value, port: +f.port.value || 0, days: f.days.value }); reload(); } catch (x) { e.textContent = x.message; }
    };
    form.replaceChildren(h("div", { class: "card", style: "margin-top:10px" }, h("div", {}, h("strong", {}, cert ? "Watch a certificate" : "Watch a service")),
      note(cert ? "Tether reads the HTTPS certificate of this host and port and warns before it runs out. Example: host example.com, port 443." : "Tether tries to connect to this host and port every 30 seconds. Two failed tries in a row raise the alert. Example: host 203.0.113.20, port 32400 for Plex."),
      h("label", {}, "Name"), f.name, h("label", {}, "Host (name or IP address)"), f.host, h("label", {}, "Port"), f.port,
      cert ? h("div", {}, h("label", {}, "Warn when this many days are left (comma separated)"), f.days) : null, e,
      h("div", { class: "row" }, h("button", { class: "primary", onclick: go }, "Add"), h("button", { onclick: () => form.replaceChildren() }, "Cancel"))));
    f.name.focus();
  }
  return h("div", { class: "card", style: "margin-top:12px" }, h("strong", {}, "Watched services and certificates"),
    note("Get told when a service stops answering, or when a certificate is about to run out. Tether checks from the server, so it works for any machine, with or without an agent. Services are checked every 30 seconds, certificates every 30 minutes."),
    ...(rows.length ? rows : [h("p", { class: "mute" }, "Nothing watched yet. Examples: a web server at 203.0.113.20 port 443, or the certificate of example.com.")]),
    h("div", { class: "row", style: "margin-top:6px" }, h("button", { onclick: () => add("port") }, "Add a service"), h("button", { onclick: () => add("cert") }, "Add a certificate")), form);
}
