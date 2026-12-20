package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hast3/tether/internal/proto"
)

func TestNeedsAttention(t *testing.T) {
	ok := proto.Stats{CPU: 10, MemUsed: 5, MemTotal: 10, Disks: []proto.Disk{{Used: 50, Total: 100}}}
	if needsAttention(ok) {
		t.Fatal("healthy flagged")
	}
	ok.Disks[0].Used = 90
	if !needsAttention(ok) {
		t.Fatal("full disk not flagged")
	}
}

func TestRustdeskTask(t *testing.T) {
	lin := &proto.Hello{OS: "linux"}
	t.Setenv("TETHER_RUSTDESK_SERVER", "")
	if rustdeskTask(lin, "", 0) != nil {
		t.Fatal("task without settings")
	}
	t.Setenv("TETHER_RUSTDESK_SERVER", "192.0.2.1")
	t.Setenv("TETHER_RUSTDESK_KEY", "k")
	if rustdeskTask(lin, "", 0) == nil {
		t.Fatal("missing RustDesk not queued")
	}
	if rustdeskTask(&proto.Hello{OS: "linux", RDInstalled: true}, "", 0) != nil || rustdeskTask(&proto.Hello{OS: "linux", RustDesk: "1"}, "", 0) != nil {
		t.Fatal("queued where RustDesk exists")
	}
	if rustdeskTask(&proto.Hello{OS: "windows"}, "", 0) != nil {
		t.Fatal("queued on Windows")
	}
	t.Setenv("TETHER_RUSTDESK_WINDOWS", "Box1")
	if rustdeskTask(&proto.Hello{OS: "windows", Hostname: "other"}, "", 0) != nil || rustdeskTask(&proto.Hello{OS: "windows", Hostname: "box1"}, "", 0) == nil {
		t.Fatal("Windows must queue only for opted-in machines")
	}
	if rustdeskTask(lin, "failed", now()) != nil || rustdeskTask(lin, "running", now()) != nil {
		t.Fatal("retried too soon")
	}
	if rustdeskTask(lin, "failed", now()-7200) == nil {
		t.Fatal("no retry after an hour")
	}
}

func TestRdPasswordTask(t *testing.T) {
	has := &proto.Hello{OS: "windows", Hostname: "PC-UTIL", RustDesk: "159012574"}
	t.Setenv("TETHER_RUSTDESK_PASSWORD", "pw")
	t.Setenv("TETHER_RUSTDESK_TAKEOVER", "")
	if rdPasswordTask(has, "", 0, false) != nil {
		t.Fatal("takeover without opt-in")
	}
	if rdPasswordTask(has, "", 0, true) == nil {
		t.Fatal("fresh install not taken over")
	}
	t.Setenv("TETHER_RUSTDESK_TAKEOVER", "pc-util")
	if tk := rdPasswordTask(has, "", 0, false); tk == nil || tk.Kind != "rdpassword" {
		t.Fatal("opted-in machine with RustDesk not queued")
	}
	if rdPasswordTask(&proto.Hello{OS: "windows", Hostname: "other", RustDesk: "1"}, "", 0, false) != nil || rdPasswordTask(&proto.Hello{OS: "windows", Hostname: "PC-UTIL"}, "", 0, false) != nil {
		t.Fatal("queued for a machine not listed or without RustDesk")
	}
	if rdPasswordTask(has, "pwset", 0, false) != nil || rdPasswordTask(has, "pwfailed", now(), false) != nil {
		t.Fatal("repeated")
	}
	if rdPasswordTask(has, "pwfailed", now()-7200, false) == nil {
		t.Fatal("no retry after an hour")
	}
	t.Setenv("TETHER_RUSTDESK_TAKEOVER", "*")
	if rdPasswordTask(&proto.Hello{OS: "linux", Hostname: "x", RDInstalled: true}, "", 0, false) == nil {
		t.Fatal("* must match any machine")
	}
}

func TestSameHost(t *testing.T) {
	for ip, want := range map[string]bool{"127.0.0.1": true, "172.18.0.1": true, "192.0.2.50": false, "bad": false} {
		if got := sameHost(ip); got != want {
			t.Errorf("sameHost(%s)=%v want %v", ip, got, want)
		}
	}
}

func TestAddressedTo(t *testing.T) {
	if !addressedTo("192.0.2.10:8080", "192.0.2.10") || addressedTo("tether.example.org", "192.0.2.10") || addressedTo("192.0.2.5:8080", "192.0.2.10") {
		t.Fatal("addressedTo wrong")
	}
}

func TestClientIPBehindProxy(t *testing.T) {
	trustedProxies = parseProxies("192.0.2.5")
	defer func() { trustedProxies = nil }()
	mk := func(peer, xff string) *http.Request {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = peer + ":1234"
		if xff != "" {
			r.Header.Set("X-Forwarded-For", xff)
		}
		return r
	}
	if got := clientIP(mk("192.0.2.5", "9.9.9.9, 192.0.2.7")); got != "192.0.2.7" {
		t.Errorf("trusted proxy: got %s", got)
	}
	if got := clientIP(mk("192.0.2.9", "1.2.3.4")); got != "192.0.2.9" {
		t.Errorf("untrusted peer must not be believed: got %s", got)
	}
}

func TestHiddenDrives(t *testing.T) {
	s := testServer(t)
	ds := []proto.Disk{{Mount: "C:", Used: 99, Total: 100}, {Mount: "D:", Used: 1, Total: 100}}
	if len(s.visibleDisks("m1", ds)) != 2 {
		t.Fatal("nothing hidden yet")
	}
	s.db.Exec(`INSERT OR REPLACE INTO settings(k,v) VALUES('hidden_drives','m1|C:')`)
	if v := s.visibleDisks("m1", ds); len(v) != 1 || v[0].Mount != "D:" {
		t.Fatalf("C: should be hidden on m1: %v", v)
	}
	if len(s.visibleDisks("m2", ds)) != 2 {
		t.Fatal("other machine must keep C:")
	}
}
