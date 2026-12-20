package server

import (
	"strings"
	"net/http/httptest"
	"testing"
)

// An "enroll" API token can make enroll tokens and nothing else; a normal token cannot make them.
func TestEnrollScopeToken(t *testing.T) {
	s := testServer(t)
	s.db.Exec(`INSERT INTO api_tokens(id,name,token_hash,created,scope) VALUES('a','agent',?,1,'enroll')`, hashToken("tth_enroll"))
	s.db.Exec(`INSERT INTO api_tokens(id,name,token_hash,created) VALUES('b','cmd',?,1)`, hashToken("tth_cmd"))
	h := s.Handler()
	for _, c := range []struct {
		method, path, tok string
		want              int
	}{
		{"POST", "/api/enroll-tokens", "tth_enroll", 200},
		{"POST", "/api/enroll-tokens", "tth_cmd", 401},
		{"POST", "/api/enroll-tokens", "tth_bad", 401},
		{"GET", "/api/machines", "tth_enroll", 401},
		{"POST", "/api/machines/x/exec", "tth_enroll", 401},
		{"GET", "/api/machines", "tth_cmd", 200},
		{"GET", "/api/credentials", "tth_enroll", 401},
		{"POST", "/api/tokens", "tth_enroll", 401},
	} {
		r := httptest.NewRequest(c.method, c.path, nil)
		r.Header.Set("Authorization", "Bearer "+c.tok)
		r.Header.Set("X-Tether", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%s %s with %s: got %d, want %d", c.method, c.path, c.tok, w.Code, c.want)
		}
	}
}

// A "docs" API token can save Knowledge and Credentials entries and nothing else (no reading, no machines, no enroll).
func TestDocsScopeToken(t *testing.T) {
	s := testServer(t)
	s.db.Exec(`INSERT INTO api_tokens(id,name,token_hash,created,scope) VALUES('a','docs',?,1,'docs')`, hashToken("tth_docs"))
	s.db.Exec(`INSERT INTO api_tokens(id,name,token_hash,created) VALUES('b','cmd',?,1)`, hashToken("tth_cmd"))
	h := s.Handler()
	for _, c := range []struct {
		method, path, tok, body string
		want                    int
	}{
		{"POST", "/api/kb", "tth_docs", `{"title":"x"}`, 200},
		{"POST", "/api/credentials", "tth_docs", `{"machine":"global","name":"x","secret":"s"}`, 200},
		{"POST", "/api/kb", "tth_cmd", `{"title":"x"}`, 401},
		{"GET", "/api/kb", "tth_docs", ``, 401},
		{"GET", "/api/credentials", "tth_docs", ``, 401},
		{"POST", "/api/credentials/reveal", "tth_docs", `{}`, 401},
		{"POST", "/api/credentials/delete", "tth_docs", `{}`, 401},
		{"POST", "/api/kb/x/delete", "tth_docs", `{}`, 401},
		{"GET", "/api/machines", "tth_docs", ``, 401},
		{"POST", "/api/enroll-tokens", "tth_docs", `{}`, 401},
		{"POST", "/api/tokens", "tth_docs", `{}`, 401},
	} {
		r := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
		r.Header.Set("Authorization", "Bearer "+c.tok)
		r.Header.Set("X-Tether", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%s %s with %s: got %d, want %d", c.method, c.path, c.tok, w.Code, c.want)
		}
	}
}

// A "read" API token lists Knowledge and Credentials (no secrets) and nothing else; writes get 403.
func TestReadScopeToken(t *testing.T) {
	s := testServer(t)
	s.db.Exec(`INSERT INTO api_tokens(id,name,token_hash,created,scope) VALUES('r','read',?,1,'read')`, hashToken("tth_read"))
	h := s.Handler()
	for _, c := range []struct {
		method, path, body string
		want               int
	}{
		{"GET", "/api/kb", ``, 200},
		{"GET", "/api/credentials", ``, 200},
		{"POST", "/api/kb", `{"title":"x"}`, 403},
		{"POST", "/api/credentials", `{"machine":"global","name":"x","secret":"s"}`, 403},
		{"POST", "/api/credentials/reveal", `{}`, 401},
		{"GET", "/api/machines", ``, 403},
	} {
		r := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
		r.Header.Set("Authorization", "Bearer tth_read")
		r.Header.Set("X-Tether", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%s %s: got %d, want %d", c.method, c.path, w.Code, c.want)
		}
	}
}
