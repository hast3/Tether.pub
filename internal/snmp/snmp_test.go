package snmp

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// walkLine is one `snmpwalk -On` line: OID = TYPE: value. The value is cut to the number or text a real walk holds.
var walkLine = regexp.MustCompile(`^\.?([0-9.]+) = (?:[A-Za-z0-9-]+: )?(.*)$`)
var parenNum = regexp.MustCompile(`^[A-Za-z]+\((\d+)\)$`)
var leadNum = regexp.MustCompile(`^(\d+) [A-Za-z]+$`)

func loadWalk(t *testing.T) Tree {
	b, err := os.ReadFile("testdata/sample-walk.txt")
	if err != nil {
		t.Fatal(err)
	}
	tr := Tree{}
	for _, l := range strings.Split(string(b), "\n") {
		m := walkLine.FindStringSubmatch(strings.TrimSpace(l))
		if m == nil {
			continue
		}
		v := strings.TrimPrefix(m[2], ".")
		if p := parenNum.FindStringSubmatch(v); p != nil {
			v = p[1]
		} else if p := leadNum.FindStringSubmatch(v); p != nil {
			v = p[1]
		}
		tr[m[1]] = v
	}
	return tr
}

func TestStores(t *testing.T) {
	s := Stores(loadWalk(t))
	byName := map[string]Store{}
	for _, x := range s {
		byName[x.Name] = x
	}
	if r := byName["Physical memory"]; r.Kind != "ram" || r.Total != 16384000*1024 {
		t.Fatalf("ram: %+v", r)
	}
	if d := byName["/mnt/tank"]; d.Kind != "fixed" || d.Total != 976000000*4096 || d.Used != 927200000*4096 {
		t.Fatalf("disk: %+v", d)
	}
	if byName["Virtual memory"].Kind != "other" {
		t.Fatal("virtual memory must not count as a disk")
	}
}

func TestHost(t *testing.T) {
	in := Host(loadWalk(t))
	if in.Name != "nas01" || in.CPUPct != 20 || in.MemTotMB != 16000 || in.MemUsedMB != 4000 {
		t.Fatalf("host: %+v", in)
	}
	if in.PortsAdmin != 2 || in.PortsUp != 1 { // port 3 is switched off by an admin, so it is not counted
		t.Fatalf("ports: %+v", in)
	}
	if u := in.UPS; u == nil || u.Health != "ok" || u.Model != "Smart-UPS 1500" || !strings.Contains(u.Detail, "100% charge") || !strings.Contains(u.Detail, "45 min left") || !strings.Contains(u.Detail, "mains") {
		t.Fatalf("ups: %+v", u)
	}
}

func TestUPSStates(t *testing.T) {
	tr := loadWalk(t)
	tr["1.3.6.1.2.1.33.1.4.1.0"] = "5" // output from battery
	if Host(tr).UPS.Health != "warn" {
		t.Fatal("on battery must warn")
	}
	tr["1.3.6.1.2.1.33.1.2.1.0"] = "4"
	if Host(tr).UPS.Health != "bad" {
		t.Fatal("depleted battery must be bad")
	}
	delete(tr, "1.3.6.1.2.1.33.1.2.1.0")
	if Host(tr).UPS != nil {
		t.Fatal("no UPS-MIB means no UPS")
	}
}

func TestNoSNMPDataIsUnknownNotZero(t *testing.T) {
	if in := Host(Tree{}); in.CPUPct != -1 || in.UPS != nil || Stores(Tree{}) != nil {
		t.Fatalf("empty: %+v", in)
	}
}

func TestV3Creds(t *testing.T) {
	flags, p, err := v3("u", `{"auth":"sha256","authPass":"a","priv":"AES","privPass":"b"}`)
	if err != nil || flags != 3 || p.UserName != "u" || p.AuthenticationPassphrase != "a" {
		t.Fatalf("%v %v %+v", flags, err, p)
	}
	if f, _, err := v3("u", `{}`); err != nil || f != 0 {
		t.Fatalf("noAuthNoPriv: %v %v", f, err)
	}
	for _, bad := range []string{`public`, `{"auth":"ROT13","authPass":"x"}`, `{"auth":"SHA"}`, `{"priv":"AES","privPass":"x"}`} {
		if _, _, err := v3("u", bad); err == nil {
			t.Fatalf("%s must be refused", bad)
		}
	}
}

func TestFetchRefusesBadPort(t *testing.T) {
	if _, err := Fetch(t.Context(), Config{Host: "127.0.0.1:99999", Secret: "public"}); err == nil {
		t.Fatal("bad port must be refused")
	}
}
