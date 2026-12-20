package server

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// mockPVE is a stand-in Proxmox host: an SSH server (password "pw") that answers every command with a fixed line and exit 0.
func mockPVE(t *testing.T) (port string, setKey func()) {
	t.Helper()
	cfg := &ssh.ServerConfig{PasswordCallback: func(c ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
		if c.User() == "root" && string(p) == "pw" {
			return nil, nil
		}
		return nil, ssh.ErrNoAuth
	}}
	newKey := func() {
		_, k, _ := ed25519.GenerateKey(rand.Reader)
		sg, _ := ssh.NewSignerFromKey(k)
		cfg.AddHostKey(sg)
	}
	newKey()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			nc, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				_, chans, reqs, err := ssh.NewServerConn(nc, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for nch := range chans {
					ch, rq, _ := nch.Accept()
					go func() {
						for r := range rq {
							if r.Type == "exec" {
								n := binary.BigEndian.Uint32(r.Payload)
								r.Reply(true, nil)
								ch.Write([]byte("MOCK PVE RAN: " + string(r.Payload[4:4+n]) + "\n"))
								ch.SendRequest("exit-status", false, []byte{0, 0, 0, 0})
								ch.Close()
							}
						}
					}()
				}
			}()
		}
	}()
	_, p, _ := net.SplitHostPort(l.Addr().String())
	return p, newKey
}

func comm(s *Server, id, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/hypervisors/"+id+"/community", strings.NewReader(body))
	req.SetPathValue("id", id)
	s.handleCommunity(rec, req)
	return rec
}

func TestCommunityScriptsMockProxmox(t *testing.T) {
	s := testServer(t)
	port, _ := mockPVE(t)
	csSSHPort = port
	defer func() { csSSHPort = "22" }()
	s.db.Exec(`INSERT INTO hypervisors(id,name,type,host,insecure,created) VALUES('pve1','pve1','proxmox','127.0.0.1',1,1)`)

	// the shipped list is real data and every command points only at the pinned official repo
	l, src, err := csList(false)
	if err != nil || len(l) < 500 || !strings.HasPrefix(src, "snapshot") {
		t.Fatalf("snapshot: %d %s %v", len(l), src, err)
	}
	x, ok := csFind("debian")
	cmd, _ := csCommand(x.Slug, x.Type)
	if !ok || cmd != `PHS_SILENT=1 bash -c "$(curl -fsSL https://raw.githubusercontent.com/community-scripts/ProxmoxVE/main/ct/debian.sh)"` {
		t.Fatalf("command: %q", cmd)
	}
	if _, ok := csCommand("../../etc/passwd", "lxc"); ok {
		t.Fatal("a slug that is not a plain name must be refused")
	}
	if _, ok := csFind("nope-not-there"); ok {
		t.Fatal("unknown script found")
	}

	if rec := comm(s, "pve1", `{"action":"run","slug":"debian","confirm":"`+strings.ReplaceAll(cmd, `"`, `\"`)+`"}`); rec.Code != 400 || !strings.Contains(rec.Body.String(), "SSH login") {
		t.Fatalf("no ssh login must refuse: %d %s", rec.Code, rec.Body)
	}
	comm(s, "pve1", `{"action":"ssh-save","username":"root","secret":"pw"}`)
	if rec := comm(s, "pve1", `{"action":"run","slug":"debian","confirm":"wrong"}`); rec.Code != 400 {
		t.Fatalf("a run without the exact command must be refused: %d", rec.Code)
	}
	rec := comm(s, "pve1", `{"action":"command","slug":"debian"}`)
	if !strings.Contains(rec.Body.String(), "ct/debian.sh") {
		t.Fatal(rec.Body)
	}
	rec = comm(s, "pve1", `{"action":"run","slug":"debian","confirm":"`+strings.ReplaceAll(cmd, `"`, `\"`)+`"}`)
	if rec.Code != 200 {
		t.Fatalf("run: %d %s", rec.Code, rec.Body)
	}
	job := strings.Split(strings.Split(rec.Body.String(), `"job":"`)[1], `"`)[0]
	var out string
	for i := 0; i < 100; i++ {
		out = comm(s, "pve1", `{"action":"job","job":"`+job+`"}`).Body.String()
		if strings.Contains(out, `"done":true`) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(out, `"done":true`) || !strings.Contains(out, "MOCK PVE RAN") || !strings.Contains(out, `"exit":0`) {
		t.Fatalf("job: %s", out)
	}
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action IN ('community-script.run','community-script.done')`).Scan(&n)
	if n != 2 {
		t.Fatalf("audit rows: %d", n)
	}
	if _, fp, ok := s.credential("hv:pve1", "sshkey"); !ok || fp == "" {
		t.Fatal("host key not pinned")
	}

	// a different host key on the same address is refused
	port2, _ := mockPVE(t)
	csSSHPort = port2
	rec = comm(s, "pve1", `{"action":"run","slug":"debian","confirm":"`+strings.ReplaceAll(cmd, `"`, `\"`)+`"}`)
	job = strings.Split(strings.Split(rec.Body.String(), `"job":"`)[1], `"`)[0]
	for i := 0; i < 100 && !strings.Contains(out, "changed"); i++ {
		time.Sleep(50 * time.Millisecond)
		out = comm(s, "pve1", `{"action":"job","job":"`+job+`"}`).Body.String()
	}
	if !strings.Contains(out, "key changed") {
		t.Fatalf("changed host key must be refused: %s", out)
	}

	// the flow step: valid with a host, a script and an SSH login; Test run only says what would run
	if m := s.validateCommunity(map[string]any{"host": "pve1", "slug": "debian"}); m != "" {
		t.Fatal(m)
	}
	if m := s.validateCommunity(map[string]any{"host": "pve1", "slug": "nope"}); m == "" {
		t.Fatal("unknown script accepted")
	}
	r := s.startCommunity(flowRow{Name: "t"}, flowNode{Cfg: map[string]any{"host": "pve1", "slug": "debian"}}, true)
	if r.State != "ok" || !strings.Contains(r.Out.Text, "would run") {
		t.Fatalf("test run: %+v", r)
	}
	if !s.destructive("action.community", nil) {
		t.Fatal("a community script step must need Ask first")
	}
}

// The library page's embedded data is parsed from a stand-in site.
func TestCommunityListFromSite(t *testing.T) {
	var sb strings.Builder
	sb.WriteString(`"categories":[{"id":"c1","name":"Databases"}],"scripts":[`)
	for i := 0; i < 60; i++ {
		if i > 0 {
			sb.WriteString(",")
		}
		sb.WriteString(`{"id":"i","slug":"app` + string(rune('a'+i%26)) + string(rune('a'+i/26)) + `","name":"App","description":"d","categories":["c1"],"type":{"type":"lxc"}}`)
	}
	sb.WriteString(`]`)
	esc := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(sb.String())
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<script>self.__next_f.push([1,"` + esc + `"])</script>`))
	}))
	defer site.Close()
	old := csSite
	csSite = site.URL
	defer func() { csSite = old }()
	l, err := csFetchList()
	if err != nil || len(l) != 60 || l[0].Cats[0] != "Databases" {
		t.Fatalf("%d %v", len(l), err)
	}
}
