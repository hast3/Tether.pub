package hv

import (
	"context"
	"fmt"

	"github.com/hast3/tether/internal/snmp"
)

// snmpHost reports one host (name, CPU, memory, plus UPS and port counts in the detail) from standard MIBs over
// SNMP, read-only, for anything that has no VM API: a NAS, switch, UPS or plain server. It lists no VMs.
// Empty User means SNMPv2c with Secret as the community, else SNMPv3 (see internal/snmp).
type snmpHost struct{ c Config }

func (s *snmpHost) List(ctx context.Context) (Result, error) {
	t, err := snmp.Fetch(ctx, snmp.Config{Host: s.c.Host, User: s.c.User, Secret: s.c.Secret})
	if err != nil {
		return Result{}, errText(err, s.c.Secret)
	}
	return Result{Hosts: []HostInfo{snmpInfo(s.c.Host, snmp.Host(t))}}, nil
}

func snmpInfo(addr string, in snmp.Info) HostInfo {
	h := HostInfo{Name: in.Name, CPUPct: in.CPUPct, MemUsed: in.MemUsedMB, MemTotal: in.MemTotMB}
	if h.Name == "" {
		h.Name = addr
	}
	h.Health, h.Detail = health(h.CPUPct, h.MemUsed, h.MemTotal)
	add := func(s string) {
		if h.Detail != "" {
			h.Detail += "; "
		}
		h.Detail += s
	}
	if in.PortsAdmin > 0 {
		add(fmt.Sprintf("%d of %d ports up", in.PortsUp, in.PortsAdmin))
	}
	if u := in.UPS; u != nil {
		add(u.Detail)
		if rank := map[string]int{"ok": 0, "warn": 1, "bad": 2}; rank[u.Health] > rank[h.Health] {
			h.Health = u.Health
		}
	}
	return h
}
