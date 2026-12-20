package hv

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/vmware/govmomi/vim25/types"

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
		 {"type":"storage","id":"storage/pve1/local","storage":"local","node":"pve1","status":"available","disk":1000000000,"maxdisk":10000000000},
		 {"type":"storage","id":"storage/pve1/nfs","storage":"nfs","node":"pve1","status":"unknown"}]}`))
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
	if len(r.Hosts) != 1 || r.Hosts[0].Name != "pve1" || r.Hosts[0].Health != "bad" || r.Hosts[0].MemTotal != 8192 {
		t.Fatalf("hosts %+v", r.Hosts)
	}
	if len(r.Datastores) != 2 || r.Datastores[0].Health != "ok" || r.Datastores[0].FreeMB != 8583 || r.Datastores[1].Health != "bad" || r.Hosts[0].Health != "bad" || !strings.Contains(r.Hosts[0].Detail, "nfs") {
		t.Fatalf("datastores %+v / host %+v", r.Datastores, r.Hosts[0])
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
		if len(r.Datastores) == 0 || r.Datastores[0].Name == "" || r.Datastores[0].CapMB == 0 || !r.Datastores[0].Accessible || len(r.Datastores[0].Hosts) == 0 {
			t.Fatalf("datastores %+v", r.Datastores)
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
		if len(i.Snaps) != 1 || i.Snaps[0].Name != "s1" || i.Snaps[0].Desc != "made by Tether" || i.Snaps[0].Created == 0 {
			t.Fatalf("snapshot details %+v", i.Snaps)
		}
		if _, err := do(Action{Kind: "snap-revert", Name: "nope"}); err == nil {
			t.Fatal("reverting to a missing snapshot must be refused")
		}
		if _, err := do(Action{Kind: "snap-revert", Name: "s1"}); err != nil {
			t.Fatal(err)
		}
		if _, err := do(Action{Kind: "disk-grow", GB: i.Disks[0].GB + 5}); err == nil || !strings.Contains(err.Error(), "snapshot") {
			t.Fatalf("grow with a snapshot must be refused: %v", err)
		}
		if _, err := do(Action{Kind: "snap-delete", Name: "s1"}); err != nil {
			t.Fatal(err)
		}
		// group 3: description + memory/quiesce options, delete all, suspend
		if _, err := do(Action{Kind: "snap-create", Name: "s2", Arg: "before patch", Flag: true}); err != nil {
			t.Fatal(err)
		}
		if _, err := do(Action{Kind: "snap-create", Name: "s3"}); err != nil {
			t.Fatal(err)
		}
		if i, _ = esxiInfo(ctx, vm); len(i.Snaps) != 2 || i.Snaps[0].Desc != "before patch" {
			t.Fatalf("snapshot options %+v", i.Snaps)
		}
		if _, err := do(Action{Kind: "snap-delete-all"}); err != nil {
			t.Fatal(err)
		}
		if i, _ = esxiInfo(ctx, vm); len(i.Snapshots) != 0 {
			t.Fatalf("delete all left %v", i.Snapshots)
		}
		if _, err := do(Action{Kind: "snap-delete-all"}); err == nil {
			t.Fatal("delete all with no snapshots must say so")
		}
		if _, err := do(Action{Kind: "suspend"}); err != nil {
			t.Fatal(err)
		}
		if _, err := do(Action{Kind: "suspend"}); err == nil {
			t.Fatal("suspending a VM that is not on must be refused")
		}
		if _, err := do(Action{Kind: "snap-create", Name: "s4", Flag2: true}); err == nil {
			t.Fatal("quiesce on a VM that is not running must be refused")
		}
		if _, err := do(Action{Kind: "poweron"}); err != nil {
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
		if len(i.Nets) == 0 || i.Nets[0].MAC == "" || len(i.Networks) == 0 {
			t.Fatalf("network cards %+v / %v", i.Nets, i.Networks)
		}
		if _, err := do(Action{Kind: "net-set", Disk: 0, Net: "no-such-pg"}); err == nil {
			t.Fatal("an unknown port group must be refused")
		}
		if _, err := do(Action{Kind: "net-set", Disk: 9, Net: i.Networks[0]}); err == nil {
			t.Fatal("an unknown card must be refused")
		}
		if _, err := do(Action{Kind: "net-set", Disk: 0, Net: i.Networks[len(i.Networks)-1]}); err != nil {
			t.Fatal(err)
		}
		if n, _ := esxiInfo(ctx, vm); n.Nets[0].Network != i.Networks[len(i.Networks)-1] {
			t.Fatalf("card not moved: %+v", n.Nets)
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

// Clone from a template against the simulator: validation, template list, the clone itself, duplicate refusal.
func TestESXiCloneSimulator(t *testing.T) {
	simulator.Test(func(ctx context.Context, c *vim25.Client) {
		r, _ := esxiRead(ctx, c)
		src, err := esxiVM(ctx, c, r.VMs[0].Name)
		if err != nil {
			t.Fatal(err)
		}
		if i, _ := esxiInfo(ctx, src); i.Power == "on" {
			pt, _ := src.PowerOff(ctx)
			task(ctx, pt, nil)
		}
		if err := src.MarkAsTemplate(ctx); err != nil {
			t.Fatal(err)
		}
		tn := r.VMs[0].Name
		for _, bad := range []CloneSpec{{Template: tn, Name: ""}, {Template: tn, Name: "a/b"}, {Template: tn, Name: "x", MB: 3}, {Template: "nope", Name: "x"}, {Template: tn, Name: tn}} {
			if _, err := esxiClone(ctx, c, bad); err == nil {
				t.Fatalf("must refuse %+v", bad)
			}
		}
		out, err := esxiClone(ctx, c, CloneSpec{Template: tn, Name: "fresh", MB: 2048, CPUs: 2, PowerOn: true})
		if err != nil || !strings.Contains(out, "powered on") {
			t.Fatalf("%q %v", out, err)
		}
		nv, _ := esxiVM(ctx, c, "fresh")
		if i, _ := esxiInfo(ctx, nv); i.MemMB != 2048 || i.CPUs != 2 || i.Power != "on" {
			t.Fatalf("%+v", i)
		}
		if _, err := esxiClone(ctx, c, CloneSpec{Template: "fresh", Name: "again"}); err == nil || !strings.Contains(err.Error(), "not a template") {
			t.Fatalf("a normal VM is not a template: %v", err)
		}
	})
}

func TestFinishStores(t *testing.T) {
	r := Result{Hosts: []HostInfo{{Name: "a", Health: "ok"}, {Name: "b", Health: "ok"}}, Datastores: []Datastore{
		{Name: "full", Hosts: []string{"a"}, CapMB: 1000, FreeMB: 40, Accessible: true},
		{Name: "low", Hosts: []string{"b"}, CapMB: 1000, FreeMB: 90, Accessible: true},
		{Name: "fine", Hosts: []string{"b"}, CapMB: 1000, FreeMB: 500, Accessible: true}}}
	finishStores(&r)
	if r.Datastores[0].Health != "bad" || r.Datastores[1].Health != "warn" || r.Datastores[2].Health != "ok" || r.Hosts[0].Health != "bad" || r.Hosts[1].Health != "warn" || !strings.Contains(r.Hosts[1].Detail, "low") {
		t.Fatalf("%+v", r)
	}
}

func TestOldSnaps(t *testing.T) {
	now := time.Now()
	tr := []types.VirtualMachineSnapshotTree{{CreateTime: now.AddDate(0, 0, -10), ChildSnapshotList: []types.VirtualMachineSnapshotTree{{CreateTime: now.AddDate(0, 0, -1)}}}}
	if n := oldSnaps(tr, now); n != 1 {
		t.Fatal(n)
	}
}

func TestESXiHealthSimulator(t *testing.T) {
	simulator.Test(func(ctx context.Context, c *vim25.Client) {
		v, err := esxiView(ctx, c, "health", "")
		if err != nil {
			t.Fatal(err)
		}
		h := v.(HealthView)
		if len(h.Hosts) == 0 || h.Hosts[0].Name == "" || len(h.Datastores) == 0 || h.Datastores[0].CapGB == 0 {
			t.Fatalf("%+v", h)
		}
	})
}

func TestHealthKind(t *testing.T) {
	if healthKind("vmfailedtopoweronevent") != "error" || healthKind("alarmstatuschangedevent") != "warning" || healthKind("vmpoweredonevent") != "" {
		t.Fatal("kinds")
	}
}

func TestESXiEditSimulator(t *testing.T) {
	simulator.Test(func(ctx context.Context, c *vim25.Client) {
		r, _ := esxiRead(ctx, c)
		vm, err := esxiVM(ctx, c, r.VMs[0].Name)
		if err != nil {
			t.Fatal(err)
		}
		do := func(a Action) error { _, err := esxiDo(ctx, vm, a); return err }
		i, _ := esxiInfo(ctx, vm)
		if i.Power == "on" {
			if err := do(Action{Kind: "poweroff"}); err != nil {
				t.Fatal(err)
			}
		}
		if err := do(Action{Kind: "notes", Arg: "hello"}); err != nil {
			t.Fatal(err)
		}
		if err := do(Action{Kind: "hotadd", Flag: true, Flag2: true}); err != nil {
			t.Fatal(err)
		}
		if err := do(Action{Kind: "cores-per-socket", Num: 7}); err == nil {
			t.Fatal("7 cores per socket does not divide the CPU count")
		}
		if err := do(Action{Kind: "cores-per-socket", Num: 1}); err != nil {
			t.Fatal(err)
		}
		if i, _ = esxiInfo(ctx, vm); i.Notes != "hello" || !i.HotAdd || !i.HotCPU || i.Cores != 1 {
			t.Fatalf("%+v", i)
		}
		if err := do(Action{Kind: "disk-remove", Disk: 0}); err == nil {
			t.Fatal("the only disk must not be removable")
		}
		if err := do(Action{Kind: "disk-add", GB: 1}); err != nil {
			t.Fatal(err)
		}
		if err := do(Action{Kind: "disk-remove", Disk: 1}); err != nil {
			t.Fatal(err)
		}
		if err := do(Action{Kind: "rename", Arg: "a/b"}); err == nil {
			t.Fatal("slash in name must be refused")
		}
		if err := do(Action{Kind: "rename", Arg: "renamed-vm"}); err != nil {
			t.Fatal(err)
		}
		vm, err = esxiVM(ctx, c, "renamed-vm")
		if err != nil {
			t.Fatal(err)
		}
		if err := do(Action{Kind: "vm-delete"}); err != nil {
			t.Fatal(err)
		}
		if _, err := esxiVM(ctx, c, "renamed-vm"); err == nil {
			t.Fatal("deleted VM still there")
		}
	})
}
