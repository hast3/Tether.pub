package server

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func signJWT(t *testing.T, k *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	enc := func(v any) string { b, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(b) }
	head := enc(map[string]string{"alg": "RS256", "kid": kid}) + "." + enc(claims)
	sum := sha256.Sum256([]byte(head))
	sig, err := rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return head + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestRemoteGate(t *testing.T) {
	s := testServer(t)
	s.db.Exec(`INSERT INTO sessions(token_hash,user_id,created,last_seen) VALUES(?,1,?,?)`, hashToken("adm"), now(), now())
	good, _ := rsa.GenerateKey(rand.Reader, 2048)
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	old := fetchAccessKeys
	fetchAccessKeys = func(string) (map[string]*rsa.PublicKey, error) {
		return map[string]*rsa.PublicKey{"k1": &good.PublicKey}, nil
	}
	t.Cleanup(func() { fetchAccessKeys = old; accessKeys.byKid = nil })
	h := s.Handler()

	exp := time.Now().Add(time.Hour).Unix()
	claims := func(mod func(map[string]any)) map[string]any {
		c := map[string]any{"iss": "https://team1.cloudflareaccess.com", "aud": []string{"aud1"}, "exp": exp, "email": "Me@Example.com"}
		if mod != nil {
			mod(c)
		}
		return c
	}
	tok := signJWT(t, good, "k1", claims(nil))
	do := func(method, path, jwt, body string, hdr map[string]string) int {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("X-Tether", "1")
		r.AddCookie(&http.Cookie{Name: cookieName, Value: "adm"})
		if jwt != "" {
			r.Header.Set("Cf-Access-Jwt-Assertion", jwt)
		}
		for k, v := range hdr {
			if k == "Host" {
				r.Host = v
			} else {
				r.Header.Set(k, v)
			}
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	cf := map[string]string{"Cf-Ray": "x", "Cf-Connecting-Ip": "203.0.113.5"}

	// Not set up: every remote request is refused, LAN is untouched.
	if c := do("GET", "/api/version", tok, "", cf); c != 403 {
		t.Fatalf("remote without TETHER_ACCESS_*: %d, want 403", c)
	}
	if c := do("GET", "/api/version", "", "", nil); c != 200 {
		t.Fatalf("LAN: %d", c)
	}

	t.Setenv("TETHER_ACCESS_TEAM", "team1")
	t.Setenv("TETHER_ACCESS_AUD", "aud1")
	t.Setenv("TETHER_ACCESS_EMAILS", "someone@else.com, me@example.com")
	t.Setenv("TETHER_REMOTE_HOST", "tether.example.com")

	for _, c := range []struct {
		name, method, path, jwt, body string
		hdr                           map[string]string
		want                          int
	}{
		{"good token", "GET", "/api/version", tok, "", cf, 200},
		{"good token, pages", "GET", "/api/machines", tok, "", cf, 200},
		{"no token", "GET", "/api/version", "", "", cf, 403},
		{"public host name, no cf headers", "GET", "/api/version", "", "", map[string]string{"Host": "tether.example.com:443"}, 403},
		{"other key", "GET", "/api/version", signJWT(t, other, "k1", claims(nil)), "", cf, 403},
		{"unknown key id", "GET", "/api/version", signJWT(t, good, "k9", claims(nil)), "", cf, 403},
		{"wrong email", "GET", "/api/version", signJWT(t, good, "k1", claims(func(c map[string]any) { c["email"] = "x@evil.com" })), "", cf, 403},
		{"wrong aud", "GET", "/api/version", signJWT(t, good, "k1", claims(func(c map[string]any) { c["aud"] = "aud2" })), "", cf, 403},
		{"wrong team", "GET", "/api/version", signJWT(t, good, "k1", claims(func(c map[string]any) { c["iss"] = "https://x.cloudflareaccess.com" })), "", cf, 403},
		{"expired", "GET", "/api/version", signJWT(t, good, "k1", claims(func(c map[string]any) { c["exp"] = time.Now().Add(-time.Hour).Unix() })), "", cf, 403},
		{"aud as a string", "GET", "/api/version", signJWT(t, good, "k1", claims(func(c map[string]any) { c["aud"] = "aud1" })), "", cf, 200},
		// LAN-only routes and actions, even with a good token and an admin session
		{"setup page", "GET", "/setup", tok, "", cf, 403},
		{"short install", "GET", "/i", tok, "", cf, 403},
		{"install script", "GET", "/install.sh", tok, "", cf, 403},
		{"agent download", "GET", "/dl/manifest.json", tok, "", cf, 403},
		{"enrol", "POST", "/api/agent/enroll", tok, `{"token":"x"}`, cf, 403},
		{"status key", "GET", "/api/status", tok, "", cf, 403},
		{"API token", "GET", "/api/machines", tok, "", map[string]string{"Cf-Ray": "x", "Authorization": "Bearer tth_x"}, 403},
		{"exec", "POST", "/api/machines/x/exec", tok, `{"cmd":"id","confirm":true}`, cf, 403},
		{"script run", "POST", "/api/scripts/x/run", tok, `{}`, cf, 403},
		{"patch install", "POST", "/api/machines/x/patches/install", tok, `{}`, cf, 403},
		{"credentials", "GET", "/api/credentials", tok, "", cf, 403},
		{"save credential", "POST", "/api/credentials", tok, `{}`, cf, 403},
		{"reveal credential", "POST", "/api/credentials/reveal", tok, `{}`, cf, 403},
		{"settings", "POST", "/api/settings", tok, `{}`, cf, 403},
		{"enrol tokens", "POST", "/api/enroll-tokens", tok, `{}`, cf, 403},
		{"network action", "POST", "/api/network/x/action", tok, `{}`, cf, 403},
		{"VM memory", "POST", "/api/hypervisors/x/vm-action", tok, `{"VM":"a","Confirm":"a","Action":"memory"}`, cf, 403},
	} {
		if got := do(c.method, c.path, c.jwt, c.body, c.hdr); (got == 403) != (c.want == 403) {
			t.Errorf("%s: %s %s got %d, want %d", c.name, c.method, c.path, got, c.want)
		}
	}
	// A VM power action passes the gate (it then fails on the unknown hypervisor, not with 403).
	if c := do("POST", "/api/hypervisors/x/vm-action", tok, `{"VM":"a","Confirm":"a","Action":"restart"}`, cf); c == 403 {
		t.Errorf("remote VM restart refused by the gate")
	}
	// The same calls on the LAN still work as before.
	if c := do("GET", "/setup", "", "", nil); c != 200 {
		t.Errorf("LAN /setup: %d", c)
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Cf-Connecting-Ip", "203.0.113.5")
	if ip := clientIP(r); ip != "remote 203.0.113.5" {
		t.Errorf("clientIP for remote = %q", ip)
	}
	if directLAN(r) {
		t.Errorf("a remote request counted as LAN")
	}
}
