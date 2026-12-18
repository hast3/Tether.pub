// Package hv lists virtual machines from a hypervisor, read-only. One Provider per platform;
// adding a platform means adding a file here and one line in New.
package hv

import (
	"context"
	"fmt"
	"strings"
)

// Config is one saved connection. User and Secret come from Tether's encrypted credential store.
type Config struct {
	Type, Host, User, Secret string
	Insecure                 bool // accept a self-signed certificate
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
}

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
	Hosts []HostInfo `json:"hosts"`
	VMs   []VM       `json:"vms"`
}

type Provider interface {
	List(ctx context.Context) (Result, error)
}

var Types = []string{"proxmox", "esxi", "hyperv", "snmp"}

func New(c Config) (Provider, error) {
	switch c.Type {
	case "proxmox":
		return &proxmox{c}, nil
	case "esxi":
		return &esxi{c}, nil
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
}

type DiskInfo struct {
	Label string `json:"label"`
	GB    int64  `json:"gb"`
}

// Action Kind: restart, poweron, shutdown, snap-create, snap-delete, memory, disk-grow.
type Action struct {
	Kind string
	Name string // snapshot name
	MB   int64  // memory: new size
	CPUs int32  // cpu: new count
	GB   int64  // disk-grow: new size
	Disk int    // disk-grow: index in VMInfo.Disks
}
