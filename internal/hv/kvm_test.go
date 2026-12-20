package hv

import (
	"context"
	"strings"
	"testing"
)

// A fake SSH: answers the list commands from a canned libvirt and records anything else.
func fakeKVM(state string, ran *[]string) *kvm {
	return &kvm{cfg: Config{Secret: "pw"}, run: func(_ context.Context, _ Config, cmd string) (string, error) {
		switch {
		case strings.HasPrefix(cmd, "hostname"):
			return "kvm1\nCPU(s):  8\nMemory size:  16777216 KiB\n---\nweb\trunning\t2\t2097152\ndb\tshut off\t4\t4194304\n", nil
		case strings.HasSuffix(cmd, "list --all --name"):
			return "web\ndb\n", nil
		case strings.Contains(cmd, "domstate"):
			return state + "\n2 2097152\n---\nbefore\n", nil
		}
		*ran = append(*ran, cmd)
		return "", nil
	}}
}

func TestKVM(t *testing.T) {
	ctx := context.Background()
	var ran []string
	k := fakeKVM("running", &ran)
	r, err := k.List(ctx)
	if err != nil || r.Hosts[0].Name != "kvm1" || r.Hosts[0].MemTotal != 16384 || len(r.VMs) != 2 || r.VMs[0].Power != "on" || r.VMs[1].Power != "off" || r.VMs[1].CPUs != 4 || r.VMs[1].MemTotal != 4096 {
		t.Fatalf("%+v %v", r, err)
	}
	i, err := k.Info(ctx, "web")
	if err != nil || i.Power != "on" || i.CPUs != 2 || i.MemMB != 2048 || len(i.Snapshots) != 1 {
		t.Fatalf("%+v %v", i, err)
	}
	// Refused without running anything: shell text and unknown names, already on, unknown snapshot, unknown action.
	for _, n := range []string{"web; reboot", "nope", "$(id)", "", "a b"} {
		if _, err := k.Do(ctx, n, Action{Kind: "restart"}); err == nil {
			t.Errorf("name %q must be refused", n)
		}
	}
	for _, a := range []Action{{Kind: "poweron"}, {Kind: "snap-revert", Name: "nope"}, {Kind: "snap-create", Name: "x;id"}, {Kind: "snap-create", Name: "before"}, {Kind: "memory", MB: 1024}} {
		if _, err := k.Do(ctx, "web", a); err == nil {
			t.Errorf("%s should be refused", a.Kind)
		}
	}
	if len(ran) != 0 {
		t.Fatalf("refused actions ran: %v", ran)
	}
	if _, err := k.Do(ctx, "web", Action{Kind: "snap-revert", Name: "before"}); err != nil || ran[0] != "virsh -c qemu:///system snapshot-revert 'web' 'before'" {
		t.Fatalf("%v %v", ran, err)
	}
	ran = nil
	k = fakeKVM("paused", &ran)
	if _, err := k.Do(ctx, "web", Action{Kind: "poweron"}); err != nil || !strings.Contains(ran[0], " resume ") {
		t.Fatalf("%v %v", ran, err)
	}
	if _, err := New(Config{Type: "kvm"}); err != nil {
		t.Fatal(err)
	}
	if _, err := kvmSSH(ctx, Config{}, "x"); err == nil {
		t.Fatal("no key store must refuse")
	}
}
