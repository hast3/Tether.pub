package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestViewerReadOnly(t *testing.T) {
	s := testServer(t)
	if _, _, err := s.SetupViewer(); err != nil {
		t.Fatal(err)
	}
	var uid int64
	s.db.QueryRow(`SELECT id FROM users WHERE name='viewer'`).Scan(&uid)
	s.db.Exec(`INSERT INTO sessions(token_hash,user_id,created,last_seen) VALUES(?,?,?,?)`, hashToken("vt"), uid, now(), now())
	h := s.Handler()
	for _, c := range []struct {
		method, path string
		want         int
	}{
		{"GET", "/api/machines", 200}, {"GET", "/api/hypervisors", 200}, {"GET", "/api/storage", 200}, {"POST", "/api/storage", 403}, {"POST", "/api/storage/x/delete", 403},
		{"POST", "/api/machines/x/exec", 403}, {"POST", "/api/settings", 403}, {"POST", "/api/hypervisors/x/vm-action", 403},
		{"POST", "/api/machines/x/patches/install", 403}, {"GET", "/api/credentials", 403}, {"GET", "/api/commands/1", 403},
		{"GET", "/api/machines/x/commands", 403}, {"POST", "/api/password", 403}, {"POST", "/api/credentials/reveal", 403},
	} {
		r := httptest.NewRequest(c.method, c.path, nil)
		r.Header.Set("X-Tether", "1")
		r.AddCookie(&http.Cookie{Name: cookieName, Value: "vt"})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if (c.want == 403) != (w.Code == 403) {
			t.Errorf("%s %s: got %d, want %d", c.method, c.path, w.Code, c.want)
		}
	}
}
