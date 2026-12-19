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
		case r.Form.Get("api") == "SYNO.Core.Share":
			w.Write([]byte(`{"success":true,"data":{"shares":[{"name":"Data","vol_path":"/volume1","encryption":0,"enable_recycle_bin":true,"share_quota_used":2528738.75}]}}`))
		case r.Form.Get("api") == "SYNO.Core.Package":
			w.Write([]byte(`{"success":true,"data":{"packages":[{"id":"SMBService","name":"SMBService","version":"4-1","additional":{"status":"running"}},{"id":"Drive","name":"SynologyDrive","additional":{"status":"stop"}}]}}`))
		case r.Form.Get("api") == "SYNO.Core.System":
			w.Write([]byte(`{"success":true,"data":{"model":"RS422+","firmware_ver":"DSM7.4.1-90080","sys_temp":49,"up_time":"621:55:3"}}`))
		case r.Form.Get("api") == "SYNO.Core.System.Utilization":
			w.Write([]byte(`{"success":true,"data":{"cpu":{"user_load":5,"system_load":2},"memory":{"real_usage":40},"network":[{"device":"total","rx":1715,"tx":23346}]}}`))
		case r.Form.Get("api") == "SYNO.Core.Upgrade.Server":
			w.Write([]byte(`{"success":true,"data":{"update":{"available":true}}}`))
		case r.Form.Get("api") == "SYNO.Core.ExternalDevice.UPS":
			w.Write([]byte(`{"success":true,"data":{"enable":true,"status":"OB","charge":80}}`))
		default: // anything else (containers, connections...) answers with nothing: the page just hides it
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
	if len(r.Shares) != 1 || r.Shares[0].Used != 2528738*1048576+786432 || !r.Shares[0].Recycle || r.Shares[0].Volume != "volume1" {
		t.Fatalf("shares: %+v", r.Shares)
	}
	if len(r.Services) != 2 || !r.Services[0].Running || r.Services[1].Running || r.Services[1].Name != "SynologyDrive" {
		t.Fatalf("services: %+v", r.Services)
	}
	if sy := r.System; sy == nil || sy.Model != "RS422+" || sy.CPUPct != 7 || sy.MemPct != 40 || sy.NetTx != 23346 || sy.UptimeSec != 621*3600+55*60+3 || !sy.UpdateWaiting || sy.UPS == nil || !sy.UPS.OnBattery {
		t.Fatalf("system: %+v", sy)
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

func TestSynologyDisksNumericOrder(t *testing.T) {
	r, err := parseSynology([]byte(`{"disks":[{"id":"sata10","name":"Drive 10"},{"id":"x","name":"Cache"},{"id":"sata2","name":"Drive 2"},{"id":"sata1","name":"Drive 1","order":7}]}`))
	if err != nil || len(r.Disks) != 4 {
		t.Fatal(err, r.Disks)
	}
	got := r.Disks[0].Name + "," + r.Disks[1].Name + "," + r.Disks[2].Name + "," + r.Disks[3].Name
	if got != "Drive 2,Drive 1,Drive 10,Cache" { // slot 7 from the NAS's own "order" beats the name
		t.Fatal(got)
	}
}
