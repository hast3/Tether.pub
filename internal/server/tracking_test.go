package server

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hast3/tether/internal/proto"
)

func testServer(t *testing.T) *Server {
	t.Helper()
	t.Setenv("TETHER_SECRET_KEY", "test-key")
	s, err := New(t.TempDir()+"/t.db", false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.db.Close() })
	return s
}

func TestCredentialsEncryptedAndWriteOnly(t *testing.T) {
	s := testServer(t)
	enc, _ := s.seal("hunter2")
	if strings.Contains(enc, "hunter2") {
		t.Fatal("secret stored in clear")
	}
	if p, err := s.unseal(enc); err != nil || p != "hunter2" {
		t.Fatal("round trip failed")
	}
	s.db.Exec(`INSERT INTO credentials(machine,name,user_enc,secret_enc,updated) VALUES('global','x',?,?,1)`, enc, enc)
	if u, p, ok := s.credential("global", "x"); !ok || u != "hunter2" || p != "hunter2" {
		t.Fatal("server cannot read its own credential")
	}
	if _, ok := s.credentialSet("global", "nope"); ok {
		t.Fatal("unset credential reported set")
	}
}

func TestCredentialListHasUsernameNotPassword(t *testing.T) {
	s := testServer(t)
	u, _ := s.seal("admin")
	p, _ := s.seal("hunter2")
	s.db.Exec(`INSERT INTO credentials(machine,name,user_enc,secret_enc,updated) VALUES('global','nas-1',?,?,1)`, u, p)
	w := httptest.NewRecorder()
	s.handleCredentials(w, httptest.NewRequest("GET", "/api/credentials", nil))
	if b := w.Body.String(); !strings.Contains(b, `"username":"admin"`) || strings.Contains(b, "hunter2") {
		t.Fatalf("list payload: %s", b)
	}
	w = httptest.NewRecorder()
	s.handleRevealCredential(w, httptest.NewRequest("POST", "/api/credentials/reveal", strings.NewReader(`{"machine":"global","name":"nas-1"}`)))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"secret":"hunter2"`) {
		t.Fatalf("reveal: %d %s", w.Code, w.Body)
	}
	w = httptest.NewRecorder()
	s.handleRevealCredential(w, httptest.NewRequest("POST", "/api/credentials/reveal", strings.NewReader(`{"machine":"global","name":"nope"}`)))
	if w.Code != 404 {
		t.Fatalf("missing: %d", w.Code)
	}
}

func TestSampleStoredOncePerMinuteAndUptime(t *testing.T) {
	s := testServer(t)
	st := proto.Stats{CPU: 50, MemUsed: 5, MemTotal: 10, Disks: []proto.Disk{{Mount: "/", Used: 80, Total: 100}}}
	s.recordSample("m1", st)
	s.recordSample("m1", st) // same minute: dropped
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM samples WHERE machine='m1'`).Scan(&n)
	if n != 1 {
		t.Fatalf("want 1 sample, got %d", n)
	}
	if u := s.uptimePct("m1", 86400); u != 100 {
		t.Fatalf("uptime %v", u)
	}
	if s.uptimePct("none", 86400) != -1 {
		t.Fatal("no data should be -1")
	}
	s.db.Exec(`UPDATE samples SET ts=ts-40*86400`)
	s.prune()
	s.db.QueryRow(`SELECT COUNT(*) FROM samples`).Scan(&n)
	if n != 0 {
		t.Fatal("old sample not pruned")
	}
}

func TestAlertFiresOnceAndRecovers(t *testing.T) {
	s := testServer(t)
	var sent []string
	s.notify = func(m string) string { sent = append(sent, m); return "sent" }
	s.db.Exec(`INSERT INTO machines(id,name,os,key_hash,created,last_seen) VALUES('m1','box','linux','k',1,?)`, now()-3600)
	s.checkAlerts()
	s.checkAlerts() // still offline: no second message
	if len(sent) != 1 || !strings.Contains(sent[0], "box") {
		t.Fatalf("want one alert, got %v", sent)
	}
	s.db.Exec(`UPDATE machines SET last_seen=?`, now())
	s.checkAlerts()
	if len(sent) != 2 || !strings.Contains(sent[1], "recovered") {
		t.Fatalf("want a recovery message, got %v", sent)
	}
}

func TestDismissedAlertStaysHiddenUntilItComesBack(t *testing.T) {
	s := testServer(t)
	s.notify = func(m string) string { return "sent" }
	s.db.Exec(`INSERT INTO machines(id,name,os,key_hash,created,last_seen) VALUES('m1','box','linux','k',1,?)`, now()-3600)
	s.checkAlerts()
	state := func() (live, hid int) {
		rec := httptest.NewRecorder()
		s.handleAllAlerts(rec, httptest.NewRequest("GET", "/api/alerts", nil))
		var d struct{ Firing []struct{ Dismissed bool } }
		json.Unmarshal(rec.Body.Bytes(), &d)
		for _, f := range d.Firing {
			if f.Dismissed {
				hid++
			} else {
				live++
			}
		}
		return
	}
	post := func(dismiss bool) int {
		rec := httptest.NewRecorder()
		b, _ := json.Marshal(map[string]any{"machine": "m1", "kind": "offline", "dismiss": dismiss})
		s.handleAlertDismiss(rec, httptest.NewRequest("POST", "/api/alerts/dismiss", bytes.NewReader(b)))
		return rec.Code
	}
	if l, h := state(); l != 1 || h != 0 {
		t.Fatalf("start: live %d hidden %d", l, h)
	}
	post(true)
	s.checkAlerts() // still firing: stays dismissed
	if l, h := state(); l != 0 || h != 1 {
		t.Fatalf("dismissed: live %d hidden %d", l, h)
	}
	post(false)
	if l, _ := state(); l != 1 {
		t.Fatal("bring back failed")
	}
	post(true)
	s.db.Exec(`UPDATE machines SET last_seen=?`, now())
	s.checkAlerts() // clears
	s.db.Exec(`UPDATE machines SET last_seen=?`, now()-3600)
	s.checkAlerts() // fires again
	if l, h := state(); l != 1 || h != 0 {
		t.Fatalf("after coming back: live %d hidden %d", l, h)
	}
	if post(true); post(true) != 200 {
		t.Fatal("dismiss of a firing alert should work")
	}
}

func TestMutedMachineDoesNotStayFiring(t *testing.T) {
	s := testServer(t)
	s.notify = func(m string) string { return "sent" }
	s.db.Exec(`INSERT INTO machines(id,name,os,key_hash,created,last_seen) VALUES('m1','box','linux','k',1,?)`, now()-3600)
	s.checkAlerts()
	s.db.Exec(`UPDATE machines SET alerts_off=1`)
	s.checkAlerts()
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM alert_state WHERE firing=1`).Scan(&n)
	if n != 0 {
		t.Fatal("a muted machine's old alert must clear")
	}
}
