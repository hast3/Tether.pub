package main

import (
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/hast3/tether/internal/proto"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
)

// inventory is what Tether shows on a machine's Inventory tab; read-only facts.
func inventory() *proto.Inventory {
	inv := &proto.Inventory{}
	if h, err := host.Info(); err == nil {
		inv.OSVersion = h.Platform + " " + h.PlatformVersion
		inv.Kernel = h.KernelVersion
		inv.Boot = int64(h.BootTime)
	}
	if c, err := cpu.Info(); err == nil && len(c) > 0 {
		inv.CPUModel = c[0].ModelName
	}
	inv.CPUCores = runtime.NumCPU()
	if m, err := mem.VirtualMemory(); err == nil {
		inv.MemTotal = m.Total
	}
	inv.Disks = disksNow()
	inv.IP = localIP()
	return inv
}

// virtName is the VM platform this machine runs on as a guest, "" when physical or unknown.
func virtName() string {
	if h, err := host.Info(); err == nil && h.VirtualizationRole == "guest" {
		return h.VirtualizationSystem
	}
	return ""
}

// localIP is the address this machine uses to reach the network (no packet is sent).
func localIP() string {
	c, err := net.Dial("udp", "192.0.2.1:9")
	if err != nil {
		return ""
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).IP.String()
}

// newestFile reports the age info for one watched folder (recursive, capped so a huge tree cannot stall the agent).
func newestFile(path string) proto.BackupRep {
	r := proto.BackupRep{Path: path}
	n := 0
	err := walkFiles(path, func(mod int64) bool {
		r.Files++
		r.Newest = max(r.Newest, mod)
		n++
		return n < 50000
	})
	if err != nil {
		r.Err = err.Error()
	}
	return r
}

func walkFiles(root string, fn func(mod int64) bool) error {
	if _, err := os.Stat(root); err != nil {
		return err
	}
	stop := errors.New("stop")
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, e := d.Info(); e == nil && !fn(info.ModTime().Unix()) {
			return stop
		}
		return nil
	})
	if err == stop {
		return nil
	}
	return err
}

var (
	watchMu sync.Mutex
	watches []proto.Watch
)

func checkWatches() []proto.BackupRep {
	watchMu.Lock()
	ws := append([]proto.Watch(nil), watches...)
	watchMu.Unlock()
	out := []proto.BackupRep{}
	for _, w := range ws {
		out = append(out, newestFile(w.Path))
	}
	return out
}
