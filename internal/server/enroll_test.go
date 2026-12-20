package server

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func enrollWith(s *Server, tok string) int {
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/agent/enroll", strings.NewReader(`{"token":"`+tok+`","hostname":"pc1","os":"windows"}`))
	s.handleAgentEnroll(w, r)
	return w.Code
}

func TestBatchTokenUsesAndRevoke(t *testing.T) {
	s := testServer(t)
	s.db.Exec(`INSERT INTO enroll_tokens(token_hash,expires,created_by,max_uses,label) VALUES(?,?,?,?,?)`, hashToken("batch"), now()+3600, "t", 2, "office")
	s.db.Exec(`INSERT INTO enroll_tokens(token_hash,expires,created_by,max_uses) VALUES(?,?,?,1)`, hashToken("gone"), now()+3600, "t")
	for i, want := range []int{200, 200, 401} {
		if got := enrollWith(s, "batch"); got != want {
			t.Fatalf("use %d: got %d want %d", i+1, got, want)
		}
	}
	s.db.Exec(`UPDATE enroll_tokens SET revoked=1 WHERE token_hash=?`, hashToken("gone"))
	if enrollWith(s, "gone") != 401 {
		t.Fatal("revoked token enrolled")
	}
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action='enroll.ok' AND detail LIKE '%pc1%office%'`).Scan(&n)
	if n != 2 {
		t.Fatalf("want 2 audited enrolments with machine name and label, got %d", n)
	}
}

func TestNeverExpiresUnlimitedToken(t *testing.T) {
	s := testServer(t)
	mk := func(body string) (int, string) {
		w := httptest.NewRecorder()
		s.handleNewEnrollToken(w, httptest.NewRequest("POST", "/api/enroll-tokens", strings.NewReader(body)))
		var o struct{ Token string }
		json.Unmarshal(w.Body.Bytes(), &o)
		return w.Code, o.Token
	}
	if c, _ := mk(`{"never":true}`); c != 400 {
		t.Fatalf("never without 'I understand' got %d", c)
	}
	c, tok := mk(`{"never":true,"unlimited":true,"understood":true,"label":"template"}`)
	if c != 200 {
		t.Fatalf("got %d", c)
	}
	for i := 0; i < 3; i++ {
		if enrollWith(s, tok) != 200 {
			t.Fatal("never/unlimited token refused")
		}
	}
	w := httptest.NewRecorder()
	s.handleEnrollTokens(w, httptest.NewRequest("GET", "/api/enroll-tokens", nil))
	if !strings.Contains(w.Body.String(), `"never":true`) {
		t.Fatal("not listed as never: " + w.Body.String())
	}
	r := httptest.NewRequest("POST", "/", nil)
	r.SetPathValue("id", "1")
	s.handleRevokeEnrollToken(httptest.NewRecorder(), r)
	if enrollWith(s, tok) != 401 {
		t.Fatal("revoked never-token still enrols")
	}
}

func TestInstallScriptCarriesHash(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TETHER_DL_DIR", dir)
	s := testServer(t)
	h := s.handleInstallScript("install.sh")
	w := httptest.NewRecorder()
	h(w, httptest.NewRequest("GET", "http://tether.test/install.sh", nil))
	if w.Code != http.StatusNotFound {
		t.Fatal("served a script with no binary behind it")
	}
	writeFile(t, dir+"/tether-agent-linux-amd64", "abc")
	w = httptest.NewRecorder()
	h(w, httptest.NewRequest("GET", "http://tether.test/install.sh", nil))
	// sha256("abc")
	if !strings.Contains(w.Body.String(), "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad") || !strings.Contains(w.Body.String(), "http://tether.test") || strings.Contains(w.Body.String(), "@@") {
		t.Fatal("script not filled in:\n" + w.Body.String())
	}
	t.Setenv("TETHER_PUBLIC_URL", "https://rmm.example.org/")
	w = httptest.NewRecorder()
	h(w, httptest.NewRequest("GET", "http://192.0.2.5:8080/install.sh", nil))
	if b := w.Body.String(); !strings.Contains(b, "SERVER='https://rmm.example.org'") || strings.Contains(b, "192.0.2.5") {
		t.Fatal("TETHER_PUBLIC_URL must win over the Host header:\n" + b)
	}
}

func writeFile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestShortInstallLine(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TETHER_DL_DIR", dir)
	writeFile(t, dir+"/tether-agent-linux-amd64", "abc")
	s := testServer(t)
	h := s.installScript("install.sh", true)
	get := func(addr string, hdr map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://192.0.2.10:8080/i", nil)
		r.RemoteAddr = addr
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		h(w, r)
		return w
	}
	refused := func(w *httptest.ResponseRecorder) bool { return !strings.Contains(w.Body.String(), "only works on the LAN") || strings.Contains(w.Body.String(), "TOKEN") }
	if refused(get("203.0.113.5:4000", nil)) || refused(get("192.0.2.20:4000", map[string]string{"X-Forwarded-For": "203.0.113.5"})) {
		t.Fatal("served to a public or proxied caller")
	}
	// through the trusted proxy: the real client decides
	_, pn, _ := net.ParseCIDR("192.0.2.176/32")
	trustedProxies = []*net.IPNet{pn}
	defer func() { trustedProxies = nil }()
	if refused(get("192.0.2.176:4000", map[string]string{"X-Forwarded-For": "203.0.113.5"})) || refused(get("192.0.2.176:4000", nil)) || refused(get("192.0.2.176:4000", map[string]string{"X-Forwarded-For": "junk"})) {
		t.Fatal("served an outside caller through the proxy")
	}
	if !strings.Contains(get("192.0.2.176:4000", map[string]string{"X-Forwarded-For": "9.9.9.9, 192.0.2.173", "X-Forwarded-Proto": "https"}).Body.String(), "https://") {
		t.Fatal("LAN caller through the proxy was refused")
	}
	trustedProxies = nil
	w := get("192.0.2.20:4000", nil)
	if w.Code != 200 || strings.Contains(w.Body.String(), "@@") || strings.Contains(w.Body.String(), "TOKEN=''") {
		t.Fatal("no token baked in: " + w.Body.String())
	}
}
