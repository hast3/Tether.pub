package server

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/hast3/tether/internal/network"
)

// Network connections (a controller or firewall: UniFi, OPNsense). Read-only, same shape as storage: the key
// is saved encrypted in the credentials table under machine "nw:<id>", name "login", and is never returned.
// Alerts use the same alert_state/raise path, filed under machine "nw:<id>".

const schemaNetwork = `
CREATE TABLE IF NOT EXISTS networks(
  id TEXT PRIMARY KEY, name TEXT NOT NULL, type TEXT NOT NULL, host TEXT NOT NULL, site TEXT NOT NULL DEFAULT '',
  insecure INTEGER NOT NULL DEFAULT 0, created INTEGER NOT NULL);
`

// schemaNetworkActions adds the "Allow actions" switch (default off); fails harmlessly once the column exists.
const schemaNetworkActions = `ALTER TABLE networks ADD COLUMN actions INTEGER NOT NULL DEFAULT 0`

const networkPollEvery = 5 * time.Minute

type nwConn struct {
	ID       string           `json:"id"`
	Name     string           `json:"name"`
	Type     string           `json:"type"`
	Host     string           `json:"host"`
	Site     string           `json:"site"`
	Insecure bool             `json:"insecure"`
	Created  int64            `json:"created"`
	Actions  bool             `json:"actions"`  // the "Allow actions" switch
	Untested bool             `json:"untested"` // never tried on a real device: switch is locked off
	Offered  []network.Action `json:"offered"`  // what the source can do; empty until actions are built
}

// nwSnap is the last poll of one controller (guarded by s.mu).
type nwSnap struct {
	res network.Result
	err string
	at  int64
}

func (s *Server) nwAll() []nwConn {
	out := []nwConn{}
	rows, err := s.db.Query(`SELECT id,name,type,host,site,insecure,created,actions FROM networks ORDER BY name`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var c nwConn
		rows.Scan(&c.ID, &c.Name, &c.Type, &c.Host, &c.Site, &c.Insecure, &c.Created, &c.Actions)
		c.Untested = network.Untested[c.Type]
		c.Actions = c.Actions && !c.Untested
		c.Offered = []network.Action{}
		if src, err := network.New(network.Config{Type: c.Type}); err == nil {
			if a, ok := src.(network.Actor); ok {
				c.Offered = a.Actions()
			}
		}
		out = append(out, c)
	}
	return out
}

func (s *Server) nwLoad(id string) (nwConn, bool) {
	for _, c := range s.nwAll() {
		if c.ID == id {
			return c, true
		}
	}
	return nwConn{}, false
}

func (s *Server) handleNetworks(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, s.nwAll()) }

// nwFetch asks the controller with the given settings (used for the test call and for polls).
func (s *Server) nwSource(cfg network.Config) (network.Source, error) {
	if s.nwNew != nil {
		return s.nwNew(cfg)
	}
	return network.New(cfg)
}

func (s *Server) nwFetch(ctx context.Context, cfg network.Config) (network.Result, error) {
	p, err := s.nwSource(cfg)
	if err != nil {
		return network.Result{}, err
	}
	return p.Fetch(ctx)
}

func (s *Server) handleSaveNetwork(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name, Type, Host, Site, Key, Secret string
		Insecure                            bool
	}
	if !readJSON(r, &in) {
		http.Error(w, "bad request", 400)
		return
	}
	in.Name, in.Host, in.Site = strings.TrimSpace(in.Name), strings.TrimSpace(in.Host), strings.TrimSpace(in.Site)
	known := false
	for _, t := range network.Types {
		known = known || t == in.Type
	}
	bad := func(v string) bool { return v == "" || len(v) > 500 || strings.ContainsAny(v, "\r\n\x00") }
	switch {
	case !known:
		http.Error(w, "Type must be unifi or opnsense", 400)
	case in.Name == "" || len(in.Name) > 60:
		http.Error(w, "Name is required (up to 60 characters)", 400)
	case !hvHost.MatchString(in.Host):
		http.Error(w, "Address: a name or address such as 192.0.2.1 or router.example.org:8443", 400)
	case len(in.Site) > 60 || strings.ContainsAny(in.Site, "/?#\r\n"):
		http.Error(w, "Site: leave empty, or the site name", 400)
	case in.Type == "unifi" && bad(in.Secret):
		http.Error(w, "The UniFi API key is required. Create one in Network, Settings, Control Plane, Integrations", 400)
	case in.Type == "opnsense" && (bad(in.Key) || bad(in.Secret)):
		http.Error(w, "The OPNsense API key and secret are both required (System, Access, Users, API keys)", 400)
	default:
		cfg := network.Config{Type: in.Type, Host: in.Host, Site: in.Site, Key: in.Key, Secret: in.Secret, Insecure: in.Insecure}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		if _, err := s.nwFetch(ctx, cfg); err != nil { // test first: nothing is saved unless it answers
			http.Error(w, err.Error(), 400)
			return
		}
		id := randToken(6)
		s.db.Exec(`INSERT INTO networks(id,name,type,host,site,insecure,created) VALUES(?,?,?,?,?,?,?)`, id, in.Name, in.Type, in.Host, in.Site, in.Insecure, now())
		ue, _ := s.seal(in.Key)
		se, _ := s.seal(in.Secret)
		s.db.Exec(`INSERT INTO credentials(machine,name,user_enc,secret_enc,updated) VALUES(?,?,?,?,?)`, "nw:"+id, "login", ue, se, now())
		s.audit(user(r), "network.add", in.Type+" / "+in.Name+" / "+in.Host, clientIP(r)) // never the key
		writeJSON(w, 200, map[string]string{"id": id})
	}
}

func (s *Server) handleDeleteNetwork(w http.ResponseWriter, r *http.Request) {
	c, ok := s.nwLoad(r.PathValue("id"))
	if !ok {
		http.Error(w, "not found", 404)
		return
	}
	s.db.Exec(`DELETE FROM networks WHERE id=?`, c.ID)
	s.db.Exec(`DELETE FROM credentials WHERE machine=?`, "nw:"+c.ID)
	s.db.Exec(`DELETE FROM alert_state WHERE machine=?`, "nw:"+c.ID)
	s.mu.Lock()
	delete(s.nwCache, c.ID)
	s.mu.Unlock()
	s.audit(user(r), "network.delete", c.Type+" / "+c.Name, clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// handleNetworkAllow flips the "Allow actions" switch. Untested sources cannot be switched on.
func (s *Server) handleNetworkAllow(w http.ResponseWriter, r *http.Request) {
	c, ok := s.nwLoad(r.PathValue("id"))
	var in struct{ On bool }
	if !ok || !readJSON(r, &in) {
		http.Error(w, "not found", 404)
		return
	}
	if in.On && c.Untested {
		http.Error(w, "untested, no device to try it on", 400)
		return
	}
	s.db.Exec(`UPDATE networks SET actions=? WHERE id=?`, in.On, c.ID)
	s.audit(user(r), "network.actions", fmt.Sprintf("%s / %s: allow actions %v", c.Type, c.Name, in.On), clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// handleNetworkAction is the ONE gate every write action goes through: switch must be on, source must offer the action,
// and one audit line is written per call. Nothing else in this package may send a write to a controller.
func (s *Server) handleNetworkAction(w http.ResponseWriter, r *http.Request) {
	c, ok := s.nwLoad(r.PathValue("id"))
	var in struct{ Action, Target string }
	if !ok || !readJSON(r, &in) {
		http.Error(w, "not found", 404)
		return
	}
	if !c.Actions {
		http.Error(w, "Actions are switched off for this connection", 403)
		return
	}
	k, sec, ok := s.credential("nw:"+c.ID, "login")
	if !ok {
		http.Error(w, "The saved key cannot be read. Delete this connection and add it again.", 502)
		return
	}
	src, err := s.nwSource(network.Config{Type: c.Type, Host: c.Host, Site: c.Site, Key: k, Secret: sec, Insecure: c.Insecure})
	a, isActor := src.(network.Actor)
	if err != nil || !isActor {
		http.Error(w, "This connection has no actions", 400)
		return
	}
	known := false
	for _, x := range a.Actions() {
		known = known || x.Name == in.Action
	}
	if !known {
		http.Error(w, "Unknown action", 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	err = a.Do(ctx, in.Action, in.Target)
	res := "ok"
	if err != nil {
		res = "failed: " + short(err.Error(), 100)
	}
	s.audit(user(r), "network.action", fmt.Sprintf("%s / %s: %s %s: %s", c.Type, c.Name, in.Action, short(in.Target, 60), res), clientIP(r))
	if err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// nwPoll asks the controller now and remembers the answer.
func (s *Server) nwPoll(ctx context.Context, c nwConn) (network.Result, error) {
	var res network.Result
	var err error
	if k, sec, ok := s.credential("nw:"+c.ID, "login"); !ok {
		err = fmt.Errorf("The saved key cannot be read. Delete this connection and add it again.")
	} else {
		res, err = s.nwFetch(ctx, network.Config{Type: c.Type, Host: c.Host, Site: c.Site, Key: k, Secret: sec, Insecure: c.Insecure})
	}
	snap := nwSnap{res: res, at: now()}
	if err != nil {
		snap.err = err.Error()
	}
	s.mu.Lock()
	if s.nwCache == nil {
		s.nwCache = map[string]nwSnap{}
	}
	s.nwCache[c.ID] = snap
	s.mu.Unlock()
	return res, err
}

func (s *Server) handleNetworkData(w http.ResponseWriter, r *http.Request) {
	c, ok := s.nwLoad(r.PathValue("id"))
	if !ok {
		http.Error(w, "not found", 404)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	res, err := s.nwPoll(ctx, c)
	if err != nil {
		s.audit(user(r), "network.error", c.Name+": "+err.Error(), clientIP(r))
		http.Error(w, err.Error(), 502)
		return
	}
	writeJSON(w, 200, res)
}

// networkConds turns one poll into alert rules: controller unreachable, a device offline, a WAN down, PoE nearly
// full. Firmware waiting is shown on the page but does not alert (it would nag). While unreachable only the
// "unreachable" rule is returned, so the others keep their last state.
func networkConds(res network.Result, errMsg string) []cond {
	un := cond{Kind: "unreachable", Label: "Network cannot be reached", Known: true, Firing: errMsg != "", Detail: "answering"}
	if errMsg != "" {
		un.Detail = short(errMsg, 100)
		return []cond{un}
	}
	out := []cond{un}
	for _, d := range res.Devices {
		out = append(out, cond{Kind: "dev:" + d.ID, Label: d.Name + " is offline", Known: true, Firing: d.State == "offline", Detail: d.Model})
		if d.PoEMax > 0 {
			out = append(out, cond{Kind: "poe:" + d.ID, Label: d.Name + " PoE is nearly full", Known: true, Firing: d.PoEUsed >= d.PoEMax*0.9, Detail: fmt.Sprintf("%.0f of %.0f W", d.PoEUsed, d.PoEMax)})
		}
	}
	for _, w := range res.WAN {
		out = append(out, cond{Kind: "wan:" + w.Name, Label: "Internet connection " + w.Name + " is down", Known: true, Firing: !w.Up, Detail: w.Detail})
	}
	return out
}

// pollNetwork runs every few minutes from the background loop: asks each controller and raises or clears its alerts.
func (s *Server) pollNetwork() {
	for _, c := range s.nwAll() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		res, err := s.nwPoll(ctx, c)
		cancel()
		if !s.pollConfirmed("nw:"+c.ID, err != nil) {
			continue
		}
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		t, conds := now(), networkConds(res, msg)
		live := map[string]bool{}
		for _, k := range conds {
			live[k.Kind] = true
			s.raise("nw:"+c.ID, c.Name, k, t)
		}
		if err == nil { // a device removed in the controller is cleaned up, not alerted
			var stale []string
			rows, _ := s.db.Query(`SELECT kind FROM alert_state WHERE machine=?`, "nw:"+c.ID)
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
				s.db.Exec(`DELETE FROM alert_state WHERE machine=? AND kind=?`, "nw:"+c.ID, k)
			}
		}
	}
}
