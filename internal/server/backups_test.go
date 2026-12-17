package server

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hast3/tether/internal/proto"
)

func TestBackupAgeAlertFiresOnceAndRecovers(t *testing.T) {
	s := testServer(t)
	var sent []string
	s.notify = func(m string) string { sent = append(sent, m); return "sent" }
	s.db.Exec(`INSERT INTO machines(id,name,os,key_hash,created,last_seen) VALUES('m1','SERVICES-1','linux','k',1,?)`, now())
	s.liveState["m1"] = &live{hello: proto.Hello{Version: "0.0.14"}}
	s.db.Exec(`INSERT INTO backup_watch(machine,path) VALUES('m1','/backup')`)
	s.checkAlerts() // not checked yet: no alert
	s.storeBackups("m1", []proto.BackupRep{{Path: "/backup", Newest: now() - 40*3600, Files: 3}})
	s.checkAlerts()
	s.checkAlerts() // same state: no second message
	if len(sent) != 1 || !strings.Contains(sent[0], "/backup") {
		t.Fatalf("want one backup alert, got %v", sent)
	}
	s.storeBackups("m1", []proto.BackupRep{{Path: "/backup", Newest: now() - 3600, Files: 4}})
	s.checkAlerts()
	if len(sent) != 2 || !strings.Contains(sent[1], "recovered") {
		t.Fatalf("want one recovery message, got %v", sent)
	}
	rec := httptest.NewRecorder()
	s.handleMachines(rec, httptest.NewRequest("GET", "/api/machines", nil))
	if !strings.Contains(rec.Body.String(), `"backupMax":36`) || !strings.Contains(rec.Body.String(), `"/backup"`) {
		t.Fatalf("machine list lacks backup info: %s", rec.Body.String())
	}
}

func TestBackupOmitHidesBackupsAndAlerts(t *testing.T) {
	s := testServer(t)
	var sent []string
	s.notify = func(m string) string { sent = append(sent, m); return "sent" }
	s.db.Exec(`INSERT INTO machines(id,name,os,key_hash,created,last_seen) VALUES('m1','SERVICES-1','linux','k',1,?)`, now())
	s.liveState["m1"] = &live{hello: proto.Hello{Version: "0.0.14"}}
	s.db.Exec(`INSERT INTO backup_watch(machine,path) VALUES('m1','/backup')`)
	s.db.Exec(`INSERT OR REPLACE INTO settings(k,v) VALUES('backup_omit','m1')`)
	s.storeBackups("m1", []proto.BackupRep{{Path: "/backup", Newest: now() - 40*3600, Files: 3}})
	s.checkAlerts()
	if len(sent) != 0 {
		t.Fatalf("omitted machine must not alert, got %v", sent)
	}
	rec := httptest.NewRecorder()
	s.handleMachines(rec, httptest.NewRequest("GET", "/api/machines", nil))
	if b := rec.Body.String(); !strings.Contains(b, `"backupOmit":true`) || strings.Contains(b, `"/backup"`) {
		t.Fatalf("omitted machine still shows backups: %s", b)
	}
}
