package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpdaterNowOnlyWithDockerUpdater(t *testing.T) {
	s := testServer(t)
	run := func() int {
		w := httptest.NewRecorder()
		s.handleUpdaterRun(w, httptest.NewRequest("POST", "/api/updater/run", nil))
		return w.Code
	}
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
	// not reachable without a session
	w = httptest.NewRecorder()
	s.authed(s.handleUpdaterRun)(w, httptest.NewRequest("POST", "/api/updater/run", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatal("unauthenticated call got", w.Code)
	}
}
