package server

import (
	"encoding/json"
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
	cfg := map[string]any{"op": "reboot", "targets": []any{"m1"}}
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

	f := svcFlow(t, s, flowNode{ID: "a", Type: "action.service", Cfg: map[string]any{"kind": "service", "name": "nginx", "op": "restart", "targets": []any{"m1"}}})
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
