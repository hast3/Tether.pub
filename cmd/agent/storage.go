package main

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/hast3/tether/internal/proto"
	"github.com/hast3/tether/internal/storage"
)

// Storage report for a Linux host, sent only when the server asks ("storagecheck"). Read-only: zpool list/status,
// /proc/mdstat, smartctl -j -H -A. Each command is time-boxed; a missing tool leaves its section empty.

const storageStep = 10 * time.Second

// runOut runs one read-only command and returns its output. smartctl exits non-zero for many harmless reasons, so
// output is returned whenever there is some.
func runOut(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), storageStep)
	defer cancel()
	cmd := command(ctx, name, args...)
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.Output()
	if len(out) > 0 {
		err = nil
	}
	return string(out), err
}

func haveBin(name string) bool { _, err := exec.LookPath(name); return err == nil }

func storageReport() *proto.Msg {
	if runtime.GOOS != "linux" {
		return &proto.Msg{Type: "storage", Storage: &storage.Result{}, Note: "Linux only"}
	}
	mdstat, _ := os.ReadFile("/proc/mdstat")
	return &proto.Msg{Type: "storage", Storage: buildStorage(runOut, haveBin, string(mdstat), disksNow())}
}

// buildStorage is storageReport with the outside world passed in, so tests can feed fake command output.
func buildStorage(run func(string, ...string) (string, error), have func(string) bool, mdstat string, fs []proto.Disk) *storage.Result {
	r := &storage.Result{Pools: []storage.Pool{}, Volumes: []storage.Volume{}, Disks: []storage.Disk{}}
	if have("zpool") {
		if list, err := run("zpool", "list", "-Hp", "-o", "name,size,alloc,health"); err == nil {
			st, _ := run("zpool", "status")
			r.Pools = append(r.Pools, storage.ParseZpool(list, st)...)
		}
	}
	r.Pools = append(r.Pools, storage.ParseMdstat(mdstat)...)
	for _, d := range fs {
		r.Volumes = append(r.Volumes, storage.Volume{Name: d.Mount, Status: "mounted", Health: "ok", Total: int64(d.Total), Used: int64(d.Used)})
	}
	if have("smartctl") {
		scan, _ := run("smartctl", "--scan")
		for n, ln := range strings.Split(scan, "\n") {
			f := strings.Fields(strings.SplitN(ln, "#", 2)[0])
			if len(f) == 0 || !strings.HasPrefix(f[0], "/dev/") || n >= 32 {
				continue
			}
			js, err := run("smartctl", append([]string{"-j", "-H", "-A"}, f...)...)
			if err != nil {
				continue
			}
			if d, ok := storage.ParseSmart(f[0], js); ok {
				r.Disks = append(r.Disks, d)
			}
		}
	}
	return r
}
