package server

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hast3/tether/internal/proto"
)

func TestRollbackOutOfDateAndTokenAlerts(t *testing.T) {
	s := testServer(t)
	var sent []string
	s.notify = func(m string) string { sent = append(sent, m); return "sent" }
	s.db.Exec(`INSERT INTO machines(id,name,os,key_hash,created,last_seen) VALUES('m1','box','linux','k',1,?)`, now())
	s.liveState["m1"] = &live{hello: proto.Hello{Version: "0.0.1", RolledBack: "9.9.9"}}
	s.checkAlerts()
	if len(sent) != 1 || !strings.Contains(sent[0], "rolled back") {
		t.Fatalf("want one rollback alert, got %v", sent)
	}
	s.db.Exec(`UPDATE agent_behind SET since=?`, now()-4*86400) // behind for 4 days, limit is 3
	s.checkAlerts()
	if len(sent) != 2 || !strings.Contains(sent[1], "out of date") {
		t.Fatalf("want an out-of-date alert, got %v", sent)
	}
	s.db.Exec(`INSERT INTO enroll_tokens(token_hash,expires,created_by,max_uses,uses,label) VALUES('h',?,'a',10,8,'office')`, now()+3600)
	s.checkAlerts()
	if len(sent) != 3 || !strings.Contains(sent[2], "office") {
		t.Fatalf("want a token alert, got %v", sent)
	}
	s.checkAlerts()
	if len(sent) != 3 {
		t.Fatalf("alert repeated: %v", sent)
	}
}

func TestNeverRunAndParam(t *testing.T) {
	s := testServer(t)
	for _, n := range []string{"HAOS-1", "Home Assistant", "homeassistant-vm"} {
		if !s.neverRun(n) {
			t.Fatalf("%s must be blocked", n)
		}
	}
	if s.neverRun("UTIL-1") {
		t.Fatal("ordinary machine blocked")
	}
	if paramOK.MatchString("x; rm -rf /") || !paramOK.MatchString("nginx.service") {
		t.Fatal("param check wrong")
	}
	if n := len(s.loadScripts("")); n != 3 {
		t.Fatalf("want 3 seeded scripts, got %d", n)
	}
	if !versionBefore("0.0.8", "0.0.9") || versionBefore("0.0.9", "0.0.9") || versionBefore("0.1.0", "0.0.9") {
		t.Fatal("versionBefore wrong")
	}
}

func TestStatusEndpointCounts(t *testing.T) {
	s := testServer(t)
	t.Setenv("TETHER_API_KEY", "k")
	s.notify = func(string) string { return "sent" }
	s.db.Exec(`INSERT INTO machines(id,name,os,key_hash,created,last_seen) VALUES('m1','box','linux','k',1,?)`, now())
	s.liveState["m1"] = &live{hello: proto.Hello{Version: "0.0.1"}}
	s.checkAlerts() // out-of-date rule is not due yet, so only counts are checked
	req := httptest.NewRequest("GET", "/api/status", nil)
	req.Header.Set("Authorization", "Bearer k")
	w := httptest.NewRecorder()
	s.handleStatus(w, req)
	if !strings.Contains(w.Body.String(), `"outOfDate":1`) || !strings.Contains(w.Body.String(), `"online":1`) {
		t.Fatal(w.Body.String())
	}
}

// The default always-block list (Home Assistant names): a script run on them must be refused before anything is sent.
func TestScriptRunRefusesHomeAssistant(t *testing.T) {
	s := testServer(t)
	sent := 0
	for i, n := range []string{"homeassistant", "hassio-1", "Home Assistant", "HAOS", "pc-1"} {
		id := "m" + string(rune('a'+i))
		s.db.Exec(`INSERT INTO machines(id,name,os,key_hash,created,last_seen) VALUES(?,?,'linux','k',1,?)`, id, n, now())
		s.liveState[id] = &live{hello: proto.Hello{Version: "0.0.10"}, send: func(proto.Msg) error { sent++; return nil }}
		_, code, _ := s.dispatch("t", "ip", id, "df -h", "", 60, "script x")
		if blocked := n != "pc-1"; blocked != (code == 403) {
			t.Fatalf("%s: code %d", n, code)
		}
	}
	if sent != 1 {
		t.Fatalf("want exactly 1 task sent (pc-1), got %d", sent)
	}
}

// Per-machine alert choices: a rule switched off or a longer limit stops that alert for that machine only.
func TestPerMachineAlertChoices(t *testing.T) {
	s := testServer(t)
	var sent []string
	s.notify = func(m string) string { sent = append(sent, m); return "sent" }
	for _, id := range []string{"a", "b", "c"} {
		s.db.Exec(`INSERT INTO machines(id,name,os,key_hash,created,last_seen) VALUES(?,?,'linux','k',1,?)`, id, "box-"+id, now()-3600)
	}
	save := func(id, body string) {
		s.db.Exec(`INSERT INTO settings(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, "alertcfg:"+id, body)
	}
	save("a", `{"laptop":true,"rulesOff":["offline"]}`)
	save("b", `{"offMin":120}`)
	s.checkAlerts()
	if len(sent) != 1 || !strings.Contains(sent[0], "box-c") {
		t.Fatalf("only the untouched machine should alert, got %v", sent)
	}
	if !s.laptops()["a"] || s.laptops()["b"] {
		t.Fatal("only a is often off")
	}
	for _, c := range s.conditions("a", now()-3600, now()) {
		if c.Kind == "offline" && (c.Firing || !c.Off) {
			t.Fatal("offline should read as switched off")
		}
	}
}
