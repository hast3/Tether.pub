package server

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hast3/tether/internal/hv"
)

type fakeBackups struct{ fakeHV }

func (fakeBackups) Backups(context.Context, time.Time) (hv.BackupResult, error) {
	n := time.Now().Unix()
	return hv.BackupResult{Storages: []string{"pbs"}, Items: []hv.BackupItem{
		{VMID: 1, Name: "fresh", Newest: n - 3600, Result: "Success"},
		{VMID: 2, Name: "stale", Newest: n - 40*3600, Result: "Success"},
		{VMID: 3, Name: "failed", Newest: n - 3600, Result: "Failed"},
		{VMID: 4, Name: "none"},
	}}, nil
}

func TestProxmoxBackupsEndpoint(t *testing.T) {
	s := testServer(t)
	pveBackupCache.val = nil
	s.hvNew = func(c hv.Config) (hv.Provider, error) { return fakeBackups{fakeHV{c}}, nil }
	if rec := hvPost(s, "/api/hypervisors", `{"name":"pve","type":"proxmox","host":"192.0.2.5","username":"ro@pve!t","secret":"TOP-SECRET-VALUE"}`); rec.Code != 200 {
		t.Fatal(rec.Code, rec.Body)
	}
	rec := httptest.NewRecorder()
	s.handleBackupsProxmox(rec, httptest.NewRequest("GET", "/api/backups/proxmox", nil))
	b := rec.Body.String()
	for _, want := range []string{`"name":"fresh"`, `"level":"ok"`, `"level":"bad"`} {
		if !strings.Contains(b, want) {
			t.Fatalf("missing %s in %s", want, b)
		}
	}
	if strings.Count(b, `"level":"bad"`) != 3 || strings.Contains(b, "TOP-SECRET") { // stale, failed, none
		t.Fatalf("levels wrong or secret leaked: %s", b)
	}
}
