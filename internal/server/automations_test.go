package server

import (
	"strings"
	"testing"
	"time"

	"github.com/hast3/tether/internal/proto"
)

func TestScheduledRunBlockedFailsAndAlerts(t *testing.T) {
	s := testServer(t)
	var sent []string
	s.notify = func(m string) string { sent = append(sent, m); return "sent" }
	tasks := 0
	for id, n := range map[string]string{"r1": "Home Assistant", "ok1": "pc-1"} {
		s.db.Exec(`INSERT INTO machines(id,name,os,key_hash,created,last_seen) VALUES(?,?,'linux','k',1,?)`, id, n, now())
		s.liveState[id] = &live{hello: proto.Hello{Version: "0.0.10"}, send: func(proto.Msg) error { tasks++; return nil }}
	}
	sc := s.loadScripts(`WHERE name=?`, "Show disk space")[0]
	s.db.Exec(`INSERT INTO automations(id,name,script,machines,kind,hours,enabled,next_run,created) VALUES('a1','disk',?,'r1,ok1','hours',1,1,?,1)`, sc.ID, now()-5)
	s.runDueAutomations()
	if tasks != 1 {
		t.Fatalf("only the ordinary machine may get a task, got %d", tasks)
	}
	if len(sent) != 1 || !strings.Contains(sent[0], "scheduled run failed") {
		t.Fatalf("want one failure alert for the blocked machine, got %v", sent)
	}
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action LIKE 'script%.blocked' AND actor='automation:disk'`).Scan(&n)
	if n != 1 {
		t.Fatal("blocked run not audited")
	}
	s.db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action='script.run' AND actor='automation:disk'`).Scan(&n)
	if n != 1 {
		t.Fatal("run not audited")
	}
	// the ordinary machine's command fails: a second alert; a later success clears it
	var cmd string
	s.db.QueryRow(`SELECT cmd FROM automation_runs`).Scan(&cmd)
	s.finishCommand("ok1", &proto.TaskResult{ID: cmd, State: "done", Exit: 2, Stderr: "boom"})
	s.checkAutomationRuns()
	if len(sent) != 2 || !strings.Contains(sent[1], "boom") {
		t.Fatalf("want a failed-command alert, got %v", sent)
	}
	var next int64
	s.db.QueryRow(`SELECT next_run FROM automations`).Scan(&next)
	if next <= now() {
		t.Fatal("next run not moved forward")
	}
}

func TestNextRun(t *testing.T) {
	from := time.Date(2026, 12, 15, 10, 0, 0, 0, time.Local) // a Tuesday
	if got := time.Unix(nextRun("daily", 9*60, 0, 0, from), 0); got.Day() != 16 || got.Hour() != 9 {
		t.Fatal(got)
	}
	if got := time.Unix(nextRun("weekly", 8*60, 1, 0, from), 0); got.Weekday() != time.Monday || got.Day() != 21 {
		t.Fatal(got)
	}
	if nextRun("hours", 0, 0, 6, from) != from.Add(6*time.Hour).Unix() || nextRun("hours", 0, 0, 0, from) != 0 {
		t.Fatal("hours")
	}
}

func TestGroupTargetResolvesAtRunTime(t *testing.T) {
	s := testServer(t)
	tasks := 0
	for _, id := range []string{"m1", "m2", "m3"} {
		s.db.Exec(`INSERT INTO machines(id,name,os,key_hash,created,last_seen) VALUES(?,?,'linux','k',1,?)`, id, "Box"+id, now())
		s.liveState[id] = &live{hello: proto.Hello{Version: "0.0.10"}, send: func(proto.Msg) error { tasks++; return nil }}
	}
	s.db.Exec(`INSERT INTO groups(id,name) VALUES('g1','web')`)
	s.db.Exec(`INSERT INTO group_members(grp,machine) VALUES('g1','m1')`)
	sc := s.loadScripts(`WHERE name=?`, "Show disk space")[0]
	s.db.Exec(`INSERT INTO automations(id,name,script,machines,kind,hours,enabled,next_run,created) VALUES('a1','disk',?,'group:g1,m1','hours',1,1,?,1)`, sc.ID, now()-5)
	s.runDueAutomations()
	if tasks != 1 {
		t.Fatalf("group plus the same machine listed twice must run once, got %d", tasks)
	}
	s.db.Exec(`INSERT INTO group_members(grp,machine) VALUES('g1','m2')`) // later change to the group is picked up
	s.db.Exec(`UPDATE machines SET revoked=1 WHERE id='m1'`)
	if got := s.expandTargets([]string{"group:g1", "m3"}); strings.Join(got, ",") != "m2,m3" {
		t.Fatalf("got %v", got)
	}
	s.db.Exec(`DELETE FROM group_members WHERE grp='g1'`)
	s.db.Exec(`DELETE FROM groups WHERE id='g1'`)
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM machines`).Scan(&n)
	if n != 3 {
		t.Fatal("deleting a group must not touch machines")
	}
}
