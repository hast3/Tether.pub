package hv

import (
	"strings"
	"testing"

	"github.com/hast3/tether/internal/snmp"
)

func TestSnmpInfo(t *testing.T) {
	h := snmpInfo("192.0.2.9", snmp.Info{Name: "nas01", CPUPct: 20, MemUsedMB: 4000, MemTotMB: 16000, PortsUp: 1, PortsAdmin: 2,
		UPS: &snmp.UPS{Health: "warn", Detail: "UPS battery normal, output from battery"}})
	if h.Health != "warn" || h.Name != "nas01" || !strings.Contains(h.Detail, "1 of 2 ports up") || !strings.Contains(h.Detail, "output from battery") {
		t.Fatalf("%+v", h)
	}
	if h := snmpInfo("192.0.2.9", snmp.Info{CPUPct: -1}); h.Name != "192.0.2.9" || h.Health != "ok" {
		t.Fatalf("unnamed, no data: %+v", h)
	}
}
