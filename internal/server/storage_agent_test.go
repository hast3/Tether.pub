package server

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hast3/tether/internal/proto"
	"github.com/hast3/tether/internal/storage"
)

func TestStorageFromAgent(t *testing.T) {
	s := testServer(t)
	s.db.Exec(`INSERT INTO machines(id,name,os,key_hash,created,last_seen) VALUES('m1','nas-vm','linux','k',1,?)`, now())
	var sent []string
	s.notify = func(m string) string { sent = append(sent, m); return "sent" }
	res := storage.Result{Pools: []storage.Pool{{Name: "tank", Kind: "zfs", Status: "online", Health: "ok", Total: 8e12, Used: 1e12}},
		Disks: []storage.Disk{{Name: "/dev/sda", Health: "ok", TempC: 33}}}
	reply := func(m proto.Msg) { // what agents.go does with a "storage" message
		s.mu.Lock()
		s.stWait["m1"] <- m
		s.mu.Unlock()
	}
	var asked int
	setAgent := func(m *proto.Msg) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if m == nil {
			delete(s.liveState, "m1") // agent offline
			return
		}
		s.liveState["m1"] = &live{send: func(q proto.Msg) error {
			if q.Type == "storagecheck" {
				asked++
				go reply(*m)
			}
			return nil
		}}
	}
	ok := &proto.Msg{Type: "storage", Storage: &res}
	setAgent(ok)

	save := func(body string) int {
		rec := httptest.NewRecorder()
		s.handleSaveStorage(rec, httptest.NewRequest("POST", "/api/storage", strings.NewReader(body)))
		return rec.Code
	}
	if save(`{"name":"x","type":"agent","host":"nope"}`) != 400 {
		t.Fatal("an unknown machine must be refused")
	}
	if save(`{"name":"Lab ZFS","type":"agent","host":"m1"}`) != 200 {
		t.Fatal("agent connection needs no login")
	}
	var id string
	s.db.QueryRow(`SELECT id FROM storages`).Scan(&id)
	var n int
	s.db.QueryRow(`SELECT count(*) FROM credentials WHERE machine=?`, "st:"+id).Scan(&n)
	rec := httptest.NewRecorder()
	s.handleStorages(rec, httptest.NewRequest("GET", "/api/storage", nil))
	if n != 0 || !strings.Contains(rec.Body.String(), "nas-vm") {
		t.Fatalf("no credential row, host shown by name: %d %s", n, rec.Body)
	}
	rec = httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/storage/"+id+"/data", nil)
	req.SetPathValue("id", id)
	s.handleStorageData(rec, req)
	if rec.Code != 200 || asked != 1 || !strings.Contains(rec.Body.String(), "tank") {
		t.Fatalf("%d %s asked=%d", rec.Code, rec.Body, asked)
	}

	s.pollStorage()
	if len(sent) != 0 {
		t.Fatalf("healthy host sends nothing: %v", sent)
	}
	setAgent(nil)
	s.pollStorage() // one miss: no alert yet
	if len(sent) != 0 {
		t.Fatalf("a single failed poll must not alert: %v", sent)
	}
	for i := 1; i < missesToAlert; i++ {
		s.pollStorage()
	}
	if len(sent) != 1 || !strings.Contains(sent[0], "cannot be reached") {
		t.Fatalf("offline must raise the unreachable alert: %v", sent)
	}
	setAgent(ok)
	s.pollStorage()
	if len(sent) != 2 || !strings.Contains(sent[1], "recovered") {
		t.Fatalf("answering again must clear it: %v", sent)
	}
	setAgent(&proto.Msg{Type: "storage", Storage: &storage.Result{}, Note: "Linux only"})
	if _, err := s.agentStorage(context.Background(), "m1"); err == nil || !strings.Contains(err.Error(), "Linux only") {
		t.Fatalf("a note must come back as the reason: %v", err)
	}
}
