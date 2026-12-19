package server

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hast3/tether/internal/storage"
)

type fakeNAS struct{ res *storage.Result }

func (f fakeNAS) List(context.Context) (storage.Result, error) { return *f.res, nil }

func TestStorageConnectionsAndAlerts(t *testing.T) {
	s := testServer(t)
	res := &storage.Result{
		Pools:   []storage.Pool{{Name: "Pool 1", Status: "normal", Health: "ok", Total: 8e12, Used: 4e12}},
		Volumes: []storage.Volume{{Name: "volume_1", Status: "normal", Health: "ok", Total: 7e12, Used: 3e12}},
		Disks:   []storage.Disk{{Name: "Drive 1", Health: "ok"}},
	}
	var got storage.Config
	s.stNew = func(c storage.Config) (storage.Provider, error) { got = c; return fakeNAS{res}, nil }
	var sent []string
	s.notify = func(m string) string { sent = append(sent, m); return "sent" }

	save := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		s.handleSaveStorage(rec, httptest.NewRequest("POST", "/api/storage", strings.NewReader(body)))
		return rec
	}
	if save(`{"name":"x","type":"qnap","host":"h","username":"u","secret":"s"}`).Code != 400 {
		t.Fatal("unknown type must be refused")
	}
	if save(`{"name":"x","type":"synology","host":"h h","username":"u","secret":"s"}`).Code != 400 {
		t.Fatal("bad address must be refused")
	}
	if rec := save(`{"name":"NAS-1","type":"synology","host":"192.0.2.20","username":"readonly-user","secret":"TOP-SECRET-VALUE"}`); rec.Code != 200 {
		t.Fatal(rec.Code, rec.Body)
	}
	rec := httptest.NewRecorder()
	s.handleStorages(rec, httptest.NewRequest("GET", "/api/storage", nil))
	if strings.Contains(rec.Body.String(), "TOP-SECRET") || strings.Contains(rec.Body.String(), "readonly-user") || !strings.Contains(rec.Body.String(), "NAS-1") {
		t.Fatalf("list wrong or leaks the login: %s", rec.Body)
	}
	var id string
	s.db.QueryRow(`SELECT id FROM storages`).Scan(&id)

	rec = httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/storage/"+id+"/data", nil)
	req.SetPathValue("id", id)
	s.handleStorageData(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Pool 1") || got.User != "readonly-user" || got.Secret != "TOP-SECRET-VALUE" {
		t.Fatalf("%d %s %+v", rec.Code, rec.Body, got)
	}

	s.pollStorage()
	if len(sent) != 0 {
		t.Fatalf("healthy NAS must send nothing: %v", sent)
	}
	res.Pools[0].Health, res.Pools[0].Status = "warn", "degraded"
	res.Volumes[0].Used = 6.8e12 // 97% of 7 TB
	s.pollStorage()
	s.pollStorage() // same state: no second message
	if len(sent) != 2 || !strings.Contains(strings.Join(sent, "|"), "Pool 1 is not healthy") || !strings.Contains(strings.Join(sent, "|"), "volume_1 is 90% full") {
		t.Fatalf("want degraded + nearly full once each: %v", sent)
	}
	rec = httptest.NewRecorder()
	s.handleAllAlerts(rec, httptest.NewRequest("GET", "/api/alerts", nil))
	if !strings.Contains(rec.Body.String(), "NAS-1") {
		t.Fatalf("storage alerts must show on the Alerts page with the NAS name: %s", rec.Body)
	}
	res.Pools[0].Health, res.Pools[0].Status = "ok", "normal"
	res.Volumes[0].Used = 3e12
	res.Disks = nil // a removed disk must not stay "firing"
	s.pollStorage()
	if len(sent) != 4 || !strings.Contains(sent[3], "recovered") {
		t.Fatalf("want two recoveries: %v", sent)
	}

	rec = httptest.NewRecorder()
	dreq := httptest.NewRequest("POST", "/api/storage/"+id+"/delete", nil)
	dreq.SetPathValue("id", id)
	s.handleDeleteStorage(rec, dreq)
	var n int
	s.db.QueryRow(`SELECT count(*) FROM credentials WHERE machine=?`, "st:"+id).Scan(&n)
	if rec.Code != 200 || n != 0 {
		t.Fatal("delete must remove the saved login too")
	}
}

func TestStorageUnreachableAlerts(t *testing.T) {
	c := storageConds(storage.Result{}, "connection refused", 90)
	if len(c) != 1 || !c[0].Firing || c[0].Kind != "unreachable" {
		t.Fatalf("%+v", c)
	}
}

func TestStorageExtraAlerts(t *testing.T) {
	r := storage.Result{Services: []storage.Service{{Name: "Drive", Kind: "package"}, {Name: "web", Kind: "container", Running: true}},
		System: &storage.System{Version: "DSM 7", UpdateWaiting: true, UPS: &storage.UPS{Status: "OB", OnBattery: true}}}
	got := map[string]bool{}
	for _, c := range storageConds(r, "", 90) {
		got[c.Kind] = c.Firing
	}
	if !got["svc:package:Drive"] || got["svc:container:web"] || !got["dsm-update"] || !got["ups"] {
		t.Fatalf("%v", got)
	}
}
