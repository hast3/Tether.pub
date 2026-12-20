package server

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/hast3/tether/internal/proto"
)

func svcFlow(t *testing.T, s *Server, nodes ...flowNode) flowRow {
	d := flowDoc{Nodes: append([]flowNode{{ID: "t", Type: "trigger.manual"}}, nodes...)}
	for _, n := range nodes {
		d.Edges = append(d.Edges, flowEdge{"t", "next", n.ID})
	}
	if bad, _ := s.validateFlow(d); bad != "" {
		t.Fatal(bad)
	}
	doc, _ := json.Marshal(d)
	s.db.Exec(`INSERT INTO flows(id,name,doc,enabled,version,created,updated) VALUES('f2','svc',?,1,1,1,1)`, string(doc))
	f, _ := s.loadFlow("f2")
	return f
}

func TestMachineNodesNeedConfirmAndGoThroughDispatch(t *testing.T) {
	s, _, tasks := flowFixture(t)
	cfg := map[string]any{"op": "reboot", "targets": []any{"m1"}, "noAsk": true}
	d := flowDoc{Nodes: []flowNode{{ID: "t", Type: "trigger.manual"}, {ID: "a", Type: "action.power", Cfg: cfg}}, Edges: []flowEdge{{"t", "next", "a"}}}
	if bad, _ := s.validateFlow(d); !strings.Contains(bad, "confirm") {
		t.Fatalf("reboot saved without a confirm: %q", bad)
	}
	cfg["confirmed"] = true
	if bad, _ := s.validateFlow(d); bad != "" {
		t.Fatal(bad)
	}
	d.Nodes[1] = flowNode{ID: "a", Type: "action.service", Cfg: map[string]any{"kind": "service", "name": "nginx", "op": "startup", "mode": "disabled", "targets": []any{"m1"}}}
	if bad, _ := s.validateFlow(d); !strings.Contains(bad, "confirm") {
		t.Fatalf("disable saved without a confirm: %q", bad)
	}
	d.Nodes[1].Cfg["name"] = "x; rm -rf /"
	d.Nodes[1].Cfg["confirmed"] = true
	if bad, _ := s.validateFlow(d); bad == "" {
		t.Fatal("service name with shell characters accepted")
	}
	d.Nodes[1] = flowNode{ID: "a", Type: "action.wake", Cfg: map[string]any{"mac": "nope", "targets": []any{"m1"}}}
	if bad, _ := s.validateFlow(d); bad == "" {
		t.Fatal("bad MAC accepted")
	}

	f := svcFlow(t, s, flowNode{ID: "a", Type: "action.service", Cfg: map[string]any{"kind": "service", "name": "nginx", "op": "restart", "targets": []any{"m1"}, "noAsk": true}})
	run, _ := s.startFlowRun(f, "", "tester", true)
	if *tasks != 0 || s.loadNodeRuns(run)["a"].Out.Machines[0].State != "would run" {
		t.Fatal("Test run sent something")
	}
	s.db.Exec(`DELETE FROM flow_runs`)
	run, _ = s.startFlowRun(f, "", "tester", false)
	var cmd, id string
	s.db.QueryRow(`SELECT id,cmd FROM commands`).Scan(&id, &cmd)
	if *tasks != 1 || cmd != "systemctl restart nginx" {
		t.Fatalf("sent %d: %q", *tasks, cmd)
	}
	s.finishCommand("m1", &proto.TaskResult{ID: id, State: "done", Exit: 0})
	s.advanceFlows()
	if nr := s.loadNodeRuns(run); nr["a"].State != "ok" {
		t.Fatal(nr["a"].State, nr["a"].Out.Text)
	}
}

func TestWindowsAndLinuxCommands(t *testing.T) {
	s, _, _ := flowFixture(t)
	svc := map[string]any{"kind": "service", "name": "Spooler", "op": "startup", "mode": "delayed"}
	if c, _, _ := s.machineCmd("action.service", svc, "m1", "windows"); c != "sc.exe config Spooler start= delayed-auto" {
		t.Fatal(c)
	}
	if _, _, bad := s.machineCmd("action.service", svc, "m1", "linux"); bad == "" {
		t.Fatal("delayed start accepted on Linux")
	}
	svc["mode"] = "manual"
	if c, _, _ := s.machineCmd("action.service", svc, "m1", "windows"); c != "Set-Service -Name 'Spooler' -StartupType Manual" {
		t.Fatal(c)
	}
	svc["kind"] = "docker"
	svc["op"] = "restart"
	if c, _, _ := s.machineCmd("action.service", svc, "m1", "linux"); c != "docker restart Spooler" {
		t.Fatal(c)
	}
	if c, _, _ := s.machineCmd("action.wake", map[string]any{"mac": "aa:bb:cc:dd:ee:ff"}, "m1", "linux"); !strings.Contains(c, "aabbccddeeff") {
		t.Fatal(c)
	}
}

func TestServiceTriggerFiresOnChangeNotOnFirstLook(t *testing.T) {
	s, _, _ := flowFixture(t)
	tr := flowNode{ID: "s", Type: "trigger.service", Cfg: map[string]any{"kind": "service", "name": "nginx", "event": "stopped", "every": float64(1), "targets": []any{"m1"}}}
	d := flowDoc{Nodes: []flowNode{tr, {ID: "g", Type: "action.telegram", Cfg: map[string]any{"text": "{event}"}}}, Edges: []flowEdge{{"s", "next", "g"}}}
	if bad, _ := s.validateFlow(d); bad != "" {
		t.Fatal(bad)
	}
	doc, _ := json.Marshal(d)
	s.db.Exec(`INSERT INTO flows(id,name,doc,enabled,version,created,updated) VALUES('f3','watch',?,1,1,1,1)`, string(doc))
	f, _ := s.loadFlow("f3")
	count := func() (n int) { s.db.QueryRow(`SELECT COUNT(*) FROM flow_runs`).Scan(&n); return }
	s.serviceSeen(f, tr, "m1", "stopped") // first look: baseline only
	if count() != 0 {
		t.Fatal("fired on the first look")
	}
	s.serviceSeen(f, tr, "m1", "running")
	s.serviceSeen(f, tr, "m1", "running")
	if count() != 0 {
		t.Fatal("fired on starting")
	}
	s.serviceSeen(f, tr, "m1", "failed")
	if count() != 1 {
		t.Fatal("no run when the service stopped")
	}
	var text string
	s.db.QueryRow(`SELECT out FROM flow_node_runs WHERE node='s'`).Scan(&text)
	if !strings.Contains(text, "nginx on pc-1 is failed") {
		t.Fatal(text)
	}
}

func TestFlowsxNeverInsertCommandsDirectly(t *testing.T) {
	b, _ := os.ReadFile("flowsx.go")
	if strings.Contains(string(b), "INTO commands") {
		t.Fatal("flowsx.go must go through dispatch")
	}
}

func runCount(s *Server) (n int) { s.db.QueryRow(`SELECT COUNT(*) FROM flow_runs`).Scan(&n); return }

func TestDiskTriggerFiresOnlyWhenCrossingTheLimit(t *testing.T) {
	s, _, _ := flowFixture(t)
	tr := flowNode{ID: "d", Type: "trigger.disk", Cfg: map[string]any{"pct": float64(90), "targets": []any{"m1"}}}
	f := evtFlow(t, s, tr)
	if bad, _ := s.validateFlow(flowDoc{Nodes: []flowNode{{ID: "d", Type: "trigger.disk", Cfg: map[string]any{"pct": float64(0), "targets": []any{"m1"}}}}}); bad == "" {
		t.Fatal("a 0% disk trigger was accepted")
	}
	set := func(used uint64) { s.liveState["m1"].stats.Disks = []proto.Disk{{Mount: "/", Used: used, Total: 100}} }
	set(95) // already over when the flow is turned on: baseline only
	s.pollEventTrigger(f, tr)
	set(50)
	s.pollEventTrigger(f, tr)
	if runCount(s) != 0 {
		t.Fatal("fired without crossing")
	}
	set(91)
	s.pollEventTrigger(f, tr)
	s.pollEventTrigger(f, tr)
	if runCount(s) != 1 {
		t.Fatalf("runs=%d", runCount(s))
	}
}

func TestAlertAndNewAgentTriggers(t *testing.T) {
	s, _, _ := flowFixture(t)
	at := flowNode{ID: "a", Type: "trigger.alert", Cfg: map[string]any{"kind": "disk"}}
	ag := flowNode{ID: "g", Type: "trigger.agent"}
	f := evtFlow(t, s, at, ag)
	s.pollEventTrigger(f, at)
	s.pollEventTrigger(f, ag)
	ins := func(kind, msg string) { s.db.Exec(`INSERT INTO alert_log(ts,machine,kind,msg,sent) VALUES(1,'m1',?,?,'')`, kind, msg) }
	ins("offline", "Tether: pc-1 - offline")           // other kind
	ins("flow:x", "Tether: flow failed")                // a flow's own failure must never loop
	ins("disk", "Tether: pc-1 recovered - disk full") // recovery is not an alert
	s.pollEventTrigger(f, at)
	if runCount(s) != 0 {
		t.Fatal("fired on the wrong alert")
	}
	ins("disk", "Tether: pc-1 - A disk is 90% full")
	s.pollEventTrigger(f, at)
	if runCount(s) != 1 {
		t.Fatal("no run for the disk alert")
	}
	s.db.Exec(`UPDATE flow_runs SET state='ok'`)
	s.db.Exec(`INSERT INTO machines(id,name,os,key_hash,created) VALUES('m2','new-box','linux','k',1)`)
	s.pollEventTrigger(f, ag)
	if runCount(s) != 2 {
		t.Fatal("no run for the new agent")
	}
}

func TestWebhookTokenIsHashedRevocableAndLimited(t *testing.T) {
	s, _, _ := flowFixture(t)
	f := evtFlow(t, s, flowNode{ID: "w", Type: "trigger.webhook"})
	mk := func(op string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/flows/"+f.ID+"/webhook/w?op="+op, nil)
		r.SetPathValue("id", f.ID)
		r.SetPathValue("node", "w")
		w := httptest.NewRecorder()
		s.handleHookToken(w, r)
		return w
	}
	call := func(tok string) int {
		r := httptest.NewRequest("POST", "/api/hook/"+tok, nil)
		r.SetPathValue("token", tok)
		w := httptest.NewRecorder()
		s.handleHook(w, r)
		return w.Code
	}
	var out map[string]string
	json.Unmarshal(mk("").Body.Bytes(), &out)
	tok := strings.TrimPrefix(out["path"], "/api/hook/")
	var raw int
	s.db.QueryRow(`SELECT COUNT(*) FROM flow_state WHERE key LIKE '%'||?||'%' OR val LIKE '%'||?||'%'`, tok, tok).Scan(&raw)
	if len(tok) < 30 || raw != 0 {
		t.Fatalf("token too short or stored in the clear: %q %d", tok, raw)
	}
	if call("wrong") != 404 || call(tok) != 200 || runCount(s) != 1 {
		t.Fatal("webhook did not start the flow")
	}
	s.db.Exec(`UPDATE flow_runs SET state='ok'`)
	for i := 0; i < 9; i++ {
		call(tok)
	}
	if call(tok) != 429 {
		t.Fatal("no rate limit")
	}
	mk("revoke")
	hookCalls.at = map[string][]int64{}
	if call(tok) != 404 {
		t.Fatal("revoked token still works")
	}
}

// evtFlow saves an enabled flow with the given triggers, each wired to one Notify step.
func evtFlow(t *testing.T, s *Server, trig ...flowNode) flowRow {
	d := flowDoc{Nodes: append(trig, flowNode{ID: "n", Type: "action.telegram", Cfg: map[string]any{"text": "x"}})}
	for _, n := range trig {
		d.Edges = append(d.Edges, flowEdge{n.ID, "next", "n"})
	}
	if bad, _ := s.validateFlow(d); bad != "" {
		t.Fatal(bad)
	}
	doc, _ := json.Marshal(d)
	s.db.Exec(`INSERT INTO flows(id,name,doc,enabled,version,created,updated) VALUES('f9','evt',?,1,1,1,1)`, string(doc))
	f, _ := s.loadFlow("f9")
	return f
}
