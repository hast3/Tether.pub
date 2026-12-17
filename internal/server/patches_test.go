package server

import (
	"strings"
	"testing"

	"github.com/hast3/tether/internal/proto"
)

func TestInstallCommand(t *testing.T) {
	p := &proto.Patches{Manager: "apt", Updates: []proto.Update{{Name: "libssl3", Security: true}, {Name: "vim"}, {Name: "bad;rm -rf /", Security: true}}}
	if c, _ := installCommand(p, "security"); !strings.Contains(c, "--only-upgrade libssl3") || strings.Contains(c, "vim") || strings.Contains(c, "rm") {
		t.Fatalf("security install must list only valid security package names: %q", c)
	}
	if c, _ := installCommand(p, "all"); !strings.HasSuffix(c, " upgrade") {
		t.Fatalf("%q", c)
	}
	if c, why := installCommand(&proto.Patches{Manager: "apt"}, "security"); c != "" || why == "" {
		t.Fatal("no security updates listed must refuse")
	}
	for m, want := range map[string]string{"dnf": "dnf -y upgrade --security", "yum": "yum -y update --security", "zypper": "zypper -n patch --category security"} {
		if c, _ := installCommand(&proto.Patches{Manager: m}, "security"); c != want {
			t.Fatalf("%s: %q", m, c)
		}
	}
	if c, why := installCommand(&proto.Patches{Manager: "pacman"}, "security"); c != "" || why == "" {
		t.Fatal("arch has no security marking: must refuse")
	}
	if c, _ := installCommand(&proto.Patches{Manager: "pacman"}, "all"); c != "pacman -Syu --noconfirm" {
		t.Fatalf("%q", c)
	}
	if c, _ := installCommand(&proto.Patches{Manager: "windows"}, "security"); !strings.Contains(c, "$scope='security'") {
		t.Fatal("windows scope not set")
	}
}

func TestPatchesStoredAndInstallBlocked(t *testing.T) {
	s := testServer(t)
	tasks := 0
	for id, n := range map[string]string{"r1": "Home Assistant", "ok1": "pc-1"} {
		s.db.Exec(`INSERT INTO machines(id,name,os,key_hash,created,last_seen) VALUES(?,?,'linux','k',1,?)`, id, n, now())
		s.liveState[id] = &live{hello: proto.Hello{Version: "0.0.19"}, send: func(proto.Msg) error { tasks++; return nil }}
		s.storePatches(id, &proto.Patches{Manager: "apt", Pending: 3, Security: 1, Updates: []proto.Update{{Name: "libssl3", Security: true}}})
	}
	if ps := s.patchSummaries(); ps["ok1"]["pending"] != 3 || ps["ok1"]["security"] != 1 {
		t.Fatalf("%v", ps)
	}
	p, _ := s.loadPatches("r1")
	cmd, _ := installCommand(p, "all")
	if _, code, _ := s.dispatch("tester", "", "r1", cmd, "", 600, "patch install (all)"); code != 403 || tasks != 0 {
		t.Fatalf("always-blocked machine must refuse installs: code %d tasks %d", code, tasks)
	}
	if _, code, _ := s.dispatch("tester", "", "ok1", cmd, "", 600, "patch install (all)"); code != 200 || tasks != 1 {
		t.Fatalf("ordinary machine must get the install: code %d tasks %d", code, tasks)
	}
}
