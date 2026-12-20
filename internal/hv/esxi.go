package hv

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/vmware/govmomi"
	"github.com/vmware/govmomi/view"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/mo"
)

// esxi works for an ESXi host or vCenter; the account needs only the built-in Read-only role.
type esxi struct{ c Config }

func (e *esxi) connect(ctx context.Context) (*govmomi.Client, error) {
	raw := e.c.Host
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("bad address %q", e.c.Host)
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/sdk"
	}
	u.User = url.UserPassword(e.c.User, e.c.Secret)
	cl, err := govmomi.NewClient(ctx, u, e.c.Insecure)
	if err != nil {
		return nil, errText(err, e.c.Secret)
	}
	return cl, nil
}

func (e *esxi) List(ctx context.Context) (Result, error) {
	cl, err := e.connect(ctx)
	if err != nil {
		return Result{}, err
	}
	defer cl.Logout(ctx)
	return esxiRead(ctx, cl.Client)
}

func esxiRead(ctx context.Context, cl *vim25.Client) (Result, error) {
	v, err := view.NewManager(cl).CreateContainerView(ctx, cl.ServiceContent.RootFolder, []string{"VirtualMachine", "HostSystem", "Datastore"}, true)
	if err != nil {
		return Result{}, err
	}
	defer v.Destroy(ctx)
	var vms []mo.VirtualMachine
	var hosts []mo.HostSystem
	if err := v.Retrieve(ctx, []string{"VirtualMachine"}, []string{"name", "summary", "runtime.host", "snapshot"}, &vms); err != nil {
		return Result{}, err
	}
	if err := v.Retrieve(ctx, []string{"HostSystem"}, []string{"name", "summary"}, &hosts); err != nil {
		return Result{}, err
	}
	var stores []mo.Datastore
	if err := v.Retrieve(ctx, []string{"Datastore"}, []string{"summary", "host"}, &stores); err != nil {
		return Result{}, err
	}
	var r Result
	names := map[string]string{}
	for _, h := range hosts {
		hw, q := h.Summary.Hardware, h.Summary.QuickStats
		names[h.Reference().Value] = h.Name
		hi := HostInfo{Name: h.Name, CPUPct: -1, MemUsed: int64(q.OverallMemoryUsage)}
		if hw != nil {
			hi.MemTotal = hw.MemorySize >> 20
			hi.CPUPct = pct(float64(q.OverallCpuUsage), float64(int64(hw.CpuMhz)*int64(hw.NumCpuCores)))
		}
		switch {
		case h.Summary.Runtime != nil && string(h.Summary.Runtime.ConnectionState) != "connected":
			hi.Health, hi.Detail = "bad", string(h.Summary.Runtime.ConnectionState)
		case h.Summary.OverallStatus == "red":
			hi.Health, hi.Detail = "bad", "host status red"
		case h.Summary.OverallStatus == "yellow":
			hi.Health, hi.Detail = "warn", "host status yellow"
		default:
			hi.Health = "ok"
		}
		r.Hosts = append(r.Hosts, hi)
	}
	for _, d := range stores {
		x := Datastore{Name: d.Summary.Name, Type: d.Summary.Type, CapMB: d.Summary.Capacity >> 20, FreeMB: d.Summary.FreeSpace >> 20, Accessible: d.Summary.Accessible}
		if d.Summary.Uncommitted > 0 {
			x.ProvMB = (d.Summary.Capacity - d.Summary.FreeSpace + d.Summary.Uncommitted) >> 20
		}
		for _, m := range d.Host {
			x.Hosts = append(x.Hosts, names[m.Key.Value])
		}
		r.Datastores = append(r.Datastores, x)
	}
	finishStores(&r)
	for _, vm := range vms {
		s := vm.Summary
		power := map[string]string{"poweredOn": "on", "poweredOff": "off", "suspended": "suspended"}[string(s.Runtime.PowerState)]
		if power == "" {
			power = "unknown"
		}
		x := VM{Name: vm.Name, Power: power, CPUs: int(s.Config.NumCpu), MemTotal: int64(s.Config.MemorySizeMB), CPUPct: -1}
		if g := s.Guest; g != nil && net.ParseIP(g.IpAddress).To4() != nil {
			x.IP = g.IpAddress
		}
		if vm.Snapshot != nil {
			x.OldSnaps = oldSnaps(vm.Snapshot.RootSnapshotList, time.Now())
		}
		if vm.Runtime.Host != nil {
			x.Host = names[vm.Runtime.Host.Value]
		}
		if power == "on" {
			x.CPUPct = pct(float64(s.QuickStats.OverallCpuUsage), float64(s.Runtime.MaxCpuUsage))
			x.MemUsed = int64(s.QuickStats.GuestMemoryUsage)
		}
		r.VMs = append(r.VMs, x)
	}
	return r, nil
}
