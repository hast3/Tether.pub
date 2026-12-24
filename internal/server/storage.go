package server

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/hast3/tether/internal/proto"
	"github.com/hast3/tether/internal/storage"
)

// Storage connections (a NAS; Synology first). Read-only, same shape as the hypervisors: the login is saved
// encrypted in the credentials table under machine "st:<id>", name "login", and is never returned.
// Alerts use the same alert_state/raise path as machines, filed under machine "st:<id>".

const schemaStorage = `
CREATE TABLE IF NOT EXISTS storages(
  id TEXT PRIMARY KEY, name TEXT NOT NULL, type TEXT NOT NULL, host TEXT NOT NULL,
  insecure INTEGER NOT NULL DEFAULT 0, created INTEGER NOT NULL);
`

const storagePollEvery = 5 * time.Minute

type stConn struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Host     string `json:"host"`
	Insecure bool   `json:"insecure"`
	Created  int64  `json:"created"`
}

// stSnap is the last poll of one NAS (guarded by s.mu), so alerts never ask the NAS more than every few minutes.
type stSnap struct {
	res storage.Result
	err string
	at  int64
}

func (s *Server) stLoad(id string) (c stConn, ok bool) {
	return c, s.db.QueryRow(`SELECT id,name,type,host,insecure,created FROM storages WHERE id=?`, id).Scan(&c.ID, &c.Name, &c.Type, &c.Host, &c.Insecure, &c.Created) == nil
}

func (s *Server) stAll() []stConn {
	out := []stConn{}
	rows, err := s.db.Query(`SELECT id,name,type,host,insecure,created FROM storages ORDER BY name`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var c stConn
		rows.Scan(&c.ID, &c.Name, &c.Type, &c.Host, &c.Insecure, &c.Created)
		out = append(out, c)
	}
	return out
}

func (s *Server) handleStorages(w http.ResponseWriter, r *http.Request) {
	cs := s.stAll()
	for i, c := range cs {
		if c.Type == "agent" { // show the machine's name, not its id
			s.db.QueryRow(`SELECT name FROM machines WHERE id=?`, c.Host).Scan(&cs[i].Host)
		}
	}
	writeJSON(w, 200, cs)
}

// agentStorage asks the Tether agent on machine id for its storage report and waits for the answer.
func (s *Server) agentStorage(ctx context.Context, id string) (storage.Result, error) {
	s.stAgent.Lock()
	defer s.stAgent.Unlock()
	var name string
	s.db.QueryRow(`SELECT name FROM machines WHERE id=?`, id).Scan(&name)
	s.mu.Lock()
	l := s.liveState[id]
	if l == nil || l.send == nil {
		s.mu.Unlock()
		return storage.Result{}, fmt.Errorf("The agent on %s is offline", name)
	}
	ch := make(chan proto.Msg, 1)
	if s.stWait == nil {
		s.stWait = map[string]chan proto.Msg{}
	}
	s.stWait[id] = ch
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.stWait, id); s.mu.Unlock() }()
	if err := l.send(proto.Msg{Type: "storagecheck"}); err != nil {
		return storage.Result{}, fmt.Errorf("The agent on %s is offline", name)
	}
	select {
	case m := <-ch:
		if m.Note != "" {
			return storage.Result{}, fmt.Errorf("%s: %s", name, m.Note)
		}
		return *m.Storage, nil
	case <-ctx.Done():
	case <-time.After(25 * time.Second):
	}
	return storage.Result{}, fmt.Errorf("The agent on %s did not answer (is it an older version?)", name)
}

func (s *Server) handleSaveStorage(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name, Type, Host, Username, Secret string
		Insecure                           bool
	}
	if !readJSON(r, &in) {
		http.Error(w, "bad request", 400)
		return
	}
	in.Name, in.Host = strings.TrimSpace(in.Name), strings.TrimSpace(in.Host)
	known := false
	for _, t := range storage.Types {
		known = known || t == in.Type
	}
	switch {
	case !known:
		http.Error(w, "Type must be synology, truenas, agent or snmp", 400)
	case in.Name == "" || len(in.Name) > 60:
		http.Error(w, "Name is required (up to 60 characters)", 400)
	case in.Type == "agent": // a Linux host reporting through its agent: Host is the machine id, no login is stored
		var n int
		s.db.QueryRow(`SELECT COUNT(*) FROM machines WHERE id=? AND revoked=0`, in.Host).Scan(&n)
		if n == 0 {
			http.Error(w, "Pick one of your machines", 400)
			return
		}
		id := randToken(6)
		s.db.Exec(`INSERT INTO storages(id,name,type,host,insecure,created) VALUES(?,?,?,?,0,?)`, id, in.Name, in.Type, in.Host, now())
		s.audit(user(r), "storage.add", in.Type+" / "+in.Name+" / "+in.Host, clientIP(r))
		writeJSON(w, 200, map[string]string{"id": id})
	case !hvHost.MatchString(in.Host):
		http.Error(w, "Address: a name or address such as nas.example.org or 192.0.2.20:5001", 400)
	case (in.Username == "" && in.Type != "snmp" && in.Type != "truenas") || in.Secret == "" || len(in.Secret) > 500 || len(in.Username) > 200 || strings.ContainsAny(in.Secret+in.Username, "\r\n\x00"):
		http.Error(w, "Username and password are required, without line breaks", 400)
	default:
		id := randToken(6)
		s.db.Exec(`INSERT INTO storages(id,name,type,host,insecure,created) VALUES(?,?,?,?,?,?)`, id, in.Name, in.Type, in.Host, in.Insecure, now())
		ue, _ := s.seal(in.Username)
		se, _ := s.seal(in.Secret)
		s.db.Exec(`INSERT INTO credentials(machine,name,user_enc,secret_enc,updated) VALUES(?,?,?,?,?)`, "st:"+id, "login", ue, se, now())
		s.audit(user(r), "storage.add", in.Type+" / "+in.Name+" / "+in.Host, clientIP(r)) // never the login
		writeJSON(w, 200, map[string]string{"id": id})
	}
}

func (s *Server) handleDeleteStorage(w http.ResponseWriter, r *http.Request) {
	c, ok := s.stLoad(r.PathValue("id"))
	if !ok {
		http.Error(w, "not found", 404)
		return
	}
	s.db.Exec(`DELETE FROM storages WHERE id=?`, c.ID)
	s.db.Exec(`DELETE FROM credentials WHERE machine=?`, "st:"+c.ID)
	s.db.Exec(`DELETE FROM alert_state WHERE machine=?`, "st:"+c.ID)
	s.mu.Lock()
	delete(s.stCache, c.ID)
	s.mu.Unlock()
	s.audit(user(r), "storage.delete", c.Type+" / "+c.Name, clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// stPoll asks the NAS now and remembers the answer.
func (s *Server) stPoll(ctx context.Context, c stConn) (storage.Result, error) {
	var res storage.Result
	var err error
	if c.Type == "agent" {
		res, err = s.agentStorage(ctx, c.Host)
	} else {
		u, sec, ok := s.credential("st:"+c.ID, "login")
		if !ok {
			return storage.Result{}, fmt.Errorf("The saved login cannot be read. Delete this connection and add it again.")
		}
		newProvider := s.stNew
		if newProvider == nil {
			newProvider = storage.New
		}
		var p storage.Provider
		if p, err = newProvider(storage.Config{Type: c.Type, Host: c.Host, User: u, Secret: sec, Insecure: c.Insecure}); err == nil {
			res, err = p.List(ctx)
		}
	}
	snap := stSnap{res: res, at: now()}
	if err != nil {
		snap.err = err.Error()
	}
	s.mu.Lock()
	if s.stCache == nil {
		s.stCache = map[string]stSnap{}
	}
	s.stCache[c.ID] = snap
	s.mu.Unlock()
	return res, err
}

// handleStorageData asks the NAS live and returns pools, volumes and disks.
func (s *Server) handleStorageData(w http.ResponseWriter, r *http.Request) {
	c, ok := s.stLoad(r.PathValue("id"))
	if !ok {
		http.Error(w, "not found", 404)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	res, err := s.stPoll(ctx, c)
	if err != nil {
		s.audit(user(r), "storage.error", c.Name+": "+err.Error(), clientIP(r))
		http.Error(w, err.Error(), 502)
		return
	}
	writeJSON(w, 200, res)
}

func gbText(b int64) string { return fmt.Sprintf("%.1f TB", float64(b)/1e12) }

// storageConds turns one poll into alert rules: pool or volume not healthy, volume nearly full, a disk with a
// problem, or the NAS unreachable. limit is the global "disk full" percent.
func storageConds(res storage.Result, errMsg string, limit int64) []cond {
	un := cond{Kind: "unreachable", Label: "Storage cannot be reached", Known: true, Firing: errMsg != "", Detail: "answering"}
	if errMsg != "" {
		un.Detail = short(errMsg, 100)
		return []cond{un}
	}
	out := []cond{un}
	for _, p := range res.Pools {
		out = append(out, cond{Kind: "pool:" + p.Name, Label: "Storage pool " + p.Name + " is not healthy", Known: true, Firing: p.Health != "ok", Detail: "status " + p.Status})
	}
	type fl struct {
		name        string
		total, used int64
	}
	var fulls []fl
	for _, v := range res.Volumes {
		out = append(out, cond{Kind: "volume:" + v.Name, Label: "Volume " + v.Name + " is not healthy", Known: true, Firing: v.Health != "ok", Detail: "status " + v.Status})
		fulls = append(fulls, fl{v.Name, v.Total, v.Used})
	}
	if len(res.Volumes) == 0 { // no volume list: judge the pools themselves
		for _, p := range res.Pools {
			fulls = append(fulls, fl{p.Name, p.Total, p.Used})
		}
	}
	for _, f := range fulls {
		pct := int64(0)
		if f.total > 0 {
			pct = f.used * 100 / f.total
		}
		out = append(out, cond{Kind: "full:" + f.name, Label: fmt.Sprintf("%s is %d%% full or more", f.name, limit), Known: f.total > 0, Firing: pct >= limit, Detail: fmt.Sprintf("%d%% used, %s of %s", pct, gbText(f.used), gbText(f.total))})
	}
	for _, v := range res.Services { // a package or container that is installed but not running
		out = append(out, cond{Kind: "svc:" + v.Kind + ":" + v.Name, Label: strings.ToUpper(v.Kind[:1]) + v.Kind[1:] + " " + v.Name + " is stopped", Known: true, Firing: !v.Running, Detail: "stopped"})
	}
	if sy := res.System; sy != nil {
		out = append(out, cond{Kind: "dsm-update", Label: "A DSM update is waiting", Known: true, Firing: sy.UpdateWaiting, Detail: "installed " + sy.Version})
		if sy.UPS != nil {
			out = append(out, cond{Kind: "ups", Label: "The UPS is running on battery", Known: true, Firing: sy.UPS.OnBattery, Detail: fmt.Sprintf("%s, charge %d%%", sy.UPS.Status, sy.UPS.ChargePct)})
		}
	}
	for _, d := range res.Disks {
		out = append(out, cond{Kind: "disk:" + d.Name, Label: "Disk " + d.Name + " has a problem", Known: true, Firing: d.Health != "ok", Detail: d.Detail})
	}
	return out
}

// pollConfirmed: one failed poll is not an alert (a NAS or controller drops a login now and then and answers the next
// poll); missesToAlert in a row are. A good poll resets the count. Only the poll loop calls this.
func (s *Server) pollConfirmed(key string, failed bool) bool {
	if !failed {
		delete(s.pollMiss, key)
		return true
	}
	s.pollMiss[key]++
	return s.pollMiss[key] >= missesToAlert
}

// pollStorage runs every few minutes from the background loop: asks each NAS and raises or clears its alerts.
func (s *Server) pollStorage() {
	limit := s.settingInt("disk_pct")
	for _, c := range s.stAll() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		res, err := s.stPoll(ctx, c)
		cancel()
		if !s.pollConfirmed("st:"+c.ID, err != nil) {
			continue
		}
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		t, conds := now(), storageConds(res, msg, limit)
		live := map[string]bool{}
		for _, k := range conds {
			live[k.Kind] = true
			s.raise("st:"+c.ID, c.Name, k, t)
		}
		if err == nil { // drop state for pools, volumes or disks that no longer exist, so nothing stays "firing" forever
			var stale []string
			rows, _ := s.db.Query(`SELECT kind FROM alert_state WHERE machine=?`, "st:"+c.ID)
			for rows != nil && rows.Next() {
				var k string
				rows.Scan(&k)
				if !live[k] {
					stale = append(stale, k)
				}
			}
			if rows != nil {
				rows.Close()
			}
			for _, k := range stale {
				s.db.Exec(`DELETE FROM alert_state WHERE machine=? AND kind=?`, "st:"+c.ID, k)
			}
		}
	}
}

// missesToAlert: failed polls or checks in a row before "cannot be reached" raises an alert (NAS, network, Veeam, port and
// certificate watches). Five keeps a flaky device from nagging; a real outage alerts after about five poll intervals.
const missesToAlert = 5
