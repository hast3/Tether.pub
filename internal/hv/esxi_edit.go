package hv

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vim25/types"
)

// esxiEdit: the VM edit actions (group 5). Arg = text, Num = number, Flag/Flag2 = switches, Disk = disk index.
// Disk removal keeps the file on the datastore (nothing is erased); delete destroys the VM and its files.
func esxiEdit(ctx context.Context, vm *object.VirtualMachine, i VMInfo, a Action) (string, error) {
	off := func() error {
		if i.Power != "off" {
			return errors.New("the VM must be powered off first")
		}
		return nil
	}
	switch a.Kind {
	case "rename":
		n := strings.TrimSpace(a.Arg)
		if n == "" || len(n) > 80 || strings.ContainsAny(n, "/%") {
			return "", errors.New("a name is required (up to 80 characters, no slash or %)")
		}
		t, err := vm.Rename(ctx, n)
		return "renamed to " + n, task(ctx, t, err)
	case "notes":
		if len(a.Arg) > 2000 {
			return "", errors.New("notes are limited to 2000 characters")
		}
		t, err := vm.Reconfigure(ctx, types.VirtualMachineConfigSpec{Annotation: a.Arg})
		return "notes saved", task(ctx, t, err)
	case "cores-per-socket":
		if err := off(); err != nil {
			return "", err
		}
		if a.Num < 1 || a.Num > 128 || int64(i.CPUs)%a.Num != 0 {
			return "", fmt.Errorf("cores per socket must divide the CPU count (%d) evenly", i.CPUs)
		}
		cps := int32(a.Num)
		t, err := vm.Reconfigure(ctx, types.VirtualMachineConfigSpec{NumCoresPerSocket: &cps})
		return fmt.Sprintf("%d cores per socket", a.Num), task(ctx, t, err)
	case "hotadd": // Flag = memory hot-add, Flag2 = CPU hot-add
		if err := off(); err != nil {
			return "", err
		}
		t, err := vm.Reconfigure(ctx, types.VirtualMachineConfigSpec{MemoryHotAddEnabled: &a.Flag, CpuHotAddEnabled: &a.Flag2})
		return fmt.Sprintf("hot-add: memory %v, CPU %v", a.Flag, a.Flag2), task(ctx, t, err)
	case "disk-remove":
		if err := off(); err != nil {
			return "", err
		}
		if a.Disk < 0 || a.Disk >= len(i.Disks) {
			return "", errors.New("no such disk")
		}
		if len(i.Disks) == 1 {
			return "", errors.New("this is the only disk; remove the VM instead")
		}
		m, err := esxiProps(ctx, vm)
		if err != nil {
			return "", err
		}
		disks := object.VirtualDeviceList(m.Config.Hardware.Device).SelectByType((*types.VirtualDisk)(nil))
		return fmt.Sprintf("disk %d detached; its file is kept on the datastore", a.Disk+1), vm.RemoveDevice(ctx, true, disks[a.Disk])
	case "unregister":
		if err := off(); err != nil {
			return "", err
		}
		return "removed from the host's list; its files are kept on the datastore", vm.Unregister(ctx)
	case "vm-delete":
		if err := off(); err != nil {
			return "", err
		}
		t, err := vm.Destroy(ctx)
		return "DELETED with its files", task(ctx, t, err)
	}
	return "", errors.New("unknown action")
}
