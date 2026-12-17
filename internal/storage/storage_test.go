package storage

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const loadInfo = `{"success":true,"data":{
 "disks":[{"id":"sata1","name":"Drive 1","model":"WD40 ","status":"normal","smart_status":"normal","temp":34,"size_total":"4000787030016"},
          {"id":"sata2","name":"Drive 2","model":"WD40","status":"normal","smart_status":"warning","temp":41,"size_total":4000787030016},
          {"id":"sata3","name":"Drive 3","status":"crashed","smart_status":"failing"}],
 "volumes":[{"id":"volume_1","status":"degraded","fs_type":"btrfs","pool_path":"reuse_1","size":{"total":"7000000000000","used":"6500000000000"}}],
 "storagePools":[{"id":"reuse_1","status":"degraded","device_type":"raid_5","size":{"total":"8000000000000","used":"6500000000000"}}]}}`

func fakeDSM(t *testing.T, pass string) *httptest.Server {
	return httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.URL.RawQuery != "" {
			t.Errorf("credentials or session must not be in the URL: %s", r.URL.RawQuery)
		}
		switch {
		case r.Form.Get("method") == "login":
			if r.Form.Get("passwd") != pass {
				w.Write([]byte(`{"success":false,"error":{"code":400}}`))
				return
			}
			w.Write([]byte(`{"success":true,"data":{"sid":"SID1"}}`))
		case r.Form.Get("method") == "load_info" && r.Form.Get("_sid") == "SID1":
			w.Write([]byte(loadInfo))
		default:
			w.Write([]byte(`{"success":true}`))
		}
	}))
}

func TestSynologyList(t *testing.T) {
	ts := fakeDSM(t, "pw-123")
	defer ts.Close()
	p, _ := New(Config{Type: "synology", Host: strings.TrimPrefix(ts.URL, "https://"), User: "readonly-user", Secret: "pw-123", Insecure: true})
	r, err := p.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Pools) != 1 || r.Pools[0].Health != "warn" || r.Pools[0].Total != 8000000000000 || r.Pools[0].Kind != "raid_5" {
		t.Fatalf("pool: %+v", r.Pools)
	}
	if len(r.Volumes) != 1 || r.Volumes[0].Used != 6500000000000 || r.Volumes[0].Name != "volume_1" {
		t.Fatalf("volume: %+v", r.Volumes)
	}
	if len(r.Disks) != 3 || r.Disks[0].Health != "ok" || r.Disks[0].Model != "WD40" || r.Disks[1].Health != "warn" || r.Disks[2].Health != "bad" {
		t.Fatalf("disks: %+v", r.Disks)
	}
	if r.Overall() != "bad" {
		t.Fatal("worst disk is bad, so the NAS is bad")
	}
}

func TestSynologyErrors(t *testing.T) {
	ts := fakeDSM(t, "right")
	defer ts.Close()
	p, _ := New(Config{Type: "synology", Host: strings.TrimPrefix(ts.URL, "https://"), User: "u", Secret: "wrong", Insecure: true})
	if _, err := p.List(context.Background()); err == nil || !strings.Contains(err.Error(), "wrong user name or password") || strings.Contains(err.Error(), "wrong,") {
		t.Fatalf("bad password: %v", err)
	}
	p, _ = New(Config{Type: "synology", Host: strings.TrimPrefix(ts.URL, "https://"), User: "u", Secret: "right"}) // self-signed, not accepted
	if _, err := p.List(context.Background()); err == nil {
		t.Fatal("a self-signed certificate must be refused unless allowed")
	}
	if _, err := New(Config{Type: "nope"}); err == nil {
		t.Fatal("unknown type")
	}
}
