package hv

import (
	"context"
	"strings"
	"testing"
)

// A fake WinRM: answers the info script with a VM in the given state and records every other script.
func fakeHV(state string, ran *[]string) *hyperv {
	return &hyperv{cfg: Config{Secret: "pw"}, run: func(_ context.Context, _ Config, s string) (string, error) {
		if strings.Contains(s, "ConvertTo-Json") {
			return `{"state":"` + state + `","cpus":2,"memMB":2048,"dynamic":false,"disks":[{"path":"C:\\a.vhdx","gb":40}],"snaps":[{"name":"before","created":1700000000}]}`, nil
		}
		*ran = append(*ran, s)
		return "", nil
	}}
}

func TestHyperVOps(t *testing.T) {
	ctx := context.Background()
	var ran []string
	h := fakeHV("Running", &ran)
	i, err := h.Info(ctx, "web 1")
	if err != nil || i.Power != "on" || i.CPUs != 2 || len(i.Snaps) != 1 || i.Disks[0].GB != 40 {
		t.Fatalf("%+v %v", i, err)
	}
	// Refused without running anything: needs power off, unknown checkpoint, already on, unknown action.
	for _, a := range []Action{{Kind: "cpu", CPUs: 4}, {Kind: "memory", MB: 4096}, {Kind: "disk-grow", GB: 80}, {Kind: "snap-revert", Name: "nope"}, {Kind: "poweron"}, {Kind: "bogus"}} {
		if _, err := h.Do(ctx, "web 1", a); err == nil {
			t.Errorf("%s should be refused", a.Kind)
		}
	}
	if len(ran) != 0 {
		t.Fatalf("refused actions ran scripts: %v", ran)
	}
	// Allowed: the VM name never appears in the script text, only as base64, and is matched exactly.
	if _, err := h.Do(ctx, "web 1", Action{Kind: "snap-revert", Name: "before"}); err != nil {
		t.Fatal(err)
	}
	s := ran[0]
	if strings.Contains(s, "web 1") || !strings.Contains(s, b64("web 1")) || !strings.Contains(s, "-ceq") || !strings.Contains(s, "Restore-VMSnapshot") {
		t.Fatal(s)
	}
	// A hostile name is only ever data.
	ran = nil
	evil := "x'; Remove-VM * -Force; '"
	if _, err := h.Do(ctx, evil, Action{Kind: "snap-create", Name: evil}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(ran[0], "Remove-VM") {
		t.Fatal(ran[0])
	}
	// Off VM: edits allowed, grow must be larger.
	ran = nil
	h = fakeHV("Off", &ran)
	for _, a := range []Action{{Kind: "cpu", CPUs: 4}, {Kind: "memory", MB: 4096}, {Kind: "disk-grow", GB: 80}, {Kind: "poweron"}} {
		if _, err := h.Do(ctx, "w", a); err != nil {
			t.Errorf("%s: %v", a.Kind, err)
		}
	}
	if len(ran) != 4 {
		t.Fatal(ran)
	}
	if _, err := h.Do(ctx, "w", Action{Kind: "disk-grow", GB: 40}); err == nil {
		t.Fatal("same size must be refused")
	}
}

func TestHyperVView(t *testing.T) {
	h := &hyperv{cfg: Config{}, run: func(_ context.Context, _ Config, s string) (string, error) {
		if strings.Contains(s, "Start-VM") || strings.Contains(s, "Set-") || strings.Contains(s, "Remove-") {
			t.Error("views must only read")
		}
		return `{"volumes":[{"drive":"D","sizeGB":100,"freeGB":50}]}`, nil
	}}
	for _, k := range []string{"hv-storage", "hv-network"} {
		if _, err := h.View(context.Background(), k, ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.View(context.Background(), "x", ""); err == nil {
		t.Fatal("unknown view")
	}
}
