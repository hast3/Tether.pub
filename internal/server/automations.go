package server

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Automations: a saved script run on a schedule (daily or weekly at a time, or every N hours) on chosen machines.
// Each run goes through runScriptOn, so the same hard block (TETHER_ALWAYS_BLOCK), never-run list,
// rate limit and audit log apply as for a manual run. A refused or failed run raises an alert (Alerts page + Telegram).
// Times are the server's local time. Nothing is seeded.

const schemaAuto = `
CREATE TABLE IF NOT EXISTS automations(
  id TEXT PRIMARY KEY, name TEXT UNIQUE NOT NULL, script TEXT NOT NULL, param TEXT NOT NULL DEFAULT '', machines TEXT NOT NULL,
  kind TEXT NOT NULL, minute INTEGER NOT NULL DEFAULT 0, weekday INTEGER NOT NULL DEFAULT 0, hours INTEGER NOT NULL DEFAULT 0,
  enabled INTEGER NOT NULL DEFAULT 0, next_run INTEGER NOT NULL DEFAULT 0, last_run INTEGER NOT NULL DEFAULT 0,
  last_state TEXT NOT NULL DEFAULT '', last_detail TEXT NOT NULL DEFAULT '', created INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS automation_runs(cmd TEXT PRIMARY KEY, auto TEXT NOT NULL, machine TEXT NOT NULL, done INTEGER NOT NULL DEFAULT 0);
`

type automation struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Script    string   `json:"script"`
	Param     string   `json:"param"`
	Machines  []string `json:"machines"`
	Kind      string   `json:"kind"`    // daily, weekly or hours
	At        string   `json:"at"`      // HH:MM for daily and weekly
	Weekday   int      `json:"weekday"` // 0 = Sunday, for weekly
	Hours     int      `json:"hours"`   // for hours
	Enabled   bool     `json:"enabled"`
	Confirm   bool     `json:"confirm"` // needed to save a risky script
	NextRun   int64    `json:"nextRun"`
	LastRun   int64    `json:"lastRun"`
	LastState string   `json:"lastState"`
	LastInfo  string   `json:"lastDetail"`
}

// nextRun is the first run time after from for the schedule (0 when it is not valid).
func nextRun(kind string, minute, weekday, hours int, from time.Time) int64 {
	switch kind {
	case "hours":
		if hours < 1 || hours > 168 {
			return 0
		}
		return from.Add(time.Duration(hours) * time.Hour).Unix()
	case "daily", "weekly":
		t := time.Date(from.Year(), from.Month(), from.Day(), minute/60, minute%60, 0, 0, from.Location())
		for i := 0; i < 8; i++ {
			if t.After(from) && (kind == "daily" || int(t.Weekday()) == weekday) {
				return t.Unix()
			}
			t = t.AddDate(0, 0, 1)
		}
	}
	return 0
}

const autoCols = `id,name,script,param,machines,kind,minute,weekday,hours,enabled,next_run,last_run,last_state,last_detail`

func (s *Server) loadAutomations(where string, args ...any) []automation {
	out := []automation{}
	rows, _ := s.db.Query(`SELECT `+autoCols+` FROM automations `+where+` ORDER BY name`, args...)
	for rows != nil && rows.Next() {
		var a automation
		var ms string
		var min, en int
		rows.Scan(&a.ID, &a.Name, &a.Script, &a.Param, &ms, &a.Kind, &min, &a.Weekday, &a.Hours, &en, &a.NextRun, &a.LastRun, &a.LastState, &a.LastInfo)
		a.Machines, a.Enabled, a.At = strings.Split(ms, ","), en == 1, fmt.Sprintf("%02d:%02d", min/60, min%60)
		out = append(out, a)
	}
	if rows != nil {
		rows.Close()
	}
	return out
}

func (s *Server) handleAutomations(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.loadAutomations(""))
}

func (s *Server) handleSaveAutomation(w http.ResponseWriter, r *http.Request) {
	var in automation
	if !readJSON(r, &in) {
		http.Error(w, "bad request", 400)
		return
	}
	in.Name, in.Param = strings.TrimSpace(in.Name), strings.TrimSpace(in.Param)
	var h, m int
	fmt.Sscanf(in.At, "%d:%d", &h, &m)
	minute := h*60 + m
	sc := s.loadScripts(`WHERE id=?`, in.Script)
	bad := ""
	switch {
	case in.Name == "" || len(in.Name) > 60:
		bad = "need a name (max 60 characters)"
	case len(sc) == 0:
		bad = "no such script"
	case len(in.Machines) == 0 || len(in.Machines) > 100:
		bad = "pick 1 to 100 machines"
	case sc[0].Param != "" && !paramOK.MatchString(in.Param):
		bad = sc[0].Param + " must be 1 to 64 letters, digits or . _ @ : -"
	case in.Kind != "hours" && (h < 0 || h > 23 || m < 0 || m > 59):
		bad = "time must be HH:MM"
	case in.Kind == "weekly" && (in.Weekday < 0 || in.Weekday > 6):
		bad = "pick a weekday"
	case in.Kind != "daily" && in.Kind != "weekly" && in.Kind != "hours":
		bad = "schedule must be daily, weekly or hours"
	case in.Kind == "hours" && (in.Hours < 1 || in.Hours > 168):
		bad = "hours must be 1 to 168"
	case sc[0].Risky && !in.Confirm:
		bad = "this script is risky: it can only be scheduled with an explicit confirm"
	}
	for _, mid := range in.Machines {
		var n int
		if strings.HasPrefix(mid, groupPrefix) {
			if bad == "" && !s.groupExists(strings.TrimPrefix(mid, groupPrefix)) {
				bad = "no such group"
			}
			continue
		}
		if bad == "" && (s.db.QueryRow(`SELECT COUNT(*) FROM machines WHERE id=? AND revoked=0`, mid).Scan(&n) != nil || n == 0) {
			bad = "no such machine"
		}
	}
	if bad != "" {
		http.Error(w, bad, 400)
		return
	}
	id, next := in.ID, int64(0)
	if id == "" {
		id = randToken(6)
	}
	if in.Enabled {
		next = nextRun(in.Kind, minute, in.Weekday, in.Hours, time.Now())
	}
	_, err := s.db.Exec(`INSERT INTO automations(id,name,script,param,machines,kind,minute,weekday,hours,enabled,next_run,created) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name,script=excluded.script,param=excluded.param,machines=excluded.machines,kind=excluded.kind,minute=excluded.minute,weekday=excluded.weekday,hours=excluded.hours,enabled=excluded.enabled,next_run=excluded.next_run`,
		id, in.Name, in.Script, in.Param, strings.Join(in.Machines, ","), in.Kind, minute, in.Weekday, in.Hours, b2i(in.Enabled), next, now())
	if err != nil {
		http.Error(w, "that name is already used by another automation", 400)
		return
	}
	s.audit(user(r), "automation.save", fmt.Sprintf("%s (%s) script=%s on %d machine(s) %s enabled=%v", in.Name, id, sc[0].Name, len(in.Machines), in.Kind, in.Enabled), clientIP(r))
	writeJSON(w, 200, map[string]string{"id": id})
}

func (s *Server) handleToggleAutomation(w http.ResponseWriter, r *http.Request) {
	var in struct{ Enabled bool }
	as := s.loadAutomations(`WHERE id=?`, r.PathValue("id"))
	if !readJSON(r, &in) || len(as) == 0 {
		http.Error(w, "not found", 404)
		return
	}
	a, next := as[0], int64(0)
	if in.Enabled {
		var h, m int
		fmt.Sscanf(a.At, "%d:%d", &h, &m)
		next = nextRun(a.Kind, h*60+m, a.Weekday, a.Hours, time.Now())
	}
	s.db.Exec(`UPDATE automations SET enabled=?,next_run=? WHERE id=?`, b2i(in.Enabled), next, a.ID)
	s.audit(user(r), "automation.toggle", fmt.Sprintf("%s enabled=%v", a.Name, in.Enabled), clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleDeleteAutomation(w http.ResponseWriter, r *http.Request) {
	as := s.loadAutomations(`WHERE id=?`, r.PathValue("id"))
	if len(as) == 0 {
		http.Error(w, "not found", 404)
		return
	}
	s.db.Exec(`DELETE FROM automations WHERE id=?`, as[0].ID)
	s.db.Exec(`DELETE FROM alert_state WHERE kind LIKE ?`, "auto:"+as[0].ID+"%")
	s.audit(user(r), "automation.delete", as[0].Name, clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleRunAutomation(w http.ResponseWriter, r *http.Request) {
	as := s.loadAutomations(`WHERE id=?`, r.PathValue("id"))
	if len(as) == 0 {
		http.Error(w, "not found", 404)
		return
	}
	s.runAutomation(as[0], user(r), clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// runAutomation starts one run on every chosen machine. A machine that refuses (never-run list, offline,
// rate limit) raises the alert at once; the rest are checked when their command finishes (checkAutomationRuns).
func (s *Server) runAutomation(a automation, actor, ip string) {
	sc := s.loadScripts(`WHERE id=?`, a.Script)
	t := now()
	if len(sc) == 0 {
		s.autoAlert("global", a, "script was deleted", true, t)
		s.db.Exec(`UPDATE automations SET last_run=?,last_state='failed',last_detail='script was deleted' WHERE id=?`, t, a.ID)
		return
	}
	var fails []string
	targets := s.expandTargets(a.Machines) // groups resolve to their members now
	if len(targets) == 0 {
		fails = append(fails, "no machines (the group is empty or gone)")
		s.autoAlert("global", a, fails[0], true, t)
	}
	for _, mid := range targets {
		name, id, msg := s.runScriptOn(actor, ip, sc[0], mid, a.Param)
		if msg != "" {
			fails = append(fails, name+": "+msg)
			s.autoAlert(mid, a, msg, true, t)
			continue
		}
		s.db.Exec(`INSERT INTO automation_runs(cmd,auto,machine) VALUES(?,?,?)`, id, a.ID, mid)
	}
	state := "started"
	if len(fails) > 0 {
		state = "failed"
	}
	s.db.Exec(`UPDATE automations SET last_run=?,last_state=?,last_detail=? WHERE id=?`, t, state, short(strings.Join(fails, "; "), 300), a.ID)
	s.audit(actor, "automation.run", fmt.Sprintf("%s: %d machine(s), %d refused", a.Name, len(targets), len(fails)), ip)
}

func (s *Server) autoAlert(machine string, a automation, detail string, firing bool, t int64) {
	s.raise(machine, a.Name, cond{Kind: "auto:" + a.ID, Label: "scheduled run failed", Detail: detail, Firing: firing, Known: true}, t)
}

// runDueAutomations starts every enabled automation whose time has come, then moves its next time forward.
func (s *Server) runDueAutomations() {
	t := time.Now()
	for _, a := range s.loadAutomations(`WHERE enabled=1 AND next_run>0 AND next_run<=? AND id NOT IN (SELECT legacy_id FROM flows WHERE legacy_id!='')`, t.Unix()) {
		var h, m int
		fmt.Sscanf(a.At, "%d:%d", &h, &m)
		s.db.Exec(`UPDATE automations SET next_run=? WHERE id=?`, nextRun(a.Kind, h*60+m, a.Weekday, a.Hours, t), a.ID)
		s.runAutomation(a, "automation:"+a.Name, "")
	}
	s.checkAutomationRuns()
}

// checkAutomationRuns files the result of finished scheduled commands: a failure raises the alert, a success clears it.
func (s *Server) checkAutomationRuns() {
	type run struct{ cmd, auto, machine string }
	var rs []run
	rows, _ := s.db.Query(`SELECT cmd,auto,machine FROM automation_runs WHERE done=0`)
	for rows != nil && rows.Next() {
		var r run
		rows.Scan(&r.cmd, &r.auto, &r.machine)
		rs = append(rs, r)
	}
	if rows != nil {
		rows.Close()
	}
	for _, r := range rs {
		var state, detail, so, se string
		var exit, timeout int
		var created int64
		if s.db.QueryRow(`SELECT state,exit,detail,stdout,stderr,timeout,created FROM commands WHERE id=?`, r.cmd).Scan(&state, &exit, &detail, &so, &se, &timeout, &created) != nil {
			s.db.Exec(`UPDATE automation_runs SET done=1 WHERE cmd=?`, r.cmd)
			continue
		}
		if state == "running" {
			if now()-created <= int64(timeout)+30 {
				continue
			}
			state, exit, detail = "failed", -1, "no answer from the machine"
		}
		s.db.Exec(`UPDATE automation_runs SET done=1 WHERE cmd=?`, r.cmd)
		as := s.loadAutomations(`WHERE id=?`, r.auto)
		if len(as) == 0 {
			continue
		}
		ok := state == "done" && exit == 0
		msg := fmt.Sprintf("exit %d %s %s", exit, detail, short(se+" "+so, 100))
		s.autoAlert(r.machine, as[0], strings.TrimSpace(msg), !ok, now())
		st := "ok"
		if !ok {
			st = "failed"
			s.db.Exec(`UPDATE automations SET last_state=?,last_detail=? WHERE id=?`, st, short(msg, 300), r.auto)
		} else {
			s.db.Exec(`UPDATE automations SET last_state=?,last_detail='' WHERE id=? AND last_state!='failed'`, st, r.auto)
		}
	}
}
