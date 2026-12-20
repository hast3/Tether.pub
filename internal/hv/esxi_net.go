package hv

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/vmware/govmomi/find"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/mo"
	"github.com/vmware/govmomi/vim25/types"
)

// Read-only networking picture of an ESXi host (or each host of a vCenter): standard vSwitches, port groups with VLANs,
// physical NICs with link state, VMkernel adapters. Nothing here can change the host's network.
type NetHost struct {
	Host     string      `json:"host"`
	Switches []NetSwitch `json:"switches"`
	Groups   []NetGroup  `json:"groups"`
	NICs     []NetNIC    `json:"nics"`
	Vmk      []NetVmk    `json:"vmk"`
}
type NetSwitch struct {
	Name   string   `json:"name"`
	MTU    int32    `json:"mtu"`
	Uplink []string `json:"uplinks"`
}
type NetGroup struct {
	Name   string `json:"name"`
	Switch string `json:"switch"`
	VLAN   int32  `json:"vlan"`
	Ports  int    `json:"ports"` // connected virtual ports (VMs and VMkernel)
}
type NetNIC struct {
	Device string `json:"device"`
	MAC    string `json:"mac"`
	Mbit   int32  `json:"mbit"` // 0 = link down
	Driver string `json:"driver,omitempty"`
}
type NetVmk struct {
	Device string `json:"device"`
	Group  string `json:"group"`
	IP     string `json:"ip"`
}

func esxiNetView(ctx context.Context, c *vim25.Client) ([]NetHost, error) {
	f := find.NewFinder(c, true)
	dc, err := f.DefaultDatacenter(ctx)
	if err != nil {
		return nil, err
	}
	f.SetDatacenter(dc)
	hosts, err := f.HostSystemList(ctx, "*")
	if err != nil {
		return nil, err
	}
	out := []NetHost{}
	for _, h := range hosts {
		ns, err := h.ConfigManager().NetworkSystem(ctx)
		if err != nil {
			return nil, err
		}
		var m mo.HostNetworkSystem
		if err := ns.Properties(ctx, ns.Reference(), []string{"networkInfo"}, &m); err != nil || m.NetworkInfo == nil {
			return nil, errors.New("this login cannot read the host's network settings")
		}
		n, nh := m.NetworkInfo, NetHost{Host: h.Name(), Switches: []NetSwitch{}, Groups: []NetGroup{}, NICs: []NetNIC{}, Vmk: []NetVmk{}}
		dev := map[string]string{}
		for _, p := range n.Pnic {
			dev[p.Key] = p.Device
			x := NetNIC{Device: p.Device, MAC: p.Mac, Driver: p.Driver}
			if p.LinkSpeed != nil {
				x.Mbit = p.LinkSpeed.SpeedMb
			}
			nh.NICs = append(nh.NICs, x)
		}
		for _, s := range n.Vswitch {
			x := NetSwitch{Name: s.Name, MTU: s.Mtu, Uplink: []string{}}
			for _, k := range s.Pnic {
				x.Uplink = append(x.Uplink, dev[k])
			}
			nh.Switches = append(nh.Switches, x)
		}
		for _, g := range n.Portgroup {
			nh.Groups = append(nh.Groups, NetGroup{Name: g.Spec.Name, Switch: g.Spec.VswitchName, VLAN: g.Spec.VlanId, Ports: len(g.Port)})
		}
		for _, v := range n.Vnic {
			x := NetVmk{Device: v.Device, Group: v.Portgroup}
			if v.Spec.Ip != nil {
				x.IP = v.Spec.Ip.IpAddress
			}
			nh.Vmk = append(nh.Vmk, x)
		}
		out = append(out, nh)
	}
	return out, nil
}

// View answers the read-only host pictures; each group of features adds its kinds in esxi_view.go.
func (e *esxi) View(ctx context.Context, kind, arg string) (any, error) {
	cl, err := e.connect(ctx)
	if err != nil {
		return nil, err
	}
	defer cl.Logout(ctx)
	out, err := esxiView(ctx, cl.Client, kind, arg)
	if err != nil {
		return nil, errText(err, e.c.Secret)
	}
	return out, nil
}

func esxiView(ctx context.Context, c *vim25.Client, kind, arg string) (any, error) {
	switch kind {
	case "network":
		return esxiNetView(ctx, c)
	}
	return esxiView2(ctx, c, kind, arg)
}

// netCard finds device number idx among a VM's network cards.
func netCard(m mo.VirtualMachine, idx int) (types.BaseVirtualDevice, error) {
	cards := object.VirtualDeviceList(m.Config.Hardware.Device).SelectByType((*types.VirtualEthernetCard)(nil))
	if idx < 0 || idx >= len(cards) {
		return nil, errors.New("no such network card")
	}
	return cards[idx], nil
}

func netByName(ctx context.Context, c *vim25.Client, name string) (types.BaseVirtualDeviceBackingInfo, error) {
	nets, err := esxiNetworks(ctx, c)
	if err != nil {
		return nil, err
	}
	for _, n := range nets {
		if netName(n) == name {
			return n.EthernetCardBackingInfo(ctx)
		}
	}
	return nil, fmt.Errorf("no port group named %q on this host", name)
}

// esxiMore handles the actions added after the first release; esxiDo falls through to it.
func esxiMore(ctx context.Context, vm *object.VirtualMachine, i VMInfo, a Action) (string, error) {
	switch a.Kind {
	case "net-connect": // Disk = card index, Flag = plugged in
		m, err := esxiProps(ctx, vm)
		if err != nil {
			return "", err
		}
		card, err := netCard(m, a.Disk)
		if err != nil {
			return "", err
		}
		ec := card.(types.BaseVirtualEthernetCard).GetVirtualEthernetCard()
		if ec.Connectable == nil {
			ec.Connectable = &types.VirtualDeviceConnectInfo{}
		}
		if i.Power != "on" && a.Flag {
			ec.Connectable.StartConnected = true // a card of a stopped VM can only be set to connect at power on
		} else {
			ec.Connectable.Connected, ec.Connectable.StartConnected = a.Flag, a.Flag
		}
		t, err := vm.Reconfigure(ctx, types.VirtualMachineConfigSpec{DeviceChange: []types.BaseVirtualDeviceConfigSpec{
			&types.VirtualDeviceConfigSpec{Operation: types.VirtualDeviceConfigSpecOperationEdit, Device: card}}})
		w := map[bool]string{true: "connected", false: "disconnected"}[a.Flag]
		return fmt.Sprintf("network card %d %s", a.Disk+1, w), task(ctx, t, err)
	case "net-add": // Net = port group
		bk, err := netByName(ctx, vm.Client(), a.Net)
		if err != nil {
			return "", err
		}
		m, err := esxiProps(ctx, vm)
		if err != nil {
			return "", err
		}
		card, err := object.VirtualDeviceList(m.Config.Hardware.Device).CreateEthernetCard("vmxnet3", bk)
		if err != nil {
			return "", err
		}
		card.GetVirtualDevice().Connectable = &types.VirtualDeviceConnectInfo{StartConnected: true, Connected: i.Power == "on", AllowGuestControl: true}
		t, err := vm.Reconfigure(ctx, types.VirtualMachineConfigSpec{DeviceChange: []types.BaseVirtualDeviceConfigSpec{
			&types.VirtualDeviceConfigSpec{Operation: types.VirtualDeviceConfigSpecOperationAdd, Device: card}}})
		return "network card added on " + a.Net + "; the guest may need a moment (or a driver) to see it", task(ctx, t, err)
	}
	return esxiMore2(ctx, vm, i, a)
}

var _ = strings.TrimSpace
