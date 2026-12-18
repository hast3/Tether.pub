package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hast3/tether/internal/hv"
)

type fakeHV struct{ cfg hv.Config }

func (f fakeHV) List(context.Context) (hv.Result, error) {
	return hv.Result{Hosts: []hv.HostInfo{{Name: "h1", Health: "ok"}}, VMs: []hv.VM{{Name: "vm1", Power: "on", CPUPct: 3}}}, nil
}

func hvPost(s *Server, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	req.SetPathValue("id", strings.TrimPrefix(strings.TrimSuffix(path, "/delete"), "/api/hypervisors/"))
	switch {
	case strings.HasSuffix(path, "/delete"):
		s.handleDeleteHypervisor(rec, req)
	default:
		s.handleSaveHypervisor(rec, req)
	}
	return rec
}

func TestHypervisorConnections(t *testing.T) {
	s := testServer(t)
	var got hv.Config
	s.hvNew = func(c hv.Config) (hv.Provider, error) { got = c; return fakeHV{c}, nil }
	for _, typ := range hv.Types { // every type is accepted
		if rec := hvPost(s, "/api/hypervisors", `{"name":"`+typ+`","type":"`+typ+`","host":"192.0.2.5","username":"ro@pve!t","secret":"TOP-SECRET-VALUE"}`); rec.Code != 200 {
			t.Fatalf("%s: %d %s", typ, rec.Code, rec.Body)
		}
	}
	if rec := hvPost(s, "/api/hypervisors", `{"name":"v2c","type":"snmp","host":"192.0.2.5","secret":"public"}`); rec.Code != 200 {
		t.Fatalf("SNMPv2c has no username: %d %s", rec.Code, rec.Body)
	}
	if rec := hvPost(s, "/api/hypervisors", `{"name":"x","type":"esxi","host":"192.0.2.5","secret":"public"}`); rec.Code != 400 {
		t.Fatal("other types still need a username")
	}
	if rec := hvPost(s, "/api/hypervisors", `{"name":"x","type":"xen","host":"h","username":"u","secret":"s"}`); rec.Code != 400 {
		t.Fatal("unknown type must be refused")
	}
	if rec := hvPost(s, "/api/hypervisors", `{"name":"x","type":"esxi","host":"h h","username":"u","secret":"s"}`); rec.Code != 400 {
		t.Fatal("bad host must be refused")
	}
	rec := httptest.NewRecorder()
	s.handleHypervisors(rec, httptest.NewRequest("GET", "/api/hypervisors", nil))
	if strings.Contains(rec.Body.String(), "TOP-SECRET") || strings.Contains(rec.Body.String(), "ro@pve") || strings.Count(rec.Body.String(), `"type"`) != len(hv.Types)+1 {
		t.Fatalf("list wrong or leaks the login: %s", rec.Body)
	}
	var id string
	s.db.QueryRow(`SELECT id FROM hypervisors WHERE type='proxmox'`).Scan(&id)
	rec = httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/hypervisors/"+id+"/vms", nil)
	req.SetPathValue("id", id)
	s.handleHypervisorVMs(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"vm1"`) || got.User != "ro@pve!t" || got.Secret != "TOP-SECRET-VALUE" || got.Type != "proxmox" {
		t.Fatalf("%d %s %+v", rec.Code, rec.Body, got)
	}
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM audit WHERE detail LIKE '%TOP-SECRET%'`).Scan(&n)
	s.db.QueryRow(`SELECT COUNT(*) FROM credentials WHERE secret_enc LIKE '%TOP-SECRET%'`).Scan(&n)
	if n != 0 {
		t.Fatal("secret stored or logged in clear")
	}
	if rec := hvPost(s, "/api/hypervisors/"+id+"/delete", ""); rec.Code != http.StatusOK {
		t.Fatal(rec.Code)
	}
	if _, _, ok := s.credential("hv:"+id, "login"); ok {
		t.Fatal("login must be deleted with the connection")
	}
}

type fakeOps struct {
	fakeHV
	did *[]string
}

func (f fakeOps) Info(context.Context, string) (hv.VMInfo, error) { return hv.VMInfo{Power: "on"}, nil }
func (f fakeOps) Do(_ context.Context, vm string, a hv.Action) (string, error) {
	*f.did = append(*f.did, vm+":"+a.Kind)
	return "ok", nil
}

func TestVMActions(t *testing.T) {
	s := testServer(t)
	var did []string
	s.hvNew = func(c hv.Config) (hv.Provider, error) { return fakeOps{fakeHV{c}, &did}, nil }
	s.db.Exec(`INSERT INTO hypervisors(id,name,type,host,insecure,created) VALUES('h1','esx','esxi','h',0,1)`)
	post := func(h http.HandlerFunc, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.SetPathValue("id", "h1")
		h(rec, req)
		return rec
	}
	act := func(body string) *httptest.ResponseRecorder { return post(s.handleVMAction, "/api/hypervisors/h1/vm-action", body) }
	if rec := act(`{"vm":"web","action":"poweron","confirm":"web"}`); rec.Code != 400 || !strings.Contains(rec.Body.String(), "tether-ops") {
		t.Fatalf("no ops login must stay read-only: %d %s", rec.Code, rec.Body)
	}
	if rec := post(s.handleOpsLogin, "/x", `{"username":"tether-ops","secret":"OPS-SECRET"}`); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	if rec := act(`{"vm":"web","action":"poweron","confirm":"wrong"}`); rec.Code != 400 || len(did) != 0 {
		t.Fatalf("a wrong typed name must do nothing: %d", rec.Code)
	}
	if rec := act(`{"vm":"web","action":"format","confirm":"web"}`); rec.Code != 400 {
		t.Fatal("unknown action")
	}
	if rec := act(`{"vm":"web","action":"restart","confirm":"web"}`); rec.Code != 200 || len(did) != 1 {
		t.Fatalf("%d %s %v", rec.Code, rec.Body, did)
	}
	// player-gated VM: no agent, offline agent, old agent, players, then clear
	if realmVM.MatchString("game-1") {
		t.Fatal("no VM is player-gated unless TETHER_PLAYER_GATE is set")
	}
	old := realmVM
	realmVM = envPattern("TEST_UNSET_GATE", `^game-`)
	defer func() { realmVM = old }()
	did = nil
	realm := `{"vm":"game-1","action":"restart","confirm":"game-1"}`
	if rec := act(realm); rec.Code != 409 || len(did) != 0 {
		t.Fatalf("unknown realm agent must refuse: %d %s", rec.Code, rec.Body)
	}
	s.db.Exec(`INSERT INTO machines(id,name,key_hash,created) VALUES('m1','GAME-1','x',1)`)
	if rec := act(realm); rec.Code != 409 {
		t.Fatal("offline agent must refuse")
	}
	l := &live{}
	s.liveState = map[string]*live{"m1": l}
	if rec := act(realm); rec.Code != 409 {
		t.Fatal("agent not reporting players must refuse")
	}
	three := 3
	l.stats.Players = &three
	if rec := act(realm); rec.Code != 409 || !strings.Contains(rec.Body.String(), "3 player") || len(did) != 0 {
		t.Fatalf("players connected must refuse: %d %s", rec.Code, rec.Body)
	}
	zero := 0
	l.stats.Players = &zero
	if rec := act(realm); rec.Code != 200 || len(did) != 2 || did[0] != "game-1:snap-create" || did[1] != "game-1:restart" {
		t.Fatalf("snapshot must come first: %d %s %v", rec.Code, rec.Body, did)
	}
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action IN ('vm.action','vm.refused','vm.snapshot')`).Scan(&n)
	var leak int
	s.db.QueryRow(`SELECT COUNT(*) FROM audit WHERE detail LIKE '%OPS-SECRET%'`).Scan(&leak)
	s.db.QueryRow(`SELECT COUNT(*) FROM credentials WHERE secret_enc LIKE '%OPS-SECRET%'`).Scan(new(int))
	if leak != 0 || n < 6 {
		t.Fatalf("every action must be logged, got %d", n)
	}
}

func TestVMMapOnlyWithOpsLogin(t *testing.T) {
	s := testServer(t)
	s.hvNew = func(c hv.Config) (hv.Provider, error) { return fakeOps{fakeHV{c}, new([]string)}, nil }
	s.db.Exec(`INSERT INTO hypervisors(id,name,type,host,insecure,created) VALUES('h1','esx','esxi','h',0,1)`)
	u, _ := s.seal("u")
	s.db.Exec(`INSERT INTO credentials(machine,name,user_enc,secret_enc,updated) VALUES('hv:h1','login',?,?,1)`, u, u)
	get := func() string {
		vmMapCache.val = nil
		rec := httptest.NewRecorder()
		s.handleVMMap(rec, httptest.NewRequest("GET", "/api/vm-map", nil))
		return rec.Body.String()
	}
	if b := get(); !strings.Contains(b, `"ops":false`) || strings.Contains(b, `"ops":true`) {
		t.Fatalf("no tether-ops login: VM listed but actions off, got %s", b)
	}
	s.db.Exec(`INSERT INTO credentials(machine,name,user_enc,secret_enc,updated) VALUES('hv:h1','ops',?,?,1)`, u, u)
	if b := get(); !strings.Contains(b, `"hv":"h1"`) || !strings.Contains(b, `"ops":true`) {
		t.Fatalf("with the login the VMs are mapped, got %s", b)
	}
}

func TestOpsLoginReuse(t *testing.T) {
	s := testServer(t)
	s.db.Exec(`INSERT INTO hypervisors(id,name,type,host,insecure,created) VALUES('h1','esx','esxi','h',0,1)`)
	u, _ := s.seal("u")
	s.db.Exec(`INSERT INTO credentials(machine,name,user_enc,secret_enc,updated) VALUES('hv:h1','login',?,?,1)`, u, u)
	req := httptest.NewRequest("POST", "/api/hypervisors/h1/ops-login", strings.NewReader(`{"reuse":true}`))
	req.SetPathValue("id", "h1")
	if rec := httptest.NewRecorder(); func() int { s.handleOpsLogin(rec, req); return rec.Code }() != 200 {
		t.Fatal("reuse must save")
	}
	if _, ok := s.credentialSet("hv:h1", "ops"); !ok {
		t.Fatal("reuse must create the ops login from the connection login")
	}
}
