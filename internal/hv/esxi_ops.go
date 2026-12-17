package hv

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vmware/govmomi/find"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/mo"
	"github.com/vmware/govmomi/vim25/types"
)

func (e *esxi) Info(ctx context.Context, name string) (VMInfo, error) {
	cl, err := e.connect(ctx)
	if err != nil {
		return VMInfo{}, err
	}
	defer cl.Logout(ctx)
	vm, err := esxiVM(ctx, cl.Client, name)
	if err != nil {
		return VMInfo{}, err
	}
	return esxiInfo(ctx, vm)
}

func (e *esxi) Do(ctx context.Context, name string, a Action) (string, error) {
	cl, err := e.connect(ctx)
	if err != nil {
		return "", err
	}
	defer cl.Logout(ctx)
	vm, err := esxiVM(ctx, cl.Client, name)
	if err != nil {
		return "", err
	}
	out, err := esxiDo(ctx, vm, a)
	if err != nil {
		return "", errText(err, e.c.Secret)
	}
	return out, nil
}

func esxiVM(ctx context.Context, c *vim25.Client, name string) (*object.VirtualMachine, error) {
	f := find.NewFinder(c, true)
	dc, err := f.DefaultDatacenter(ctx)
	if err != nil {
		return nil, err
	}
	f.SetDatacenter(dc)
	return f.VirtualMachine(ctx, name)
}

func snapNames(ts []types.VirtualMachineSnapshotTree) (out []string) {
	for _, t := range ts {
		out = append(out, t.Name)
		out = append(out, snapNames(t.ChildSnapshotList)...)
	}
	return
}

func esxiProps(ctx context.Context, vm *object.VirtualMachine) (mo.VirtualMachine, error) {
	var m mo.VirtualMachine
	err := vm.Properties(ctx, vm.Reference(), []string{"config", "snapshot", "runtime.powerState"}, &m)
	if err == nil && m.Config == nil {
		err = errors.New("this login cannot read the VM's configuration")
	}
	return m, err
}

func esxiInfo(ctx context.Context, vm *object.VirtualMachine) (VMInfo, error) {
	m, err := esxiProps(ctx, vm)
	if err != nil {
		return VMInfo{}, err
	}
	i := VMInfo{Power: map[types.VirtualMachinePowerState]string{"poweredOn": "on", "poweredOff": "off", "suspended": "suspended"}[m.Runtime.PowerState],
		MemMB: int64(m.Config.Hardware.MemoryMB), CPUs: m.Config.Hardware.NumCPU, HotAdd: m.Config.MemoryHotAddEnabled != nil && *m.Config.MemoryHotAddEnabled, Disks: []DiskInfo{}, Snapshots: []string{}}
	for _, d := range object.VirtualDeviceList(m.Config.Hardware.Device).SelectByType((*types.VirtualDisk)(nil)) {
		dk := d.(*types.VirtualDisk)
		i.Disks = append(i.Disks, DiskInfo{Label: dk.DeviceInfo.GetDescription().Label, GB: dk.CapacityInKB >> 20})
	}
	if m.Snapshot != nil {
		i.Snapshots = append(i.Snapshots, snapNames(m.Snapshot.RootSnapshotList)...)
	}
	return i, nil
}

func waitPower(ctx context.Context, vm *object.VirtualMachine, want types.VirtualMachinePowerState, d time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	if err := vm.WaitForPowerState(ctx, want); err != nil {
		return fmt.Errorf("the VM did not reach %s in time", want)
	}
	return nil
}

func task(ctx context.Context, t *object.Task, err error) error {
	if err != nil {
		return err
	}
	return t.Wait(ctx)
}

func esxiDo(ctx context.Context, vm *object.VirtualMachine, a Action) (string, error) {
	i, err := esxiInfo(ctx, vm)
	if err != nil {
		return "", err
	}
	switch a.Kind {
	case "poweron":
		if i.Power == "on" {
			return "", errors.New("it is already on")
		}
		t, err := vm.PowerOn(ctx)
		return "powered on", task(ctx, t, err)
	case "shutdown":
		if i.Power != "on" {
			return "", errors.New("it is not on")
		}
		if err := vm.ShutdownGuest(ctx); err != nil {
			return "", fmt.Errorf("guest shut down failed (is VMware Tools running?): %w", err)
		}
		return "guest shut down requested", nil
	case "restart":
		if i.Power != "on" {
			return "", errors.New("it is not on")
		}
		if err := vm.RebootGuest(ctx); err == nil {
			return "guest restart requested", nil
		}
		t, err := vm.Reset(ctx) // no VMware Tools: hard reset
		return "hard reset (the guest did not answer a restart)", task(ctx, t, err)
	case "snap-create":
		t, err := vm.CreateSnapshot(ctx, a.Name, "made by Tether", false, false)
		return "snapshot " + a.Name + " created", task(ctx, t, err)
	case "snap-delete":
		found := false
		for _, n := range i.Snapshots {
			found = found || n == a.Name
		}
		if !found {
			return "", errors.New("no snapshot with that name")
		}
		t, err := vm.RemoveSnapshot(ctx, a.Name, false, nil)
		return "snapshot " + a.Name + " deleted", task(ctx, t, err)
	case "memory":
		if a.MB < 512 || a.MB%4 != 0 {
			return "", errors.New("memory must be at least 512 MB and a multiple of 4")
		}
		return cycleReconfig(ctx, vm, i, i.HotAdd && a.MB > i.MemMB, types.VirtualMachineConfigSpec{MemoryMB: a.MB}, fmt.Sprintf("memory set to %d MB", a.MB))
	case "cpu":
		if a.CPUs < 1 || a.CPUs > 128 {
			return "", errors.New("CPU count must be 1 to 128")
		}
		// shortcut: a CPU change always takes a guest shut down and power on, never hot-add; upgrade if CPU hot-add is ever needed
		return cycleReconfig(ctx, vm, i, false, types.VirtualMachineConfigSpec{NumCPUs: a.CPUs}, fmt.Sprintf("CPU count set to %d", a.CPUs))
	case "disk-grow":
		if len(i.Snapshots) > 0 {
			return "", errors.New("this VM has a snapshot; delete it first (a disk cannot grow while one exists)")
		}
		if a.Disk < 0 || a.Disk >= len(i.Disks) {
			return "", errors.New("no such disk")
		}
		if a.GB <= i.Disks[a.Disk].GB {
			return "", fmt.Errorf("new size must be larger than %d GB (disks are never shrunk)", i.Disks[a.Disk].GB)
		}
		m, err := esxiProps(ctx, vm)
		if err != nil {
			return "", err
		}
		d := object.VirtualDeviceList(m.Config.Hardware.Device).SelectByType((*types.VirtualDisk)(nil))[a.Disk].(*types.VirtualDisk)
		d.CapacityInKB, d.CapacityInBytes = a.GB<<20, a.GB<<30
		t, err := vm.Reconfigure(ctx, types.VirtualMachineConfigSpec{DeviceChange: []types.BaseVirtualDeviceConfigSpec{
			&types.VirtualDeviceConfigSpec{Operation: types.VirtualDeviceConfigSpecOperationEdit, Device: d}}})
		return fmt.Sprintf("disk grown to %d GB; extend the partition inside the guest OS", a.GB), task(ctx, t, err)
	case "disk-add":
		if a.GB < 1 || a.GB > 4096 {
			return "", errors.New("new disk size must be 1 to 4096 GB")
		}
		m, err := esxiProps(ctx, vm)
		if err != nil {
			return "", err
		}
		devs := object.VirtualDeviceList(m.Config.Hardware.Device)
		ctl, err := devs.FindDiskController("")
		if err != nil {
			return "", fmt.Errorf("no disk controller found: %w", err)
		}
		old := devs.SelectByType((*types.VirtualDisk)(nil))
		if len(old) == 0 {
			return "", errors.New("the VM has no disk to take the datastore from")
		}
		ob, _ := old[0].(*types.VirtualDisk).Backing.(*types.VirtualDiskFlatVer2BackingInfo)
		if ob == nil || ob.Datastore == nil {
			return "", errors.New("cannot tell which datastore the first disk is on")
		}
		dir := ob.FileName[:strings.LastIndex(ob.FileName, "/")+1] // "[ds] vmfolder/"
		nd := devs.CreateDisk(ctl, *ob.Datastore, fmt.Sprintf("%stether-%d.vmdk", dir, time.Now().Unix()))
		nd.CapacityInKB, nd.CapacityInBytes = a.GB<<20, a.GB<<30
		t, err := vm.Reconfigure(ctx, types.VirtualMachineConfigSpec{DeviceChange: []types.BaseVirtualDeviceConfigSpec{
			&types.VirtualDeviceConfigSpec{Operation: types.VirtualDeviceConfigSpecOperationAdd, FileOperation: types.VirtualDeviceConfigSpecFileOperationCreate, Device: nd}}})
		return fmt.Sprintf("new %d GB disk added; initialise and format it inside the guest OS", a.GB), task(ctx, t, err)
	}
	return "", errors.New("unknown action")
}

// cycleReconfig applies spec; a running VM that cannot take it live is shut down (guest) first and powered on after.
func cycleReconfig(ctx context.Context, vm *object.VirtualMachine, i VMInfo, hot bool, spec types.VirtualMachineConfigSpec, done string) (string, error) {
	cycle := i.Power == "on" && !hot
	if cycle {
		if err := vm.ShutdownGuest(ctx); err != nil {
			return "", fmt.Errorf("guest shut down failed, nothing changed (is VMware Tools running?): %w", err)
		}
		if err := waitPower(ctx, vm, types.VirtualMachinePowerStatePoweredOff, 3*time.Minute); err != nil {
			return "", fmt.Errorf("%w; nothing changed", err)
		}
	}
	t, err := vm.Reconfigure(ctx, spec)
	if err := task(ctx, t, err); err != nil {
		return "", err
	}
	if cycle {
		t, err := vm.PowerOn(ctx)
		if err := task(ctx, t, err); err != nil {
			return "", fmt.Errorf("changed but power on failed: %w", err)
		}
	}
	return done, nil
}
