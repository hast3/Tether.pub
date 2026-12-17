package hv

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/vmware/govmomi/simulator"
	"github.com/vmware/govmomi/vim25"
)

func TestProxmoxMocked(t *testing.T) {
	var auth string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		if r.URL.Path != "/api2/json/cluster/resources" || r.Method != "GET" {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		w.Write([]byte(`{"data":[
		 {"type":"node","node":"pve1","status":"online","cpu":0.2,"maxmem":8589934592,"mem":2147483648},
		 {"type":"qemu","name":"web","node":"pve1","status":"running","cpu":0.5,"maxcpu":2,"mem":1073741824,"maxmem":2147483648},
		 {"type":"lxc","name":"dns","node":"pve1","status":"stopped","maxcpu":1,"maxmem":536870912},
		 {"type":"qemu","name":"tmpl","node":"pve1","status":"stopped","template":1},
		 {"type":"storage","id":"storage/pve1/local"}]}`))
	}))
	defer srv.Close()
	p, _ := New(Config{Type: "proxmox", Host: srv.URL, User: "ro@pve!tether", Secret: "s3cret", Insecure: true})
	r, err := p.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if auth != "PVEAPIToken=ro@pve!tether=s3cret" {
		t.Fatal(auth)
	}
	if len(r.Hosts) != 1 || r.Hosts[0].Name != "pve1" || r.Hosts[0].Health != "ok" || r.Hosts[0].MemTotal != 8192 {
		t.Fatalf("hosts %+v", r.Hosts)
	}
	if len(r.VMs) != 2 || r.VMs[0].Power != "on" || r.VMs[0].CPUPct != 50 || r.VMs[0].MemUsed != 1024 || r.VMs[1].Power != "off" {
		t.Fatalf("vms %+v", r.VMs)
	}
}

func TestProxmoxTokenSeesNothing(t *testing.T) {
	if _, err := parseProxmox([]byte(`{"data":[]}`)); err == nil || !strings.Contains(err.Error(), "Privilege Separation") {
		t.Fatal("an empty answer must say the token has no rights:", err)
	}
}

func TestProxmoxRefusedToken(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) }))
	defer srv.Close()
	p, _ := New(Config{Type: "proxmox", Host: srv.URL, User: "u", Secret: "x", Insecure: true})
	if _, err := p.List(context.Background()); err == nil || !strings.Contains(err.Error(), "PVEAuditor") {
		t.Fatal(err)
	}
}

func TestHyperVMocked(t *testing.T) {
	h := &hyperv{cfg: Config{Secret: "pw"}, run: func(_ context.Context, c Config, script string) (string, error) {
		if strings.Contains(script, "Start-VM") || strings.Contains(script, "Stop-VM") || !strings.Contains(script, "Get-VM") {
			t.Error("script must only read")
		}
		return `{"host":"HV1","cpu":10,"memTotal":16384,"memFree":8192,"vms":[
		  {"name":"dc","state":"Running","cpus":2,"memUsed":2048,"memTotal":2048,"cpu":7},
		  {"name":"old","state":"Off","cpus":1,"memUsed":0,"memTotal":1024,"cpu":0}]}`, nil
	}}
	r, err := h.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if r.Hosts[0].Name != "HV1" || r.Hosts[0].Health != "ok" || r.Hosts[0].MemUsed != 8192 {
		t.Fatalf("%+v", r.Hosts)
	}
	if len(r.VMs) != 2 || r.VMs[0].Power != "on" || r.VMs[0].CPUPct != 7 || r.VMs[1].Power != "off" || r.VMs[1].CPUPct != -1 {
		t.Fatalf("%+v", r.VMs)
	}
	if _, err := parseHyperV("not json"); err == nil {
		t.Fatal("bad output must be an error")
	}
}

// The simulator speaks the real vSphere protocol, so this exercises the whole ESXi path.
func TestESXiSimulator(t *testing.T) {
	simulator.Test(func(ctx context.Context, c *vim25.Client) {
		r, err := esxiRead(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		if len(r.VMs) == 0 || len(r.Hosts) == 0 || r.VMs[0].Name == "" || r.VMs[0].Host == "" {
			t.Fatalf("%+v", r)
		}
	})
}

// Live check against a real ESXi using the GOVC_* variables; skipped when they are not set.
func TestESXiLive(t *testing.T) {
	u := os.Getenv("GOVC_URL")
	if u == "" {
		t.Skip("GOVC_URL not set")
	}
	p, _ := New(Config{Type: "esxi", Host: u, User: os.Getenv("GOVC_USERNAME"), Secret: os.Getenv("GOVC_PASSWORD"), Insecure: os.Getenv("GOVC_INSECURE") == "1"})
	r, err := p.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("live ESXi: %d host(s), %d VM(s)", len(r.Hosts), len(r.VMs))
	for _, h := range r.Hosts {
		t.Logf("host %s %s cpu %.0f%% mem %d/%d MB", h.Name, h.Health, h.CPUPct, h.MemUsed, h.MemTotal)
	}
	for _, v := range r.VMs {
		t.Logf("vm %s %s cpu %.0f%% mem %d/%d MB", v.Name, v.Power, v.CPUPct, v.MemUsed, v.MemTotal)
	}
}

// The simulator: every ESXi action runs for real against it.
func TestESXiOpsSimulator(t *testing.T) {
	simulator.Test(func(ctx context.Context, c *vim25.Client) {
		r, _ := esxiRead(ctx, c)
		name := r.VMs[0].Name
		vm, err := esxiVM(ctx, c, name)
		if err != nil {
			t.Fatal(err)
		}
		do := func(a Action) (string, error) { return esxiDo(ctx, vm, a) }
		i, _ := esxiInfo(ctx, vm)
		if i.Power == "off" {
			if _, err := do(Action{Kind: "poweron"}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := do(Action{Kind: "snap-create", Name: "s1"}); err != nil {
			t.Fatal(err)
		}
		if i, _ = esxiInfo(ctx, vm); len(i.Snapshots) != 1 || i.Snapshots[0] != "s1" {
			t.Fatalf("%+v", i)
		}
		if _, err := do(Action{Kind: "disk-grow", GB: i.Disks[0].GB + 5}); err == nil || !strings.Contains(err.Error(), "snapshot") {
			t.Fatalf("grow with a snapshot must be refused: %v", err)
		}
		if _, err := do(Action{Kind: "snap-delete", Name: "s1"}); err != nil {
			t.Fatal(err)
		}
		if _, err := do(Action{Kind: "disk-grow", GB: i.Disks[0].GB}); err == nil {
			t.Fatal("shrink or same size must be refused")
		}
		if _, err := do(Action{Kind: "disk-grow", GB: i.Disks[0].GB + 5}); err != nil {
			t.Fatal(err)
		}
		if n, _ := esxiInfo(ctx, vm); n.Disks[0].GB != i.Disks[0].GB+5 {
			t.Fatalf("disk %+v", n.Disks)
		}
		if _, err := do(Action{Kind: "disk-add", GB: 0}); err == nil {
			t.Fatal("zero-size new disk must be refused")
		}
		if _, err := do(Action{Kind: "disk-add", GB: 3}); err != nil {
			t.Fatal(err)
		}
		if n, _ := esxiInfo(ctx, vm); len(n.Disks) != len(i.Disks)+1 {
			t.Fatalf("disks %+v", n.Disks)
		}
		if _, err := do(Action{Kind: "memory", MB: 3}); err == nil {
			t.Fatal("bad memory must be refused")
		}
		if _, err := do(Action{Kind: "restart"}); err != nil {
			t.Fatal(err)
		}
	})
}

// Live READ-ONLY check of the ops code path (Info only, never an action) on the first VM not matching TETHER_PLAYER_GATE.
func TestESXiLiveInfo(t *testing.T) {
	u := os.Getenv("GOVC_URL")
	if u == "" {
		t.Skip("GOVC_URL not set")
	}
	e := &esxi{Config{Type: "esxi", Host: u, User: os.Getenv("GOVC_USERNAME"), Secret: os.Getenv("GOVC_PASSWORD"), Insecure: os.Getenv("GOVC_INSECURE") == "1"}}
	r, err := e.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range r.VMs {
		if g := os.Getenv("TETHER_PLAYER_GATE"); g != "" && regexp.MustCompile("(?i)"+g).MatchString(v.Name) {
			continue
		}
		i, err := e.Info(context.Background(), v.Name)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %+v", v.Name, i)
		return
	}
}
