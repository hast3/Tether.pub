package server

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLanKeyAndSetupTrailer(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TETHER_DL_DIR", dir)
	writeFile(t, dir+"/"+setupExe, "MZexe")
	s := testServer(t)
	w := httptest.NewRecorder()
	s.handleSetupFile(w, httptest.NewRequest("GET", "http://tether.test:8080/setup/tether-setup.exe", nil))
	if w.Code != 404 {
		t.Fatal("shared installer served while the key is off")
	}
	// switch on
	w = httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/lan-key", strings.NewReader(`{"on":true}`))
	s.handleLanKey(w, r)
	key := s.lanKey()
	if key == "" {
		t.Fatal("key not created")
	}
	w = httptest.NewRecorder()
	s.handleSetupFile(w, httptest.NewRequest("GET", "http://tether.test:8080/setup/tether-setup.exe", nil))
	b := w.Body.String()
	if !strings.HasPrefix(b, "MZexe") || !strings.HasSuffix(b, "TETHERSETUP1") || !strings.Contains(b, `"server":"http://tether.test:8080"`) || !strings.Contains(b, key) {
		t.Fatalf("bad installer: %q", b)
	}
	w = httptest.NewRecorder()
	s.handleSetupPage(w, httptest.NewRequest("GET", "http://tether.test:8080/setup", nil))
	if !strings.Contains(w.Body.String(), "curl -fsSL http://tether.test:8080/install.sh | sudo sh -s -- --token "+key) {
		t.Fatal("setup page has no Linux command")
	}
	// reusable: three PCs enrol with the same key
	for i := 0; i < 3; i++ {
		if enrollWith(s, key) != 200 {
			t.Fatal("reusable key refused")
		}
	}
	// switch off revokes
	s.handleLanKey(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/lan-key", strings.NewReader(`{"on":false}`)))
	if enrollWith(s, key) != 401 || s.lanKey() != "" {
		t.Fatal("key still works after switching off")
	}
}
