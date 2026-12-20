package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

// tgStandIn plays Telegram: it records what is sent and hands out queued button presses once.
type tgStandIn struct {
	mu      sync.Mutex
	sent    []string
	replies []string
	updates []string
}

func newTG(t *testing.T, s *Server, chat string) *tgStandIn {
	tg := &tgStandIn{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(b))
		tg.mu.Lock()
		defer tg.mu.Unlock()
		switch {
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			tg.sent = append(tg.sent, form.Get("text")+" | "+form.Get("reply_markup"))
			io.WriteString(w, `{"ok":true,"result":{}}`)
		case strings.HasSuffix(r.URL.Path, "/getUpdates"):
			io.WriteString(w, `{"ok":true,"result":[`+strings.Join(tg.updates, ",")+`]}`)
			tg.updates = nil
		case strings.HasSuffix(r.URL.Path, "/answerCallbackQuery"):
			tg.replies = append(tg.replies, form.Get("text"))
			io.WriteString(w, `{"ok":true,"result":true}`)
		default:
			io.WriteString(w, `{"ok":true,"result":true}`)
		}
	}))
	telegramAPI = srv.URL
	t.Cleanup(func() { telegramAPI = "https://api.telegram.org"; srv.Close() })
	enc, _ := s.seal("tok")
	s.db.Exec(`INSERT INTO channels(id,name,type,cfg,secret_enc,created) VALUES('tg1','Phone','telegram',?,?,1)`, jsonBody(map[string]string{"chat": chat}), enc)
	return tg
}

// press queues a button press (answer "a" or "d") for the newest question, from the given chat.
func (tg *tgStandIn) press(s *Server, answer, chat string, id int) {
	var tok string
	s.db.QueryRow(`SELECT token FROM flow_approvals ORDER BY created DESC, rowid DESC LIMIT 1`).Scan(&tok)
	tg.mu.Lock()
	tg.updates = append(tg.updates, fmt.Sprintf(`{"update_id":%d,"callback_query":{"id":"cb%d","data":"ap:%s:%s","from":{"id":7,"username":"alice"},"message":{"message_id":5,"chat":{"id":%s}}}}`, id, id, tok, answer, chat))
	tg.mu.Unlock()
}

func gateDoc(noGate bool) flowDoc {
	reboot := flowNode{ID: "r", Type: "action.power", Cfg: map[string]any{"op": "reboot", "targets": []any{"m1"}, "confirmed": true}}
	d := flowDoc{Nodes: []flowNode{{ID: "t", Type: "trigger.manual"}, {ID: "q", Type: "logic.approval", Cfg: map[string]any{"channel": "tg1", "minutes": float64(5)}}, reboot},
		Edges: []flowEdge{{"t", "next", "q"}, {"q", "next", "r"}}}
	if noGate {
		d.Edges = []flowEdge{{"t", "next", "r"}}
	}
	return d
}

func gateFlow(t *testing.T, s *Server, d flowDoc) flowRow {
	doc, _ := json.Marshal(d)
	s.db.Exec(`DELETE FROM flows`)
	s.db.Exec(`INSERT INTO flows(id,name,doc,enabled,version,created,updated) VALUES('g1','gate',?,1,1,1,1)`, string(doc))
	f, _ := s.loadFlow("g1")
	return f
}

func TestDestructiveStepNeedsAnApprovalOnEveryPath(t *testing.T) {
	s, _, _ := flowFixture(t)
	newTG(t, s, "42")
	if bad, _ := s.validateFlow(gateDoc(false)); bad != "" {
		t.Fatal(bad)
	}
	if bad, _ := s.validateFlow(gateDoc(true)); !strings.Contains(bad, "Ask first") {
		t.Fatalf("a reboot with no gate saved: %q", bad)
	}
	d := gateDoc(false) // a second wire that goes round the gate
	d.Nodes = append(d.Nodes, flowNode{ID: "w", Type: "action.wait", Cfg: map[string]any{"seconds": float64(1)}})
	d.Edges = append(d.Edges, flowEdge{"t", "next", "w"}, flowEdge{"w", "next", "r"})
	if bad, _ := s.validateFlow(d); !strings.Contains(bad, "Ask first") {
		t.Fatalf("a wire round the gate saved: %q", bad)
	}
	d = gateDoc(false) // a switched-off gate passes everything through, so it is no gate
	d.Nodes[1].Cfg["disabled"] = true
	if bad, _ := s.validateFlow(d); !strings.Contains(bad, "Ask first") {
		t.Fatalf("a switched-off gate counted: %q", bad)
	}
	d = gateDoc(true) // the opt-out saves, but needs the explicit confirm (risky) and is audited
	d.Nodes[2].Cfg["noAsk"] = true
	if bad, risky := s.validateFlow(d); bad != "" || !risky {
		t.Fatalf("noAsk: %q risky=%v", bad, risky)
	}
	d = gateDoc(false)
	d.Nodes[1].Cfg["channel"] = "nope"
	if bad, _ := s.validateFlow(d); bad == "" {
		t.Fatal("gate with no real channel saved")
	}
}

func TestApprovalWaitsThenApproveDenyTimeout(t *testing.T) {
	s, _, tasks := flowFixture(t)
	tg := newTG(t, s, "42")
	f := gateFlow(t, s, gateDoc(false))

	// approve: nothing reaches the machine until the button is pressed
	run, _ := s.startFlowRun(f, "", "tester", false)
	if *tasks != 0 || len(tg.sent) != 1 || !strings.Contains(tg.sent[0], "Approve") || !strings.Contains(tg.sent[0], "Reboot") {
		t.Fatalf("sent=%v tasks=%d", tg.sent, *tasks)
	}
	s.advanceFlows()
	if *tasks != 0 || s.loadNodeRuns(run)["q"].State != "waiting" {
		t.Fatal("ran on without an answer")
	}
	tg.press(s, "a", "42", 1)
	s.advanceFlows()
	if *tasks != 1 || s.loadNodeRuns(run)["q"].Out.Answer != "approved" {
		t.Fatalf("approve did not continue: tasks=%d", *tasks)
	}
	tg.press(s, "d", "42", 2) // pressing again does nothing
	s.advanceFlows()
	if len(tg.replies) != 1 {
		t.Fatalf("replies %v", tg.replies) // the second press is not even asked about: the question is closed
	}
	s.db.Exec(`DELETE FROM flow_runs`)

	// deny: the run is cancelled and says so
	*tasks = 0
	run, _ = s.startFlowRun(f, "", "tester", false)
	tg.press(s, "d", "42", 3)
	s.advanceFlows()
	var st string
	s.db.QueryRow(`SELECT state FROM flow_runs WHERE id=?`, run).Scan(&st)
	if nr := s.loadNodeRuns(run); st != "denied" || *tasks != 0 || nr["r"].State != "skipped" || !strings.Contains(nr["q"].Out.Text, "denied by telegram:alice") {
		t.Fatalf("deny: run=%s tasks=%d r=%s %q", st, *tasks, nr["r"].State, nr["q"].Out.Text)
	}
	s.db.Exec(`DELETE FROM flow_runs`)

	// timeout: the run says "timed out", and a late press does nothing
	run, _ = s.startFlowRun(f, "", "tester", false)
	s.db.Exec(`UPDATE flow_node_runs SET until=1 WHERE run=? AND node='q'`, run)
	s.advanceFlows()
	s.db.QueryRow(`SELECT state FROM flow_runs WHERE id=?`, run).Scan(&st)
	if st != "timed out" || *tasks != 0 || s.loadNodeRuns(run)["q"].Out.Answer != "timeout" {
		t.Fatalf("timeout: run=%s tasks=%d", st, *tasks)
	}
	tg.press(s, "a", "42", 4)
	s.advanceFlows()
	if *tasks != 0 {
		t.Fatal("a late approve ran the step")
	}
}

func TestApprovalOnlyFromTheConfiguredChatAndTestSendsNothing(t *testing.T) {
	s, _, tasks := flowFixture(t)
	tg := newTG(t, s, "42")
	f := gateFlow(t, s, gateDoc(false))
	run, _ := s.startFlowRun(f, "", "tester", false)
	tg.press(s, "a", "999", 1) // some other chat
	s.advanceFlows()
	if *tasks != 0 || s.loadNodeRuns(run)["q"].State != "waiting" || !strings.Contains(strings.Join(tg.replies, "|"), "Only the Tether chat") {
		t.Fatalf("a stranger approved: tasks=%d replies=%v", *tasks, tg.replies)
	}
	if bad := s.answerApproval("nope", "approve", "x"); bad == "" { // the web page's path: unknown question refused
		t.Fatal("unknown token accepted")
	}
	var tok string
	s.db.QueryRow(`SELECT token FROM flow_approvals`).Scan(&tok)
	if bad := s.answerApproval(tok, "approve", "alice"); bad != "" || *tasks != 1 {
		t.Fatalf("web approve: %q tasks=%d", bad, *tasks)
	}
	s.db.Exec(`DELETE FROM flow_runs`) // Test mode never asks and never reboots
	n := len(tg.sent)
	*tasks = 0
	s.startFlowRun(f, "", "tester", true)
	if *tasks != 0 || len(tg.sent) != n {
		t.Fatal("test run asked or sent")
	}
}

func TestRunRefusesDestructiveStepWithoutApprovalEvenIfSaved(t *testing.T) {
	s, _, tasks := flowFixture(t)
	newTG(t, s, "42")
	f := gateFlow(t, s, gateDoc(true)) // skips validateFlow, like an old flow saved before gates existed
	run, _ := s.startFlowRun(f, "", "tester", false)
	nr := s.loadNodeRuns(run)
	if *tasks != 0 || nr["r"].State != "failed" || !strings.Contains(nr["r"].Out.Text, "nobody approved") {
		t.Fatalf("tasks=%d %v", *tasks, nr["r"])
	}
}
