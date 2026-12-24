package server

import (
	"fmt"
	"strings"
	"testing"
)

// Faked Veeam PowerShell answer (what veeamScript prints), no real Veeam needed.
func TestVeeamStatus(t *testing.T) {
	s := testServer(t)
	if r := s.veeamReason(s.veeamSnap()); !strings.Contains(r, "not read Veeam yet") { // before the first read
		t.Fatalf("reason before first poll: %q", r)
	}
	now0 := now()
	fail, down := false, false
	s.veeamExec = func(string) (string, error) {
		if down {
			return "", fmt.Errorf("Veeam PowerShell failed: not found")
		}
		res := "Success"
		if fail {
			res = "Failed"
		}
		return fmt.Sprintf(`WARNING noise {"jobs":[{"id":"j1","name":"Daily"}],"sessions":[{"name":"pc-a","time":%d,"status":"Failed"},{"name":"pc-a","time":%d,"status":"%s"},{"name":"OLD","time":%d,"status":"Failed"}],`+
			`"points":[{"name":"PC-A.lan","time":%d,"job":"j1"},{"name":"pc-a","time":%d,"job":"j1"},{"name":"OLD","time":%d,"job":"j1"}]}`,
			now0-60*3600, now0-3600, res, now0-80*3600, now0-3*3600, now0-90*3600, now0-50*3600), nil
	}
	for _, m := range [][2]string{{"V", "VEEAM-1"}, {"A", "pc-a"}, {"O", "OLD"}, {"N", "nojob"}} {
		s.db.Exec(`INSERT INTO machines(id,name,os,key_hash,created) VALUES(?,?,'windows','x',1)`, m[0], m[1])
	}
	s.pollVeeam()
	snap := s.veeamSnap()
	if snap.err != "" {
		t.Fatal(snap.err)
	}
	if v := s.veeamView(snap, "PC-A", now0); v["level"] != "ok" || v["job"] != "Daily" {
		t.Fatalf("fresh: %v", v)
	}
	days := snap.items["pc-a"].Days
	nbad, nok := 0, 0
	for _, d := range days {
		if d == "bad" {
			nbad++
		}
		if d == "ok" {
			nok++
		}
	}
	if nbad != 1 || nok < 1 {
		t.Fatalf("7-day dots want one failed day and some ok days: %v", days)
	}
	if v := s.veeamView(snap, "old", now0); v["level"] != "bad" { // 50 h > 36 h
		t.Fatalf("old: %v", v)
	}
	if v := s.veeamView(snap, "nojob", now0); v["none"] != true {
		t.Fatalf("no job: %v", v)
	}
	fail = true
	s.pollVeeam()
	if v := s.veeamView(s.veeamSnap(), "pc-a", now0); v["level"] != "bad" {
		t.Fatalf("failed run: %v", v)
	}
	down = true // PowerShell fails: the Veeam machine itself alerts
	s.pollVeeam()
	for _, c := range s.veeamConds("V", "VEEAM-1", now0) {
		if c.Kind == "veeam-api" && c.Firing {
			t.Fatal("one failed read must not alert")
		}
	}
	for i := 2; i <= missesToAlert; i++ {
		s.pollVeeam() // failures in a row up to the limit
	}
	fired := false
	for _, c := range s.veeamConds("V", "VEEAM-1", now0) {
		fired = fired || c.Kind == "veeam-api" && c.Firing
	}
	if !fired {
		t.Fatal("unreachable Veeam must fire veeam-api")
	}
	if r := s.veeamReason(s.veeamSnap()); !strings.Contains(r, "not found") {
		t.Fatalf("reason after failed read: %q", r)
	}
}

// A running job: done VM green at once, working VM has a percent, queued VM waits, and the poll goes fast.
func TestVeeamLive(t *testing.T) {
	n := now()
	out := fmt.Sprintf(`{"jobs":[{"id":"j","name":"D"}],"sessions":[],"points":[{"name":"a","time":%d,"job":"j"},{"name":"b","time":%d,"job":"j"},{"name":"c","time":%d,"job":"j"}],`+
		`"live":[{"name":"a","status":"Success","pct":100,"end":%d},{"name":"b","status":"InProgress","pct":54,"end":0},{"name":"c","status":"Pending","pct":0,"end":0}]}`, n-90000, n-90000, n-90000, n-60)
	items, _, busy, err := veeamPoll(out)
	if err != nil || !busy {
		t.Fatal(err, busy)
	}
	if a := items["a"]; a.Live != "ok" || a.Days[6] != "ok" || a.LiveAt != n-60 {
		t.Fatalf("a: %+v", a)
	}
	if b := items["b"]; b.Live != "run" || b.Pct != 54 {
		t.Fatalf("b: %+v", b)
	}
	if c := items["c"]; c.Live != "wait" {
		t.Fatalf("c: %+v", c)
	}
	if _, _, busy, _ := veeamPoll(`{"jobs":[],"sessions":[],"points":[]}`); busy {
		t.Fatal("no live tasks must not be busy")
	}
}

func TestAliasKey(t *testing.T) {
	m := map[string]int{"lab-web": 1, "lab-a": 1, "a": 1, "box": 1}
	if _, ok := aliasKey(m, "web"); ok {
		t.Error("no prefix set: exact names only")
	}
	t.Setenv("TETHER_VM_NAME_PREFIX", "LAB-")
	for name, want := range map[string]string{"web": "lab-web", "Web.lan": "lab-web", "box": "box", "lab-a": "lab-a", "a": "a", "lab-box": "box", "nope": ""} {
		if got, _ := aliasKey(m, name); got != want {
			t.Errorf("%s: got %q want %q", name, got, want)
		}
	}
	if _, ok := aliasKey(map[string]int{"lab-x": 1, "x": 1}, "lab-y"); ok {
		t.Error("no match must stay no match")
	}
}
