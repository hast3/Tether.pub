package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func post(h http.HandlerFunc, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest("POST", "/", strings.NewReader(body)))
	return rec
}

// A fake NPM that records every request: Tether may send only the login and the two list reads.
func TestNPMClientSendsOnlyLoginAndTwoReads(t *testing.T) {
	var seen []string
	exp := time.Now().Add(10*24*time.Hour).UTC().Format("2006-01-02 15:04:05")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		switch r.Method + " " + r.URL.Path {
		case "POST /api/tokens":
			fmt.Fprintf(w, `{"token":"T","expires":"%s"}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
		case "GET /api/nginx/certificates", "GET /api/nginx/proxy-hosts":
			if r.Header.Get("Authorization") != "Bearer T" {
				w.WriteHeader(401)
				return
			}
			if strings.HasSuffix(r.URL.Path, "certificates") {
				fmt.Fprintf(w, `[{"id":3,"provider":"letsencrypt","nice_name":"wild","domain_names":["*.example.org"],"expires_on":"%s"}]`, exp)
			} else {
				fmt.Fprint(w, `[{"id":1,"domain_names":["a.example.org"],"forward_scheme":"http","forward_host":"192.0.2.30","forward_port":8006,"certificate_id":3,"enabled":true}]`)
			}
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	s := testServer(t)
	if rec := post(s.handleSaveNPM, `{"url":"`+srv.URL+`","email":"tether@example.org","password":"pw-12345"}`); rec.Code != 200 {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	if rec := post(s.handleTestNPM, ``); rec.Code != 200 {
		t.Fatalf("test: %d %s", rec.Code, rec.Body)
	}
	if strings.Join(seen, ",") != "POST /api/tokens,GET /api/nginx/certificates" {
		t.Fatalf("test button sent %v", seen)
	}
	seen = nil
	if err := s.npmRead(false); err != nil {
		t.Fatal(err)
	}
	if strings.Join(seen, ",") != "GET /api/nginx/certificates,GET /api/nginx/proxy-hosts" { // token reused: no second login
		t.Fatalf("refresh sent %v", seen)
	}
	v := s.npmView()
	if len(v["hosts"].([]npmHost)) != 1 || v["hosts"].([]npmHost)[0].Forward != "192.0.2.30:8006" || v["hosts"].([]npmHost)[0].Cert != 3 {
		t.Fatalf("hosts: %+v", v["hosts"])
	}
	if _, has := v["password"]; has {
		t.Fatal("view must never carry the password")
	}
	conds := s.npmConds(now())
	fired := 0
	for _, c := range conds {
		if c.Firing {
			fired++
		}
	}
	if len(conds) != 3 || fired != 1 { // npm:err, plus 14 and 3 days for the certificate; 10 days left is inside 14 only
		t.Fatalf("conds %d fired %d", len(conds), fired)
	}
	if _, _, err := (npmCfg{url: srv.URL}).get("T", "/nginx/users"); err == nil {
		t.Fatal("a path outside the two lists must be refused")
	}
}

func TestNPMTwoFactorAndBadAddress(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"requires_2fa":true,"challenge_token":"x"}`) }))
	defer srv.Close()
	s := testServer(t)
	if post(s.handleSaveNPM, `{"url":"ftp://x","email":"a@b.c","password":"p"}`).Code != 400 {
		t.Fatal("bad scheme accepted")
	}
	post(s.handleSaveNPM, `{"url":"`+srv.URL+`","email":"a@b.c","password":"p"}`)
	rec := post(s.handleTestNPM, ``)
	if rec.Code != 502 || !strings.Contains(rec.Body.String(), "two-factor") {
		t.Fatalf("2FA not explained: %d %s", rec.Code, rec.Body)
	}
}

func TestLinkSecretAndAddressRules(t *testing.T) {
	s := testServer(t)
	if post(s.handleSaveLink, `{"name":"x","url":"https://u:p@h/"}`).Code != 400 {
		t.Fatal("credentials in the address accepted")
	}
	if post(s.handleSaveLink, `{"name":"x","url":"h","notes":"the password is abc"}`).Code != 409 {
		t.Fatal("secret in notes accepted")
	}
	if post(s.handleSaveLink, `{"name":"Proxmox","url":"https://192.0.2.30:8006","group":"Hypervisors"}`).Code != 200 {
		t.Fatal("plain link refused")
	}
}
