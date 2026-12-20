package server

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func muteFixture(t *testing.T) (*Server, *[]string) {
	s := testServer(t)
	sent := &[]string{}
	s.notify = func(m string) string { *sent = append(*sent, m); return "sent" }
	s.db.Exec(`INSERT INTO machines(id,name,os,key_hash,created,last_seen) VALUES('m1','box','linux','k',1,?)`, now()-3600)
	s.checkAlerts() // offline alert fires: one message
	return s, sent
}

func postMute(s *Server, forWhat string) int {
	rec := httptest.NewRecorder()
	b, _ := json.Marshal(map[string]string{"machine": "m1", "kind": "offline", "for": forWhat})
	s.handleAlertMute(rec, httptest.NewRequest("POST", "/api/alerts/mute", bytes.NewReader(b)))
	return rec.Code
}

func logRows(s *Server) (n int) {
	s.db.QueryRow(`SELECT COUNT(*) FROM alert_log`).Scan(&n)
	return
}

func muteShown(s *Server) int64 {
	rec := httptest.NewRecorder()
	s.handleAllAlerts(rec, httptest.NewRequest("GET", "/api/alerts", nil))
	var d struct{ Firing []struct{ Mute int64 } }
	json.Unmarshal(rec.Body.Bytes(), &d)
	if len(d.Firing) != 1 {
		return -99
	}
	return d.Firing[0].Mute
}

func TestMutedAlertSendsNothingAndStartsNoFlow(t *testing.T) {
	s, sent := muteFixture(t)
	if len(*sent) != 1 {
		t.Fatalf("setup: %v", *sent)
	}
	if postMute(s, "1h") != 200 || muteShown(s) <= now() {
		t.Fatal("mute for 1 hour was not saved or not shown")
	}
	rows := logRows(s) // flow "alert fired" triggers read this log, so a muted alert must add nothing to it
	s.db.Exec(`UPDATE machines SET last_seen=?`, now())
	s.checkAlerts() // recovers
	s.db.Exec(`UPDATE machines SET last_seen=?`, now()-3600)
	s.checkAlerts() // fires again inside the hour
	if len(*sent) != 1 || logRows(s) != rows {
		t.Fatalf("muted alert still spoke: sent %v, log %d -> %d", *sent, rows, logRows(s))
	}
	// the hour is up: the next change speaks again
	s.db.Exec(`UPDATE alert_mute SET until=?`, now()-1)
	s.db.Exec(`UPDATE machines SET last_seen=?`, now())
	s.checkAlerts()
	if len(*sent) != 2 || muteShown(s) != -99 {
		t.Fatalf("after the mute ended: %v", *sent)
	}
}

func TestMuteUntilItComesBackEndsOnRecovery(t *testing.T) {
	s, sent := muteFixture(t)
	if postMute(s, "back") != 200 || muteShown(s) != -1 {
		t.Fatal("mute until it recovers not saved")
	}
	s.db.Exec(`UPDATE machines SET last_seen=?`, now())
	s.checkAlerts()
	if len(*sent) != 1 {
		t.Fatalf("its own recovery should be quiet: %v", *sent)
	}
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM alert_mute`).Scan(&n)
	if n != 0 {
		t.Fatal("mute should be gone after recovery")
	}
	s.db.Exec(`UPDATE machines SET last_seen=?`, now()-3600)
	s.checkAlerts()
	if len(*sent) != 2 {
		t.Fatalf("next failure must alert again: %v", *sent)
	}
}

func TestUnmuteAndBadMuteRequests(t *testing.T) {
	s, sent := muteFixture(t)
	postMute(s, "1d")
	if postMute(s, "off") != 200 || muteShown(s) != 0 {
		t.Fatal("unmute failed")
	}
	if postMute(s, "forever") != 400 {
		t.Fatal("unknown length must be refused")
	}
	s.db.Exec(`UPDATE machines SET last_seen=?`, now())
	s.checkAlerts()
	if len(*sent) != 2 {
		t.Fatalf("unmuted alert should recover loudly: %v", *sent)
	}
	if postMute(s, "1h") != 404 { // nothing firing any more
		t.Fatal("cannot mute an alert that is not firing")
	}
}
