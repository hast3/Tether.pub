package server

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Notification channels: where alert messages go. Each alert type picks its channels (setting
// "alert_routes"); a type with no choice uses every channel. Each channel keeps one secret
// (bot token, webhook URL, SMTP password) sealed like any credential; the API only ever shows a hint.

const schemaChannels = `
CREATE TABLE IF NOT EXISTS channels(
  id TEXT PRIMARY KEY, name TEXT NOT NULL, type TEXT NOT NULL, cfg TEXT NOT NULL DEFAULT '{}', secret_enc TEXT NOT NULL DEFAULT '', created INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS watches(
  id TEXT PRIMARY KEY, kind TEXT NOT NULL, name TEXT NOT NULL, host TEXT NOT NULL, port INTEGER NOT NULL, days TEXT NOT NULL DEFAULT '', created INTEGER NOT NULL);
`

// alertClasses are the alert types a channel can be chosen for.
var alertClasses = []struct{ ID, Label string }{
	{"offline", "Machine offline"}, {"disk", "Disk space"}, {"service", "Service down"}, {"cert", "Certificate expiry"}, {"other", "Everything else (backups, updates, storage, network)"},
}

// channelTypes: type -> the non-secret fields it keeps, and whether its secret is required.
var channelTypes = map[string]struct {
	fields   []string
	needSecr bool
}{
	"telegram": {[]string{"chat"}, true},
	"ntfy":     {[]string{"url", "topic"}, false},
	"discord":  {nil, true},
	"slack":    {nil, true},
	"teams":    {nil, true},
	"webhook":  {nil, true},
	"email":    {[]string{"host", "port", "tls", "user", "from", "to"}, false},
}

type channel struct {
	ID, Name, Type string
	Cfg            map[string]string
	secret         string
}

var telegramAPI = "https://api.telegram.org" // tests point this at a stand-in

func alertClass(machine, kind string) string {
	switch {
	case strings.HasPrefix(machine, "st:") || strings.HasPrefix(machine, "nw:"):
		return "other"
	case kind == "offline" || kind == "disk":
		return kind
	case strings.HasPrefix(kind, "svc:"):
		return "service"
	case strings.HasPrefix(kind, "cert:"):
		return "cert"
	}
	return "other"
}

func (s *Server) loadChannels() []channel {
	var out []channel
	rows, err := s.db.Query(`SELECT id,name,type,cfg,secret_enc FROM channels ORDER BY created,name`)
	if err != nil {
		return nil
	}
	var encs []string
	for rows.Next() {
		var c channel
		var cfg, enc string
		rows.Scan(&c.ID, &c.Name, &c.Type, &cfg, &enc)
		json.Unmarshal([]byte(cfg), &c.Cfg)
		out, encs = append(out, c), append(encs, enc)
	}
	rows.Close()
	for i := range out {
		if encs[i] != "" {
			out[i].secret, _ = s.unseal(encs[i])
		}
	}
	return out
}

func (s *Server) routes() map[string][]string {
	r := map[string][]string{}
	json.Unmarshal([]byte(s.setting("alert_routes")), &r)
	return r
}

// notifyKind sends one alert to the channels chosen for its type. Tests replace it with s.notify.
func (s *Server) notifyKind(machine, kind, text string) string {
	if s.notify != nil {
		return s.notify(text)
	}
	chans := s.loadChannels()
	if pick, ok := s.routes()[alertClass(machine, kind)]; ok {
		var sel []channel
		for _, c := range chans {
			for _, id := range pick {
				if c.ID == id {
					sel = append(sel, c)
				}
			}
		}
		chans = sel
		if len(chans) == 0 {
			return "not sent: no channel chosen for this alert type (Settings)"
		}
	}
	return s.sendTo(chans, text)
}

func (s *Server) sendTo(chans []channel, text string) string {
	if len(chans) == 0 {
		return "not sent: no notification channel set up (Settings)"
	}
	var ok, bad []string
	for _, c := range chans {
		if r := sendChannel(c, text); r == "sent" {
			ok = append(ok, c.Name)
		} else {
			bad = append(bad, c.Name+" "+r)
		}
	}
	switch {
	case len(bad) == 0:
		return "sent"
	case len(ok) == 0:
		return strings.Join(bad, "; ")
	}
	return "sent to " + strings.Join(ok, ", ") + "; " + strings.Join(bad, "; ")
}

func postOut(c channel, target, ctype, body string, hdr map[string]string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", target, strings.NewReader(body))
	if err != nil {
		return "failed: bad address"
	}
	req.Header.Set("Content-Type", ctype)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "failed: " + redact(err.Error(), c.secret, target)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 { // the start of the reply usually says why (bad chat id, bad topic, expired webhook)
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Sprintf("failed: server said %d %s", resp.StatusCode, redact(string(b), c.secret, target))
	}
	return "sent"
}

// redact keeps secrets (and the URLs that hold them) out of error text that is logged and shown.
func redact(msg string, secrets ...string) string {
	for _, x := range secrets {
		if x != "" {
			msg = strings.ReplaceAll(msg, x, "***")
		}
	}
	return short(msg, 120)
}

func jsonBody(v any) string { b, _ := json.Marshal(v); return string(b) }

func sendChannel(c channel, text string) string {
	switch c.Type {
	case "telegram":
		return postOut(c, telegramAPI+"/bot"+c.secret+"/sendMessage", "application/x-www-form-urlencoded", url.Values{"chat_id": {c.Cfg["chat"]}, "text": {text}}.Encode(), nil)
	case "ntfy":
		h := map[string]string{"Title": "Tether"}
		if c.secret != "" {
			h["Authorization"] = "Bearer " + c.secret
		}
		return postOut(c, strings.TrimRight(c.Cfg["url"], "/")+"/"+url.PathEscape(c.Cfg["topic"]), "text/plain", text, h)
	case "discord": // Discord rejects content over 2000 characters
		if r := []rune(text); len(r) > 2000 {
			text = string(r[:1999]) + "…"
		}
		return postOut(c, c.secret, "application/json", jsonBody(map[string]string{"content": text}), nil)
	case "teams": // Teams Workflows webhooks (the old connectors are retired) only accept a message with an Adaptive Card
		card := map[string]any{"type": "AdaptiveCard", "version": "1.4", "$schema": "http://adaptivecards.io/schemas/adaptive-card.json",
			"body": []any{map[string]any{"type": "TextBlock", "text": text, "wrap": true}}}
		return postOut(c, c.secret, "application/json", jsonBody(map[string]any{"type": "message",
			"attachments": []any{map[string]any{"contentType": "application/vnd.microsoft.card.adaptive", "content": card}}}), nil)
	case "slack":
		return postOut(c, c.secret, "application/json", jsonBody(map[string]string{"text": text}), nil)
	case "webhook":
		return postOut(c, c.secret, "application/json", jsonBody(map[string]any{"source": "tether", "text": text, "time": now()}), nil)
	case "email":
		return sendMail(c, text)
	}
	return "failed: unknown channel type"
}

// sendMail: SMTP with tls "ssl" (implicit), "starttls" (default) or "none". Login only if a user is set.
func sendMail(c channel, text string) string {
	host, port := c.Cfg["host"], c.Cfg["port"]
	if port == "" {
		port = "587"
	}
	addr := net.JoinHostPort(host, port)
	fail := func(e error) string { return "failed: " + redact(e.Error(), c.secret) }
	d := net.Dialer{Timeout: 15 * time.Second}
	conn, err := d.Dial("tcp", addr)
	if err != nil {
		return fail(err)
	}
	conn.SetDeadline(time.Now().Add(30 * time.Second))
	tcfg := &tls.Config{ServerName: host}
	if c.Cfg["tls"] == "ssl" {
		conn = tls.Client(conn, tcfg)
	}
	cl, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return fail(err)
	}
	defer cl.Close()
	if c.Cfg["tls"] != "ssl" && c.Cfg["tls"] != "none" {
		if err = cl.StartTLS(tcfg); err != nil {
			return fail(err)
		}
	}
	if u := c.Cfg["user"]; u != "" {
		if err = cl.Auth(smtp.PlainAuth("", u, c.secret, host)); err != nil {
			return fail(err)
		}
	}
	from := c.Cfg["from"]
	if err = cl.Mail(from); err != nil {
		return fail(err)
	}
	var to []string
	for _, a := range strings.FieldsFunc(c.Cfg["to"], func(r rune) bool { return r == ',' || r == ';' || r == ' ' }) {
		to = append(to, a)
		if err = cl.Rcpt(a); err != nil {
			return fail(err)
		}
	}
	w, err := cl.Data()
	if err != nil {
		return fail(err)
	}
	subj := mime.QEncoding.Encode("utf-8", short(text, 80)) // short() already removes line breaks; Q-encoding keeps non-ASCII legal
	var b bytes.Buffer
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n%s\r\n", from, strings.Join(to, ", "), subj, time.Now().Format(time.RFC1123Z), text)
	if _, err = w.Write(b.Bytes()); err != nil {
		return fail(err)
	}
	if err = w.Close(); err != nil {
		return fail(err)
	}
	cl.Quit()
	return "sent"
}

// migrateTelegram makes the old single Telegram setup (settings + credential, or .env) the first channel, once.
func (s *Server) migrateTelegram() {
	if s.setting("channels_migrated") != "" {
		return
	}
	s.db.Exec(`INSERT INTO settings(k,v) VALUES('channels_migrated','1') ON CONFLICT(k) DO NOTHING`)
	var n int
	if s.db.QueryRow(`SELECT COUNT(*) FROM channels`).Scan(&n); n > 0 {
		return
	}
	chat := s.setting("telegram_chat")
	_, tok, ok := s.credential("global", "telegram-bot-token")
	if chat == "" || !ok {
		chat, tok = os.Getenv("TETHER_TELEGRAM_CHAT"), os.Getenv("TETHER_TELEGRAM_TOKEN")
	}
	if chat == "" || tok == "" {
		return
	}
	enc, _ := s.seal(tok)
	s.db.Exec(`INSERT INTO channels(id,name,type,cfg,secret_enc,created) VALUES(?,?,?,?,?,?)`, randToken(6), "Telegram", "telegram", jsonBody(map[string]string{"chat": chat}), enc, now())
}

func hint(secret string) string {
	if secret == "" {
		return ""
	}
	if len(secret) <= 8 {
		return "set"
	}
	return "set, ends " + secret[len(secret)-4:]
}

func (s *Server) handleChannels(w http.ResponseWriter, r *http.Request) {
	out := []map[string]any{}
	for _, c := range s.loadChannels() {
		out = append(out, map[string]any{"id": c.ID, "name": c.Name, "type": c.Type, "cfg": c.Cfg, "secret": hint(c.secret)})
	}
	rt := s.routes()
	for _, a := range alertClasses {
		if _, ok := rt[a.ID]; !ok {
			rt[a.ID] = nil // not chosen: every channel is used
		}
	}
	writeJSON(w, 200, map[string]any{"channels": out, "routes": rt, "classes": alertClasses, "watches": s.watchView()})
}

func (s *Server) handleSaveChannel(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID, Name, Type, Secret string
		Cfg                    map[string]string
	}
	if !readJSON(r, &in) {
		http.Error(w, "bad request", 400)
		return
	}
	ct, ok := channelTypes[in.Type]
	in.Name = strings.TrimSpace(in.Name)
	if !ok || in.Name == "" || len(in.Name) > 40 || len(in.Secret) > 500 || strings.ContainsAny(in.Secret, "\r\n\x00") {
		http.Error(w, "need a name and a channel type; secret has no line breaks", 400)
		return
	}
	cfg := map[string]string{}
	for _, f := range ct.fields {
		v := strings.TrimSpace(in.Cfg[f])
		if len(v) > 200 || strings.ContainsAny(v, "\r\n\x00") {
			http.Error(w, f+" is too long or has line breaks", 400)
			return
		}
		cfg[f] = v
	}
	var old string
	if in.ID != "" && s.db.QueryRow(`SELECT secret_enc FROM channels WHERE id=? AND type=?`, in.ID, in.Type).Scan(&old) != nil {
		http.Error(w, "no such channel", 404)
		return
	}
	if msg := checkChannel(in.Type, cfg, in.Secret, old != ""); msg != "" {
		http.Error(w, msg, 400)
		return
	}
	enc := old
	if in.Secret != "" {
		enc, _ = s.seal(in.Secret)
	} else if ct.needSecr && old == "" {
		http.Error(w, "the secret (token or webhook address) is needed", 400)
		return
	}
	if in.ID == "" {
		in.ID = randToken(6)
	}
	s.db.Exec(`INSERT INTO channels(id,name,type,cfg,secret_enc,created) VALUES(?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name,cfg=excluded.cfg,secret_enc=excluded.secret_enc`, in.ID, in.Name, in.Type, jsonBody(cfg), enc, now())
	s.audit(user(r), "channel.save", in.Name+" ("+in.Type+")", clientIP(r)) // never the secret
	writeJSON(w, 200, map[string]string{"id": in.ID})
}

// checkChannel returns what is wrong with a channel's settings, or "".
func checkChannel(typ string, cfg map[string]string, secret string, saved bool) string {
	isURL := func(u string) bool { p, err := url.Parse(u); return err == nil && (p.Scheme == "http" || p.Scheme == "https") && p.Host != "" }
	switch typ {
	case "telegram":
		if cfg["chat"] == "" {
			return "Chat ID is needed"
		}
	case "ntfy":
		if !isURL(cfg["url"]) || cfg["topic"] == "" {
			return "ntfy needs a server address (https://ntfy.sh) and a topic"
		}
	case "email":
		if cfg["host"] == "" || cfg["from"] == "" || cfg["to"] == "" || (cfg["tls"] != "" && cfg["tls"] != "starttls" && cfg["tls"] != "ssl" && cfg["tls"] != "none") {
			return "Email needs a server, a from address, a to address and a connection type"
		}
		if p := cfg["port"]; p != "" {
			if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
				return "Port must be 1 to 65535"
			}
		}
	default:
		if secret != "" && !isURL(secret) {
			return "The webhook address must start with http:// or https://"
		}
	}
	return ""
}

func (s *Server) handleDeleteChannel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	res, _ := s.db.Exec(`DELETE FROM channels WHERE id=?`, id)
	if n, _ := res.RowsAffected(); n == 0 {
		http.Error(w, "not found", 404)
		return
	}
	rt := s.routes()
	for k, ids := range rt { // a deleted channel leaves every choice list
		keep := []string{}
		for _, x := range ids {
			if x != id {
				keep = append(keep, x)
			}
		}
		rt[k] = keep
	}
	s.saveRoutes(rt)
	s.audit(user(r), "channel.delete", id, clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleTestChannel(w http.ResponseWriter, r *http.Request) {
	for _, c := range s.loadChannels() {
		if c.ID == r.PathValue("id") {
			res := sendChannel(c, "Tether test message: this channel is working.")
			s.audit(user(r), "channel.test", c.Name+": "+res, clientIP(r))
			writeJSON(w, 200, map[string]string{"result": res})
			return
		}
	}
	http.Error(w, "not found", 404)
}

func (s *Server) saveRoutes(rt map[string][]string) {
	s.db.Exec(`INSERT INTO settings(k,v) VALUES('alert_routes',?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, jsonBody(rt))
}

// handleSaveRoutes: {"routes":{"disk":["id1","id2"]}}. A type left out (or null) uses every channel.
func (s *Server) handleSaveRoutes(w http.ResponseWriter, r *http.Request) {
	var in struct{ Routes map[string][]string }
	if !readJSON(r, &in) {
		http.Error(w, "bad request", 400)
		return
	}
	valid := map[string]bool{}
	for _, c := range s.loadChannels() {
		valid[c.ID] = true
	}
	clean := map[string][]string{}
	for _, a := range alertClasses {
		ids, set := in.Routes[a.ID]
		if !set || ids == nil {
			continue
		}
		keep := []string{}
		for _, id := range ids {
			if valid[id] {
				keep = append(keep, id)
			}
		}
		sort.Strings(keep)
		clean[a.ID] = keep
	}
	s.saveRoutes(clean)
	s.audit(user(r), "channel.routes", jsonBody(clean), clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}
