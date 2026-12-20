package server

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/hast3/tether/internal/proto"
)

func flowFixture(t *testing.T) (*Server, string, *int) {
	s := testServer(t)
	tasks := new(int)
	s.db.Exec(`INSERT INTO machines(id,name,os,key_hash,created,last_seen) VALUES('m1','pc-1','linux','k',1,?)`, now())
	s.liveState["m1"] = &live{hello: proto.Hello{Version: "0.0.10"}, send: func(proto.Msg) error { *tasks++; return nil }}
	s.notify = func(string) string { return "sent" }
	return s, s.loadScripts(`WHERE name=?`, "Show disk space")[0].ID, tasks
}

func flowDocFor(script string) flowDoc {
	return flowDoc{Nodes: []flowNode{
		{ID: "t", Type: "trigger.manual"},
		{ID: "a", Type: "action.script", Cfg: map[string]any{"script": script, "targets": []any{"m1"}}},
		{ID: "c", Type: "logic.condition", Cfg: map[string]any{"node": "a", "test": "ok"}},
		{ID: "y", Type: "action.telegram", Cfg: map[string]any{"text": "ok {a.exit}"}},
		{ID: "n", Type: "action.telegram", Cfg: map[string]any{"text": "bad"}}},
		Edges: []flowEdge{{"t", "next", "a"}, {"a", "ok", "c"}, {"a", "fail", "c"}, {"c", "true", "y"}, {"c", "false", "n"}}}
}

func TestMigrationKeepsTimingAndIsRepeatable(t *testing.T) {
	s, sc, _ := flowFixture(t)
	s.db.Exec(`INSERT INTO automations(id,name,script,machines,kind,hours,enabled,next_run,created) VALUES('a1','disk',?,'m1','hours',6,1,12345,1)`, sc)
	s.migrateAutomations()
	s.migrateAutomations()
	var n int
	var next int64
	s.db.QueryRow(`SELECT COUNT(*) FROM flows WHERE legacy_id='a1'`).Scan(&n)
	s.db.QueryRow(`SELECT next FROM flow_sched`).Scan(&next)
	if n != 1 || next != 12345 {
		t.Fatalf("flows=%d next=%d", n, next)
	}
	f, _ := s.loadFlow(func() string { var id string; s.db.QueryRow(`SELECT id FROM flows`).Scan(&id); return id }())
	var d flowDoc
	json.Unmarshal([]byte(f.Doc), &d)
	if bad, _ := s.validateFlow(d); bad != "" || len(d.Nodes) != 2 {
		t.Fatal(bad)
	}
	s.db.Exec(`UPDATE flow_sched SET next=1`)
	s.db.Exec(`UPDATE automations SET next_run=1`)
	s.runDueAutomations() // the old scheduler must leave a moved automation alone
	s.db.QueryRow(`SELECT COUNT(*) FROM automation_runs`).Scan(&n)
	if n != 0 {
		t.Fatal("old scheduler ran a migrated automation")
	}
}

func TestFlowRunBranchesAndTestModeSendsNothing(t *testing.T) {
	s, sc, tasks := flowFixture(t)
	d := flowDocFor(sc)
	if bad, _ := s.validateFlow(d); bad != "" {
		t.Fatal(bad)
	}
	doc, _ := json.Marshal(d)
	s.db.Exec(`INSERT INTO flows(id,name,doc,enabled,version,created,updated) VALUES('f1','x',?,0,1,1,1)`, string(doc))
	f, _ := s.loadFlow("f1")
	run, msg := s.startFlowRun(f, "", "tester", true) // Test: nothing is sent
	if msg != "" || *tasks != 0 {
		t.Fatal(msg, *tasks)
	}
	if nr := s.loadNodeRuns(run); nr["a"].Out.Machines[0].State != "would run" || nr["y"] == nil {
		t.Fatalf("%+v", nr["a"])
	}
	run, _ = s.startFlowRun(f, "", "tester", false)
	if *tasks != 1 {
		t.Fatal("script not sent through dispatch")
	}
	var cmd string
	s.db.QueryRow(`SELECT id FROM commands ORDER BY created DESC LIMIT 1`).Scan(&cmd)
	s.finishCommand("m1", &proto.TaskResult{ID: cmd, State: "done", Exit: 3, Stderr: "boom"})
	s.advanceFlows()
	nr := s.loadNodeRuns(run)
	if nr["a"].State != "failed" || nr["n"].State != "ok" || nr["y"].State != "skipped" {
		t.Fatalf("a=%s n=%s y=%s", nr["a"].State, nr["n"].State, nr["y"].State)
	}
	var st string
	s.db.QueryRow(`SELECT state FROM flow_runs WHERE id=?`, run).Scan(&st)
	if st != "ok" { // the failure was wired onward, so the run counts as handled
		t.Fatal(st)
	}
}

func TestValidateFlowRefuses(t *testing.T) {
	s, sc, _ := flowFixture(t)
	d := flowDocFor(sc)
	d.Edges = append(d.Edges, flowEdge{"y", "ok", "a"}) // not a port of telegram? it is; makes a loop
	if bad, _ := s.validateFlow(d); !strings.Contains(bad, "loop") {
		t.Fatal(bad)
	}
	d = flowDocFor(sc)
	d.Nodes[1].Type = "action.docker"
	if bad, _ := s.validateFlow(d); bad == "" {
		t.Fatal("unknown (destructive) node type accepted")
	}
}

func TestFlowsNeverInsertCommandsDirectly(t *testing.T) {
	b, _ := os.ReadFile("flows.go")
	if strings.Contains(string(b), "INTO commands") {
		t.Fatal("flows.go must go through dispatch")
	}
}

func TestDisabledStepIsSkippedButWirePassesThrough(t *testing.T) {
	s, sc, tasks := flowFixture(t)
	d := flowDocFor(sc)
	d.Nodes[1].Cfg["disabled"] = true
	if bad, _ := s.validateFlow(d); bad != "" { // a disabled step is still checked like any other
		t.Fatal(bad)
	}
	doc, _ := json.Marshal(d)
	s.db.Exec(`INSERT INTO flows(id,name,doc,enabled,version,created,updated) VALUES('f2','y',?,0,1,1,1)`, string(doc))
	f, _ := s.loadFlow("f2")
	run, _ := s.startFlowRun(f, "", "tester", false)
	s.advanceFlows()
	nr := s.loadNodeRuns(run)
	if *tasks != 0 || nr["a"].State != "ok" || nr["y"].State != "ok" || nr["n"].State != "skipped" {
		t.Fatalf("tasks=%d a=%s y=%s n=%s", *tasks, nr["a"].State, nr["y"].State, nr["n"].State)
	}
}

func TestPickChannels(t *testing.T) {
	all := []channel{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	ids := func(l []channel) string {
		s := ""
		for _, x := range l {
			s += x.ID
		}
		return s
	}
	if g := ids(pickChannels(all, map[string]any{"channels": []any{"a", "c"}, "channel": "b"})); g != "ac" {
		t.Fatalf("two channels: %q", g)
	}
	if g := ids(pickChannels(all, map[string]any{"channel": "b"})); g != "b" {
		t.Fatalf("old single channel: %q", g)
	}
	if g := ids(pickChannels(all, map[string]any{"channel": ""})); g != "abc" {
		t.Fatalf("all: %q", g)
	}
}

func TestRiskyScriptNeedsAskFirstAndRunsAreRecorded(t *testing.T) {
	s, sc, tasks := flowFixture(t)
	newTG(t, s, "42")
	d := flowDocFor(sc)
	if bad, _ := s.validateFlow(d); bad != "" {
		t.Fatal("plain script refused:", bad)
	}
	s.db.Exec(`UPDATE scripts SET risky=1 WHERE id=?`, sc)
	if bad, _ := s.validateFlow(d); !strings.Contains(bad, "Ask first") {
		t.Fatalf("a risky script with no gate saved: %q", bad)
	}
	d.Nodes = append(d.Nodes, flowNode{ID: "q", Type: "logic.approval", Cfg: map[string]any{"channel": "tg1", "minutes": float64(5)}})
	d.Edges = []flowEdge{{"t", "next", "q"}, {"q", "next", "a"}, {"a", "ok", "c"}, {"a", "fail", "c"}, {"c", "true", "y"}, {"c", "false", "n"}}
	if bad, _ := s.validateFlow(d); bad != "" {
		t.Fatal("gated risky script refused:", bad)
	}
	// a saved flow that skips the gate still does not run the script
	doc, _ := json.Marshal(flowDocFor(sc))
	s.db.Exec(`INSERT INTO flows(id,name,doc,enabled,version,created,updated) VALUES('f2','skip',?,0,1,1,1)`, string(doc))
	f, _ := s.loadFlow("f2")
	run, _ := s.startFlowRun(f, "", "tester", false)
	if nr := s.loadNodeRuns(run); *tasks != 0 || nr["a"].State != "failed" {
		t.Fatalf("risky script ran without approval: tasks=%d state=%s", *tasks, nr["a"].State)
	}
	// a plain run records which script made the command
	s.db.Exec(`UPDATE scripts SET risky=0 WHERE id=?`, sc)
	s.startFlowRun(f, "", "tester", false)
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM commands WHERE script=? AND machine='m1'`, sc).Scan(&n)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/scripts/"+sc+"/runs", nil)
	req.SetPathValue("id", sc)
	s.handleScriptRuns(rec, req)
	if n != 1 || !strings.Contains(rec.Body.String(), `"machine":"m1"`) {
		t.Fatalf("history: n=%d %s", n, rec.Body.String())
	}
}
