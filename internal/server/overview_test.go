package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOverviewLayout(t *testing.T) {
	s := testServer(t)
	w := httptest.NewRecorder()
	s.handleOverviewGet(w, httptest.NewRequest("GET", "/api/overview", nil))
	if strings.TrimSpace(w.Body.String()) != "null" {
		t.Fatalf("empty layout should be null, got %q", w.Body.String())
	}
	w = httptest.NewRecorder()
	s.handleOverviewSave(w, httptest.NewRequest("POST", "/api/overview", strings.NewReader(`{"nodes":{"m:a":{"x":10,"y":20.5}},"zones":[{"id":"z1","name":"Rack","x":0,"y":0,"w":300,"h":200,"c":1,"junk":2}],"junk":1}`)))
	if w.Code != 200 {
		t.Fatalf("save: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	s.handleOverviewGet(w, httptest.NewRequest("GET", "/api/overview", nil))
	if w.Body.String() != `{"nodes":{"m:a":{"x":10,"y":20.5}},"zones":[{"id":"z1","name":"Rack","x":0,"y":0,"w":300,"h":200,"c":1}]}` {
		t.Fatalf("got %s", w.Body.String())
	}
	w = httptest.NewRecorder()
	s.handleOverviewSave(w, httptest.NewRequest("POST", "/api/overview", strings.NewReader(`[1]`)))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad doc accepted: %d", w.Code)
	}
}
