package server

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func postJSON(t *testing.T, s *Server, path, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	req.RemoteAddr = "192.0.2.1:1"
	req.Header.Set("X-Tether", "1")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	var m map[string]any
	json.Unmarshal(w.Body.Bytes(), &m)
	return w.Code, m
}

func TestRecoveryCodesAndMFAReset(t *testing.T) {
	s, err := New(filepath.Join(t.TempDir(), "t.db"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	pw, _ := s.ResetAdminPassword()
	login := func() map[string]any {
		c, m := postJSON(t, s, "/api/login", `{"username":"admin","password":"`+pw+`"}`)
		if c != 200 {
			t.Fatalf("login %d", c)
		}
		return m
	}
	totp := func(step int64) string {
		var secret string
		s.db.QueryRow(`SELECT totp_secret FROM users WHERE name='admin'`).Scan(&secret)
		c, _ := totpAt(secret, step)
		return c
	}
	// first set-up gives 8 codes, once
	m := login()
	c, m := postJSON(t, s, "/api/login/totp", `{"ticket":"`+m["ticket"].(string)+`","code":"`+totp(time.Now().Unix()/30)+`"}`)
	codes, _ := m["codes"].([]any)
	if c != 200 || len(codes) != recoveryCount {
		t.Fatalf("enrol: %d %v", c, m)
	}
	// a normal sign-in does not show codes again
	m = login()
	if m["enroll"] == true {
		t.Fatal("should not enrol again")
	}
	tk := m["ticket"].(string)
	code := strings.ToUpper(codes[0].(string)) // case is forgiven
	if c, _ := postJSON(t, s, "/api/login/totp", `{"ticket":"`+tk+`","code":"`+code+`"}`); c != 200 {
		t.Fatalf("recovery code refused: %d", c)
	}
	// used once only
	m = login()
	if c, _ := postJSON(t, s, "/api/login/totp", `{"ticket":"`+m["ticket"].(string)+`","code":"`+code+`"}`); c != 401 {
		t.Fatalf("used code accepted again: %d", c)
	}
	if n := s.recoveryLeft(1); n != recoveryCount-1 {
		t.Fatalf("left %d", n)
	}
	// reset: MFA cleared, password kept, next sign-in enrols again, old codes dead
	if err := s.ResetAdminMFA(); err != nil {
		t.Fatal(err)
	}
	m = login()
	if m["enroll"] != true {
		t.Fatal("expected enrol after reset")
	}
	if c, _ := postJSON(t, s, "/api/login/totp", `{"ticket":"`+m["ticket"].(string)+`","code":"`+codes[1].(string)+`"}`); c != 401 {
		t.Fatalf("old code worked after reset: %d", c)
	}
}
