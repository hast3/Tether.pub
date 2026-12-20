package server

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Automation flows: a canvas of nodes and wires (see docs/automations-flow-spec.md, slice 1).
// A flow is one JSON document. Runs are advanced by the server ticker (advanceFlows); all state lives in the
// tables below, so a restart loses nothing. Every machine action goes through runScriptOn -> dispatch
// (never-run list, rate limit, audit); this file must never write to the commands table itself.

const schemaFlows = `
CREATE TABLE IF NOT EXISTS flows(id TEXT PRIMARY KEY, name TEXT UNIQUE NOT NULL, doc TEXT NOT NULL, enabled INTEGER NOT NULL DEFAULT 0,
  version INTEGER NOT NULL DEFAULT 1, created INTEGER NOT NULL, updated INTEGER NOT NULL, legacy_id TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS flow_sched(flow TEXT NOT NULL, node TEXT NOT NULL, next INTEGER NOT NULL, PRIMARY KEY(flow,node));
CREATE TABLE IF NOT EXISTS flow_runs(id TEXT PRIMARY KEY, flow TEXT NOT NULL, flow_version INTEGER NOT NULL, doc TEXT NOT NULL, trigger TEXT NOT NULL,
  actor TEXT NOT NULL, state TEXT NOT NULL, started INTEGER NOT NULL, finished INTEGER NOT NULL DEFAULT 0, test INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS flow_runs_flow ON flow_runs(flow,started);
CREATE TABLE IF NOT EXISTS flow_node_runs(run TEXT NOT NULL, node TEXT NOT NULL, state TEXT NOT NULL, until INTEGER NOT NULL DEFAULT 0, out TEXT NOT NULL DEFAULT '',
  started INTEGER NOT NULL DEFAULT 0, finished INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(run,node));
`

type flowNode struct {
	ID   string         `json:"id"`
	Type string         `json:"type"`
	X    float64        `json:"x"`
	Y    float64        `json:"y"`
	Cfg  map[string]any `json:"cfg"`
}
type flowEdge struct {
	From string `json:"from"`
	Out  string `json:"out"`
	To   string `json:"to"`
}
type flowDoc struct {
	Nodes []flowNode `json:"nodes"`
	Edges []flowEdge `json:"edges"`
}
type flowRow struct {
	ID, Name, Doc, Legacy string
	Enabled               bool
	Version               int
}
type machRes struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Cmd    string `json:"cmd,omitempty"`
	State  string `json:"state"` // running, done, failed, refused, would run
	Exit   int    `json:"exit"`
	Detail string `json:"detail,omitempty"`
}
type nodeOut struct {
	Port     string    `json:"port"` // the output port taken (next, ok, fail, true, false)
	Ok       bool      `json:"ok"`
	Exit     int       `json:"exit"`
	Text     string    `json:"text"`
	Stdout   string    `json:"stdout,omitempty"`
	Machines []machRes `json:"machines,omitempty"`
	Ref      string    `json:"ref,omitempty"`    // approval steps: the question's token
	Answer   string    `json:"answer,omitempty"` // approval steps: approved, denied or timeout
}
type nodeRun struct {
	State    string  `json:"state"` // running, waiting, ok, failed, skipped
	Until    int64   `json:"until"`
	Started  int64   `json:"started"`
	Finished int64   `json:"finished"`
	Out      nodeOut `json:"out"`
}

var flowPorts = map[string][]string{"trigger.schedule": {"next"}, "trigger.manual": {"next"}, "action.script": {"ok", "fail"},
	"action.telegram": {"ok", "fail"}, "action.wait": {"next"}, "logic.condition": {"true", "false"}}
var flowIDRe = regexp.MustCompile(`^[a-z0-9]{1,12}$`)
var flowTplRe = regexp.MustCompile(`\{(\w+)\.(exit|ok|state|stdout)\}`)

const maxFlowNodes, maxFlows, keepRuns = 60, 200, 50

func cfgStr(m map[string]any, k string) string { s, _ := m[k].(string); return strings.TrimSpace(s) }
func cfgInt(m map[string]any, k string) int {
	switch v := m[k].(type) {
	case float64:
		return int(v)
	case string:
		n, _ := strconv.Atoi(v)
		return n
	}
	return 0
}
// pickChannels: a Notify step's `channels` list, else its old single `channel`, else every channel.
func pickChannels(all []channel, c map[string]any) []channel {
	ids := cfgStrs(c, "channels")
	if len(ids) == 0 {
		if ch := cfgStr(c, "channel"); ch != "" {
			ids = []string{ch}
		}
	}
	if len(ids) == 0 {
		return all
	}
	var out []channel
	for _, x := range all {
		for _, id := range ids {
			if x.ID == id {
				out = append(out, x)
				break
			}
		}
	}
	return out
}

func cfgStrs(m map[string]any, k string) []string {
	var out []string
	if l, ok := m[k].([]any); ok {
		for _, x := range l {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

// schedOf reads a schedule node's settings: its minute of the day and the next time it is due after from.
func schedOf(cfg map[string]any) (kind string, minute, weekday, hours int, bad string) {
	kind, weekday, hours = cfgStr(cfg, "kind"), cfgInt(cfg, "weekday"), cfgInt(cfg, "hours")
	var h, m int
	fmt.Sscanf(cfgStr(cfg, "at"), "%d:%d", &h, &m)
	minute = h*60 + m
	switch {
	case kind != "daily" && kind != "weekly" && kind != "hours":
		bad = "schedule must be daily, weekly or hours"
	case kind != "hours" && (h < 0 || h > 23 || m < 0 || m > 59):
		bad = "time must be HH:MM"
	case kind == "weekly" && (weekday < 0 || weekday > 6):
		bad = "pick a weekday"
	case kind == "hours" && (hours < 1 || hours > 168):
		bad = "hours must be 1 to 168"
	}
	return
}

// validateFlow checks a document the way handleSaveAutomation checks an automation: plain messages.
// risky reports whether any script node uses a risky script (the save then needs the explicit confirm).
func (s *Server) validateFlow(d flowDoc) (bad string, risky bool) {
	if len(d.Nodes) == 0 || len(d.Nodes) > maxFlowNodes {
		return "a flow needs 1 to 60 nodes", false
	}
	byID, triggers := map[string]*flowNode{}, 0
	for i := range d.Nodes {
		n := &d.Nodes[i]
		if _, ok := flowPorts[n.Type]; !ok || !flowIDRe.MatchString(n.ID) || byID[n.ID] != nil {
			return "bad node (unknown type or repeated id)", false
		}
		byID[n.ID] = n
		if n.Cfg == nil {
			n.Cfg = map[string]any{}
		}
		if strings.HasPrefix(n.Type, "trigger.") {
			triggers++
		}
	}
	if triggers == 0 {
		return "add a trigger: a schedule or a manual button", false
	}
	for _, n := range d.Nodes {
		c := n.Cfg
		switch n.Type {
		case "trigger.schedule":
			if _, _, _, _, b := schedOf(c); b != "" {
				return b, false
			}
		case "action.script":
			sc := s.loadScripts(`WHERE id=?`, cfgStr(c, "script"))
			ts := cfgStrs(c, "targets")
			switch {
			case len(sc) == 0:
				return "a Run script step has no script (or it was deleted)", false
			case len(ts) == 0 || len(ts) > 100:
				return "a Run script step needs 1 to 100 machines", false
			case sc[0].Param != "" && !paramOK.MatchString(cfgStr(c, "param")):
				return sc[0].Param + " must be 1 to 64 letters, digits or . _ @ : -", false
			}
			risky = risky || sc[0].Risky
			for _, mid := range ts {
				var cnt int
				if strings.HasPrefix(mid, groupPrefix) {
					if !s.groupExists(strings.TrimPrefix(mid, groupPrefix)) {
						return "no such group", false
					}
				} else if s.db.QueryRow(`SELECT COUNT(*) FROM machines WHERE id=? AND revoked=0`, mid).Scan(&cnt) != nil || cnt == 0 {
					return "no such machine", false
				}
			}
		case "action.community":
			if b := s.validateCommunity(c); b != "" {
				return b, false
			}
		case "action.telegram":
			t := cfgStr(c, "text")
			if t == "" || len(t) > 1000 {
				return "a Notify step needs a message (max 1000 characters)", false
			}
			ids := cfgStrs(c, "channels")
			if ch := cfgStr(c, "channel"); ch != "" {
				ids = append(ids, ch)
			}
			for _, id := range ids {
				if !s.channelExists(id) {
					return "no such notification channel", false
				}
			}
		case "action.wait":
			if n := cfgInt(c, "seconds"); n < 1 || n > 86400 {
				return "a Wait step must be 1 second to 24 hours", false
			}
		case "trigger.disk", "trigger.alert":
			if b := s.validateEventTrigger(n); b != "" {
				return b, false
			}
		case "logic.approval":
		case "action.service", "action.power", "action.wake", "action.updates", "action.compose", "trigger.service", "trigger.machine", "logic.machine":
			if b := s.validateMachineNode(n); b != "" {
				return b, false
			}
		case "logic.condition":
			ref := cfgStr(c, "node")
			if byID[ref] == nil || ref == n.ID {
				return "an If step must look at another step in the flow", false
			}
			switch cfgStr(c, "test") {
			case "ok", "failed":
			case "exit_is", "exit_not", "contains":
				if cfgStr(c, "value") == "" || len(cfgStr(c, "value")) > 200 {
					return "an If step needs a value to compare with", false
				}
			default:
				return "an If step needs a test", false
			}
		}
	}
	indeg := map[string]int{}
	for _, e := range d.Edges {
		f, t := byID[e.From], byID[e.To]
		if f == nil || t == nil || f == t || strings.HasPrefix(t.Type, "trigger.") {
			return "a wire joins steps that do not exist (or goes into a trigger)", false
		}
		okPort := false
		for _, p := range flowPorts[f.Type] {
			okPort = okPort || p == e.Out
		}
		if !okPort {
			return "a wire leaves a port that does not exist", false
		}
		indeg[e.To]++
	}
	// no cycles: peel off nodes with no incoming wire until none is left
	left, queue := len(d.Nodes), []string{}
	for _, n := range d.Nodes {
		if indeg[n.ID] == 0 {
			queue = append(queue, n.ID)
		}
	}
	for len(queue) > 0 {
		id := queue[0]
		queue, left = queue[1:], left-1
		for _, e := range d.Edges {
			if e.From == id {
				if indeg[e.To]--; indeg[e.To] == 0 {
					queue = append(queue, e.To)
				}
			}
		}
	}
	if left > 0 {
		return "wires must not make a loop", false
	}
	bad, noAsk := s.validateGates(d, byID)
	return bad, risky || noAsk
}

func (s *Server) channelExists(id string) bool {
	for _, c := range s.loadChannels() {
		if c.ID == id {
			return true
		}
	}
	return false
}

func (s *Server) loadFlow(id string) (f flowRow, ok bool) {
	var en int
	ok = s.db.QueryRow(`SELECT id,name,doc,enabled,version,legacy_id FROM flows WHERE id=?`, id).Scan(&f.ID, &f.Name, &f.Doc, &en, &f.Version, &f.Legacy) == nil
	f.Enabled = en == 1
	return
}

// syncSched rewrites a flow's schedule timers: one per schedule node while the flow is enabled.
func (s *Server) syncSched(id string, d flowDoc, enabled bool) {
	s.db.Exec(`DELETE FROM flow_sched WHERE flow=?`, id)
	for _, n := range d.Nodes {
		if kind, min, wd, hrs, bad := schedOf(n.Cfg); enabled && n.Type == "trigger.schedule" && bad == "" {
			s.db.Exec(`INSERT INTO flow_sched(flow,node,next) VALUES(?,?,?)`, id, n.ID, nextRun(kind, min, wd, hrs, time.Now()))
		}
	}
}

func (s *Server) handleFlows(w http.ResponseWriter, r *http.Request) {
	type view struct {
		ID        string          `json:"id"`
		Name      string          `json:"name"`
		Doc       json.RawMessage `json:"doc"`
		Enabled   bool            `json:"enabled"`
		Version   int             `json:"version"`
		Legacy    bool            `json:"legacy"`
		LastState string          `json:"lastState"`
		LastRun   int64           `json:"lastRun"`
		NextRun   int64           `json:"nextRun"`
	}
	out := []view{}
	rows, _ := s.db.Query(`SELECT id,name,doc,enabled,version,legacy_id,
		COALESCE((SELECT state FROM flow_runs r WHERE r.flow=flows.id AND r.test=0 ORDER BY started DESC LIMIT 1),''),
		COALESCE((SELECT started FROM flow_runs r WHERE r.flow=flows.id AND r.test=0 ORDER BY started DESC LIMIT 1),0),
		COALESCE((SELECT MIN(next) FROM flow_sched WHERE flow=flows.id AND next>0),0) FROM flows ORDER BY name`)
	for rows != nil && rows.Next() {
		var v view
		var doc, leg string
		var en int
		rows.Scan(&v.ID, &v.Name, &doc, &en, &v.Version, &leg, &v.LastState, &v.LastRun, &v.NextRun)
		v.Doc, v.Enabled, v.Legacy = json.RawMessage(doc), en == 1, leg != ""
		out = append(out, v)
	}
	if rows != nil {
		rows.Close()
	}
	writeJSON(w, 200, out)
}

func (s *Server) handleSaveFlow(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID, Name string
		Doc      flowDoc
		Enabled  bool
		Version  int
		Confirm  bool
	}
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
	if !readJSON(r, &in) {
		http.Error(w, "bad request (a flow must be under 256 KB)", 400)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	old, exists := s.loadFlow(in.ID)
	bad, risky := s.validateFlow(in.Doc)
	var n int
	switch {
	case in.Name == "" || len(in.Name) > 60:
		bad = "need a name (max 60 characters)"
	case bad != "":
	case risky && !in.Confirm:
		bad = "this flow has a risky script or a step that runs without asking: it can only be saved with an explicit confirm"
	case exists && old.Version != in.Version:
		http.Error(w, "this flow was changed somewhere else: reload the page, then make your change again", 409)
		return
	case !exists && s.db.QueryRow(`SELECT COUNT(*) FROM flows`).Scan(&n) == nil && n >= maxFlows:
		bad = "too many flows (max 200)"
	}
	if bad != "" {
		http.Error(w, bad, 400)
		return
	}
	doc, _ := json.Marshal(in.Doc)
	id, ver := in.ID, old.Version+1
	if !exists {
		id, ver = randToken(6), 1
		_, err := s.db.Exec(`INSERT INTO flows(id,name,doc,enabled,version,created,updated) VALUES(?,?,?,?,1,?,?)`, id, in.Name, string(doc), b2i(in.Enabled), now(), now())
		if err != nil {
			http.Error(w, "that name is already used by another flow", 400)
			return
		}
	} else if _, err := s.db.Exec(`UPDATE flows SET name=?,doc=?,enabled=?,version=?,updated=? WHERE id=?`, in.Name, string(doc), b2i(in.Enabled), ver, now(), id); err != nil {
		http.Error(w, "that name is already used by another flow", 400)
		return
	}
	s.syncSched(id, in.Doc, in.Enabled)
	for _, n := range in.Doc.Nodes {
		if s.destructive(n.Type, n.Cfg) && n.Cfg["noAsk"] == true {
			s.audit(user(r), "flow.noask", fmt.Sprintf("%s (%s): step %s runs without asking", in.Name, id, n.ID), clientIP(r))
		}
	}
	s.audit(user(r), "flow.save", fmt.Sprintf("%s (%s) %d step(s) enabled=%v", in.Name, id, len(in.Doc.Nodes), in.Enabled), clientIP(r))
	writeJSON(w, 200, map[string]any{"id": id, "version": ver})
}

func (s *Server) handleToggleFlow(w http.ResponseWriter, r *http.Request) {
	var in struct{ Enabled bool }
	f, ok := s.loadFlow(r.PathValue("id"))
	if !readJSON(r, &in) || !ok {
		http.Error(w, "not found", 404)
		return
	}
	var d flowDoc
	json.Unmarshal([]byte(f.Doc), &d)
	s.db.Exec(`UPDATE flows SET enabled=?,version=version+1 WHERE id=?`, b2i(in.Enabled), f.ID)
	s.syncSched(f.ID, d, in.Enabled)
	s.audit(user(r), "flow.toggle", fmt.Sprintf("%s enabled=%v", f.Name, in.Enabled), clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleDeleteFlow(w http.ResponseWriter, r *http.Request) {
	f, ok := s.loadFlow(r.PathValue("id"))
	if !ok {
		http.Error(w, "not found", 404)
		return
	}
	s.db.Exec(`DELETE FROM flow_node_runs WHERE run IN (SELECT id FROM flow_runs WHERE flow=?)`, f.ID)
	s.db.Exec(`DELETE FROM flow_runs WHERE flow=?`, f.ID)
	s.db.Exec(`DELETE FROM flow_sched WHERE flow=?`, f.ID)
	s.db.Exec(`DELETE FROM flows WHERE id=?`, f.ID)
	s.db.Exec(`DELETE FROM flow_state WHERE key LIKE ? OR (key LIKE 'whh|%' AND val LIKE ?) OR key LIKE ?`, "wh|"+f.ID+"|%", f.ID+"|%", "e|"+f.ID+"|%")
	if f.Legacy != "" { // the old scheduler takes this job back: start its clock from now so it does not fire at once
		for _, a := range s.loadAutomations(`WHERE id=? AND enabled=1`, f.Legacy) {
			var h, m int
			fmt.Sscanf(a.At, "%d:%d", &h, &m)
			s.db.Exec(`UPDATE automations SET next_run=? WHERE id=?`, nextRun(a.Kind, h*60+m, a.Weekday, a.Hours, time.Now()), a.ID)
		}
	} else {
		s.db.Exec(`DELETE FROM alert_state WHERE kind=?`, "flow:"+f.ID)
	}
	s.audit(user(r), "flow.delete", f.Name, clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleRunFlow(w http.ResponseWriter, r *http.Request)  { s.runFlowHTTP(w, r, false) }
func (s *Server) handleTestFlow(w http.ResponseWriter, r *http.Request) { s.runFlowHTTP(w, r, true) }

func (s *Server) runFlowHTTP(w http.ResponseWriter, r *http.Request, test bool) {
	var in struct {
		Trigger string
		Doc     *flowDoc // test only: the unsaved draft from the editor
	}
	f, ok := s.loadFlow(r.PathValue("id"))
	if r.PathValue("id") == "draft" && test {
		f, ok = flowRow{ID: "draft", Name: "(unsaved)", Doc: "{}"}, true
	}
	if !ok || !readJSON(r, &in) {
		http.Error(w, "not found", 404)
		return
	}
	if test && in.Doc != nil {
		if bad, _ := s.validateFlow(*in.Doc); bad != "" {
			http.Error(w, bad, 400)
			return
		}
		b, _ := json.Marshal(in.Doc)
		f.Doc = string(b)
	}
	run, msg := s.startFlowRun(f, in.Trigger, user(r), test)
	if msg != "" {
		http.Error(w, msg, 409)
		return
	}
	act := "flow.run"
	if test {
		act = "flow.test"
	}
	s.audit(user(r), act, f.Name, clientIP(r))
	writeJSON(w, 200, map[string]string{"run": run})
}

func (s *Server) handleStopFlow(w http.ResponseWriter, r *http.Request) {
	f, ok := s.loadFlow(r.PathValue("id"))
	if !ok {
		http.Error(w, "not found", 404)
		return
	}
	rows, _ := s.db.Query(`SELECT id FROM flow_runs WHERE flow=? AND state IN ('running','waiting')`, f.ID)
	var ids []string
	for rows != nil && rows.Next() {
		var id string
		rows.Scan(&id)
		ids = append(ids, id)
	}
	if rows != nil {
		rows.Close()
	}
	for _, id := range ids { // commands already sent finish by themselves
		s.db.Exec(`UPDATE flow_node_runs SET state='skipped',finished=? WHERE run=? AND state IN ('running','waiting')`, now(), id)
		s.db.Exec(`UPDATE flow_runs SET state='cancelled',finished=? WHERE id=?`, now(), id)
	}
	s.audit(user(r), "flow.stop", f.Name, clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleFlowRuns(w http.ResponseWriter, r *http.Request) {
	out := []map[string]any{}
	rows, _ := s.db.Query(`SELECT id,state,actor,started,finished,test FROM flow_runs WHERE flow=? ORDER BY started DESC, rowid DESC LIMIT ?`, r.PathValue("id"), keepRuns)
	for rows != nil && rows.Next() {
		var id, st, actor string
		var a, b int64
		var t int
		rows.Scan(&id, &st, &actor, &a, &b, &t)
		out = append(out, map[string]any{"id": id, "state": st, "actor": actor, "started": a, "finished": b, "test": t == 1})
	}
	if rows != nil {
		rows.Close()
	}
	writeJSON(w, 200, out)
}

func (s *Server) handleFlowRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("run")
	var st, flow, actor string
	var a, b int64
	var t int
	if s.db.QueryRow(`SELECT flow,state,actor,started,finished,test FROM flow_runs WHERE id=?`, id).Scan(&flow, &st, &actor, &a, &b, &t) != nil {
		http.Error(w, "not found", 404)
		return
	}
	writeJSON(w, 200, map[string]any{"id": id, "flow": flow, "state": st, "actor": actor, "started": a, "finished": b, "test": t == 1, "nodes": s.loadNodeRuns(id)})
}

func (s *Server) loadNodeRuns(run string) map[string]*nodeRun {
	out := map[string]*nodeRun{}
	rows, _ := s.db.Query(`SELECT node,state,until,out,started,finished FROM flow_node_runs WHERE run=?`, run)
	for rows != nil && rows.Next() {
		var id, o string
		n := &nodeRun{}
		rows.Scan(&id, &n.State, &n.Until, &o, &n.Started, &n.Finished)
		json.Unmarshal([]byte(o), &n.Out)
		out[id] = n
	}
	if rows != nil {
		rows.Close()
	}
	return out
}

func (s *Server) saveNodeRun(run, node string, n *nodeRun) {
	o, _ := json.Marshal(n.Out)
	if len(o) > 20000 { // same cap as command output
		n.Out.Stdout = ""
		o, _ = json.Marshal(n.Out)
	}
	s.db.Exec(`INSERT INTO flow_node_runs(run,node,state,until,out,started,finished) VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(run,node) DO UPDATE SET state=excluded.state,until=excluded.until,out=excluded.out,finished=excluded.finished`, run, node, n.State, n.Until, string(o), n.Started, n.Finished)
}

// startFlowRun begins a run at a trigger node (the first manual one when trigger is empty). It returns the run id or a plain refusal.
func (s *Server) startFlowRun(f flowRow, trigger, actor string, test bool, why ...string) (string, string) {
	var d flowDoc
	json.Unmarshal([]byte(f.Doc), &d)
	for _, n := range d.Nodes {
		if strings.HasPrefix(n.Type, "trigger.") && (n.ID == trigger || (trigger == "" && (n.Type == "trigger.manual" || trigger == ""))) {
			trigger = n.ID
			if n.Type == "trigger.manual" {
				break
			}
		}
	}
	found := false
	for _, n := range d.Nodes {
		found = found || (n.ID == trigger && strings.HasPrefix(n.Type, "trigger."))
	}
	var active int
	s.db.QueryRow(`SELECT COUNT(*) FROM flow_runs WHERE flow=? AND state IN ('running','waiting')`, f.ID).Scan(&active)
	switch {
	case !found:
		return "", "this flow has no trigger to start from"
	case active > 0:
		return "", "this flow is still running"
	}
	id := randToken(8)
	s.db.Exec(`INSERT INTO flow_runs(id,flow,flow_version,doc,trigger,actor,state,started,test) VALUES(?,?,?,?,?,?,'running',?,?)`, id, f.ID, f.Version, f.Doc, trigger, actor, now(), b2i(test))
	s.saveNodeRun(id, trigger, &nodeRun{State: "ok", Started: now(), Finished: now(), Out: nodeOut{Port: "next", Ok: true, Text: strings.Join(append([]string{"started by " + actor}, why...), ": ")}})
	s.advanceRun(id)
	return id, ""
}

// advanceFlows is called by the ticker: it starts schedules that are due, then moves every active run forward.
func (s *Server) advanceFlows() {
	s.pollApprovals()
	s.pollFlowTriggers()
	type due struct{ flow, node string }
	var ds []due
	rows, _ := s.db.Query(`SELECT s.flow,s.node FROM flow_sched s JOIN flows f ON f.id=s.flow WHERE f.enabled=1 AND s.next>0 AND s.next<=?`, now())
	for rows != nil && rows.Next() {
		var d due
		rows.Scan(&d.flow, &d.node)
		ds = append(ds, d)
	}
	if rows != nil {
		rows.Close()
	}
	for _, x := range ds {
		f, ok := s.loadFlow(x.flow)
		if !ok {
			continue
		}
		var d flowDoc
		json.Unmarshal([]byte(f.Doc), &d)
		for _, n := range d.Nodes {
			if n.ID == x.node {
				kind, min, wd, hrs, _ := schedOf(n.Cfg)
				s.db.Exec(`UPDATE flow_sched SET next=? WHERE flow=? AND node=?`, nextRun(kind, min, wd, hrs, time.Now()), x.flow, x.node)
			}
		}
		s.fireFlow(f, x.node, "")
	}
	var ids []string
	rows, _ = s.db.Query(`SELECT id FROM flow_runs WHERE state IN ('running','waiting')`)
	for rows != nil && rows.Next() {
		var id string
		rows.Scan(&id)
		ids = append(ids, id)
	}
	if rows != nil {
		rows.Close()
	}
	for _, id := range ids {
		s.advanceRun(id)
	}
}

func (s *Server) flowAlert(f flowRow, machine, detail string, firing bool) {
	kind, label := "flow:"+f.ID, "flow step failed"
	if f.Legacy != "" { // same kind as before the move, so existing alert state, mutes and dismissals carry over
		kind, label = "auto:"+f.Legacy, "scheduled run failed"
	}
	s.raise(machine, f.Name, cond{Kind: kind, Label: label, Detail: detail, Firing: firing, Known: true}, now())
}

// advanceRun moves one run as far as it can go right now: polls running commands and timers, starts every node whose
// incoming wire has fired, marks nodes that can no longer run as skipped, and closes the run when nothing is left.
func (s *Server) advanceRun(id string) {
	var flow, docs, state, actor string
	var test int
	if s.db.QueryRow(`SELECT flow,doc,state,actor,test FROM flow_runs WHERE id=?`, id).Scan(&flow, &docs, &state, &actor, &test) != nil || (state != "running" && state != "waiting") {
		return
	}
	f, ok := s.loadFlow(flow)
	if !ok {
		s.db.Exec(`UPDATE flow_runs SET state='cancelled',finished=? WHERE id=?`, now(), id)
		return
	}
	var d flowDoc
	json.Unmarshal([]byte(docs), &d)
	nr, dry := s.loadNodeRuns(id), test == 1
	for pass := 0; pass <= len(d.Nodes); pass++ {
		changed := false
		for _, n := range d.Nodes {
			if cur := nr[n.ID]; cur != nil {
				if (cur.State == "running" || cur.State == "waiting") && s.pollNode(f, cur, dry) {
					s.saveNodeRun(id, n.ID, cur)
					changed = true
				}
				continue
			}
			ready, live := false, false
			for _, e := range d.Edges {
				if e.To != n.ID {
					continue
				}
				src := nr[e.From]
				switch {
				case src == nil || src.State == "running" || src.State == "waiting":
					live = true
				case src.Out.Port == e.Out && (src.State == "ok" || src.State == "failed"):
					ready = true
				}
			}
			switch {
			case ready:
				nr[n.ID] = s.startNode(f, d, n, nr, dry, actor, id)
			case !live:
				nr[n.ID] = &nodeRun{State: "skipped", Started: now(), Finished: now(), Out: nodeOut{Text: "not reached"}}
			default:
				continue
			}
			s.saveNodeRun(id, n.ID, nr[n.ID])
			changed = true
		}
		if !changed {
			break
		}
	}
	active, waiting, unhandled := false, false, false
	for _, n := range d.Nodes {
		c := nr[n.ID]
		switch {
		case c == nil:
		case c.State == "running":
			active = true
		case c.State == "waiting":
			waiting = true
		case c.State == "failed":
			handled := false
			for _, e := range d.Edges {
				handled = handled || (e.From == n.ID && e.Out == "fail")
			}
			unhandled = unhandled || !handled
		}
	}
	st := "ok"
	for _, n := range d.Nodes { // the history says which way an approval went
		if c := nr[n.ID]; c != nil && c.State == "failed" && (c.Out.Answer == "denied" || c.Out.Answer == "timeout") {
			unhandled = true
			st = map[string]string{"denied": "denied", "timeout": "timed out"}[c.Out.Answer]
		}
	}
	switch {
	case active:
		st = "running"
	case waiting:
		st = "waiting"
	case unhandled && st == "ok":
		st = "failed"
	}
	if st == "running" || st == "waiting" {
		s.db.Exec(`UPDATE flow_runs SET state=? WHERE id=?`, st, id)
		return
	}
	s.db.Exec(`UPDATE flow_runs SET state=?,finished=? WHERE id=?`, st, now(), id)
	s.db.Exec(`DELETE FROM flow_node_runs WHERE run IN (SELECT id FROM flow_runs WHERE flow=? ORDER BY started DESC, rowid DESC LIMIT -1 OFFSET ?)`, flow, keepRuns)
	s.db.Exec(`DELETE FROM flow_runs WHERE id IN (SELECT id FROM flow_runs WHERE flow=? ORDER BY started DESC, rowid DESC LIMIT -1 OFFSET ?)`, flow, keepRuns)
	s.db.Exec(`DELETE FROM flow_approvals WHERE run NOT IN (SELECT id FROM flow_runs)`)
}

func (s *Server) machineName(mid string) string {
	var n string
	if s.db.QueryRow(`SELECT name FROM machines WHERE id=?`, mid).Scan(&n) != nil {
		return mid
	}
	return n
}

func finished(state string) *nodeRun {
	return &nodeRun{State: state, Started: now(), Finished: now()}
}

func failNode(text string) *nodeRun {
	n := finished("failed")
	n.Out = nodeOut{Port: "fail", Text: text, Exit: -1}
	return n
}

func okNode(port, text string) *nodeRun {
	n := finished("ok")
	n.Out = nodeOut{Port: port, Ok: true, Text: text}
	return n
}

// startNode runs one node. dry (a Test run) never changes anything: scripts and waits are shown as "would run".
func (s *Server) startNode(f flowRow, d flowDoc, n flowNode, nr map[string]*nodeRun, dry bool, actor, run string) *nodeRun {
	c := n.Cfg
	if c["disabled"] == true && !strings.HasPrefix(n.Type, "trigger.") { // switched off in the editor: do nothing, let the wire pass through its first port
		return okNode(flowPorts[n.Type][0], "disabled, passed through")
	}
	switch n.Type {
	case "action.script":
		sc := s.loadScripts(`WHERE id=?`, cfgStr(c, "script"))
		if len(sc) == 0 {
			if !dry {
				s.flowAlert(f, "global", "script was deleted", true)
			}
			return failNode("script was deleted")
		}
		if !dry && s.destructive(n.Type, c) && c["noAsk"] != true && !s.approvedBefore(d, nr, n.ID) {
			s.flowAlert(f, "global", "a risky script had no approval before it", true)
			return failNode("not run: nobody approved this risky script (add an Ask first step before it)")
		}
		targets := s.expandTargets(cfgStrs(c, "targets"))
		if len(targets) == 0 {
			if !dry {
				s.flowAlert(f, "global", "no machines (the group is empty or gone)", true)
			}
			return failNode("no machines (the group is empty or gone)")
		}
		run := &nodeRun{State: "running", Started: now()}
		for _, mid := range targets {
			if dry {
				run.Out.Machines = append(run.Out.Machines, machRes{ID: mid, Name: s.machineName(mid), State: "would run"})
				continue
			}
			name, cmd, msg := s.runScriptOn("flow:"+f.Name, "", sc[0], mid, cfgStr(c, "param"))
			if msg != "" {
				s.flowAlert(f, mid, msg, true)
				run.Out.Machines = append(run.Out.Machines, machRes{ID: mid, Name: name, State: "refused", Exit: -1, Detail: msg})
				continue
			}
			run.Out.Machines = append(run.Out.Machines, machRes{ID: mid, Name: name, Cmd: cmd, State: "running"})
		}
		if dry {
			run = okNode("ok", fmt.Sprintf("TEST: would run \"%s\" on %d machine(s)", sc[0].Name, len(targets)))
			run.Out.Machines = nil
			for _, mid := range targets {
				run.Out.Machines = append(run.Out.Machines, machRes{ID: mid, Name: s.machineName(mid), State: "would run"})
			}
			return run
		}
		s.pollNode(f, run, dry) // a refused machine (or a send failure) may settle it straight away
		return run
	case "action.community":
		if !dry && s.destructive(n.Type, c) && c["noAsk"] != true && !s.approvedBefore(d, nr, n.ID) {
			s.flowAlert(f, "global", "a community script had no approval before it", true)
			return failNode("not run: nobody approved this community script (add an Ask first step before it)")
		}
		return s.startCommunity(f, n, dry)
	case "action.telegram":
		text := strings.ReplaceAll(cfgStr(c, "text"), "{flow}", f.Name)
		for _, x := range d.Nodes { // {event}: what started the run (a service stopped, a machine came online ...)
			if r := nr[x.ID]; r != nil && strings.HasPrefix(x.Type, "trigger.") && r.Out.Text != "" {
				text = strings.ReplaceAll(text, "{event}", r.Out.Text)
			}
		}
		var names []string
		for _, x := range nr {
			for _, m := range x.Out.Machines {
				names = append(names, m.Name)
			}
		}
		text = strings.ReplaceAll(text, "{machines}", strings.Join(names, ", "))
		text = flowTplRe.ReplaceAllStringFunc(text, func(m string) string {
			p := flowTplRe.FindStringSubmatch(m)
			x := nr[p[1]]
			if x == nil {
				return "?"
			}
			switch p[2] {
			case "exit":
				return strconv.Itoa(x.Out.Exit)
			case "ok":
				return strconv.FormatBool(x.Out.Ok)
			case "stdout":
				return short(x.Out.Stdout, 300)
			}
			return x.State
		})
		if dry {
			text = "[TEST] " + text
		}
		chans := pickChannels(s.loadChannels(), c)
		res := ""
		if s.notify != nil { // tests replace sending, as notifyKind does
			res = s.notify(short(text, 1000))
		} else {
			res = s.sendTo(chans, short(text, 1000))
		}
		if !strings.HasPrefix(res, "sent") {
			if !dry {
				s.flowAlert(f, "global", res, true)
			}
			return failNode(res)
		}
		s.flowAlert(f, "global", "", false)
		return okNode("ok", "sent: "+short(text, 120))
	case "action.wait":
		secs := cfgInt(c, "seconds")
		if dry {
			return okNode("next", fmt.Sprintf("TEST: would wait %d s", secs))
		}
		return &nodeRun{State: "waiting", Started: now(), Until: now() + int64(secs), Out: nodeOut{Text: fmt.Sprintf("waiting %d s", secs)}}
	case "logic.approval":
		return s.startApproval(f, d, n, run, dry)
	case "action.service", "action.power", "action.wake", "action.updates", "action.compose":
		if !dry && s.destructive(n.Type, c) && c["noAsk"] != true && !s.approvedBefore(d, nr, n.ID) {
			s.flowAlert(f, "global", "a step that changes machines had no approval before it", true)
			return failNode("not run: nobody approved this flow's destructive step (add an Ask first step before it)")
		}
		return s.startMachineAction(f, n, dry)
	case "logic.machine":
		res, text := s.evalMachine(c)
		return okNode(map[bool]string{true: "true", false: "false"}[res], text)
	case "logic.condition":
		ref, val := nr[cfgStr(c, "node")], cfgStr(c, "value")
		res, why := false, "that step did not run"
		if ref != nil && (ref.State == "ok" || ref.State == "failed") {
			switch cfgStr(c, "test") {
			case "ok":
				res = ref.State == "ok" && ref.Out.Ok
			case "failed":
				res = ref.State == "failed"
			case "exit_is":
				res = strconv.Itoa(ref.Out.Exit) == val
			case "exit_not":
				res = strconv.Itoa(ref.Out.Exit) != val
			case "contains":
				res = strings.Contains(strings.ToLower(ref.Out.Stdout), strings.ToLower(val))
			}
			why = "the test"
		}
		p := "false"
		if res {
			p = "true"
		}
		return okNode(p, fmt.Sprintf("%s: %v", why, res))
	}
	return okNode("next", "")
}

// pollNode checks a running script's commands, or a wait timer. It reports whether the node changed.
func (s *Server) pollNode(f flowRow, cur *nodeRun, dry bool) bool {
	if cur.State == "waiting" && cur.Out.Ref != "" {
		return s.pollApproval(f, cur)
	}
	if cur.State == "waiting" {
		if now() < cur.Until {
			return false
		}
		*cur = *okNode("next", "waited")
		return true
	}
	changed := false
	for i, m := range cur.Out.Machines {
		if m.State != "running" {
			continue
		}
		var state, detail, so, se string
		var exit, timeout int
		var created int64
		if strings.HasPrefix(m.Cmd, "cs:") { // a community script on a Proxmox host (an in-memory run)
			state, exit, detail, so = csJobState(m.Cmd)
			if state == "running" {
				continue
			}
		} else if s.db.QueryRow(`SELECT state,exit,detail,stdout,stderr,timeout,created FROM commands WHERE id=?`, m.Cmd).Scan(&state, &exit, &detail, &so, &se, &timeout, &created) != nil {
			state, exit, detail = "failed", -1, "command record is gone"
		} else if state == "running" {
			if now()-created <= int64(timeout)+30 {
				continue
			}
			state, exit, detail = "failed", -1, "no answer from the machine"
		}
		ok := state == "done" && exit == 0
		m.State, m.Exit, m.Detail = "done", exit, short(strings.TrimSpace(detail+" "+short(se+" "+so, 100)), 200)
		if !ok {
			m.State = "failed"
		}
		cur.Out.Machines[i], changed = m, true
		cur.Out.Stdout += short(so, 1500) + short(se, 500)
		s.flowAlert(f, m.ID, fmt.Sprintf("exit %d %s", exit, m.Detail), !ok)
	}
	for _, m := range cur.Out.Machines {
		if m.State == "running" {
			return changed
		}
	}
	bad := 0
	for _, m := range cur.Out.Machines {
		if m.State != "done" {
			bad++
			if cur.Out.Exit == 0 {
				cur.Out.Exit = m.Exit
			}
		}
	}
	cur.Finished, cur.Out.Ok = now(), bad == 0
	cur.State, cur.Out.Port, cur.Out.Text = "ok", "ok", fmt.Sprintf("%d machine(s) ok", len(cur.Out.Machines))
	if bad > 0 {
		cur.State, cur.Out.Port, cur.Out.Text = "failed", "fail", fmt.Sprintf("%d of %d machine(s) failed or refused", bad, len(cur.Out.Machines))
	}
	return true
}

// migrateAutomations turns each old automation into a two-node flow (schedule -> run script) with the same timing.
// It is safe to run on every start: an automation already moved (its id is some flow's legacy_id) is skipped.
// The old tables are left as they are; the old scheduler skips moved automations (see runDueAutomations).
func (s *Server) migrateAutomations() {
	moved := 0
	for _, a := range s.loadAutomations("") {
		var n int
		if s.db.QueryRow(`SELECT COUNT(*) FROM flows WHERE legacy_id=?`, a.ID).Scan(&n); n > 0 {
			continue
		}
		var h, m int
		fmt.Sscanf(a.At, "%d:%d", &h, &m)
		scfg := map[string]any{"script": a.Script, "param": a.Param, "targets": a.Machines}
		if sc := s.loadScripts(`WHERE id=?`, a.Script); len(sc) == 1 && sc[0].Risky {
			scfg["noAsk"] = true // it was confirmed when the automation was saved; keeps running as before
		}
		doc, _ := json.Marshal(flowDoc{
			Nodes: []flowNode{
				{ID: "n1", Type: "trigger.schedule", X: 80, Y: 60, Cfg: map[string]any{"kind": a.Kind, "at": a.At, "weekday": a.Weekday, "hours": a.Hours}},
				{ID: "n2", Type: "action.script", X: 380, Y: 60, Cfg: scfg}},
			Edges: []flowEdge{{From: "n1", Out: "next", To: "n2"}}})
		tx, err := s.db.Begin()
		if err != nil {
			return
		}
		id, name := randToken(6), a.Name
		if tx.QueryRow(`SELECT COUNT(*) FROM flows WHERE name=?`, name).Scan(&n); n > 0 {
			name += " (automation)"
		}
		_, err = tx.Exec(`INSERT INTO flows(id,name,doc,enabled,version,created,updated,legacy_id) VALUES(?,?,?,?,1,?,?,?)`, id, name, string(doc), b2i(a.Enabled), now(), now(), a.ID)
		if err == nil && a.Enabled {
			next := a.NextRun
			if next <= 0 {
				next = nextRun(a.Kind, h*60+m, a.Weekday, a.Hours, time.Now())
			}
			_, err = tx.Exec(`INSERT INTO flow_sched(flow,node,next) VALUES(?,'n1',?)`, id, next) // next_run kept: nothing fires twice or is skipped
		}
		if err == nil && a.LastRun > 0 { // the old last result becomes the first history row
			st := "ok"
			if a.LastState == "failed" {
				st = "failed"
			}
			_, err = tx.Exec(`INSERT INTO flow_runs(id,flow,flow_version,doc,trigger,actor,state,started,finished) VALUES(?,?,1,?,'n1','migrated',?,?,?)`, randToken(8), id, string(doc), st, a.LastRun, a.LastRun)
		}
		if err != nil {
			tx.Rollback()
			continue
		}
		tx.Commit()
		moved++
	}
	if moved > 0 {
		s.audit("system", "flows.migrate", fmt.Sprintf("%d automation(s) became flows", moved), "")
	}
}

var _ = sql.ErrNoRows
