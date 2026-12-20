// Package hv lists virtual machines from a hypervisor, read-only. One Provider per platform;
// adding a platform means adding a file here and one line in New.
package hv

import (
	"context"
	"fmt"
	"io"
	"strings"
)

// Config is one saved connection. User and Secret come from Tether's encrypted credential store.
type Config struct {
	Type, Host, User, Secret string
	Insecure                 bool // accept a self-signed certificate
	Pin                      func(fingerprint string) error // KVM: checks or stores the host SSH key (first use pins it)
}

// VM: CPUPct is -1 when unknown; memory is in MB, 0 when unknown.
type VM struct {
	Name     string  `json:"name"`
	Host     string  `json:"host,omitempty"`
	Power    string  `json:"power"` // on, off, suspended, unknown
	CPUPct   float64 `json:"cpuPct"`
	CPUs     int     `json:"cpus"`
	MemUsed  int64   `json:"memUsedMB"`
	MemTotal int64   `json:"memTotalMB"`
	IP       string  `json:"ip,omitempty"` // guest IPv4 when the platform reports one (ESXi tools, Hyper-V)
	OldSnaps int     `json:"oldSnaps,omitempty"` // snapshots older than StaleSnapDays (ESXi only: the Proxmox list does not carry them)
}

// StaleSnapDays: a snapshot older than this is flagged (it grows, and it slows the VM).
const StaleSnapDays = 7

// HostInfo: Health is ok, warn or bad.
type HostInfo struct {
	Name     string  `json:"name"`
	Health   string  `json:"health"`
	Detail   string  `json:"detail,omitempty"`
	CPUPct   float64 `json:"cpuPct"`
	MemUsed  int64   `json:"memUsedMB"`
	MemTotal int64   `json:"memTotalMB"`
}

type Result struct {
	Hosts      []HostInfo  `json:"hosts"`
	VMs        []VM        `json:"vms"`
	Datastores []Datastore `json:"datastores"`
}

// Datastore: storage a host keeps VM disks on. Sizes in MB. ProvMB is what the disks could grow to
// (thin disks included); 0 = unknown. Health is ok, warn or bad.
type Datastore struct {
	Name       string   `json:"name"`
	Type       string   `json:"type,omitempty"`
	Hosts      []string `json:"hosts,omitempty"`
	CapMB      int64    `json:"capMB"`
	FreeMB     int64    `json:"freeMB"`
	ProvMB     int64    `json:"provMB,omitempty"`
	Accessible bool     `json:"accessible"`
	Health     string   `json:"health"`
	Detail     string   `json:"detail,omitempty"`
}

// finishStores sets each datastore's health (under 10% free warns, under 5% or unreachable fails) and
// lifts the health of the hosts that use a bad one, so the host tile and "Needs a look" show it.
func finishStores(r *Result) {
	for i := range r.Datastores {
		d := &r.Datastores[i]
		free := pct(float64(d.FreeMB), float64(d.CapMB))
		switch {
		case !d.Accessible:
			d.Health, d.Detail = "bad", "datastore "+d.Name+" is not accessible"
		case d.CapMB > 0 && free < 5:
			d.Health, d.Detail = "bad", fmt.Sprintf("datastore %s is almost full (%.0f%% free)", d.Name, free)
		case d.CapMB > 0 && free < 10:
			d.Health, d.Detail = "warn", fmt.Sprintf("datastore %s is getting full (%.0f%% free)", d.Name, free)
		default:
			d.Health = "ok"
		}
		if d.Health == "ok" {
			continue
		}
		for _, hn := range d.Hosts {
			for j := range r.Hosts {
				if h := &r.Hosts[j]; h.Name == hn && (h.Health == "ok" || h.Health == "warn" && d.Health == "bad") {
					h.Health, h.Detail = d.Health, d.Detail
				}
			}
		}
	}
}

type Provider interface {
	List(ctx context.Context) (Result, error)
}

var Types = []string{"proxmox", "esxi", "hyperv", "kvm", "snmp"}

func New(c Config) (Provider, error) {
	switch c.Type {
	case "proxmox":
		return &proxmox{c}, nil
	case "esxi":
		return &esxi{c}, nil
	case "kvm":
		return &kvm{cfg: c, run: kvmSSH}, nil
	case "snmp":
		return &snmpHost{c}, nil
	case "hyperv":
		return &hyperv{cfg: c, run: winrmRun}, nil
	}
	return nil, fmt.Errorf("unknown type %q", c.Type)
}

func pct(used, total float64) float64 {
	if total <= 0 {
		return -1
	}
	return used / total * 100
}

func health(cpu float64, memUsed, memTotal int64) (string, string) {
	m := pct(float64(memUsed), float64(memTotal))
	switch {
	case cpu > 95 || m > 95:
		return "bad", "very busy"
	case cpu > 85 || m > 90:
		return "warn", "busy"
	}
	return "ok", ""
}

// errText keeps the secret out of any error shown to the page.
func errText(err error, secret string) error {
	s := err.Error()
	if secret != "" {
		s = strings.ReplaceAll(s, secret, "***")
	}
	return fmt.Errorf("%s", s)
}

// Ops is the optional write side (power, snapshots, memory, disk). Only a provider built from the
// separate tether-ops login is ever asked to do these; the read-only login never reaches here.
type Ops interface {
	Info(ctx context.Context, vm string) (VMInfo, error)
	Do(ctx context.Context, vm string, a Action) (string, error)
}

type VMInfo struct {
	Power     string     `json:"power"`
	MemMB     int64      `json:"memMB"`
	CPUs      int32      `json:"cpus"`
	HotAdd    bool       `json:"hotAdd"`
	Disks     []DiskInfo `json:"disks"`
	Snapshots []string   `json:"snapshots"`
	Snaps     []SnapInfo `json:"snaps"` // the same snapshots with date, size and description
	Nets      []NetInfo  `json:"nets"`
	Networks  []string   `json:"networks"`       // port groups a card can be moved to
	Caps      []string   `json:"caps"`           // what this platform can do for this VM: restart, power, poweroff, reset, snap, memory, cpu, disk-grow, disk-add, net, link, screen
	Link      string     `json:"link,omitempty"` // the host's own page for this VM
	CD        string     `json:"cd"`             // ISO in the CD drive ("[ds] path.iso"), "" none; HasCD: the VM has a CD drive
	HasCD     bool       `json:"hasCD"`
	Notes     string     `json:"notes"`
	Cores     int32      `json:"coresPerSocket"`
	HotCPU    bool       `json:"hotAddCPU"`
}

// Uploader is the optional "put an ISO on a datastore" side of Ops.
type Uploader interface {
	UploadISO(ctx context.Context, datastore, name string, r io.Reader, size int64) (string, error)
}

type NetInfo struct {
	Label     string `json:"label"`
	Network   string `json:"network"`
	MAC       string `json:"mac"`
	Connected bool   `json:"connected"`
}

// SnapInfo: Created is Unix seconds; SizeMB 0 = unknown (the host did not say).
type SnapInfo struct {
	Name    string `json:"name"`
	Desc    string `json:"desc,omitempty"`
	Created int64  `json:"created"`
	SizeMB  int64  `json:"sizeMB"`
}

type DiskInfo struct {
	Label string `json:"label"`
	GB    int64  `json:"gb"`
}

// Action Kind: restart, poweron, shutdown, poweroff (hard), reset (hard), snap-create, snap-delete, snap-revert, memory, disk-grow.
type Action struct {
	Kind string
	Name string // snapshot name
	MB   int64  // memory: new size
	CPUs int32  // cpu: new count
	GB   int64  // disk-grow: new size
	Disk int    // disk-grow: index in VMInfo.Disks; net-set: index in VMInfo.Nets
	Net  string // net-set / net-add: port group name
	// Generic fields for the newer actions; what each means is stated where the action is handled (esxi_*.go, proxmox_*.go).
	Arg, Arg2   string
	Flag, Flag2 bool
	Num, Num2   int64
}

// Viewer is the optional read-only side: host-level pictures (networking, health, events, datastores' ISOs...).
// kind names the picture, arg narrows it. Asked with the connection's read login, never the ops login. The answer is plain JSON data.
type Viewer interface {
	View(ctx context.Context, kind, arg string) (any, error)
}

// Screener is the optional console picture (ESXi host only): one JPEG of what the VM shows on screen.
type Screener interface {
	Screenshot(ctx context.Context, vm string) ([]byte, error)
}
