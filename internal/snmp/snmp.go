// Package snmp reads standard MIBs from any SNMP device, read-only (GET/WALK only, never SET).
// Standard MIBs only; every OID below is taken from its RFC:
//   - HOST-RESOURCES-MIB, RFC 2790: hrStorage 1.3.6.1.2.1.25.2, hrProcessorLoad 1.3.6.1.2.1.25.3.3.1.2
//   - IF-MIB, RFC 2863: ifAdminStatus 1.3.6.1.2.1.2.2.1.7, ifOperStatus 1.3.6.1.2.1.2.2.1.8, ifName 1.3.6.1.2.1.31.1.1.1.1
//   - UPS-MIB, RFC 1628: upsIdent 1.3.6.1.2.1.33.1.1, upsBattery 1.3.6.1.2.1.33.1.2, upsOutputSource 1.3.6.1.2.1.33.1.4.1
//   - SNMPv2-MIB: sysName 1.3.6.1.2.1.1.5.0, sysDescr 1.3.6.1.2.1.1.1.0
//
// Fetch walks those subtrees into a Tree; the parsers are pure functions of a Tree so tests need no device.
package snmp

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gosnmp/gosnmp"
)

// Config: empty User means SNMPv2c and Secret is the community string. A User means SNMPv3 and Secret is JSON,
// e.g. {"auth":"SHA256","authPass":"...","priv":"AES","privPass":"..."} ("{}" for no auth, no privacy).
type Config struct{ Host, User, Secret string }

// Tree is a walk: OID (no leading dot) to value text. Strings are as sent; numbers are decimal; OID values have no leading dot.
type Tree map[string]string

// Subtrees that Fetch walks (and nothing else).
var roots = []string{
	"1.3.6.1.2.1.1",          // system
	"1.3.6.1.2.1.25.2",       // hrStorage
	"1.3.6.1.2.1.25.3.3",     // hrProcessorTable
	"1.3.6.1.2.1.2.2.1.7",    // ifAdminStatus
	"1.3.6.1.2.1.2.2.1.8",    // ifOperStatus
	"1.3.6.1.2.1.31.1.1.1.1", // ifName
	"1.3.6.1.2.1.33.1.1",     // upsIdent
	"1.3.6.1.2.1.33.1.2",     // upsBattery
	"1.3.6.1.2.1.33.1.4.1",   // upsOutputSource
}

var authProto = map[string]gosnmp.SnmpV3AuthProtocol{"MD5": gosnmp.MD5, "SHA": gosnmp.SHA, "SHA224": gosnmp.SHA224, "SHA256": gosnmp.SHA256, "SHA384": gosnmp.SHA384, "SHA512": gosnmp.SHA512}
var privProto = map[string]gosnmp.SnmpV3PrivProtocol{"DES": gosnmp.DES, "AES": gosnmp.AES, "AES192": gosnmp.AES192, "AES256": gosnmp.AES256}

// v3 turns a User and JSON Secret into the SNMPv3 settings.
func v3(user, secret string) (gosnmp.SnmpV3MsgFlags, *gosnmp.UsmSecurityParameters, error) {
	var in struct{ Auth, AuthPass, Priv, PrivPass string }
	if err := json.Unmarshal([]byte(secret), &in); err != nil {
		return 0, nil, fmt.Errorf("SNMPv3 secret must be JSON such as {\"auth\":\"SHA256\",\"authPass\":\"...\",\"priv\":\"AES\",\"privPass\":\"...\"}")
	}
	p := &gosnmp.UsmSecurityParameters{UserName: user, AuthenticationProtocol: gosnmp.NoAuth, PrivacyProtocol: gosnmp.NoPriv}
	flags := gosnmp.NoAuthNoPriv
	if in.Auth != "" {
		a, ok := authProto[strings.ToUpper(in.Auth)]
		if !ok || in.AuthPass == "" {
			return 0, nil, fmt.Errorf("SNMPv3 auth must be MD5, SHA, SHA224, SHA256, SHA384 or SHA512, with authPass")
		}
		p.AuthenticationProtocol, p.AuthenticationPassphrase, flags = a, in.AuthPass, gosnmp.AuthNoPriv
	}
	if in.Priv != "" {
		pr, ok := privProto[strings.ToUpper(in.Priv)]
		if !ok || in.PrivPass == "" || in.Auth == "" {
			return 0, nil, fmt.Errorf("SNMPv3 priv must be DES, AES, AES192 or AES256, with privPass, and needs auth too")
		}
		p.PrivacyProtocol, p.PrivacyPassphrase, flags = pr, in.PrivPass, gosnmp.AuthPriv
	}
	return flags, p, nil
}

// Fetch walks the standard subtrees. Read-only: BulkWalk is the only request sent.
func Fetch(ctx context.Context, c Config) (Tree, error) {
	host, port := c.Host, uint16(161)
	if h, p, err := net.SplitHostPort(c.Host); err == nil {
		n, perr := strconv.Atoi(p)
		if perr != nil || n < 1 || n > 65535 {
			return nil, fmt.Errorf("bad SNMP port %q", p)
		}
		host, port = h, uint16(n)
	}
	g := &gosnmp.GoSNMP{Target: host, Port: port, Transport: "udp", Timeout: 4 * time.Second, Retries: 1, MaxRepetitions: 10, Context: ctx}
	if c.User == "" {
		g.Version, g.Community = gosnmp.Version2c, c.Secret
	} else {
		flags, usm, err := v3(c.User, c.Secret)
		if err != nil {
			return nil, err
		}
		g.Version, g.SecurityModel, g.MsgFlags, g.SecurityParameters = gosnmp.Version3, gosnmp.UserSecurityModel, flags, usm
	}
	scrub := func(err error) error { // never let a secret reach the page
		s := err.Error()
		if c.Secret != "" {
			s = strings.ReplaceAll(s, c.Secret, "***")
		}
		return fmt.Errorf("%s", s)
	}
	if err := g.Connect(); err != nil {
		return nil, scrub(err)
	}
	defer g.Conn.Close()
	t := Tree{}
	for _, root := range roots {
		err := g.BulkWalk(root, func(p gosnmp.SnmpPDU) error {
			switch p.Type {
			case gosnmp.NoSuchObject, gosnmp.NoSuchInstance, gosnmp.EndOfMibView, gosnmp.Null:
				return nil
			}
			var v string
			switch x := p.Value.(type) {
			case []byte:
				v = string(x)
			case string:
				v = strings.TrimPrefix(x, ".")
			default:
				v = fmt.Sprint(x)
			}
			t[strings.TrimPrefix(p.Name, ".")] = v
			return nil
		})
		if err != nil {
			if len(t) == 0 { // nothing came back at all: wrong address, community, user or keys
				return nil, fmt.Errorf("no SNMP answer from %s (check the address, port 161, the community or v3 user and keys, and that the device allows this machine): %v", c.Host, scrub(err))
			}
			// a device that lacks one subtree is normal
		}
	}
	if len(t) == 0 {
		return nil, fmt.Errorf("the device answered but returned none of the standard MIBs Tether reads")
	}
	return t, nil
}

// col returns one table column: row index to value, for OIDs under prefix.
func (t Tree) col(prefix string) map[string]string {
	out := map[string]string{}
	for k, v := range t {
		if strings.HasPrefix(k, prefix+".") {
			out[k[len(prefix)+1:]] = v
		}
	}
	return out
}

func (t Tree) num(oid string) (int64, bool) {
	n, err := strconv.ParseInt(strings.TrimSpace(t[oid]), 10, 64)
	return n, err == nil
}

// Store is one hrStorage row. Sizes are bytes.
type Store struct {
	Name        string
	Kind        string // ram, fixed, network, other
	Total, Used int64
}

const hrStorageTypes = "1.3.6.1.2.1.25.2.1."

// Stores lists hrStorageTable rows. Rows with no size are dropped (the table also lists empty drives).
func Stores(t Tree) []Store {
	descr, typ, unit, size, used := t.col("1.3.6.1.2.1.25.2.3.1.3"), t.col("1.3.6.1.2.1.25.2.3.1.2"), t.col("1.3.6.1.2.1.25.2.3.1.4"), t.col("1.3.6.1.2.1.25.2.3.1.5"), t.col("1.3.6.1.2.1.25.2.3.1.6")
	var out []Store
	for _, idx := range sortedKeys(descr) {
		u, _ := strconv.ParseInt(unit[idx], 10, 64)
		sz, _ := strconv.ParseInt(size[idx], 10, 64)
		us, _ := strconv.ParseInt(used[idx], 10, 64)
		if sz <= 0 || u <= 0 {
			continue
		}
		kind := "other"
		switch strings.TrimPrefix(typ[idx], hrStorageTypes) {
		case "2":
			kind = "ram"
		case "4":
			kind = "fixed"
		case "10":
			kind = "network"
		}
		out = append(out, Store{descr[idx], kind, sz * u, us * u})
	}
	return out
}

// Info is the host-level reading: name, CPU, memory, UPS and ports.
type Info struct {
	Name, Descr         string
	CPUPct              float64 // -1 unknown
	MemUsedMB, MemTotMB int64
	UPS                 *UPS
	PortsUp, PortsAdmin int // ports with admin status up, and how many of those are operationally up
}

// UPS is the RFC 1628 reading. Health: ok, warn (battery low, or running on battery) or bad (battery depleted).
type UPS struct {
	Model, Health, Detail string
}

// Host reads the host-level values from a walk.
func Host(t Tree) Info {
	in := Info{Name: t["1.3.6.1.2.1.1.5.0"], Descr: t["1.3.6.1.2.1.1.1.0"], CPUPct: -1}
	var sum, n float64
	for _, v := range t.col("1.3.6.1.2.1.25.3.3.1.2") {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			sum, n = sum+f, n+1
		}
	}
	if n > 0 {
		in.CPUPct = sum / n
	}
	for _, s := range Stores(t) {
		if s.Kind == "ram" {
			in.MemUsedMB, in.MemTotMB = s.Used>>20, s.Total>>20
			break
		}
	}
	if kb, ok := t.num("1.3.6.1.2.1.25.2.2.0"); ok && in.MemTotMB == 0 { // hrMemorySize, KBytes
		in.MemTotMB = kb >> 10
	}
	oper := t.col("1.3.6.1.2.1.2.2.1.8")
	for idx, a := range t.col("1.3.6.1.2.1.2.2.1.7") {
		if a == "1" {
			in.PortsAdmin++
			if oper[idx] == "1" {
				in.PortsUp++
			}
		}
	}
	in.UPS = ups(t)
	return in
}

func ups(t Tree) *UPS {
	st, ok := t.num("1.3.6.1.2.1.33.1.2.1.0")
	if !ok {
		return nil
	}
	u := &UPS{Model: t["1.3.6.1.2.1.33.1.1.2.0"], Health: "ok"}
	parts := []string{"battery " + map[int64]string{1: "status unknown", 2: "normal", 3: "low", 4: "depleted"}[st]}
	switch st {
	case 3:
		u.Health = "warn"
	case 4:
		u.Health = "bad"
	}
	if c, ok := t.num("1.3.6.1.2.1.33.1.2.4.0"); ok {
		parts = append(parts, fmt.Sprintf("%d%% charge", c))
	}
	if m, ok := t.num("1.3.6.1.2.1.33.1.2.3.0"); ok {
		parts = append(parts, fmt.Sprintf("%d min left", m))
	}
	if src, ok := t.num("1.3.6.1.2.1.33.1.4.1.0"); ok {
		parts = append(parts, "output from "+map[int64]string{1: "other", 2: "none", 3: "mains", 4: "bypass", 5: "battery", 6: "booster", 7: "reducer"}[src])
		if src == 5 && u.Health == "ok" { // on battery means mains power is lost
			u.Health = "warn"
		}
		if src == 2 {
			u.Health = "bad"
		}
	}
	u.Detail = "UPS " + strings.TrimSpace(u.Model+" "+strings.Join(parts, ", "))
	return u
}

func sortedKeys(m map[string]string) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Slice(ks, func(i, j int) bool { return less(ks[i], ks[j]) }) // row indexes are numbers: sort numerically
	return ks
}

func less(a, b string) bool {
	x, e1 := strconv.Atoi(a)
	y, e2 := strconv.Atoi(b)
	if e1 == nil && e2 == nil {
		return x < y
	}
	return a < b
}
