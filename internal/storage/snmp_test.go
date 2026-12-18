package storage

import (
	"testing"

	"github.com/hast3/tether/internal/snmp"
)

func TestSnmpResult(t *testing.T) {
	tr := snmp.Tree{}
	add := func(idx, typ, descr, unit, size, used string) {
		tr["1.3.6.1.2.1.25.2.3.1.3."+idx], tr["1.3.6.1.2.1.25.2.3.1.2."+idx] = descr, "1.3.6.1.2.1.25.2.1."+typ
		tr["1.3.6.1.2.1.25.2.3.1.4."+idx], tr["1.3.6.1.2.1.25.2.3.1.5."+idx], tr["1.3.6.1.2.1.25.2.3.1.6."+idx] = unit, size, used
	}
	add("1", "2", "Physical memory", "1024", "1000", "500")
	add("31", "4", "/mnt/tank", "4096", "1000", "950")
	add("40", "4", "/run/user/1000", "4096", "100", "1")
	add("50", "10", "nfs-share", "4096", "10", "1")
	r := snmpResult(tr)
	if len(r.Volumes) != 2 || r.Volumes[0].Name != "/mnt/tank" || r.Volumes[0].Total != 4096000 || r.Volumes[0].Used != 950*4096 || r.Volumes[1].Name != "nfs-share" {
		t.Fatalf("%+v", r.Volumes)
	}
	if r.Overall() != "ok" {
		t.Fatal("capacity only: health is ok")
	}
}
