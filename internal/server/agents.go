package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"crypto/subtle"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/hast3/tether/internal/proto"
	"github.com/hast3/tether/internal/version"
)

// Sentinels, so the "live token" checks (expires>now, uses+1>=max_uses) need no special case and a zero value can never mean "forever".
const (
	neverExpires  = int64(1) << 62
	unlimitedUses = 1 << 30
)

// handleNewEnrollToken: {uses, label, days, never, unlimited, understood}. Default: one use valid 1 h, a batch (2+) valid 24 h.
// days (1-3650) overrides the expiry; never / unlimited need understood=true because anyone holding the token can enrol a machine.
// Only the hash is stored, the raw token is returned once.
func (s *Server) handleNewEnrollToken(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Uses       int    `json:"uses"`
		Label      string `json:"label"`
		Days       int    `json:"days"`
		Never      bool   `json:"never"`
		Unlimited  bool   `json:"unlimited"`
		Understood bool   `json:"understood"`
	}
	readJSON(r, &in)
	if (in.Never || in.Unlimited) && !in.Understood {
		http.Error(w, "tick \"I understand\" first", 400)
		return
	}
	if in.Uses < 1 {
		in.Uses = 1
	}
	if in.Uses > 500 {
		in.Uses = 500
	}
	if in.Unlimited {
		in.Uses = unlimitedUses
	}
	if len(in.Label) > 60 {
		in.Label = in.Label[:60]
	}
	hours := 1
	if in.Uses > 1 {
		hours = 24
	}
	if in.Days > 3650 {
		in.Days = 3650
	}
	if in.Days > 0 {
		hours = in.Days * 24
	}
	exp := time.Now().Add(time.Duration(hours) * time.Hour).Unix()
	if in.Never {
		exp = neverExpires
	}
	tok := randToken(24)
	s.db.Exec(`INSERT INTO enroll_tokens(token_hash,expires,created_by,max_uses,label) VALUES(?,?,?,?,?)`,
		hashToken(tok), exp, user(r), in.Uses, in.Label)
	s.audit(user(r), "enroll-token.create", fmt.Sprintf("%d use(s), expires %d (never=%v), label %q", in.Uses, exp, in.Never, in.Label), clientIP(r))
	writeJSON(w, 200, map[string]any{"token": tok, "uses": in.Uses, "expiresInMinutes": hours * 60, "never": in.Never})
}

// handleEnrollTokens lists tokens that can still be used (never the secret).
func (s *Server) handleEnrollTokens(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query(`SELECT rowid,label,uses,max_uses,expires,created_by FROM enroll_tokens WHERE revoked=0 AND used=0 AND expires>? ORDER BY rowid DESC`, now())
	if err != nil {
		http.Error(w, "error", 500)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, uses, max, exp int64
		var label, by string
		rows.Scan(&id, &label, &uses, &max, &exp, &by)
		out = append(out, map[string]any{"id": id, "label": label, "uses": uses, "maxUses": max, "expires": exp, "never": exp >= neverExpires, "unlimited": max >= unlimitedUses, "createdBy": by})
	}
	writeJSON(w, 200, out)
}

func (s *Server) handleRevokeEnrollToken(w http.ResponseWriter, r *http.Request) {
	res, _ := s.db.Exec(`UPDATE enroll_tokens SET revoked=1 WHERE rowid=? AND revoked=0`, r.PathValue("id"))
	if n, _ := res.RowsAffected(); n == 0 {
		http.Error(w, "not found", 404)
		return
	}
	s.audit(user(r), "enroll-token.revoke", r.PathValue("id"), clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// handleAgentEnroll swaps a one-time token for the agent's own revocable key.
func (s *Server) handleAgentEnroll(w http.ResponseWriter, r *http.Request) {
	var in proto.EnrollRequest
	if !readJSON(r, &in) || in.Token == "" {
		http.Error(w, "bad request", 400)
		return
	}
	ip := clientIP(r)
	if s.locked("enroll:" + ip) {
		http.Error(w, "too many attempts", http.StatusTooManyRequests)
		return
	}
	// The UPDATE only matches a live token; the last allowed use marks it used. SET reads the old row, so uses+1 is right.
	th := hashToken(in.Token)
	res, err := s.db.Exec(`UPDATE enroll_tokens SET uses=uses+1, used=(uses+1>=max_uses) WHERE token_hash=? AND used=0 AND revoked=0 AND expires>?`, th, now())
	n := int64(0)
	if err == nil {
		n, _ = res.RowsAffected()
	}
	if n != 1 {
		s.fail("enroll:" + ip)
		s.audit("agent", "enroll.fail", "bad or used token", ip)
		http.Error(w, "invalid token", http.StatusUnauthorized)
		return
	}
	id, key := randToken(8), randToken(32)
	name := in.Hostname
	if name == "" {
		name = id
	}
	s.db.Exec(`INSERT INTO machines(id,name,os,key_hash,created) VALUES(?,?,?,?,?)`, id, name, in.OS, hashToken(key), now())
	var label string
	s.db.QueryRow(`SELECT label FROM enroll_tokens WHERE token_hash=?`, th).Scan(&label)
	s.audit("agent", "enroll.ok", name+" ("+id+") token "+strconv.Quote(label), ip)
	writeJSON(w, 200, proto.EnrollResponse{AgentID: id, Key: key})
}

// handleAgentWS authenticates with "Authorization: Bearer <id>.<key>" and reads hello/stats frames.
func (s *Server) handleAgentWS(w http.ResponseWriter, r *http.Request) {
	id, key, _ := strings.Cut(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), ".")
	var keyHash string
	var revoked int
	err := s.db.QueryRow(`SELECT key_hash,revoked FROM machines WHERE id=?`, id).Scan(&keyHash, &revoked)
	if err != nil || revoked != 0 || hashToken(key) != keyHash {
		http.Error(w, "unauthorized", 401)
		return
	}
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	c.SetReadLimit(1 << 20) // command output frames
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	l := &live{seen: time.Now(), disconn: cancel, send: func(m proto.Msg) error { return wsjson.Write(ctx, c, m) }}
	s.mu.Lock()
	if old := s.liveState[id]; old != nil {
		old.disconn() // a newer connection replaces the old one
	}
	s.liveState[id] = l
	if ip := clientIP(r); sameHost(ip) || addressedTo(r.Host, ip) {
		s.hostID = id
	}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if s.liveState[id] == l {
			delete(s.liveState, id)
		}
		s.mu.Unlock()
		c.CloseNow()
	}()
	for {
		var m proto.Msg
		if err := wsjson.Read(ctx, c, &m); err != nil {
			return
		}
		s.mu.Lock()
		var task *proto.Task
		switch {
		case m.Type == "taskresult" && m.Result != nil && m.Result.ID != "":
			s.finishCommand(id, m.Result)
		case m.Type == "taskresult" && m.Result != nil:
			d := m.Result.Detail
			if len(d) > 300 {
				d = d[len(d)-300:]
			}
			if m.Result.State == "running" { // keep the last failure reason visible while a retry runs
				s.db.Exec(`UPDATE machines SET rd_state=?,rd_time=? WHERE id=?`, m.Result.State, now(), id)
			} else {
				s.db.Exec(`UPDATE machines SET rd_state=?,rd_detail=?,rd_time=? WHERE id=?`, m.Result.State, d, now(), id)
			}
			s.audit("agent", "rustdesk."+m.Result.State, id, "")
		case m.Type == "hello" && m.Hello != nil:
			l.hello = *m.Hello
			if hn := m.Hello.Hostname; hn != "" { // a rename shows without reinstall (no hand-set names exist yet)
				s.db.Exec(`UPDATE machines SET name=? WHERE id=? AND name<>?`, hn, id, hn)
			}
			if kindOK[m.Hello.Kind] { // an older agent sends none: keep what was stored
				s.db.Exec(`UPDATE machines SET kind=? WHERE id=?`, m.Hello.Kind, id)
			}
			if m.Hello.RustDesk != "" { // kept with the machine record so the button works when offline
				s.db.Exec(`UPDATE machines SET rustdesk_id=? WHERE id=?`, m.Hello.RustDesk, id)
			}
			var st, storedID string
			var t, created int64
			s.db.QueryRow(`SELECT rd_state,rd_time,rustdesk_id,created FROM machines WHERE id=?`, id).Scan(&st, &t, &storedID, &created)
			if storedID == "" { // an ID seen before means RustDesk exists even if this agent can't find it now: never reinstall
				task = rustdeskTask(m.Hello, st, t)
			}
			if task == nil {
				task = rdPasswordTask(m.Hello, st, t, now()-created < 86400)
			}
			if task != nil { // mark it before sending so a reconnect cannot queue it twice
				run := "running"
				if task.Kind == "rdpassword" {
					run = "pwrunning"
				}
				s.db.Exec(`UPDATE machines SET rd_state=?,rd_time=? WHERE id=?`, run, now(), id)
			}
		case m.Type == "stats" && m.Stats != nil:
			l.stats = *m.Stats
			if min := now() / 60; min != l.lastSample {
				l.lastSample = min
				s.recordSample(id, l.stats)
			}
		case m.Type == "inventory" && m.Inv != nil:
			s.storeInventory(id, m.Inv)
		case m.Type == "migrated":
			l.hello.Migration = short(m.Note, 200)
			s.audit("agent", "agent.migrate", id+": "+short(m.Note, 200), "")
		case m.Type == "backup":
			s.storeBackups(id, m.Backup)
		case m.Type == "storage" && m.Storage != nil:
			if ch := s.stWait[id]; ch != nil {
				select { // the poll waiting for this host; never blocks the reader
				case ch <- m:
				default:
				}
			}
		case m.Type == "patches" && m.Patches != nil:
			s.storePatches(id, m.Patches)
		}
		l.seen = time.Now()
		s.mu.Unlock()
		s.db.Exec(`UPDATE machines SET last_seen=? WHERE id=?`, now(), id)
		if m.Type == "hello" {
			s.sendWatch(id)
			s.sendMigrate(id)
		}
		if task != nil {
			s.audit("system", "rustdesk.queue", id, "")
			wsjson.Write(ctx, c, proto.Msg{Type: "task", Task: task})
		}
	}
}

// rustdeskTask decides whether to ask this agent to install RustDesk: only when the
// server has the RustDesk settings, the machine is Linux, RustDesk is missing, and no
// install is running or failed within the last hour. It never runs where RustDesk exists,
// so an existing password is never overwritten.
func rustdeskTask(h *proto.Hello, state string, stateTime int64) *proto.Task {
	srv, key := os.Getenv("TETHER_RUSTDESK_SERVER"), os.Getenv("TETHER_RUSTDESK_KEY")
	if srv == "" || key == "" || h.RDInstalled || h.RustDesk != "" {
		return nil
	}
	// Windows is opt-in per machine (TETHER_RUSTDESK_WINDOWS=name1,name2): never queued on its own.
	if h.OS == "windows" && (h.Hostname == "" || !strings.Contains(","+strings.ToLower(os.Getenv("TETHER_RUSTDESK_WINDOWS"))+",", ","+strings.ToLower(h.Hostname)+",")) || h.OS != "linux" && h.OS != "windows" {
		return nil
	}
	if (state == "running" || state == "failed") && now()-stateTime < 3600 {
		return nil
	}
	return &proto.Task{Kind: "rustdesk", Server: srv, Key: key, Password: os.Getenv("TETHER_RUSTDESK_PASSWORD")}
}

// rdPasswordTask asks an agent that already has RustDesk to set Tether's permanent password on it.
// Machines enrolled in the last 24 h get it automatically; older ones are opt-in per name (TETHER_RUSTDESK_TAKEOVER=name1,name2 or *); done once (state pwset), a failure retries after an hour.
func rdPasswordTask(h *proto.Hello, state string, stateTime int64, fresh bool) *proto.Task {
	pw, list := os.Getenv("TETHER_RUSTDESK_PASSWORD"), strings.ToLower(os.Getenv("TETHER_RUSTDESK_TAKEOVER"))
	if pw == "" || (h.RustDesk == "" && !h.RDInstalled) || h.Hostname == "" {
		return nil
	}
	// A machine enrolled in the last 24 h (a fresh install) is taken over without being listed.
	if !fresh && list == "" {
		return nil
	}
	if !fresh && list != "*" && !strings.Contains(","+list+",", ","+strings.ToLower(h.Hostname)+",") {
		return nil
	}
	if state == "pwset" || state == "installed" || state == "running" || (state == "pwrunning" || state == "pwfailed") && now()-stateTime < 3600 {
		return nil
	}
	return &proto.Task{Kind: "rdpassword", Password: pw}
}

// handleRemote gives the signed-in admin what the Remote button needs: the ID, and the password
// only for machines where Tether set it (state pwset or installed), so the link never carries a wrong one.
func (s *Server) handleRemote(w http.ResponseWriter, r *http.Request) {
	var id, st string
	if s.db.QueryRow(`SELECT rustdesk_id,rd_state FROM machines WHERE id=? AND revoked=0`, r.PathValue("id")).Scan(&id, &st) != nil || id == "" {
		http.Error(w, "no RustDesk on this machine", 404)
		return
	}
	pw := ""
	if st == "pwset" || st == "installed" {
		pw = os.Getenv("TETHER_RUSTDESK_PASSWORD")
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]string{"id": id, "password": pw})
}

func (s *Server) handleMachines(w http.ResponseWriter, r *http.Request) {
	bk := map[string][]map[string]any{} // read first: the single DB connection is busy while the machines query is open
	if br, _ := s.db.Query(`SELECT machine,path,newest,err,checked FROM backup_watch ORDER BY path`); br != nil {
		for br.Next() {
			var mid, p, e string
			var newest, checked int64
			br.Scan(&mid, &p, &newest, &e, &checked)
			bk[mid] = append(bk[mid], map[string]any{"path": p, "newest": newest, "err": e, "checked": checked})
		}
		br.Close()
	}
	ips := map[string]string{} // machine IP from its inventory, read before the machines query for the same reason
	if ir, _ := s.db.Query(`SELECT machine,data FROM inventory`); ir != nil {
		for ir.Next() {
			var mid, d string
			var inv struct{ IP string `json:"ip"` }
			ir.Scan(&mid, &d)
			if json.Unmarshal([]byte(d), &inv) == nil {
				ips[mid] = inv.IP
			}
		}
		ir.Close()
	}
	maxH := s.settingInt("backup_max_hours")
	ps := s.patchSummaries()
	gm := s.groupsByMachine()
	rows, err := s.db.Query(`SELECT id,name,os,last_seen,rustdesk_id,rd_state,rd_detail,roles,kind,kind_set FROM machines WHERE revoked=0 ORDER BY name`)
	if err != nil {
		http.Error(w, "error", 500)
		return
	}
	type mrow struct {
		id, name, os, rd, rds, rdd, roles, kind, kindSet string
		seen                                           int64
	}
	var ms []mrow // closed before the loop: neverRun reads settings, and there is only one DB connection
	for rows.Next() {
		var r mrow
		var ro sql.NullString
		rows.Scan(&r.id, &r.name, &r.os, &r.seen, &r.rd, &r.rds, &r.rdd, &ro, &r.kind, &r.kindSet)
		r.roles = ro.String
		ms = append(ms, r)
	}
	rows.Close()
	ign := strings.ReplaceAll(s.setting("patch_ignore"), " ", "")
	hid := strings.ReplaceAll(s.setting("hidden_drives"), " ", "")
	bo := strings.ReplaceAll(s.setting("backup_omit"), " ", "")
	lap := s.laptops()
	vd := s.veeamSnap()
	out, srvName := []map[string]any{}, os.Getenv("TETHER_SERVER_MACHINE")
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range ms {
		id, name, os, seen, rd, rds, rdd := r.id, r.name, r.os, r.seen, r.rd, r.rds, r.rdd
		om := strings.Contains(","+bo+",", ","+id+",")
		m := map[string]any{"backupOmit": om, "oftenOff": lap[id], "id": id, "name": name, "os": os, "lastSeen": seen, "online": false, "rustdesk": rd, "rdState": rds, "rdDetail": rdd, "isServer": id == s.hostID || (name != "" && name == srvName), "neverRun": s.neverRun(name), "ignoreWarn": strings.Contains(","+ign+",", ","+id+","), "backups": bk[id], "backupMax": maxH, "patches": ps[id], "hiddenDrives": hiddenOf(hid, id), "roles": splitRoles(r.roles), "groups": gm[id], "ip": ips[id], "veeam": s.veeamView(vd, name, now()), "kindSet": r.kindSet != ""}
		if om {
			m["backups"], m["veeam"] = nil, nil
		}
		kind := r.kindSet
		if kind == "" {
			kind = r.kind
		}
		if l := s.liveState[id]; l != nil {
			if kind == "" && l.hello.Virt != "" {
				kind = "vm" // an older agent still reports that it runs as a VM guest
			}
			m["online"], m["stats"], m["hello"] = true, l.stats, l.hello
		}
		if kind != "" && kind != "unknown" {
			m["kind"] = kind
		}
		out = append(out, m)
	}
	writeJSON(w, 200, out)
}

func (s *Server) handleRevoke(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	res, _ := s.db.Exec(`UPDATE machines SET revoked=1 WHERE id=? AND revoked=0`, id)
	if n, _ := res.RowsAffected(); n == 0 {
		http.Error(w, "not found", 404)
		return
	}
	s.mu.Lock()
	if l := s.liveState[id]; l != nil {
		l.disconn()
	}
	s.mu.Unlock()
	s.audit(user(r), "machine.revoke", id, clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query(`SELECT ts,actor,action,detail,ip FROM audit ORDER BY id DESC LIMIT 200`)
	if err != nil {
		http.Error(w, "error", 500)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var ts int64
		var a, ac, d, ip string
		rows.Scan(&ts, &a, &ac, &d, &ip)
		out = append(out, map[string]any{"ts": ts, "actor": a, "action": ac, "detail": d, "ip": ip})
	}
	writeJSON(w, 200, out)
}

// handleStatus is a read-only summary for dashboard tiles (Homepage). It needs
// "Authorization: Bearer $TETHER_API_KEY"; with the key unset the endpoint is off.
func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	key := os.Getenv("TETHER_API_KEY")
	got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if key == "" || subtle.ConstantTimeCompare([]byte(got), []byte(key)) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var total int
	s.db.QueryRow(`SELECT COUNT(*) FROM machines WHERE revoked=0`).Scan(&total)
	s.mu.Lock()
	online, attention, old := len(s.liveState), 0, 0
	for id, l := range s.liveState {
		st := l.stats
		st.Disks = s.visibleDisks(id, st.Disks)
		if needsAttention(st) {
			attention++
		}
		if versionBefore(l.hello.Version, version.V) {
			old++
		}
	}
	s.mu.Unlock()
	var alerts int
	s.db.QueryRow(`SELECT COUNT(*) FROM alert_state a LEFT JOIN machines m ON m.id=a.machine WHERE a.firing=1 AND a.ack<>a.since AND NOT `+muteSQL+` AND (a.machine='global' OR m.revoked=0)`, now()).Scan(&alerts)
	writeJSON(w, 200, map[string]int{"machines": total, "online": online, "offline": total - online, "attention": attention, "outOfDate": old, "alerts": alerts})
}

// needsAttention: CPU, memory or any disk at 90% or more.
func needsAttention(st proto.Stats) bool {
	hot := func(used, total uint64) bool { return total > 0 && used*10 >= total*9 }
	if st.CPU >= 90 || hot(st.MemUsed, st.MemTotal) {
		return true
	}
	for _, d := range st.Disks {
		if hot(d.Used, d.Total) {
			return true
		}
	}
	return false
}

// sameHost: the agent connects from the server's own machine (loopback, one of its
// addresses, or the Docker bridge range 172.16/12 that host-local traffic arrives from).
// shortcut: a remote agent behind a 172.16/12 address would match too; set TETHER_SERVER_MACHINE then.
func sameHost(ip string) bool {
	a := net.ParseIP(ip)
	if a == nil {
		return false
	}
	if a.IsLoopback() {
		return true
	}
	if _, br, _ := net.ParseCIDR("172.16.0.0/12"); br.Contains(a) {
		return true
	}
	addrs, _ := net.InterfaceAddrs()
	for _, x := range addrs {
		if n, ok := x.(*net.IPNet); ok && n.IP.Equal(a) {
			return true
		}
	}
	return false
}

// addressedTo: the agent dials the very IP it connects from (Docker hides the host's own
// address from sameHost, but the Host header still says it).
func addressedTo(host, ip string) bool {
	h, _, err := net.SplitHostPort(host)
	if err != nil {
		h = host
	}
	return net.ParseIP(h) != nil && net.ParseIP(h).Equal(net.ParseIP(ip))
}

// backupOmitted: the machine is switched off for backups (setting backup_omit).
func (s *Server) backupOmitted(id string) bool {
	return strings.Contains(","+strings.ReplaceAll(s.setting("backup_omit"), " ", "")+",", ","+id+",")
}

// hiddenOf lists the mounts hidden for machine id in the hidden_drives setting.
func hiddenOf(setting, id string) []string {
	out := []string{}
	for _, e := range strings.Split(setting, ",") {
		if m, ok := strings.CutPrefix(e, id+"|"); ok && m != "" {
			out = append(out, m)
		}
	}
	return out
}

func splitRoles(v string) []string {
	out := []string{}
	for _, r := range strings.Split(v, ",") {
		if r = strings.TrimSpace(r); r != "" {
			out = append(out, r)
		}
	}
	return out
}

// handleRoles saves the roles shown on a machine card: up to 8, each up to 24 characters.
func (s *Server) handleRoles(w http.ResponseWriter, r *http.Request) {
	var in struct{ Roles []string }
	if !readJSON(r, &in) || len(in.Roles) > 8 {
		http.Error(w, "bad request", 400)
		return
	}
	clean := []string{}
	for _, v := range in.Roles {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if len(v) > 24 || strings.ContainsAny(v, ",\r\n\x00") {
			http.Error(w, "a role is too long (24 characters) or has a comma or line break", 400)
			return
		}
		clean = append(clean, v)
	}
	res, _ := s.db.Exec(`UPDATE machines SET roles=? WHERE id=? AND revoked=0`, strings.Join(clean, ","), r.PathValue("id"))
	if n, _ := res.RowsAffected(); n == 0 {
		http.Error(w, "no such machine", 404)
		return
	}
	s.audit(user(r), "roles.set", r.PathValue("id")+" "+strings.Join(clean, ","), clientIP(r))
	writeJSON(w, 200, map[string]any{"roles": clean})
}

// kindOK: the machine types an agent may report ("unknown" means it looked and could not tell).
var kindOK = map[string]bool{"laptop": true, "tablet": true, "desktop": true, "vm": true, "server": true, "unknown": true}

// handleKind saves the admin's own choice of machine type; empty goes back to what the agent detects.
// It lives in the machines table, so it survives agent restarts and updates.
func (s *Server) handleKind(w http.ResponseWriter, r *http.Request) {
	var in struct{ Kind string }
	if !readJSON(r, &in) || (in.Kind != "" && !kindOK[in.Kind]) || in.Kind == "unknown" {
		http.Error(w, "bad request", 400)
		return
	}
	res, _ := s.db.Exec(`UPDATE machines SET kind_set=? WHERE id=? AND revoked=0`, in.Kind, r.PathValue("id"))
	if n, _ := res.RowsAffected(); n == 0 {
		http.Error(w, "no such machine", 404)
		return
	}
	s.audit(user(r), "machine.kind", r.PathValue("id")+" "+in.Kind, clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}
