package server

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type hit struct{ path, ctype, auth, title, body string }

// receiver is a stand-in web service: it records what it was sent.
func receiver(t *testing.T) (*httptest.Server, func() []hit) {
	var mu sync.Mutex
	var got []hit
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, hit{r.URL.Path, r.Header.Get("Content-Type"), r.Header.Get("Authorization"), r.Header.Get("Title"), string(b)})
		mu.Unlock()
	}))
	t.Cleanup(srv.Close)
	return srv, func() []hit { mu.Lock(); defer mu.Unlock(); return append([]hit(nil), got...) }
}

// smtpStandIn speaks just enough SMTP (AUTH PLAIN, one message) and reports the mail it received.
func smtpStandIn(t *testing.T) (string, chan string) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	mail := make(chan string, 4)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				rd := bufio.NewReader(c)
				say := func(s string) { c.Write([]byte(s + "\r\n")) }
				say("220 stand-in")
				var sb strings.Builder
				for {
					l, err := rd.ReadString('\n')
					if err != nil {
						return
					}
					l = strings.TrimSpace(l)
					switch {
					case strings.HasPrefix(l, "EHLO"):
						say("250-stand-in\r\n250 AUTH PLAIN")
					case strings.HasPrefix(l, "AUTH PLAIN"):
						raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(l, "AUTH PLAIN "))
						sb.WriteString("auth=" + strings.ReplaceAll(string(raw), "\x00", "|") + "\n")
						say("235 ok")
					case strings.HasPrefix(l, "MAIL"), strings.HasPrefix(l, "RCPT"):
						sb.WriteString(l + "\n")
						say("250 ok")
					case l == "DATA":
						say("354 go")
						for {
							d, _ := rd.ReadString('\n')
							if strings.TrimSpace(d) == "." {
								break
							}
							sb.WriteString(d)
						}
						say("250 queued")
					case l == "QUIT":
						say("221 bye")
						mail <- sb.String()
						return
					default:
						say("250 ok")
					}
				}
			}()
		}
	}()
	return ln.Addr().String(), mail
}

func addChannel(t *testing.T, s *Server, typ, name string, cfg map[string]string, secret string) string {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"name": name, "type": typ, "cfg": cfg, "secret": secret})
	rec := httptest.NewRecorder()
	s.handleSaveChannel(rec, httptest.NewRequest("POST", "/", strings.NewReader(string(b))))
	if rec.Code != 200 {
		t.Fatalf("save %s: %d %s", typ, rec.Code, rec.Body.String())
	}
	var out map[string]string
	json.Unmarshal(rec.Body.Bytes(), &out)
	return out["id"]
}

func TestEveryChannelTypeReachesItsStandIn(t *testing.T) {
	s := testServer(t)
	web, hits := receiver(t)
	telegramAPI = web.URL + "/tg"
	t.Cleanup(func() { telegramAPI = "https://api.telegram.org" })
	smtpAddr, mail := smtpStandIn(t)
	host, port, _ := net.SplitHostPort(smtpAddr)
	ids := map[string]string{
		"telegram": addChannel(t, s, "telegram", "TG", map[string]string{"chat": "42"}, "BOTTOKEN123"),
		"ntfy":     addChannel(t, s, "ntfy", "Ntfy", map[string]string{"url": web.URL + "/", "topic": "alerts"}, "ntfytoken9"),
		"discord":  addChannel(t, s, "discord", "Discord", nil, web.URL+"/discord/hook-secret"),
		"slack":    addChannel(t, s, "slack", "Slack", nil, web.URL+"/slack/hook-secret"),
		"teams":    addChannel(t, s, "teams", "Teams", nil, web.URL+"/teams/hook-secret"),
		"webhook":  addChannel(t, s, "webhook", "Hook", nil, web.URL+"/generic/hook-secret"),
		"email":    addChannel(t, s, "email", "Mail", map[string]string{"host": host, "port": port, "tls": "none", "user": "bob", "from": "tether@example.test", "to": "ops@example.test"}, "mailpass"),
	}
	for typ, id := range ids {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/", nil)
		req.SetPathValue("id", id)
		s.handleTestChannel(rec, req)
		if !strings.Contains(rec.Body.String(), `"sent"`) {
			t.Fatalf("%s test: %s", typ, rec.Body.String())
		}
	}
	by := map[string]hit{}
	for _, h := range hits() {
		by[strings.Split(h.path, "/")[1]] = h
	}
	if h := by["tg"]; !strings.Contains(h.body, "chat_id=42") || !strings.Contains(h.body, "Tether+test") || !strings.Contains(h.path, "BOTTOKEN123") {
		t.Fatalf("telegram: %+v", h)
	}
	if h := by["alerts"]; h.auth != "Bearer ntfytoken9" || h.title != "Tether" || !strings.Contains(h.body, "test message") {
		t.Fatalf("ntfy: %+v", h)
	}
	if h := by["discord"]; !strings.Contains(h.body, `"content"`) {
		t.Fatalf("discord: %+v", h)
	}
	if h := by["slack"]; !strings.Contains(h.body, `"text"`) {
		t.Fatalf("slack: %+v", h)
	}
	if h := by["teams"]; !strings.Contains(h.body, `application/vnd.microsoft.card.adaptive`) || !strings.Contains(h.body, "test message") {
		t.Fatalf("teams needs an Adaptive Card message: %+v", h)
	}
	if h := by["generic"]; !strings.Contains(h.body, `"source":"tether"`) || h.ctype != "application/json" {
		t.Fatalf("webhook: %+v", h)
	}
	select {
	case m := <-mail:
		if !strings.Contains(m, "auth=|bob|mailpass") || !strings.Contains(m, "ops@example.test") || !strings.Contains(m, "Tether test message") {
			t.Fatalf("email: %s", m)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no email arrived")
	}
}

func TestChannelSecretsSealedAndNeverShown(t *testing.T) {
	s := testServer(t)
	id := addChannel(t, s, "discord", "D", nil, "https://example.test/webhooks/SECRETVALUE1234")
	var enc string
	s.db.QueryRow(`SELECT secret_enc FROM channels WHERE id=?`, id).Scan(&enc)
	if strings.Contains(enc, "SECRET") || enc == "" {
		t.Fatal("secret not sealed")
	}
	rec := httptest.NewRecorder()
	s.handleChannels(rec, httptest.NewRequest("GET", "/", nil))
	if strings.Contains(rec.Body.String(), "SECRETVALUE") || !strings.Contains(rec.Body.String(), "ends 1234") {
		t.Fatalf("API shows too much: %s", rec.Body.String())
	}
	// editing without a new secret keeps the old one
	b, _ := json.Marshal(map[string]any{"id": id, "name": "D2", "type": "discord"})
	rec = httptest.NewRecorder()
	s.handleSaveChannel(rec, httptest.NewRequest("POST", "/", strings.NewReader(string(b))))
	if c := s.loadChannels(); rec.Code != 200 || len(c) != 1 || c[0].Name != "D2" || !strings.HasSuffix(c[0].secret, "SECRETVALUE1234") {
		t.Fatalf("edit lost the secret: %d %+v", rec.Code, c)
	}
	// a failure message never contains the address (it holds the secret)
	r := sendChannel(channel{Type: "webhook", secret: "http://127.0.0.1:1/SECRETPATH"}, "x")
	if !strings.HasPrefix(r, "failed") || strings.Contains(r, "SECRETPATH") {
		t.Fatalf("leaky failure: %s", r)
	}
}

func TestTelegramMigrationKeepsOldSetup(t *testing.T) {
	s := testServer(t)
	s.db.Exec(`DELETE FROM channels`)
	s.db.Exec(`DELETE FROM settings WHERE k='channels_migrated'`)
	s.db.Exec(`INSERT INTO settings(k,v) VALUES('telegram_chat','777')`)
	enc, _ := s.seal("OLDTOKEN")
	s.db.Exec(`INSERT INTO credentials(machine,name,user_enc,secret_enc,updated) VALUES('global','telegram-bot-token',?,?,1)`, enc, enc)
	s.migrateTelegram()
	s.migrateTelegram() // twice: still one channel
	c := s.loadChannels()
	if len(c) != 1 || c[0].Type != "telegram" || c[0].Cfg["chat"] != "777" || c[0].secret != "OLDTOKEN" || c[0].Name != "Telegram" {
		t.Fatalf("migration: %+v", c)
	}
	// with no routes chosen, an alert goes to it, as before
	web, hits := receiver(t)
	telegramAPI = web.URL
	t.Cleanup(func() { telegramAPI = "https://api.telegram.org" })
	s.db.Exec(`INSERT INTO machines(id,name,os,key_hash,created,last_seen) VALUES('m1','box','linux','k',1,1)`)
	s.raise("m1", "box", cond{Kind: "offline", Label: "Offline", Detail: "x", Firing: true, Known: true}, now())
	var sent string
	s.db.QueryRow(`SELECT sent FROM alert_log`).Scan(&sent)
	if h := hits(); sent != "sent" || len(h) != 1 || !strings.Contains(h[0].path, "OLDTOKEN") || !strings.Contains(h[0].body, "chat_id=777") {
		t.Fatalf("old Telegram path broken: %q %+v", sent, h)
	}
}

func TestRoutesPickChannelsPerAlertType(t *testing.T) {
	s := testServer(t)
	a, hitsA := receiver(t)
	b, hitsB := receiver(t)
	ia := addChannel(t, s, "webhook", "A", nil, a.URL+"/x")
	ib := addChannel(t, s, "webhook", "B", nil, b.URL+"/x")
	body, _ := json.Marshal(map[string]any{"routes": map[string][]string{"disk": {ib}, "service": {}}})
	rec := httptest.NewRecorder()
	s.handleSaveRoutes(rec, httptest.NewRequest("POST", "/", strings.NewReader(string(body))))
	if rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	_ = ia
	if r := s.notifyKind("m1", "offline", "o"); r != "sent" { // not chosen: every channel
		t.Fatal(r)
	}
	if r := s.notifyKind("m1", "disk", "d"); r != "sent" {
		t.Fatal(r)
	}
	if r := s.notifyKind("global", "svc:1", "s"); !strings.HasPrefix(r, "not sent") { // chosen: none
		t.Fatal(r)
	}
	if len(hitsA()) != 1 || len(hitsB()) != 2 {
		t.Fatalf("A got %d, B got %d", len(hitsA()), len(hitsB()))
	}
	if alertClass("st:1", "disk:x") != "other" || alertClass("m", "disk") != "disk" || alertClass("global", "cert:a:14") != "cert" {
		t.Fatal("alertClass wrong")
	}
	// a deleted channel leaves the choices
	req := httptest.NewRequest("POST", "/", nil)
	req.SetPathValue("id", ib)
	s.handleDeleteChannel(httptest.NewRecorder(), req)
	if got := s.routes()["disk"]; len(got) != 0 {
		t.Fatalf("deleted channel still chosen: %v", got)
	}
}

func saveWatch(t *testing.T, s *Server, w watch) {
	t.Helper()
	b, _ := json.Marshal(w)
	rec := httptest.NewRecorder()
	s.handleSaveWatch(rec, httptest.NewRequest("POST", "/", strings.NewReader(string(b))))
	if rec.Code != 200 {
		t.Fatalf("watch: %s", rec.Body.String())
	}
}

func TestServiceDownAlertOnceThenRecovery(t *testing.T) {
	s := testServer(t)
	var sent []string
	s.notify = func(m string) string { sent = append(sent, m); return "sent" }
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	port := ln.Addr().(*net.TCPAddr).Port
	saveWatch(t, s, watch{Kind: "port", Name: "Plex", Host: "127.0.0.1", Port: port})
	s.checkWatches(now())
	if len(sent) != 0 {
		t.Fatalf("alert while answering: %v", sent)
	}
	ln.Close()
	s.checkWatches(now()) // first miss: wait
	if len(sent) != 0 {
		t.Fatalf("alerted on a single miss: %v", sent)
	}
	for i := 1; i < missesToAlert; i++ {
		s.checkWatches(now()) // misses up to the limit
	}
	s.checkWatches(now()) // still down: no repeat
	if len(sent) != 1 || !strings.Contains(sent[0], "Plex") || !strings.Contains(sent[0], "Service not answering") {
		t.Fatalf("want one service alert, got %v", sent)
	}
	ln2, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Skip("port was taken again")
	}
	defer ln2.Close()
	s.checkWatches(now())
	if len(sent) != 2 || !strings.Contains(sent[1], "recovered") {
		t.Fatalf("want a recovery, got %v", sent)
	}
}

func TestCertExpiryAlertsAtFourteenAndThreeDays(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	mk := func(days int) string {
		tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "x"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Duration(days)*24*time.Hour - time.Hour)}
		der, _ := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
		ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ln.Close() })
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				go func() { c.(*tls.Conn).Handshake(); c.Close() }()
			}
		}()
		return strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	}
	s := testServer(t)
	var sent []string
	s.notify = func(m string) string { sent = append(sent, m); return "sent" }
	p10, _ := strconv.Atoi(mk(10)) // inside 14 days, outside 3
	saveWatch(t, s, watch{Kind: "cert", Name: "Web", Host: "127.0.0.1", Port: p10})
	p60, _ := strconv.Atoi(mk(60))
	saveWatch(t, s, watch{Kind: "cert", Name: "Fine", Host: "127.0.0.1", Port: p60})
	p2, _ := strconv.Atoi(mk(2)) // inside both
	saveWatch(t, s, watch{Kind: "cert", Name: "Soon", Host: "127.0.0.1", Port: p2})
	s.checkWatches(now())
	s.checkWatches(now()) // no repeat
	got := strings.Join(sent, "\n")
	if len(sent) != 3 || strings.Contains(got, "Fine") || strings.Count(got, "Web") != 1 || strings.Count(got, "Soon") != 2 || !strings.Contains(got, "within 14 days") || !strings.Contains(got, "within 3 days") {
		t.Fatalf("cert alerts wrong (%d): %s", len(sent), got)
	}
	if v := s.watchView(); len(v) != 3 {
		t.Fatalf("view: %v", v)
	}
}

func TestWatchValidation(t *testing.T) {
	s := testServer(t)
	for _, w := range []watch{{Kind: "port", Name: "a", Host: "x y", Port: 80}, {Kind: "port", Name: "a", Host: "h", Port: 0}, {Kind: "ping", Name: "a", Host: "h", Port: 1}, {Kind: "port", Name: "", Host: "h", Port: 1}} {
		b, _ := json.Marshal(w)
		rec := httptest.NewRecorder()
		s.handleSaveWatch(rec, httptest.NewRequest("POST", "/", strings.NewReader(string(b))))
		if rec.Code != 400 {
			t.Fatalf("accepted %+v", w)
		}
	}
	if d := certDays("30, x, 7"); len(d) != 2 || d[0] != 30 || certDays("")[0] != 14 {
		t.Fatalf("certDays: %v", d)
	}
}
