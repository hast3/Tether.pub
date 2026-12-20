package server

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/hast3/tether/internal/proto"
)

func composeDoc(noGate bool) flowDoc {
	d := gateDoc(noGate)
	d.Nodes[2] = flowNode{ID: "r", Type: "action.compose", Cfg: map[string]any{"template": "uptime-kuma", "name": "kuma", "health": "http://localhost:3001/", "wait": float64(30), "targets": []any{"m1"}}}
	return d
}

func TestDeployStackNeedsAskFirstAndValidInput(t *testing.T) {
	s, _, _ := flowFixture(t)
	newTG(t, s, "42")
	if bad, _ := s.validateFlow(composeDoc(false)); bad != "" {
		t.Fatal(bad)
	}
	if bad, _ := s.validateFlow(composeDoc(true)); !strings.Contains(bad, "Ask first") {
		t.Fatalf("a deploy with no gate saved: %q", bad)
	}
	d := composeDoc(true)
	d.Nodes[2].Cfg["noAsk"] = true
	if bad, risky := s.validateFlow(d); bad != "" || !risky {
		t.Fatalf("noAsk: %q risky=%v", bad, risky)
	}
	for k, v := range map[string]any{"name": "Bad Name;rm", "health": "http://x/'; reboot; '", "wait": float64(5), "template": "../etc/passwd"} {
		d = composeDoc(false)
		d.Nodes[2].Cfg[k] = v
		if bad, _ := s.validateFlow(d); bad == "" {
			t.Fatalf("bad %s accepted", k)
		}
	}
}

func TestDeployStackRunsOnlyAfterApprovalAndKeepsRollbackScript(t *testing.T) {
	s, _, _ := flowFixture(t)
	newTG(t, s, "42")
	var cmds []string
	s.liveState["m1"].send = func(m proto.Msg) error { cmds = append(cmds, m.Task.Cmd); return nil }
	d := composeDoc(true) // saved before gates existed: the run itself still refuses
	f := gateFlow(t, s, d)
	run, _ := s.startFlowRun(f, "", "tester", false)
	if nr := s.loadNodeRuns(run); len(cmds) != 0 || nr["r"].State != "failed" || !strings.Contains(nr["r"].Out.Text, "nobody approved") {
		t.Fatalf("cmds=%d %v", len(cmds), nr["r"])
	}
	d.Nodes[2].Cfg["noAsk"] = true
	f = gateFlow(t, s, d)
	run, _ = s.startFlowRun(f, "", "tester", false)
	if nr := s.loadNodeRuns(run); len(cmds) != 1 || nr["r"].State != "running" {
		t.Fatalf("cmds=%d %v", len(cmds), nr["r"])
	}
	for _, want := range []string{"docker compose -p kuma", "rolled back to the previous version", "compose.prev.yml", "curl -fsS", "base64 -d"} {
		if !strings.Contains(cmds[0], want) {
			t.Fatalf("script lacks %q", want)
		}
	}
	if sh, err := exec.LookPath("sh"); err == nil { // the generated script must at least parse
		c := exec.Command(sh, "-n")
		c.Stdin = strings.NewReader(cmds[0])
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("script syntax: %s", out)
		}
	}
}

func TestDeployStackRefusesWindowsAndTestRunSendsNothing(t *testing.T) {
	s, _, tasks := flowFixture(t)
	if _, _, bad := s.machineCmd("action.compose", composeDoc(false).Nodes[2].Cfg, "m1", "windows"); bad == "" {
		t.Fatal("Windows accepted")
	}
	d := composeDoc(true)
	f := gateFlow(t, s, d)
	run, _ := s.startFlowRun(f, "", "tester", true)
	if nr := s.loadNodeRuns(run); *tasks != 0 || nr["r"].State != "ok" || !strings.Contains(nr["r"].Out.Text, "TEST") {
		t.Fatalf("tasks=%d %v", *tasks, nr["r"])
	}
}
