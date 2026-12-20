package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/hast3/tether/internal/proto"
	"github.com/hast3/tether/internal/version"
)

// An alert is a rule that is either firing or not. A Telegram message goes out when a rule
// starts firing and once when it recovers, never on every check (so no storms).

type cond struct {
	Kind   string `json:"kind"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
	Firing bool   `json:"firing"`
	Known  bool   `json:"known"` // false = cannot tell now (machine offline), state is left as it was
	Off    bool   `json:"off"`   // switched off for this machine (never fires, never sent)
}

// alertCfg is one machine's own alert choices (setting "alertcfg:<id>"). Zero numbers mean the global limit.
type alertCfg struct {
	RulesOff []string `json:"rulesOff"` // rule kinds switched off: offline, disk, rollback, outofdate
	OffMin   int64    `json:"offMin"`
	DiskPct  int64    `json:"diskPct"`
	OldDays  int64    `json:"oldDays"`
	Laptop   bool     `json:"laptop"` // "often off": offline is normal, never a problem on the Overview
}

func (c alertCfg) off(kind string) bool {
	for _, k := range c.RulesOff {
		if k == kind {
			return true
		}
	}
	return false
}

func (s *Server) alertCfg(id string) (c alertCfg) {
	if v := s.setting("alertcfg:" + id); v != "" {
		json.Unmarshal([]byte(v), &c)
	}
	return
}

// laptops lists machine ids marked "often off", for the machines list.
func (s *Server) laptops() map[string]bool {
	out := map[string]bool{}
	rows, err := s.db.Query(`SELECT k,v FROM settings WHERE k LIKE 'alertcfg:%'`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		var c alertCfg
		rows.Scan(&k, &v)
		if json.Unmarshal([]byte(v), &c) == nil && c.Laptop {
			out[strings.TrimPrefix(k, "alertcfg:")] = true
		}
	}
	return out
}

// gate marks a rule switched off for this machine: it cannot fire, so nothing is sent.
func (c alertCfg) gate(x cond) cond {
	if c.off(x.Kind) {
		x.Off, x.Firing, x.Known, x.Detail = true, false, false, "switched off for this machine"
	}
	return x
}

func fmtAge(sec int64) string {
	switch {
	case sec < 3600:
		return fmt.Sprintf("%d min", sec/60)
	case sec < 2*86400:
		return fmt.Sprintf("%.1f h", float64(sec)/3600)
	}
	return fmt.Sprintf("%d days", sec/86400)
}

// conditions evaluates every rule for one machine at time t.
func (s *Server) conditions(id string, lastSeen, t int64) []cond {
	s.mu.Lock()
	l := s.liveState[id]
	var st proto.Stats
	var hello proto.Hello
	if l != nil {
		st, hello = l.stats, l.hello
	}
	s.mu.Unlock()
	online := l != nil
	var out []cond

	cfg := s.alertCfg(id)
	pick := func(own, global int64) int64 {
		if own > 0 {
			return own
		}
		return global
	}
	offMin := pick(cfg.OffMin, s.settingInt("offline_min"))
	off := cond{Kind: "offline", Label: fmt.Sprintf("Offline for more than %d min", offMin), Known: true}
	switch {
	case online:
		off.Detail = "online now"
	case lastSeen == 0:
		off.Detail = "never connected"
	default:
		off.Detail = "offline for " + fmtAge(t-lastSeen)
		off.Firing = t-lastSeen > offMin*60
	}
	out = append(out, cfg.gate(off))

	pct := pick(cfg.DiskPct, s.settingInt("disk_pct"))
	dk := cond{Kind: "disk", Label: fmt.Sprintf("A disk is %d%% full or more", pct), Known: online, Detail: "machine is offline"}
	if online {
		dk.Detail = "all disks below the limit"
		for _, d := range s.visibleDisks(id, st.Disks) {
			if d.Total > 0 && int64(d.Used*100/d.Total) >= pct {
				dk.Firing, dk.Detail = true, fmt.Sprintf("%s is %d%% full", d.Mount, d.Used*100/d.Total)
				break
			}
		}
	}
	out = append(out, cfg.gate(dk))

	rb := cond{Kind: "rollback", Label: "Agent update rolled back", Known: online, Detail: "machine is offline"}
	if online {
		rb.Detail = "no failed update in the last day"
		if hello.RolledBack != "" {
			rb.Firing, rb.Detail = true, "update to v"+hello.RolledBack+" did not work and was undone; it will retry in about an hour"
		}
	}
	out = append(out, cfg.gate(rb))

	days := pick(cfg.OldDays, s.settingInt("agent_old_days"))
	od := cond{Kind: "outofdate", Label: fmt.Sprintf("Agent out of date for more than %d days", days), Known: online, Detail: "machine is offline"}
	if online && hello.Version != "" {
		if versionBefore(hello.Version, version.V) {
			var since int64
			if s.db.QueryRow(`SELECT since FROM agent_behind WHERE machine=?`, id).Scan(&since) != nil {
				since = t
				s.db.Exec(`INSERT OR IGNORE INTO agent_behind(machine,since) VALUES(?,?)`, id, t)
			}
			od.Firing, od.Detail = t-since > days*86400, fmt.Sprintf("v%s, server has v%s, behind for %s", hello.Version, version.V, fmtAge(t-since))
		} else {
			od.Detail = "v" + hello.Version + ", up to date"
			s.db.Exec(`DELETE FROM agent_behind WHERE machine=?`, id)
		}
	}
	out = append(out, cfg.gate(od))

	if s.backupOmitted(id) {
		return out
	}
	maxH := s.settingInt("backup_max_hours")
	rows, _ := s.db.Query(`SELECT path,newest,files,err,checked FROM backup_watch WHERE machine=? ORDER BY path`, id)
	for rows != nil && rows.Next() {
		var p, e string
		var newest, checked int64
		var files int
		rows.Scan(&p, &newest, &files, &e, &checked)
		b := cond{Kind: "backup:" + p, Label: fmt.Sprintf("Newest file in %s older than %d h", p, maxH), Known: online && checked > 0, Detail: "not checked yet"}
		switch {
		case checked == 0:
		case e != "":
			b.Firing, b.Detail = true, "cannot read the folder: "+short(e, 80)
		case newest == 0:
			b.Firing, b.Detail = true, "no files in the folder"
		default:
			b.Firing, b.Detail = t-newest > maxH*3600, "newest file is "+fmtAge(t-newest)+" old"
		}
		out = append(out, b)
	}
	if rows != nil {
		rows.Close()
	}
	var name string
	s.db.QueryRow(`SELECT name FROM machines WHERE id=?`, id).Scan(&name)
	return append(out, s.veeamConds(id, name, t)...)
}

// checkAlerts runs every rule on every machine that has alerts on, and reports changes.
func (s *Server) checkAlerts() {
	type mrow struct {
		id, name string
		seen     int64
	}
	var ms []mrow
	rows, err := s.db.Query(`SELECT id,name,last_seen FROM machines WHERE revoked=0 AND alerts_off=0`)
	if err != nil {
		return
	}
	for rows.Next() {
		var m mrow
		rows.Scan(&m.id, &m.name, &m.seen)
		ms = append(ms, m)
	}
	rows.Close()
	t := now()
	s.db.Exec(`UPDATE alert_state SET firing=0 WHERE firing=1 AND machine IN (SELECT id FROM machines WHERE alerts_off=1)`) // muted machines are never checked, so nothing may stay firing
	for _, m := range ms {
		for _, c := range s.conditions(m.id, m.seen, t) {
			s.raise(m.id, m.name, c, t)
		}
	}
	s.checkWatches(t)
	s.checkNPM(t)
	for _, c := range s.tokenConditions(t) { // not about one machine: filed under "global"
		s.raise("global", "Tether", c, t)
	}
}

// raise sends one message to the chosen channels when a rule changes state (starts firing, or recovers) and logs it.
func (s *Server) raise(machine, name string, c cond, t int64) {
	if c.Off { // switched off while firing: drop the old state quietly, or it would stay on the Alerts page forever
		s.db.Exec(`UPDATE alert_state SET firing=0 WHERE machine=? AND kind=?`, machine, c.Kind)
	}
	if !c.Known {
		return
	}
	var was, since int64
	known := s.db.QueryRow(`SELECT firing,since FROM alert_state WHERE machine=? AND kind=?`, machine, c.Kind).Scan(&was, &since) == nil
	if (c.Firing && was == 1) || (!c.Firing && (!known || was == 0)) {
		return
	}
	f := int64(0)
	if c.Firing {
		f = 1
	}
	s.db.Exec(`INSERT INTO alert_state(machine,kind,firing,since) VALUES(?,?,?,?) ON CONFLICT(machine,kind) DO UPDATE SET firing=excluded.firing,since=excluded.since,ack=0`, machine, c.Kind, f, t)
	if s.muteHit(machine, c.Kind, c.Firing, t) { // muted: state still tracked, but no message and no log row (flow "alert" triggers read the log)
		return
	}
	msg := fmt.Sprintf("Tether: %s - %s (%s)", name, c.Label, c.Detail)
	if !c.Firing {
		msg = fmt.Sprintf("Tether: %s recovered - %s (%s)", name, c.Label, c.Detail)
	}
	s.db.Exec(`INSERT INTO alert_log(ts,machine,kind,msg,sent) VALUES(?,?,?,?,?)`, t, machine, c.Kind, msg, s.notifyKind(machine, c.Kind, msg))
}

// muteHit: is this alert muted right now? Spent mutes are removed here: a timed one once its time is up, an "until it
// recovers" one at the recovery itself (that recovery message is muted too).
func (s *Server) muteHit(machine, kind string, firing bool, t int64) bool {
	var until int64
	if s.db.QueryRow(`SELECT until FROM alert_mute WHERE machine=? AND kind=?`, machine, kind).Scan(&until) != nil {
		return false
	}
	if (until > 0 && t >= until) || (until == 0 && !firing) {
		s.db.Exec(`DELETE FROM alert_mute WHERE machine=? AND kind=?`, machine, kind)
		return until == 0
	}
	return true
}

// muteSQL is true for a row of alert_state (alias a) that is muted at the time given as the one placeholder.
const muteSQL = `EXISTS(SELECT 1 FROM alert_mute mu WHERE mu.machine=a.machine AND mu.kind=a.kind AND (mu.until=0 OR mu.until>?))`

// handleAlertMute mutes one firing alert for 1 hour, 1 day or until it recovers, or lifts the mute. Muting also stops Telegram and flow triggers.
func (s *Server) handleAlertMute(w http.ResponseWriter, r *http.Request) {
	var in struct{ Machine, Kind, For string } // For: "1h", "1d", "back", or "off" to unmute
	if !readJSON(r, &in) || !inList(in.For, "1h", "1d", "back", "off") {
		http.Error(w, "bad request", 400)
		return
	}
	var n int
	if s.db.QueryRow(`SELECT COUNT(*) FROM alert_state WHERE machine=? AND kind=? AND firing=1`, in.Machine, in.Kind).Scan(&n); n == 0 && in.For != "off" {
		http.Error(w, "that alert is not firing", 404)
		return
	}
	until := map[string]int64{"1h": now() + 3600, "1d": now() + 86400, "back": 0}[in.For]
	if in.For == "off" {
		s.db.Exec(`DELETE FROM alert_mute WHERE machine=? AND kind=?`, in.Machine, in.Kind)
	} else {
		s.db.Exec(`INSERT INTO alert_mute(machine,kind,until) VALUES(?,?,?) ON CONFLICT(machine,kind) DO UPDATE SET until=excluded.until`, in.Machine, in.Kind, until)
	}
	s.audit(user(r), "alert.mute", fmt.Sprintf("%s %s %s", in.Machine, in.Kind, in.For), clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// tokenConditions: a batch install token that is 80% used or more (until it expires or is revoked).
func (s *Server) tokenConditions(t int64) []cond {
	var out []cond
	rows, err := s.db.Query(`SELECT rowid,label,uses,max_uses,expires,revoked FROM enroll_tokens WHERE max_uses>1 AND expires>?`, t-86400)
	if err != nil {
		return nil
	}
	defer rows.Close()
	for rows.Next() {
		var id, uses, max, exp, rev int64
		var label string
		rows.Scan(&id, &label, &uses, &max, &exp, &rev)
		if label == "" {
			label = "unlabelled"
		}
		out = append(out, cond{Kind: fmt.Sprintf("token:%d", id), Label: fmt.Sprintf("Install token \"%s\" nearly used up", label), Known: true,
			Firing: rev == 0 && exp > t && uses*5 >= max*4, Detail: fmt.Sprintf("%d of %d uses taken", uses, max)})
	}
	return out
}

// versionBefore: a < b for "1.2.3" style versions.
func versionBefore(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 3; i++ {
		var p, q int
		if i < len(x) {
			p, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			q, _ = strconv.Atoi(y[i])
		}
		if p != q {
			return p < q
		}
	}
	return false
}

// handleAllAlerts: everything firing now across all machines, and the latest messages, for the Alerts page.
func (s *Server) handleAllAlerts(w http.ResponseWriter, r *http.Request) {
	firing, logs := []map[string]any{}, []map[string]any{}
	rows, _ := s.db.Query(`SELECT a.machine,a.kind,a.ack=a.since,COALESCE(m.name,(SELECT name FROM storages WHERE 'st:'||id=a.machine),(SELECT name FROM networks WHERE 'nw:'||id=a.machine),'Tether'),a.since,COALESCE((SELECT msg FROM alert_log l WHERE l.machine=a.machine AND l.kind=a.kind ORDER BY l.id DESC LIMIT 1),a.kind),
		COALESCE((SELECT CASE WHEN mu.until=0 THEN -1 ELSE mu.until END FROM alert_mute mu WHERE mu.machine=a.machine AND mu.kind=a.kind AND (mu.until=0 OR mu.until>?)),0)
		FROM alert_state a LEFT JOIN machines m ON m.id=a.machine WHERE a.firing=1 AND (a.machine='global' OR a.machine LIKE 'st:%' OR a.machine LIKE 'nw:%' OR m.revoked=0) ORDER BY a.since DESC`, now())
	for rows != nil && rows.Next() {
		var mid, kind, name, msg string
		var since, mute int64
		var dismissed bool
		rows.Scan(&mid, &kind, &dismissed, &name, &since, &msg, &mute)
		firing = append(firing, map[string]any{"machine": mid, "kind": kind, "dismissed": dismissed, "name": name, "since": since, "msg": msg, "mute": mute}) // mute: 0 none, -1 until it recovers, else the unix time it ends
	}
	if rows != nil {
		rows.Close()
	}
	rows, _ = s.db.Query(`SELECT l.ts,l.machine,l.msg,l.sent FROM alert_log l ORDER BY l.id DESC LIMIT 50`)
	for rows != nil && rows.Next() {
		var mid, msg, sent string
		var ts int64
		rows.Scan(&ts, &mid, &msg, &sent)
		logs = append(logs, map[string]any{"ts": ts, "machine": mid, "msg": msg, "sent": sent})
	}
	if rows != nil {
		rows.Close()
	}
	writeJSON(w, 200, map[string]any{"firing": firing, "log": logs})
}

// handleAlertDismiss hides (or brings back) one firing alert. It stays hidden until the rule clears and fires again (new "since").
func (s *Server) handleAlertDismiss(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Machine, Kind string
		Dismiss       bool
	}
	if !readJSON(r, &in) {
		http.Error(w, "bad request", 400)
		return
	}
	q := `UPDATE alert_state SET ack=0 WHERE machine=? AND kind=? AND firing=1`
	if in.Dismiss {
		q = `UPDATE alert_state SET ack=since WHERE machine=? AND kind=? AND firing=1`
	}
	res, _ := s.db.Exec(q, in.Machine, in.Kind)
	if n, _ := res.RowsAffected(); n == 0 {
		http.Error(w, "that alert is not firing", 404)
		return
	}
	s.audit(user(r), "alert.dismiss", fmt.Sprintf("%s %s dismissed=%v", in.Machine, in.Kind, in.Dismiss), clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// handleTestAlert sends one test message to every channel (each channel also has its own Test button).
func (s *Server) handleTestAlert(w http.ResponseWriter, r *http.Request) {
	msg := "Tether test message: alerts are working."
	var res string
	if s.notify != nil {
		res = s.notify(msg)
	} else {
		res = s.sendTo(s.loadChannels(), msg)
	}
	s.audit(user(r), "alert.test", res, clientIP(r))
	writeJSON(w, 200, map[string]string{"result": res})
}

func (s *Server) handleAlerts(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var seen, off int64
	if s.db.QueryRow(`SELECT last_seen,alerts_off FROM machines WHERE id=? AND revoked=0`, id).Scan(&seen, &off) != nil {
		http.Error(w, "no such machine", 404)
		return
	}
	conds := s.conditions(id, seen, now())
	logs := []map[string]any{}
	rows, _ := s.db.Query(`SELECT ts,msg,sent FROM alert_log WHERE machine=? ORDER BY id DESC LIMIT 20`, id)
	for rows != nil && rows.Next() {
		var ts int64
		var msg, sent string
		rows.Scan(&ts, &msg, &sent)
		logs = append(logs, map[string]any{"ts": ts, "msg": msg, "sent": sent})
	}
	if rows != nil {
		rows.Close()
	}
	writeJSON(w, 200, map[string]any{"off": off == 1, "rules": conds, "log": logs, "cfg": s.alertCfg(id),
		"defaults": map[string]int64{"offMin": s.settingInt("offline_min"), "diskPct": s.settingInt("disk_pct"), "oldDays": s.settingInt("agent_old_days")}})
}

// handleAlertCfg saves one machine's rule switches, limits and "often off" choice.
func (s *Server) handleAlertCfg(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var c alertCfg
	var n int
	if !readJSON(r, &c) || s.db.QueryRow(`SELECT count(*) FROM machines WHERE id=? AND revoked=0`, id).Scan(&n) != nil || n == 0 {
		http.Error(w, "bad request", 400)
		return
	}
	ok := map[string]bool{"offline": true, "disk": true, "rollback": true, "outofdate": true}
	keep := []string{}
	for _, k := range c.RulesOff {
		if ok[k] {
			keep = append(keep, k)
		}
	}
	c.RulesOff = keep
	if c.OffMin < 0 || c.OffMin > 525600 || c.DiskPct < 0 || c.DiskPct > 100 || c.OldDays < 0 || c.OldDays > 3650 {
		http.Error(w, "limit out of range", 400)
		return
	}
	if c.Laptop && !c.off("offline") {
		c.RulesOff = append(c.RulesOff, "offline") // "often off" always means the offline rule is off
	}
	b, _ := json.Marshal(c)
	s.db.Exec(`INSERT INTO settings(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, "alertcfg:"+id, string(b))
	s.audit(user(r), "alerts.config", fmt.Sprintf("%s %s", id, b), clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleAlertsToggle(w http.ResponseWriter, r *http.Request) {
	var in struct{ Off bool }
	if !readJSON(r, &in) {
		http.Error(w, "bad request", 400)
		return
	}
	v := 0
	if in.Off {
		v = 1
	}
	res, _ := s.db.Exec(`UPDATE machines SET alerts_off=? WHERE id=? AND revoked=0`, v, r.PathValue("id"))
	if n, _ := res.RowsAffected(); n == 0 {
		http.Error(w, "no such machine", 404)
		return
	}
	s.audit(user(r), "alerts.toggle", fmt.Sprintf("%s muted=%v", r.PathValue("id"), in.Off), clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// ---- backup tracking: Tether does not make backups, it watches how old the newest file in a folder is ----

func (s *Server) watchList(id string) []proto.Watch {
	out := []proto.Watch{}
	rows, _ := s.db.Query(`SELECT path FROM backup_watch WHERE machine=? ORDER BY path`, id)
	for rows != nil && rows.Next() {
		var w proto.Watch
		rows.Scan(&w.Path)
		out = append(out, w)
	}
	if rows != nil {
		rows.Close()
	}
	return out
}

// sendWatch tells a connected agent which folders to check.
func (s *Server) sendWatch(id string) {
	s.mu.Lock()
	l := s.liveState[id]
	s.mu.Unlock()
	if l != nil && l.send != nil {
		l.send(proto.Msg{Type: "watch", Watch: s.watchList(id)})
	}
}

func (s *Server) storeBackups(id string, reps []proto.BackupRep) {
	for _, b := range reps {
		s.db.Exec(`UPDATE backup_watch SET newest=?,files=?,err=?,checked=? WHERE machine=? AND path=?`, b.Newest, b.Files, short(b.Err, 200), now(), id, b.Path)
	}
}

func (s *Server) handleBackups(w http.ResponseWriter, r *http.Request) {
	out := []map[string]any{}
	if s.backupOmitted(r.PathValue("id")) {
		writeJSON(w, 200, map[string]any{"watches": out, "maxHours": s.settingInt("backup_max_hours"), "veeam": nil, "omit": true})
		return
	}
	rows, _ := s.db.Query(`SELECT path,newest,files,err,checked FROM backup_watch WHERE machine=? ORDER BY path`, r.PathValue("id"))
	for rows != nil && rows.Next() {
		var p, e string
		var newest, checked int64
		var files int
		rows.Scan(&p, &newest, &files, &e, &checked)
		out = append(out, map[string]any{"path": p, "newest": newest, "files": files, "err": e, "checked": checked})
	}
	if rows != nil {
		rows.Close()
	}
	var name string
	s.db.QueryRow(`SELECT name FROM machines WHERE id=?`, r.PathValue("id")).Scan(&name)
	writeJSON(w, 200, map[string]any{"watches": out, "maxHours": s.settingInt("backup_max_hours"), "veeam": s.veeamView(s.veeamSnap(), name, now())})
}

func (s *Server) handleBackupSave(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path   string
		Remove bool
	}
	id := r.PathValue("id")
	if !readJSON(r, &in) {
		http.Error(w, "bad request", 400)
		return
	}
	in.Path = strings.TrimSpace(in.Path)
	if in.Path == "" || len(in.Path) > 300 || strings.ContainsAny(in.Path, "\r\n\x00") {
		http.Error(w, "need a folder path (max 300 characters)", 400)
		return
	}
	if in.Remove {
		s.db.Exec(`DELETE FROM backup_watch WHERE machine=? AND path=?`, id, in.Path)
		s.db.Exec(`DELETE FROM alert_state WHERE machine=? AND kind=?`, id, "backup:"+in.Path)
	} else if res, err := s.db.Exec(`INSERT OR IGNORE INTO backup_watch(machine,path) SELECT id,? FROM machines WHERE id=? AND revoked=0`, in.Path, id); err != nil {
		http.Error(w, "error", 500)
		return
	} else if n, _ := res.RowsAffected(); n == 0 {
		var c int
		if s.db.QueryRow(`SELECT COUNT(*) FROM machines WHERE id=? AND revoked=0`, id).Scan(&c); c == 0 {
			http.Error(w, "no such machine", 404)
			return
		}
	}
	s.audit(user(r), "backup.watch", fmt.Sprintf("%s remove=%v %s", id, in.Remove, in.Path), clientIP(r))
	s.sendWatch(id)
	writeJSON(w, 200, map[string]bool{"ok": true})
}
