package main

import (
	"testing"

	"github.com/shirou/gopsutil/v4/disk"
)

func TestSkipDisk(t *testing.T) {
	const g = 1 << 30
	for _, c := range []struct {
		p    disk.PartitionStat
		size uint64
		skip bool
	}{
		{disk.PartitionStat{Mountpoint: "C:", Fstype: "NTFS"}, 100 * g, false},
		{disk.PartitionStat{Mountpoint: "D:", Fstype: "NTFS"}, 500 * g, false},
		{disk.PartitionStat{Mountpoint: "E:", Fstype: "NTFS"}, 500 << 20, true}, // recovery
		{disk.PartitionStat{Mountpoint: "/", Fstype: "ext4"}, 50 * g, false},
		{disk.PartitionStat{Mountpoint: "/data", Fstype: "xfs"}, 500 * g, false},
		{disk.PartitionStat{Mountpoint: "/boot/efi", Fstype: "vfat"}, 2 * g, true},
		{disk.PartitionStat{Mountpoint: "/run", Fstype: "tmpfs"}, 2 * g, true},
		{disk.PartitionStat{Mountpoint: "/snap/core/1", Fstype: "squashfs"}, 2 * g, true},
		{disk.PartitionStat{Mountpoint: "/mnt/x", Fstype: "ext4", Device: "/dev/loop3"}, 2 * g, true},
	} {
		if skipDisk(c.p, c.size) != c.skip {
			t.Errorf("%s: want skip=%v", c.p.Mountpoint, c.skip)
		}
	}
}
