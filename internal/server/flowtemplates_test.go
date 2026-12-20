package server

import (
	"strings"
	"testing"
)

// fill puts made-up machines, a channel and a script into a template, the way a person would in the editor.
func fillTemplate(s *Server, d flowDoc, script string) flowDoc {
	for _, n := range d.Nodes {
		c := n.Cfg
		for k, v := range map[string]any{"targets": []any{"m1"}, "channel": "tg1", "confirmed": true, "mac": "AA:BB:CC:DD:EE:FF", "name": "web"} {
			if _, ok := c[k]; ok && (c[k] == "" || k == "targets" || k == "confirmed") {
				c[k] = v
			}
		}
		if c["script"] == "" {
			c["script"] = script
		}
	}
	return d
}

func TestTemplatesShipFiveAndAreSafeOnceFilledIn(t *testing.T) {
	s, sc, _ := flowFixture(t)
	newTG(t, s, "42")
	tpls := s.flowTemplates()
	if len(tpls) != 5 {
		t.Fatalf("want 5 templates, got %d", len(tpls))
	}
	for _, tp := range tpls {
		// as shipped, the editor shows the flow but it is not savable until machines are picked
		if bad, _ := s.validateFlow(tp.Doc); bad == "" {
			t.Errorf("%s: saves with nothing filled in", tp.Name)
		}
		d := fillTemplate(s, tp.Doc, sc)
		if tp.ID == "disk-full" && d.Nodes[3].Cfg["script"] == "" {
			t.Errorf("clean-up script was not found by name")
		}
		bad, _ := s.validateFlow(d)
		if bad != "" {
			t.Errorf("%s: filled-in template refused: %s", tp.Name, bad)
		}
		// every destructive step sits behind an Ask first step on every wire, with no opt-out in the file
		byID := map[string]*flowNode{}
		for i := range d.Nodes {
			byID[d.Nodes[i].ID] = &d.Nodes[i]
		}
		for _, n := range d.Nodes {
			if n.Cfg["noAsk"] != nil {
				t.Errorf("%s: step %s ships with an opt-out", tp.Name, n.ID)
			}
			if s.destructive(n.Type, n.Cfg) && !everyPathAsks(d, n.ID, byID) {
				t.Errorf("%s: %s is not behind Ask first", tp.Name, n.ID)
			}
		}
		// the filled flow must not save with its Ask first step removed (checks the rule, not just the file)
		if tp.ID == "nightly-patch" || tp.ID == "container-down" {
			d2 := fillTemplate(s, tp.Doc, sc)
			for i := range d2.Edges {
				if d2.Edges[i].From == "q" {
					d2.Edges[i].From = "t"
					d2.Edges[i].Out = "next"
				}
			}
			if bad, _ := s.validateFlow(d2); !strings.Contains(bad, "Ask first") {
				t.Errorf("%s: gate bypass saved: %q", tp.Name, bad)
			}
		}
	}
}

func TestTemplateRunStillGoesThroughDispatch(t *testing.T) {
	s, _, tasks := flowFixture(t)
	newTG(t, s, "42")
	for _, tp := range s.flowTemplates() {
		if tp.ID != "nightly-patch" {
			continue
		}
		f := gateFlow(t, s, fillTemplate(s, tp.Doc, ""))
		run, _ := s.startFlowRun(f, "", "tester", true) // a test run sends nothing
		if nr := s.loadNodeRuns(run); *tasks != 0 || nr["u"] == nil {
			t.Fatalf("tasks=%d nodes=%v", *tasks, nr)
		}
	}
}
