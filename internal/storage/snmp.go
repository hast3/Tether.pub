package storage

import (
	"context"
	"strings"

	"github.com/hast3/tether/internal/snmp"
)

// snmpSource lists disks and network shares from HOST-RESOURCES-MIB (RFC 2790) over SNMP, read-only. It gives
// capacity only: HOST-RESOURCES has no RAID, SMART or temperature, so health is "ok" and the nearly-full alert does the work.
// Host is address[:port]; an empty User means SNMPv2c with Secret as the community, else SNMPv3 (see internal/snmp).
type snmpSource struct{ c Config }

func (s *snmpSource) List(ctx context.Context) (Result, error) {
	t, err := snmp.Fetch(ctx, snmp.Config{Host: s.c.Host, User: s.c.User, Secret: s.c.Secret})
	if err != nil {
		return Result{}, errText(err, s.c.Secret)
	}
	return snmpResult(t), nil
}

// snmpResult is split out so tests need no device.
func snmpResult(t snmp.Tree) Result {
	r := Result{Pools: []Pool{}, Volumes: []Volume{}, Disks: []Disk{}}
	for _, st := range snmp.Stores(t) {
		// net-snmp on Linux also lists system mounts as fixed disks; they are not storage a person manages.
		if st.Kind == "fixed" || st.Kind == "network" {
			if strings.HasPrefix(st.Name, "/dev") || strings.HasPrefix(st.Name, "/sys") || strings.HasPrefix(st.Name, "/proc") || strings.HasPrefix(st.Name, "/run") || strings.HasPrefix(st.Name, "/snap") {
				continue
			}
			r.Volumes = append(r.Volumes, Volume{Name: st.Name, Status: "reported", Health: "ok", Total: st.Total, Used: st.Used})
		}
	}
	return r
}
