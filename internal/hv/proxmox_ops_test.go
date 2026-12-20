package hv

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// A recorded-style Proxmox: one VM "web" (qemu 100, running) and one container "ct" (lxc 101). Every write is logged.
func fakePVEOps(t *testing.T) (*proxmox, *[]string) {
	var mu sync.Mutex
	var calls []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.Header.Get("Authorization") != "PVEAPIToken=ops@pve!t=SECRET" {
			w.WriteHeader(401)
			return
		}
		p := r.URL.Path[len("/api2/json"):]
		if r.Method != "GET" {
			mu.Lock()
			calls = append(calls, r.Method+" "+p+" "+string(b))
			mu.Unlock()
		}
		switch {
		case p == "/nodes":
			io.WriteString(w, `{"data":[{"node":"n1"}]}`)
		case p == "/cluster/nextid":
			io.WriteString(w, `{"data":"200"}`)
		case p == "/cluster/resources":
			io.WriteString(w, `{"data":[{"type":"qemu","name":"web","node":"n1","vmid":100,"status":"running"},{"type":"lxc","name":"ct","node":"n1","vmid":101,"status":"running"},{"type":"qemu","name":"dup","node":"n1","vmid":102},{"type":"qemu","name":"dup","node":"n1","vmid":103},{"type":"qemu","name":"tpl","node":"n1","vmid":104,"template":1}]}`)
		case strings.HasSuffix(p, "/config") && r.Method == "GET":
			io.WriteString(w, `{"data":{"memory":2048,"cores":2,"sockets":1,"scsi0":"local-lvm:vm-100-disk-0,size=32G","ide2":"local:iso/x.iso,media=cdrom,size=1G","net0":"virtio=AA,bridge=vmbr0"}}`)
		case strings.HasSuffix(p, "/status/current"):
			io.WriteString(w, `{"data":{"status":"running"}}`)
		case strings.HasSuffix(p, "/snapshot") && r.Method == "GET":
			io.WriteString(w, `{"data":[{"name":"s1","description":"d","snaptime":1700000000},{"name":"current"}]}`)
		case strings.Contains(p, "/tasks/"):
			io.WriteString(w, `{"data":{"status":"stopped","exitstatus":"OK"}}`)
		case strings.HasSuffix(p, "/config"), strings.HasSuffix(p, "/resize"):
			io.WriteString(w, `{"data":null}`)
		default:
			io.WriteString(w, `{"data":"UPID:n1:0001:0002:0003:qmx:100:ops@pve!t:"}`)
		}
	}))
	t.Cleanup(srv.Close)
	return &proxmox{Config{Type: "proxmox", Host: srv.URL, User: "ops@pve!t", Secret: "SECRET", Insecure: true}}, &calls
}

func TestProxmoxOps(t *testing.T) {
	p, calls := fakePVEOps(t)
	ctx := context.Background()
	i, err := p.Info(ctx, "web")
	if err != nil || i.Power != "on" || i.MemMB != 2048 || i.CPUs != 2 || len(i.Disks) != 1 || i.Disks[0].Label != "scsi0" || i.Disks[0].GB != 32 || len(i.Snaps) != 1 || i.Snaps[0].Name != "s1" {
		t.Fatalf("info: %+v %v", i, err)
	}
	if !strings.Contains(i.Link, "/#v1:0:=qemu/100") || !strings.Contains(strings.Join(i.Caps, " "), "reset") {
		t.Fatalf("link or caps: %+v", i)
	}
	if _, err := p.Info(ctx, "dup"); err == nil || !strings.Contains(err.Error(), "2 VMs") {
		t.Fatalf("duplicate names must be refused: %v", err)
	}
	if _, err := p.Info(ctx, "tpl"); err == nil {
		t.Fatal("templates are not VMs")
	}
	for _, c := range []struct {
		a    Action
		want string
	}{
		{Action{Kind: "poweroff"}, "POST /nodes/n1/qemu/100/status/stop"},
		{Action{Kind: "reset"}, "POST /nodes/n1/qemu/100/status/reset"},
		{Action{Kind: "snap-create", Name: "a-1"}, "POST /nodes/n1/qemu/100/snapshot description=made+by+Tether&snapname=a-1"},
		{Action{Kind: "snap-revert", Name: "s1"}, "POST /nodes/n1/qemu/100/snapshot/s1/rollback"},
		{Action{Kind: "snap-delete", Name: "s1"}, "DELETE /nodes/n1/qemu/100/snapshot/s1"},
		{Action{Kind: "disk-grow", Disk: 0, GB: 40}, "PUT /nodes/n1/qemu/100/resize disk=scsi0&size=40G"},
	} {
		*calls = nil
		if _, err := p.Do(ctx, "web", c.a); err != nil || len(*calls) != 1 || !strings.Contains((*calls)[0], c.want) {
			t.Fatalf("%s: %v %v, want %s", c.a.Kind, err, *calls, c.want)
		}
	}
	// a running VM takes a memory change through shut down, config, start; a container takes it live
	*calls = nil
	if _, err := p.Do(ctx, "web", Action{Kind: "memory", MB: 4096}); err != nil || len(*calls) != 3 || !strings.Contains((*calls)[1], "PUT /nodes/n1/qemu/100/config memory=4096") {
		t.Fatalf("memory cycle: %v %v", err, *calls)
	}
	*calls = nil
	if _, err := p.Do(ctx, "ct", Action{Kind: "cpu", CPUs: 4}); err != nil || len(*calls) != 1 || !strings.Contains((*calls)[0], "PUT /nodes/n1/lxc/101/config cores=4") {
		t.Fatalf("container cpu: %v %v", err, *calls)
	}
	// refusals send nothing
	*calls = nil
	for _, a := range []Action{
		{Kind: "snap-revert", Name: "nope"}, {Kind: "snap-delete", Name: "../x"}, {Kind: "snap-create", Name: "bad name"}, {Kind: "snap-create", Name: "s1"},
		{Kind: "disk-grow", Disk: 0, GB: 32}, {Kind: "disk-grow", Disk: 5, GB: 99}, {Kind: "memory", MB: 100}, {Kind: "disk-add", GB: 5}, {Kind: "net-set"}, {Kind: "shell"},
	} {
		if _, err := p.Do(ctx, "web", a); err == nil {
			t.Fatalf("%+v must be refused", a)
		}
	}
	if _, err := p.Do(ctx, "ct", Action{Kind: "reset"}); err == nil {
		t.Fatal("a container has no hard reset")
	}
	if len(*calls) != 0 {
		t.Fatalf("refused actions sent %v", *calls)
	}
	bad := &proxmox{Config{Type: "proxmox", Host: p.c.Host, User: "x", Secret: "SECRET", Insecure: true}}
	if _, err := bad.Do(ctx, "web", Action{Kind: "poweroff"}); err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("a wrong token must fail and not echo the secret: %v", err)
	}
}

func TestProxmoxCloneAndViews(t *testing.T) {
	p, calls := fakePVEOps(t)
	ctx := context.Background()
	tp, err := p.Templates(ctx)
	if err != nil || len(tp) != 1 || tp[0] != "tpl" {
		t.Fatalf("templates %v %v", tp, err)
	}
	if _, err := p.Clone(ctx, CloneSpec{Template: "tpl", Name: "bad name"}); err == nil {
		t.Fatal("bad name accepted")
	}
	if _, err := p.Clone(ctx, CloneSpec{Template: "tpl", Name: "new1", IP: "1.2.3.4"}); err == nil {
		t.Fatal("IP must be refused")
	}
	if _, err := p.Clone(ctx, CloneSpec{Template: "web", Name: "new1"}); err == nil {
		t.Fatal("a normal VM is not a template unless Live")
	}
	if _, err := p.Clone(ctx, CloneSpec{Template: "tpl", Name: "web"}); err == nil {
		t.Fatal("existing name accepted")
	}
	if out, err := p.Clone(ctx, CloneSpec{Template: "tpl", Name: "new1", MB: 1024, PowerOn: true}); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	got := strings.Join(*calls, "\n")
	if !strings.Contains(got, "POST /nodes/n1/qemu/104/clone") || !strings.Contains(got, "full=1") || !strings.Contains(got, "memory=1024") || !strings.Contains(got, "/status/start") {
		t.Fatalf("calls:\n%s", got)
	}
	if _, err := p.View(ctx, "pve-bogus", ""); err == nil {
		t.Fatal("unknown view")
	}
	if _, err := p.View(ctx, "pve-status", ""); err != nil {
		t.Fatal(err)
	}
}
