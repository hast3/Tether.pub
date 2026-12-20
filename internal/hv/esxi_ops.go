package hv

import (
	"context"
	"errors"
	"fmt"
	"slices"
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

// snapSizes maps snapshot id to its size in MB from layoutEx: the snapshot's own data files plus the
// disk delta it froze. Approximate (the host client shows no size at all); missing layout = no entry.
func snapSizes(m mo.VirtualMachine) map[string]int64 {
	out := map[string]int64{}
	if m.LayoutEx == nil {
		return out
	}
	size := map[int32]int64{}
	for _, f := range m.LayoutEx.File {
		size[f.Key] = f.Size
	}
	for _, sn := range m.LayoutEx.Snapshot {
		var b int64
		if sn.DataKey != 0 {
			b += size[sn.DataKey]
		}
		for _, d := range sn.Disk {
			if n := len(d.Chain); n > 1 { // chain of one is the base disk itself, not a snapshot delta
				for _, k := range d.Chain[n-1].FileKey {
					b += size[k]
				}
			}
		}
		out[sn.Key.Value] = b >> 20
	}
	return out
}

// oldSnaps counts snapshots older than StaleSnapDays.
func oldSnaps(ts []types.VirtualMachineSnapshotTree, now time.Time) (n int) {
	for _, t := range ts {
		if now.Sub(t.CreateTime) > StaleSnapDays*24*time.Hour {
			n++
		}
		n += oldSnaps(t.ChildSnapshotList, now)
	}
	return
}

func snapList(ts []types.VirtualMachineSnapshotTree, sizes map[string]int64) (out []SnapInfo) {
	for _, t := range ts {
		out = append(out, SnapInfo{Name: t.Name, Desc: t.Description, Created: t.CreateTime.Unix(), SizeMB: sizes[t.Snapshot.Value]})
		out = append(out, snapList(t.ChildSnapshotList, sizes)...)
	}
	return
}

func esxiProps(ctx context.Context, vm *object.VirtualMachine) (mo.VirtualMachine, error) {
	var m mo.VirtualMachine
	err := vm.Properties(ctx, vm.Reference(), []string{"config", "snapshot", "layoutEx", "runtime.powerState"}, &m)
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
		MemMB: int64(m.Config.Hardware.MemoryMB), CPUs: m.Config.Hardware.NumCPU, HotAdd: m.Config.MemoryHotAddEnabled != nil && *m.Config.MemoryHotAddEnabled, Disks: []DiskInfo{}, Snapshots: []string{}, Snaps: []SnapInfo{}}
	for _, d := range object.VirtualDeviceList(m.Config.Hardware.Device).SelectByType((*types.VirtualDisk)(nil)) {
		dk := d.(*types.VirtualDisk)
		i.Disks = append(i.Disks, DiskInfo{Label: dk.DeviceInfo.GetDescription().Label, GB: dk.CapacityInKB >> 20})
	}
	i.Notes = m.Config.Annotation
	if p := m.Config.Hardware.NumCoresPerSocket; p != nil {
		i.Cores = *p
	}
	i.HotCPU = m.Config.CpuHotAddEnabled != nil && *m.Config.CpuHotAddEnabled
	i.Nets, i.Networks = []NetInfo{}, []string{}
	i.Caps = []string{"restart", "power", "poweroff", "reset", "snap", "memory", "cpu", "disk-grow", "disk-add", "net", "net-add", "link", "screen", "iso", "template", "suspend", "edit"}
	i.Link = esxiLink(vm.Client(), vm.Reference().Value, m.Config.InstanceUuid)
	pg := map[string]string{} // distributed port group key to its name
	if nets, err := esxiNetworks(ctx, vm.Client()); err == nil {
		for _, n := range nets {
			i.Networks = append(i.Networks, netName(n))
			pg[n.Reference().Value] = netName(n)
		}
	}
	for _, d := range object.VirtualDeviceList(m.Config.Hardware.Device).SelectByType((*types.VirtualEthernetCard)(nil)) {
		c := d.(types.BaseVirtualEthernetCard).GetVirtualEthernetCard()
		n := NetInfo{Label: c.DeviceInfo.GetDescription().Label, MAC: c.MacAddress, Connected: c.Connectable != nil && c.Connectable.Connected}
		switch b := c.Backing.(type) {
		case *types.VirtualEthernetCardNetworkBackingInfo:
			n.Network = b.DeviceName
		case *types.VirtualEthernetCardDistributedVirtualPortBackingInfo:
			if n.Network = pg[b.Port.PortgroupKey]; n.Network == "" {
				n.Network = "distributed port group " + b.Port.PortgroupKey
			}
		}
		i.Nets = append(i.Nets, n)
	}
	for _, d := range object.VirtualDeviceList(m.Config.Hardware.Device).SelectByType((*types.VirtualCdrom)(nil)) {
		i.HasCD = true
		if b, ok := d.(*types.VirtualCdrom).Backing.(*types.VirtualCdromIsoBackingInfo); ok {
			i.CD = b.FileName
		}
	}
	if m.Snapshot != nil {
		i.Snapshots = append(i.Snapshots, snapNames(m.Snapshot.RootSnapshotList)...)
		i.Snaps = snapList(m.Snapshot.RootSnapshotList, snapSizes(m))
	}
	return i, nil
}

func esxiNetworks(ctx context.Context, c *vim25.Client) ([]object.NetworkReference, error) {
	f := find.NewFinder(c, true)
	dc, err := f.DefaultDatacenter(ctx)
	if err != nil {
		return nil, err
	}
	f.SetDatacenter(dc)
	return f.NetworkList(ctx, "*")
}

func netName(n object.NetworkReference) string {
	p := n.GetInventoryPath()
	return p[strings.LastIndex(p, "/")+1:]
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
	case "poweroff": // hard: no guest shut down, like pulling the plug
		if i.Power == "off" {
			return "", errors.New("it is already off")
		}
		t, err := vm.PowerOff(ctx)
		return "powered off now (not a clean shut down)", task(ctx, t, err)
	case "reset":
		if i.Power != "on" {
			return "", errors.New("it is not on")
		}
		t, err := vm.Reset(ctx)
		return "hard reset", task(ctx, t, err)
	case "snap-create":
		desc := a.Arg // Arg: description; Flag: include memory (running VM only); Flag2: quiesce the guest file system (needs VMware Tools)
		if desc == "" {
			desc = "made by Tether"
		}
		if (a.Flag || a.Flag2) && i.Power != "on" {
			return "", errors.New("memory and quiesce only apply to a running VM")
		}
		t, err := vm.CreateSnapshot(ctx, a.Name, desc, a.Flag, a.Flag2)
		return "snapshot " + a.Name + " created", task(ctx, t, err)
	case "snap-revert":
		if !slices.Contains(i.Snapshots, a.Name) {
			return "", errors.New("no snapshot with that name")
		}
		t, err := vm.RevertToSnapshot(ctx, a.Name, false)
		return "reverted to snapshot " + a.Name + " (everything since it was taken is gone)", task(ctx, t, err)
	case "snap-delete":
		if !slices.Contains(i.Snapshots, a.Name) {
			return "", errors.New("no snapshot with that name")
		}
		t, err := vm.RemoveSnapshot(ctx, a.Name, false, nil)
		return "snapshot " + a.Name + " deleted", task(ctx, t, err)
	case "net-set":
		if a.Disk < 0 || a.Disk >= len(i.Nets) {
			return "", errors.New("no such network card")
		}
		nets, err := esxiNetworks(ctx, vm.Client())
		if err != nil {
			return "", err
		}
		var want object.NetworkReference
		for _, n := range nets {
			if netName(n) == a.Net {
				want = n
			}
		}
		if want == nil {
			return "", fmt.Errorf("no port group named %q on this host", a.Net)
		}
		bk, err := want.EthernetCardBackingInfo(ctx)
		if err != nil {
			return "", err
		}
		m, err := esxiProps(ctx, vm)
		if err != nil {
			return "", err
		}
		card := object.VirtualDeviceList(m.Config.Hardware.Device).SelectByType((*types.VirtualEthernetCard)(nil))[a.Disk]
		ec := card.(types.BaseVirtualEthernetCard).GetVirtualEthernetCard()
		ec.Backing = bk
		if ec.Connectable != nil && i.Power == "on" {
			ec.Connectable.Connected = true // a card moved on a running VM must be plugged in to carry traffic
		}
		t, err := vm.Reconfigure(ctx, types.VirtualMachineConfigSpec{DeviceChange: []types.BaseVirtualDeviceConfigSpec{
			&types.VirtualDeviceConfigSpec{Operation: types.VirtualDeviceConfigSpecOperationEdit, Device: card}}})
		return fmt.Sprintf("network card %d moved to %s", a.Disk+1, a.Net), task(ctx, t, err)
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
	return esxiMore(ctx, vm, i, a)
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

// Cloner is the optional "new VM from template" side of Ops (ESXi only).
type Cloner interface {
	Templates(ctx context.Context) ([]string, error)
	Clone(ctx context.Context, c CloneSpec) (string, error)
}

type CloneSpec struct {
	Template, Name, Datastore string // Datastore empty = the template's own
	MB                        int64  // 0 = keep the template's memory
	CPUs                      int32  // 0 = keep the template's CPU count
	PowerOn                   bool
	Live                      bool   // the source may be any VM, not only a template
	Hostname, IP, Netmask     string // Linux guests only (VMware Tools / open-vm-tools): set on first boot; IP empty = DHCP
	Gateway, DNS              string
}

func (e *esxi) Templates(ctx context.Context) ([]string, error) {
	cl, err := e.connect(ctx)
	if err != nil {
		return nil, err
	}
	defer cl.Logout(ctx)
	f := find.NewFinder(cl.Client, true)
	dc, err := f.DefaultDatacenter(ctx)
	if err != nil {
		return nil, err
	}
	f.SetDatacenter(dc)
	vms, err := f.VirtualMachineList(ctx, "*")
	if err != nil {
		if _, ok := err.(*find.NotFoundError); ok {
			return []string{}, nil
		}
		return nil, errText(err, e.c.Secret)
	}
	out := []string{}
	for _, vm := range vms {
		var m mo.VirtualMachine
		if vm.Properties(ctx, vm.Reference(), []string{"name", "config.template"}, &m) == nil && m.Config != nil && m.Config.Template {
			out = append(out, m.Name)
		}
	}
	return out, nil
}

func (e *esxi) Clone(ctx context.Context, c CloneSpec) (string, error) {
	cl, err := e.connect(ctx)
	if err != nil {
		return "", err
	}
	defer cl.Logout(ctx)
	out, err := esxiClone(ctx, cl.Client, c)
	if err != nil {
		return "", errText(err, e.c.Secret)
	}
	return out, nil
}

func esxiClone(ctx context.Context, cl *vim25.Client, c CloneSpec) (string, error) {
	if c.Name == "" || len(c.Name) > 80 || strings.ContainsAny(c.Name, "/\\%\x00\r\n") {
		return "", errors.New("the new VM name must be 1 to 80 characters without a slash, backslash or %")
	}
	if c.MB != 0 && (c.MB < 512 || c.MB%4 != 0) {
		return "", errors.New("memory must be at least 512 MB and a multiple of 4")
	}
	if c.CPUs < 0 || c.CPUs > 128 {
		return "", errors.New("CPU count must be 1 to 128")
	}
	f := find.NewFinder(cl, true)
	dc, err := f.DefaultDatacenter(ctx)
	if err != nil {
		return "", err
	}
	f.SetDatacenter(dc)
	if _, err := f.VirtualMachine(ctx, c.Name); err == nil {
		return "", errors.New("a VM named " + c.Name + " already exists")
	}
	tm, err := f.VirtualMachine(ctx, c.Template)
	if err != nil {
		return "", fmt.Errorf("template %q not found", c.Template)
	}
	var m mo.VirtualMachine
	if err := tm.Properties(ctx, tm.Reference(), []string{"config.template"}, &m); err != nil || m.Config == nil || (!m.Config.Template && !c.Live) {
		return "", errors.New(c.Template + " is not a template (tick \"clone a running VM\" to copy a normal VM)")
	}
	cust, err := cloneCustomization(c)
	if err != nil {
		return "", err
	}
	pool, err := f.DefaultResourcePool(ctx)
	if err != nil { // vCenter with several clusters: take the first pool (shortcut: no pool picker yet)
		pools, perr := f.ResourcePoolList(ctx, "*")
		if perr != nil || len(pools) == 0 {
			return "", fmt.Errorf("no resource pool: %w", err)
		}
		pool = pools[0]
	}
	pr := pool.Reference()
	reloc := types.VirtualMachineRelocateSpec{Pool: &pr}
	if c.Datastore != "" {
		ds, err := f.Datastore(ctx, c.Datastore)
		if err != nil {
			return "", fmt.Errorf("datastore %q not found", c.Datastore)
		}
		dr := ds.Reference()
		reloc.Datastore = &dr
	}
	spec := types.VirtualMachineCloneSpec{Location: reloc, Customization: cust}
	if c.MB != 0 || c.CPUs != 0 {
		spec.Config = &types.VirtualMachineConfigSpec{MemoryMB: c.MB, NumCPUs: c.CPUs}
	}
	fs, err := dc.Folders(ctx)
	if err != nil {
		return "", err
	}
	t, err := tm.Clone(ctx, fs.VmFolder, c.Name, spec)
	if err != nil {
		return "", cloneErr(err)
	}
	res, err := t.WaitForResult(ctx)
	if err != nil {
		return "", cloneErr(err)
	}
	out := "VM " + c.Name + " created from " + c.Template
	if c.PowerOn {
		vm := object.NewVirtualMachine(cl, res.Result.(types.ManagedObjectReference))
		pt, err := vm.PowerOn(ctx)
		if err := task(ctx, pt, err); err != nil {
			return "", fmt.Errorf("%s, but power on failed: %w", out, err)
		}
		out += " and powered on"
	}
	return out, nil
}

// cloneErr turns the two common ESXi refusals into plain words; anything else passes through (ESXi names the missing privilege itself).
func cloneErr(err error) error {
	s := err.Error()
	switch {
	case strings.Contains(s, "Permission to perform this operation was denied"):
		return fmt.Errorf("the tether-ops login lacks a privilege for cloning (%s). Re-run tools/esxi-ops-setup.sh with CLONE=1 or add the clone privileges to its role, see docs/hypervisors.md", s)
	case strings.Contains(s, "not supported") || strings.Contains(s, "NotSupported"):
		return fmt.Errorf("this host does not clone VMs (a standalone ESXi host cannot; vCenter can): %s", s)
	}
	return err
}
