package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hast3/tether/internal/proto"
)

type fakeFleet struct {
	clock    time.Time
	online   map[string]bool
	users    map[string]*int // what each agent reports
	reboot   map[string]bool
	failInst map[string]bool
	blocked  map[string]bool
	calls    []string
	rows     map[string][]string // machine -> results
	order    []string            // machines in the order they were installed
}

func n(i int) *int { return &i }

func (f *fakeFleet) engine() *updEngine {
	p := func(id string) *proto.Patches { return &proto.Patches{Manager: "apt", Reboot: f.reboot[id], Users: f.users[id]} }
	return &updEngine{
		WarnWait: restartWait,
		Now:      func() time.Time { return f.clock },
		Sleep:    func(d time.Duration) { f.clock = f.clock.Add(d); f.calls = append(f.calls, "sleep "+d.String()) },
		Online:   func(id string) bool { return f.online[id] },
		Blocked:  func(id string) bool { return f.blocked[id] },
		Patches:  p, Recheck: p,
		Install: func(id string) (bool, string) {
			f.calls = append(f.calls, "install "+id)
			f.order = append(f.order, id)
			return !f.failInst[id], "ok"
		},
		Warn:    func(id string) { f.calls = append(f.calls, "warn "+id) },
		Restart: func(id string) error { f.calls = append(f.calls, "restart "+id); return nil },
		Log:     func(r updRow) { f.rows[r.Machine] = append(f.rows[r.Machine], r.Result) },
	}
}

func newFleet(ids ...string) *fakeFleet {
	f := &fakeFleet{clock: time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC), online: map[string]bool{}, users: map[string]*int{}, reboot: map[string]bool{}, failInst: map[string]bool{}, blocked: map[string]bool{}, rows: map[string][]string{}}
	for _, id := range ids {
		f.online[id], f.users[id], f.reboot[id] = true, n(0), true
	}
	return f
}

func (f *fakeFleet) did(call string) bool {
	for _, c := range f.calls {
		if c == call {
			return true
		}
	}
	return false
}

var win = updWindow{Length: 120, Install: true, Restart: true}

func TestRestartWarnsThenSkipsWhenUserStays(t *testing.T) {
	f := newFleet("a")
	f.users["a"] = n(1)
	f.engine().run(win, []updTarget{{"a", "alpha"}})
	if !f.did("warn a") || f.did("restart a") || !f.did("sleep 15m0s") {
		t.Fatalf("must warn, wait 15 minutes, then not restart: %v", f.calls)
	}
	if last := f.rows["a"][len(f.rows["a"])-1]; !strings.Contains(last, "skipped: user logged in") {
		t.Fatalf("skip must be recorded: %v", f.rows["a"])
	}
}

func TestRestartAnywayOnlyWhenSwitchedOn(t *testing.T) {
	f := newFleet("a")
	f.users["a"] = n(1)
	w := win
	w.Anyway = true
	f.engine().run(w, []updTarget{{"a", "alpha"}})
	if !f.did("warn a") || !f.did("restart a") {
		t.Fatalf("with the switch on it warns then restarts: %v", f.calls)
	}
}

func TestRestartNeverWhenUnknownOrNotNeededOrInstallFailed(t *testing.T) {
	f := newFleet("unknown", "norestart", "bad")
	f.users["unknown"] = nil // old agent: cannot say who is logged in
	f.reboot["norestart"] = false
	f.failInst["bad"] = true
	w := win
	w.Anyway = true // even the strongest setting must not restart these
	f.engine().run(w, []updTarget{{"unknown", "u"}, {"norestart", "n"}, {"bad", "b"}})
	if f.did("restart unknown") || f.did("restart norestart") || f.did("restart bad") || f.did("warn unknown") {
		t.Fatalf("no restart expected: %v", f.calls)
	}
}

func TestIdleMachineRestartsWithoutWarning(t *testing.T) {
	f := newFleet("a")
	f.engine().run(win, []updTarget{{"a", "alpha"}})
	if !f.did("restart a") || f.did("warn a") {
		t.Fatalf("%v", f.calls)
	}
}

func TestBlockedMachinesNeverTouched(t *testing.T) {
	f := newFleet("ha", "ok")
	f.blocked["ha"] = true
	f.engine().run(win, []updTarget{{"ha", "Home Assistant"}, {"ok", "pc"}})
	if f.did("install ha") || f.did("restart ha") || len(f.rows["ha"]) != 0 {
		t.Fatalf("blocked machine was touched: %v %v", f.calls, f.rows)
	}
}

func TestOfflineRetriedOnceAtHalfwayThenMissed(t *testing.T) {
	f := newFleet("a", "b")
	f.online["a"] = false
	f.engine().run(win, []updTarget{{"a", "alpha"}, {"b", "bravo"}})
	if !f.did("sleep 1h0m0s") || f.did("install a") {
		t.Fatalf("offline machine retried at halfway (60 min), still offline: %v", f.calls)
	}
	if r := f.rows["a"]; len(r) != 1 || r[0] != "offline, missed" {
		t.Fatalf("%v", r)
	}
	// it comes back before halfway: installed on the retry, inside the window
	f = newFleet("a")
	f.online["a"] = false
	e := f.engine()
	sleep := e.Sleep
	e.Sleep = func(d time.Duration) { f.online["a"] = true; sleep(d) }
	e.run(win, []updTarget{{"a", "alpha"}})
	if !f.did("install a") {
		t.Fatalf("retry must install: %v", f.calls)
	}
}

func TestOneAtATimeAndNothingStartsAfterEnd(t *testing.T) {
	f := newFleet("a", "b", "c")
	e := f.engine()
	inst := e.Install
	e.Install = func(id string) (bool, string) { f.clock = f.clock.Add(90 * time.Minute); return inst(id) } // each takes 90 min
	e.run(updWindow{Length: 120, Install: true}, []updTarget{{"a", "alpha"}, {"b", "bravo"}, {"c", "charlie"}})
	if strings.Join(f.order, ",") != "a,b" || f.did("install c") {
		t.Fatalf("one at a time, in order; c would start at 180 min, after the 120 min end: %v", f.order)
	}
}

func TestUpdateWindowSaveRules(t *testing.T) {
	s := testServer(t)
	for id, nm := range map[string]string{"m1": "pc-1", "m2": "pc-2", "ha": "Home Assistant"} {
		s.db.Exec(`INSERT INTO machines(id,name,os,key_hash,created,last_seen) VALUES(?,?,'linux','k',1,?)`, id, nm, now())
	}
	if ws := s.loadUpdWindows(""); len(ws) != 0 {
		t.Fatal("nothing may exist until saved")
	}
	if s.updBlocked("m1") || !s.updBlocked("ha") {
		t.Fatal("Home Assistant must be blocked, ordinary machine not")
	}
	// blocked machines are refused at save time, and the two windows share no machine
	save := func(id string, ms ...string) int {
		rec := httpPost(s.handleSaveUpdWindow, `{"id":"`+id+`","machines":["`+strings.Join(ms, `","`)+`"],"weekday":0,"at":"03:00","length":120,"install":true,"enabled":true}`)
		return rec
	}
	if save("w1", "ha") != 400 {
		t.Fatal("a blocked machine must be refused")
	}
	if save("w1", "m1", "m2") != 200 || save("w2", "m2") != 200 {
		t.Fatal("save failed")
	}
	w := s.loadUpdWindows(`WHERE id='w1'`)
	if len(w) != 1 || len(w[0].Machines) != 1 || w[0].Machines[0] != "m1" || w[0].NextRun == 0 {
		t.Fatalf("m2 must have moved to w2: %+v", w)
	}
}

func httpPost(h http.HandlerFunc, body string) int {
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest("POST", "/", strings.NewReader(body)))
	return rec.Code
}
