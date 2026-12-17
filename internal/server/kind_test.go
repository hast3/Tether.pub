package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

// The override wins over detection, survives a new hello, and clearing it goes back to what the agent said.
func TestMachineKindOverride(t *testing.T) {
	s := testServer(t)
	s.db.Exec(`INSERT INTO machines(id,name,os,key_hash,created,last_seen,kind) VALUES('m1','box','linux','k',1,?,'desktop')`, now())
	kind := func() any {
		rec := httptest.NewRecorder()
		s.handleMachines(rec, httptest.NewRequest("GET", "/api/machines", nil))
		var l []map[string]any
		json.Unmarshal(rec.Body.Bytes(), &l)
		return l[0]["kind"]
	}
	set := func(body string) int {
		r := httptest.NewRequest("POST", "/api/machines/m1/kind", strings.NewReader(body))
		r.SetPathValue("id", "m1")
		rec := httptest.NewRecorder()
		s.handleKind(rec, r)
		return rec.Code
	}
	if kind() != "desktop" {
		t.Fatalf("detected kind not shown: %v", kind())
	}
	if set(`{"kind":"laptop"}`) != 200 || kind() != "laptop" {
		t.Fatalf("override not applied: %v", kind())
	}
	s.db.Exec(`UPDATE machines SET kind='server' WHERE id='m1'`) // a later hello changes detection only
	if kind() != "laptop" {
		t.Fatalf("override lost: %v", kind())
	}
	if set(`{"kind":"toaster"}`) != 400 || set(`{"kind":"unknown"}`) != 400 {
		t.Fatal("bad kind accepted")
	}
	if set(`{"kind":""}`) != 200 || kind() != "server" {
		t.Fatalf("clearing did not go back to detection: %v", kind())
	}
}
