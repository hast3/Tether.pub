package server

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/hast3/tether/internal/proto"
)

// Update windows: a day, a start time and a length, plus a list of machines or groups. At the start the server installs
// security updates (the same command as the manual button) and, if asked, restarts, one machine at a time.
// Nothing exists until an admin saves a window. Times are the server's local time. Restart safety rules are in
// docs/update-schedule-spec.md; updEngine below is the only place that decides about restarts.

const schemaUpdWin = `
CREATE TABLE IF NOT EXISTS update_windows(id TEXT PRIMARY KEY, machines TEXT NOT NULL, weekday INTEGER NOT NULL DEFAULT 0, minute INTEGER NOT NULL DEFAULT 180,
  length INTEGER NOT NULL DEFAULT 120, install INTEGER NOT NULL DEFAULT 1, restart INTEGER NOT NULL DEFAULT 0, anyway INTEGER NOT NULL DEFAULT 0,
  once INTEGER NOT NULL DEFAULT 0, enabled INTEGER NOT NULL DEFAULT 0, next_run INTEGER NOT NULL DEFAULT 0, created INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS update_runs(id TEXT PRIMARY KEY, label TEXT NOT NULL, started INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS update_log(run TEXT NOT NULL, machine TEXT NOT NULL, name TEXT NOT NULL, kind TEXT NOT NULL, result TEXT NOT NULL, ok INTEGER NOT NULL, at INTEGER NOT NULL);
`

const (
	restartWait = 15 * time.Minute // how long a logged-in user is warned before the restart is decided
	onceMinute  = 120              // "restart tonight" runs at 02:00 server time
)

var updRunMu sync.Mutex // two windows never run at the same time

type updWindow struct {
	ID       string   `json:"id"`
	Machines []string `json:"machines"`
	Members  []string `json:"members"` // machines and groups resolved to machine ids (read only)
	Weekday  int      `json:"weekday"`
	At       string   `json:"at"`
	Length   int      `json:"length"` // minutes
	Install  bool     `json:"install"`
	Restart  bool     `json:"restart"`
	Anyway   bool     `json:"anyway"` // restart even if someone is still logged in after the warning
	Once     bool     `json:"once"`
	Enabled  bool     `json:"enabled"`
	NextRun  int64    `json:"nextRun"`
	minute   int
}

type updTarget struct{ ID, Name string }

type updRow struct {
	Machine, Name, Kind, Result string
	OK                          bool
}

// updEngine decides what happens to each machine. The real server fills the funcs with commands to agents; tests fill them with fakes.
type updEngine struct {
	Now      func() time.Time
	Sleep    func(time.Duration)
	Online   func(id string) bool
	Patches  func(id string) *proto.Patches // last stored report
	Recheck  func(id string) *proto.Patches // ask for a fresh report and wait for it; nil if none came
	Install  func(id string) (bool, string) // security updates; true when installed or nothing to install
	Warn     func(id string)
	Restart  func(id string) error
	Log      func(updRow)
	Blocked  func(id string) bool // never-run list or ignored machine
	WarnWait time.Duration
}

func (e *updEngine) run(w updWindow, targets []updTarget) {
	start := e.Now()
	end, half := start.Add(time.Duration(w.Length)*time.Minute), start.Add(time.Duration(w.Length)*time.Minute/2)
	var again []updTarget
	for _, t := range targets {
		if e.Blocked(t.ID) { // blocked machines are never touched, and never reported as a failure
			continue
		}
		if !e.one(w, t, end) {
			again = append(again, t)
		}
	}
	if len(again) > 0 { // offline machines get one more try at the halfway point, never after the window
		if d := half.Sub(e.Now()); d > 0 {
			e.Sleep(d)
		}
		for _, t := range again {
			if !e.one(w, t, end) {
				e.Log(updRow{t.ID, t.Name, "install", "offline, missed", false})
			}
		}
	}
}

// one handles one machine; false means it was offline.
func (e *updEngine) one(w updWindow, t updTarget, end time.Time) bool {
	row := func(kind, result string, ok bool) { e.Log(updRow{t.ID, t.Name, kind, result, ok}) }
	if !e.Online(t.ID) {
		return false
	}
	if !e.Now().Before(end) { // nothing new starts after the end time
		row("install", "not started: the window was over", false)
		return true
	}
	p := e.Patches(t.ID)
	if w.Install {
		ok, detail := e.Install(t.ID)
		if !ok {
			row("install", "install failed: "+detail, false)
			return true // an install that failed never leads to a restart
		}
		row("install", "installed ("+detail+")", true)
		p = e.Recheck(t.ID)
	} else if w.Restart {
		p = e.Recheck(t.ID)
	}
	if !w.Restart {
		return true
	}
	if p == nil || p.Err != "" {
		row("restart", "restart skipped: could not check if a restart is needed", false)
		return true
	}
	if !p.Reboot {
		row("restart", "no restart needed", true)
		return true
	}
	if p.Users == nil { // an agent that cannot say who is logged in is treated as someone being there
		row("restart", "restart needed, skipped: this agent cannot tell if someone is logged in (update the agent)", false)
		return true
	}
	if *p.Users > 0 {
		e.Warn(t.ID)
		e.Sleep(e.WarnWait)
		p = e.Recheck(t.ID)
		if p == nil || p.Users == nil {
			row("restart", "restart needed, skipped: could not re-check who is logged in", false)
			return true
		}
		if *p.Users > 0 && !w.Anyway {
			row("restart", "restart needed, skipped: user logged in", false)
			return true
		}
	}
	if err := e.Restart(t.ID); err != nil {
		row("restart", "restart failed: "+err.Error(), false)
		return true
	}
	row("restart", "restarted", true)
	return true
}

// ---- the real thing ----

func (s *Server) updBlocked(id string) bool {
	var name string
	if s.db.QueryRow(`SELECT name FROM machines WHERE id=? AND revoked=0`, id).Scan(&name) != nil {
		return true
	}
	return s.neverRun(name) || strings.Contains(","+strings.ReplaceAll(s.setting("patch_ignore"), " ", "")+",", ","+id+",")
}

func (s *Server) waitCommand(cid string, secs int) (ok bool, detail string) {
	for i := 0; i < secs/5+1; i++ {
		time.Sleep(5 * time.Second)
		var state, d string
		var exit int
		if s.db.QueryRow(`SELECT state,exit,detail FROM commands WHERE id=?`, cid).Scan(&state, &exit, &d) == nil && state != "running" {
			return state == "done" && exit == 0, fmt.Sprintf("exit %d %s", exit, d)
		}
	}
	return false, "no answer from the machine"
}

func (s *Server) realEngine(label string, log func(updRow)) *updEngine {
	actor := "window:" + label
	isLinux := func(id string) bool {
		var os string
		s.db.QueryRow(`SELECT os FROM machines WHERE id=?`, id).Scan(&os)
		return !strings.Contains(strings.ToLower(os), "windows")
	}
	run := func(id, cmd, kind string, secs int) (bool, string) {
		cid, code, msg := s.dispatch(actor, "", id, cmd, "", secs, kind)
		if code != 200 {
			return false, msg
		}
		return s.waitCommand(cid, secs+30)
	}
	return &updEngine{
		Now: time.Now, Sleep: time.Sleep, Log: log, Blocked: s.updBlocked, WarnWait: restartWait,
		Online: func(id string) bool {
			s.mu.Lock()
			defer s.mu.Unlock()
			l := s.liveState[id]
			return l != nil && l.send != nil
		},
		Patches: func(id string) *proto.Patches { p, _ := s.loadPatches(id); return p },
		Recheck: func(id string) *proto.Patches {
			_, since := s.loadPatches(id)
			if !s.sendPatchCheck(id) {
				return nil
			}
			for i := 0; i < 60; i++ { // up to 5 minutes
				time.Sleep(5 * time.Second)
				if p, upd := s.loadPatches(id); p != nil && upd > since {
					return p
				}
			}
			return nil
		},
		Install: func(id string) (bool, string) {
			p, _ := s.loadPatches(id)
			if p == nil || p.Manager == "" || p.Err != "" {
				return false, "no update information for this machine yet"
			}
			cmd, _ := installCommand(p, "security")
			if cmd == "" {
				return true, "nothing to install" // no security updates listed, or the package manager cannot say
			}
			return run(id, cmd, "patch install (security)", 600)
		},
		Warn: func(id string) {
			msg := "Restarting in 15 minutes for updates. Save your work."
			cmd := `wall "` + msg + `"`
			if !isLinux(id) {
				cmd = `msg * /TIME:900 "` + msg + `"`
			}
			run(id, cmd, "patch warn", 60)
		},
		Restart: func(id string) error {
			cmd := "shutdown -r +1"
			if !isLinux(id) {
				cmd = "shutdown /r /t 60"
			}
			if ok, d := run(id, cmd, "patch restart", 60); !ok {
				return fmt.Errorf("%s", d)
			}
			return nil
		},
	}
}

// runUpdateWindow runs one window now: result rows go in the log as they happen, a problem raises the normal alert.
func (s *Server) runUpdateWindow(w updWindow) {
	updRunMu.Lock()
	defer updRunMu.Unlock()
	run, t := randToken(6), now()
	label := time.Unix(t, 0).Format("Mon 15:04")
	s.db.Exec(`INSERT INTO update_runs(id,label,started) VALUES(?,?,?)`, run, label, t)
	var rows []updRow
	e := s.realEngine(label, func(r updRow) {
		rows = append(rows, r)
		s.db.Exec(`INSERT INTO update_log(run,machine,name,kind,result,ok,at) VALUES(?,?,?,?,?,?,?)`, run, r.Machine, r.Name, r.Kind, r.Result, b2i(r.OK), now())
		s.audit("window:"+label, "update.window", r.Name+": "+r.Result, "")
	})
	var targets []updTarget
	for _, id := range s.expandTargets(w.Machines) {
		var name string
		if s.db.QueryRow(`SELECT name FROM machines WHERE id=? AND revoked=0`, id).Scan(&name) == nil {
			targets = append(targets, updTarget{id, name})
		}
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i].Name < targets[j].Name })
	s.audit("window:"+label, "update.window.start", fmt.Sprintf("%d machine(s) install=%v restart=%v anyway=%v", len(targets), w.Install, w.Restart, w.Anyway), "")
	e.run(w, targets)
	bad := map[string]string{}
	for _, r := range rows {
		if !r.OK {
			bad[r.Machine] = r.Result
		}
	}
	for _, tg := range targets {
		_, isBad := bad[tg.ID]
		s.raise(tg.ID, tg.Name, cond{Kind: "updwin", Label: "scheduled update problem", Detail: bad[tg.ID], Firing: isBad, Known: true}, now())
	}
}

// runDueUpdateWindows starts every enabled window whose time has come (called from the same ticker as automations).
// A window the server slept through (older than its own length) is skipped, never run late.
func (s *Server) runDueUpdateWindows() {
	t := time.Now()
	for _, w := range s.loadUpdWindows(`WHERE enabled=1 AND next_run>0 AND next_run<=?`, t.Unix()) {
		next, en := nextRun("weekly", w.minute, w.Weekday, 0, t), 1
		if w.Once {
			next, en = 0, 0
		}
		s.db.Exec(`UPDATE update_windows SET next_run=?,enabled=? WHERE id=?`, next, en, w.ID)
		if t.Unix()-w.NextRun > int64(w.Length)*60 {
			s.audit("window", "update.window.missed", "the server was not running at the start time", "")
			continue
		}
		go s.runUpdateWindow(w)
	}
}

// ---- storage and API ----

func (s *Server) loadUpdWindows(where string, args ...any) []updWindow {
	out := []updWindow{}
	rows, _ := s.db.Query(`SELECT id,machines,weekday,minute,length,install,restart,anyway,once,enabled,next_run FROM update_windows `+where+` ORDER BY once,minute,weekday`, args...)
	for rows != nil && rows.Next() {
		var w updWindow
		var ms string
		var in, re, an, on, en int
		rows.Scan(&w.ID, &ms, &w.Weekday, &w.minute, &w.Length, &in, &re, &an, &on, &en, &w.NextRun)
		w.Machines, w.Install, w.Restart, w.Anyway, w.Once, w.Enabled = strings.Split(ms, ","), in == 1, re == 1, an == 1, on == 1, en == 1
		w.At = fmt.Sprintf("%02d:%02d", w.minute/60, w.minute%60)
		out = append(out, w)
	}
	if rows != nil {
		rows.Close()
	}
	for i := range out {
		out[i].Members = s.expandTargets(out[i].Machines)
	}
	return out
}

func (s *Server) handleUpdSchedule(w http.ResponseWriter, r *http.Request) {
	type item struct {
		Machine string `json:"machine"`
		Name    string `json:"name"`
		Kind    string `json:"kind"`
		Result  string `json:"result"`
		OK      bool   `json:"ok"`
	}
	last := map[string]any{}
	var run, label string
	var started int64
	if s.db.QueryRow(`SELECT id,label,started FROM update_runs ORDER BY started DESC LIMIT 1`).Scan(&run, &label, &started) == nil {
		items := []item{}
		rows, _ := s.db.Query(`SELECT machine,name,kind,result,ok FROM update_log WHERE run=? ORDER BY at`, run)
		for rows != nil && rows.Next() {
			var it item
			var ok int
			rows.Scan(&it.Machine, &it.Name, &it.Kind, &it.Result, &ok)
			it.OK = ok == 1
			items = append(items, it)
		}
		if rows != nil {
			rows.Close()
		}
		last = map[string]any{"label": label, "started": started, "items": items}
	}
	writeJSON(w, 200, map[string]any{"windows": s.loadUpdWindows(""), "last": last, "restartAt": nextRun("daily", onceMinute, 0, 0, time.Now()), "now": now()})
}

func (s *Server) handleSaveUpdWindow(w http.ResponseWriter, r *http.Request) {
	var in updWindow
	if !readJSON(r, &in) {
		http.Error(w, "bad request", 400)
		return
	}
	var h, m int
	fmt.Sscanf(in.At, "%d:%d", &h, &m)
	bad := ""
	switch {
	case len(in.Machines) == 0 || len(in.Machines) > 200:
		bad = "pick at least one machine or group"
	case h < 0 || h > 23 || m < 0 || m > 59:
		bad = "time must be HH:MM"
	case in.Weekday < 0 || in.Weekday > 6:
		bad = "pick a weekday"
	case in.Length < 30 || in.Length > 480:
		bad = "length must be 30 to 480 minutes"
	case !in.Install && !in.Restart:
		bad = "turn on installing, restarting, or both"
	}
	for _, id := range in.Machines {
		switch {
		case bad != "":
		case strings.HasPrefix(id, groupPrefix):
			if !s.groupExists(strings.TrimPrefix(id, groupPrefix)) {
				bad = "no such group"
			}
		case s.updBlocked(id):
			bad = "a machine you picked is on the patching-blocked list or has updates ignored: take it out"
		}
	}
	if bad != "" {
		http.Error(w, bad, 400)
		return
	}
	id := in.ID
	if id == "" {
		id = randToken(6)
	}
	minute, next := h*60+m, int64(0)
	if in.Enabled {
		next = nextRun("weekly", minute, in.Weekday, 0, time.Now())
	}
	// A machine is in at most one window: picking it here moves it out of the others.
	picked := map[string]bool{}
	for _, mid := range s.expandTargets(in.Machines) {
		picked[mid] = true
	}
	for _, o := range s.loadUpdWindows(`WHERE once=0 AND id!=?`, id) {
		keep := []string{}
		for _, mid := range o.Machines {
			if !picked[mid] {
				keep = append(keep, mid)
			}
		}
		if len(keep) == len(o.Machines) {
			continue
		}
		if len(keep) == 0 {
			s.db.Exec(`DELETE FROM update_windows WHERE id=?`, o.ID)
		} else {
			s.db.Exec(`UPDATE update_windows SET machines=? WHERE id=?`, strings.Join(keep, ","), o.ID)
		}
	}
	s.db.Exec(`INSERT INTO update_windows(id,machines,weekday,minute,length,install,restart,anyway,once,enabled,next_run,created) VALUES(?,?,?,?,?,?,?,?,0,?,?,?)
		ON CONFLICT(id) DO UPDATE SET machines=excluded.machines,weekday=excluded.weekday,minute=excluded.minute,length=excluded.length,install=excluded.install,restart=excluded.restart,anyway=excluded.anyway,enabled=excluded.enabled,next_run=excluded.next_run`,
		id, strings.Join(in.Machines, ","), in.Weekday, minute, in.Length, b2i(in.Install), b2i(in.Restart), b2i(in.Anyway), b2i(in.Enabled), next, now())
	s.audit(user(r), "update.window.save", fmt.Sprintf("%s: %d machine(s) day %d %s install=%v restart=%v anyway=%v enabled=%v", id, len(in.Machines), in.Weekday, in.At, in.Install, in.Restart, in.Anyway, in.Enabled), clientIP(r))
	writeJSON(w, 200, map[string]string{"id": id})
}

func (s *Server) handleDeleteUpdWindow(w http.ResponseWriter, r *http.Request) {
	s.db.Exec(`DELETE FROM update_windows WHERE id=?`, r.PathValue("id"))
	s.audit(user(r), "update.window.delete", r.PathValue("id"), clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// handleUpdOff is "Turn off everything": every window stops, tonight's one-time restarts are dropped.
func (s *Server) handleUpdOff(w http.ResponseWriter, r *http.Request) {
	s.db.Exec(`DELETE FROM update_windows WHERE once=1`)
	s.db.Exec(`UPDATE update_windows SET enabled=0,next_run=0`)
	s.audit(user(r), "update.window.off", "all update windows turned off", clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// handleRestartTonight adds machines to the one-time restart at 02:00 (restart only, with the same warn-and-skip rules).
func (s *Server) handleRestartTonight(w http.ResponseWriter, r *http.Request) {
	var in struct{ Machines []string }
	if !readJSON(r, &in) || len(in.Machines) == 0 || len(in.Machines) > 200 {
		http.Error(w, "bad request", 400)
		return
	}
	for _, id := range in.Machines {
		var n int
		if s.db.QueryRow(`SELECT COUNT(*) FROM machines WHERE id=? AND revoked=0`, id).Scan(&n) != nil || n == 0 {
			http.Error(w, "no such machine", 400)
			return
		}
		if s.updBlocked(id) {
			http.Error(w, "a machine you picked is on the patching-blocked list or has updates ignored", 400)
			return
		}
	}
	next := nextRun("daily", onceMinute, 0, 0, time.Now())
	if o := s.loadUpdWindows(`WHERE once=1`); len(o) > 0 {
		have := map[string]bool{}
		for _, id := range o[0].Machines {
			have[id] = true
		}
		for _, id := range in.Machines {
			if !have[id] {
				o[0].Machines = append(o[0].Machines, id)
			}
		}
		s.db.Exec(`UPDATE update_windows SET machines=?,enabled=1,next_run=? WHERE id=?`, strings.Join(o[0].Machines, ","), next, o[0].ID)
	} else {
		s.db.Exec(`INSERT INTO update_windows(id,machines,minute,length,install,restart,once,enabled,next_run,created) VALUES(?,?,?,120,0,1,1,1,?,?)`, randToken(6), strings.Join(in.Machines, ","), onceMinute, next, now())
	}
	s.audit(user(r), "update.restart.tonight", fmt.Sprintf("%d machine(s) at %s", len(in.Machines), time.Unix(next, 0).Format("Mon 15:04")), clientIP(r))
	writeJSON(w, 200, map[string]int64{"at": next})
}

// handleCancelTonight drops the one-time restarts and skips every window that would start in the next 24 hours (once).
func (s *Server) handleCancelTonight(w http.ResponseWriter, r *http.Request) {
	s.db.Exec(`DELETE FROM update_windows WHERE once=1`)
	t := time.Now()
	for _, o := range s.loadUpdWindows(`WHERE enabled=1 AND next_run>0 AND next_run<=?`, t.Add(24*time.Hour).Unix()) {
		s.db.Exec(`UPDATE update_windows SET next_run=? WHERE id=?`, nextRun("weekly", o.minute, o.Weekday, 0, time.Unix(o.NextRun, 0).Add(time.Minute)), o.ID)
	}
	s.audit(user(r), "update.cancel.tonight", "tonight's window and restarts cancelled", clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}
