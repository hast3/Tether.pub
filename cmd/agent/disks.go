package main

import (
	"runtime"
	"sort"
	"strings"

	"github.com/hast3/tether/internal/proto"
	"github.com/shirou/gopsutil/v4/disk"
)

const minDiskBytes = 1 << 30 // anything under 1 GiB is a recovery, EFI or reserved partition

// skipDisk: pseudo and tiny volumes nobody wants on a card.
func skipDisk(p disk.PartitionStat, total uint64) bool {
	if total < minDiskBytes {
		return true
	}
	switch strings.ToLower(p.Fstype) {
	case "tmpfs", "devtmpfs", "squashfs", "overlay", "ramfs", "efivarfs", "":
		return true
	case "vfat", "fat32", "fat":
		if runtime.GOOS != "windows" { // Linux EFI partition; on Windows a FAT32 USB backup disk is real
			return true
		}
	}
	m := strings.ToLower(p.Mountpoint)
	for _, pre := range []string{"/boot", "/snap", "/dev", "/run", "/sys", "/proc", "/var/lib/docker", "/var/lib/containers"} {
		if m == pre || strings.HasPrefix(m, pre+"/") {
			return true
		}
	}
	return strings.HasPrefix(p.Device, "/dev/loop")
}

// disksNow lists the real disks: C:\ (or /) first, then the others by name.
func disksNow() []proto.Disk {
	var out []proto.Disk
	parts, err := disk.Partitions(false)
	if err != nil && len(parts) == 0 { // gopsutil returns the drives it could read together with a warning: keep them
		return nil
	}
	for _, p := range parts {
		if u, err := disk.Usage(p.Mountpoint); err == nil && u.Total > 0 && !skipDisk(p, u.Total) {
			out = append(out, proto.Disk{Mount: p.Mountpoint, Used: u.Used, Total: u.Total})
		}
	}
	first := func(m string) bool { return m == "/" || strings.EqualFold(m, "C:") || strings.EqualFold(m, `C:\`) }
	sort.SliceStable(out, func(i, j int) bool {
		if fi, fj := first(out[i].Mount), first(out[j].Mount); fi != fj {
			return fi
		}
		return strings.ToLower(out[i].Mount) < strings.ToLower(out[j].Mount)
	})
	return out
}
