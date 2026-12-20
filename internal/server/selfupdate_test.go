package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUpdaterNowOnlyWithDockerUpdater(t *testing.T) {
	s := testServer(t)
	run := func() int {
		w := httptest.NewRecorder()
		s.handleUpdaterRun(w, httptest.NewRequest("POST", "/api/updater/run", nil))
		return w.Code
	}
	startedAt = time.Now().Add(-time.Hour) // a long-running server
	if run() != 409 {
		t.Fatal("without an updater heartbeat the button must refuse")
	}
	os.WriteFile(filepath.Join(s.dir, ".updater-alive"), nil, 0o644)
	if run() != 200 {
		t.Fatal("with a heartbeat the request must be accepted")
	}
	w := httptest.NewRecorder()
	s.handleUpdaterGet(w, httptest.NewRequest("GET", "/api/updater", nil))
	if !strings.Contains(w.Body.String(), `"status":"checking"`) || !strings.Contains(w.Body.String(), `"docker":true`) {
		t.Fatal(w.Body.String())
	}
	os.WriteFile(filepath.Join(s.dir, ".update-info"), []byte("new:9.9.9"), 0o644)
	w = httptest.NewRecorder()
	s.handleUpdaterGet(w, httptest.NewRequest("GET", "/api/updater", nil))
	if !strings.Contains(w.Body.String(), `"state":"new"`) || !strings.Contains(w.Body.String(), `"latest":"9.9.9"`) {
		t.Fatal(w.Body.String())
	}
	os.WriteFile(filepath.Join(s.dir, ".update-info"), []byte("error"), 0o644)
	w = httptest.NewRecorder()
	s.handleUpdaterGet(w, httptest.NewRequest("GET", "/api/updater", nil))
	if !strings.Contains(w.Body.String(), `"state":"unknown"`) {
		t.Fatal(w.Body.String())
	}
	// a heartbeat 5 minutes old (updater rebuilding) is "checking", not "manual"; a fresh server with none is "checking"
	hb := filepath.Join(s.dir, ".updater-alive")
	old := time.Now().Add(-5 * time.Minute)
	os.Chtimes(hb, old, old)
	if s.updaterState() != "checking" {
		t.Fatal("stale heartbeat:", s.updaterState())
	}
	os.Remove(hb)
	if s.updaterState() != "no" {
		t.Fatal("no heartbeat on an old server:", s.updaterState())
	}
	startedAt = time.Now()
	if s.updaterState() != "checking" {
		t.Fatal("no heartbeat on a new server:", s.updaterState())
	}
	// not reachable without a session
	w = httptest.NewRecorder()
	s.authed(s.handleUpdaterRun)(w, httptest.NewRequest("POST", "/api/updater/run", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatal("unauthenticated call got", w.Code)
	}
}
