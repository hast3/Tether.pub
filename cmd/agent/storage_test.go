package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/hast3/tether/internal/proto"
)

func fakeRun(calls *[]string) func(string, ...string) (string, error) {
	return func(name string, args ...string) (string, error) {
		*calls = append(*calls, name+" "+strings.Join(args, " "))
		switch {
		case name == "zpool" && args[0] == "list":
			return "tank\t1000\t400\tDEGRADED\n", nil
		case name == "zpool":
			return "  pool: tank\n state: DEGRADED\nstatus: A device is faulted.\n", nil
		case args[0] == "--scan":
			return "/dev/sda -d sat # /dev/sda, ATA device\n/dev/sdb -d sat # /dev/sdb, ATA device\n", nil
		case args[3] == "/dev/sda":
			return `{"smart_status":{"passed":true},"temperature":{"current":31}}`, nil
		}
		return "", errors.New("no such device")
	}
}

func TestBuildStorage(t *testing.T) {
	var calls []string
	r := buildStorage(fakeRun(&calls), func(string) bool { return true },
		"md0 : active raid1 sdb1[1] sda1[0]\n      100 blocks super 1.2 [2/2] [UU]\n", []proto.Disk{{Mount: "/", Used: 5, Total: 10}})
	if len(r.Pools) != 2 || r.Pools[0].Health != "warn" || r.Pools[1].Name != "md0" || len(r.Volumes) != 1 || r.Volumes[0].Name != "/" {
		t.Fatalf("%+v", r)
	}
	if len(r.Disks) != 1 || r.Disks[0].TempC != 31 { // sdb errors and is skipped
		t.Fatalf("disks: %+v", r.Disks)
	}
	for _, c := range calls { // read-only: nothing but list, status, scan and the SMART read
		if !strings.HasPrefix(c, "zpool list") && !strings.HasPrefix(c, "zpool status") && !strings.HasPrefix(c, "smartctl --scan") && !strings.HasPrefix(c, "smartctl -j -H -A") {
			t.Fatalf("unexpected command: %s", c)
		}
	}
}

func TestBuildStorageSmartAndAbsent(t *testing.T) {
	run := func(name string, args ...string) (string, error) {
		if args[0] == "--scan" {
			return "/dev/sda -d sat # x\n", nil
		}
		return `{"model_name":"M","smart_status":{"passed":false}}`, nil
	}
	r := buildStorage(run, func(n string) bool { return n == "smartctl" }, "", nil)
	if len(r.Disks) != 1 || r.Disks[0].Health != "bad" || r.Disks[0].Name != "/dev/sda" || len(r.Pools) != 0 {
		t.Fatalf("smart only: %+v", r)
	}
	r = buildStorage(func(string, ...string) (string, error) { t.Fatal("no tool may run when none exists"); return "", nil },
		func(string) bool { return false }, "", nil)
	if len(r.Disks)+len(r.Pools) != 0 {
		t.Fatalf("absent: %+v", r)
	}
}
