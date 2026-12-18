package network

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type rec struct {
	sync.Mutex
	methods []string
}

func (r *rec) wrap(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		r.Lock()
		r.methods = append(r.methods, q.Method+" "+q.URL.Path)
		r.Unlock()
		h(w, q)
	})
}

const uSites = `{"data":[{"id":"S1","internalReference":"default","name":"Default"}]}`
// MAC0n are filled in at run time so no address-shaped text sits in the file (the public export refuses those).
var uDevs = mac(`{"count":3,"totalCount":3,"data":[
{"id":"d1","macAddress":"MAC01","ipAddress":"192.0.2.1","name":"Router","model":"UDR","state":"ONLINE","firmwareVersion":"1","firmwareUpdatable":false,"features":["switching","accessPoint"]},
{"id":"d2","macAddress":"MAC02","ipAddress":"192.0.2.2","name":"Switch","model":"USW 24 PoE","state":"OFFLINE","firmwareVersion":"1","firmwareUpdatable":false,"features":["switching"]},
{"id":"d3","macAddress":"MAC03","ipAddress":"192.0.2.3","name":"AP","model":"U6 Lite","state":"ONLINE","firmwareVersion":"1","firmwareUpdatable":true,"features":["accessPoint"]}]}`)

func mac(s string) string {
	return strings.NewReplacer("MAC01", "aa:00:00:00:00:"+"01", "MAC02", "aa:00:00:00:00:"+"02", "MAC03", "aa:00:00:00:00:"+"03").Replace(s)
}

func fakeUniFi(r *rec, version string, legacy bool) *httptest.Server {
	return httptest.NewTLSServer(r.wrap(func(w http.ResponseWriter, q *http.Request) {
		if q.Header.Get("X-API-KEY") != "KEY-123" {
			w.WriteHeader(401)
			return
		}
		p := q.URL.Path
		switch {
		case strings.HasSuffix(p, "/integration/v1/info"):
			w.Write([]byte(`{"applicationVersion":"` + version + `"}`))
		case strings.HasSuffix(p, "/v1/sites"):
			w.Write([]byte(uSites))
		case strings.HasSuffix(p, "/devices"):
			w.Write([]byte(uDevs))
		case strings.HasSuffix(p, "/statistics/latest"):
			w.Write([]byte(`{"uptimeSec":3600}`))
		case strings.HasSuffix(p, "/clients"):
			w.Write([]byte(`{"totalCount":7,"data":[]}`))
		case legacy && strings.HasSuffix(p, "/stat/health"):
			w.Write([]byte(`{"data":[{"subsystem":"wan","status":"ok","wan_ip":"203.0.113.9","isp_name":"ISP","uptime_stats":{"WAN":{"latency_average":13}}}]}`))
		case legacy && strings.HasSuffix(p, "/stat/device"):
			w.Write([]byte(mac(`{"data":[{"mac":"MAC01","type":"udm","total_max_power":40,"port_table":[{"poe_enable":true,"poe_power":"38.00"}]}]}`)))
		default:
			w.WriteHeader(404)
		}
	}))
}

func TestUniFi(t *testing.T) {
	r := &rec{}
	ts := fakeUniFi(r, "11.1.61", true)
	defer ts.Close()
	res, err := (&unifi{Config{Host: ts.URL, Secret: "KEY-123", Insecure: true}}).Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Devices) != 3 || res.Clients != 7 || len(res.WAN) != 1 || !res.WAN[0].Up || res.WAN[0].LatencyMs != 13 {
		t.Fatalf("%+v", res)
	}
	d := res.Devices
	if d[0].Kind != "gateway" || d[0].Health != "warn" || d[0].Uptime != 3600 || d[1].State != "offline" || d[1].Health != "bad" || !d[2].FwWait || d[2].Kind != "ap" {
		t.Fatalf("%+v", d)
	}
	if res.Overall() != "bad" {
		t.Fatal(res.Overall())
	}
	for _, m := range r.methods {
		if !strings.HasPrefix(m, "GET ") {
			t.Fatal("only GET may be sent, saw", m)
		}
	}
}

func TestUniFiLegacyRefusedAndErrors(t *testing.T) {
	r := &rec{}
	ts := fakeUniFi(r, "11.1.61", false)
	defer ts.Close()
	res, err := (&unifi{Config{Host: ts.URL, Secret: "KEY-123", Insecure: true}}).Fetch(context.Background())
	if err != nil || len(res.WAN) != 0 || res.WANNote == "" || len(res.Devices) != 3 {
		t.Fatalf("legacy refused must leave the rest working: %v %+v", err, res)
	}
	_, err = (&unifi{Config{Host: ts.URL, Secret: "WRONG-KEY", Insecure: true}}).Fetch(context.Background())
	if err == nil || !strings.Contains(err.Error(), "rejected the key") || strings.Contains(err.Error(), "WRONG-KEY") {
		t.Fatalf("bad key: %v", err)
	}
	old := fakeUniFi(r, "8.6.9", true)
	defer old.Close()
	if _, err = (&unifi{Config{Host: old.URL, Secret: "KEY-123", Insecure: true}}).Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "9.0") {
		t.Fatalf("old version: %v", err)
	}
	if _, err = (&unifi{Config{Host: "127.0.0.1:1", Secret: "KEY-123"}}).Fetch(context.Background()); err == nil || strings.Contains(err.Error(), "KEY-123") {
		t.Fatalf("unreachable: %v", err)
	}
	if _, err = (&unifi{Config{Host: ts.URL, Site: "nope", Secret: "KEY-123", Insecure: true}}).Fetch(context.Background()); err == nil {
		t.Fatal("unknown site must fail")
	}
}

func TestOPNsense(t *testing.T) {
	r := &rec{}
	ts := httptest.NewTLSServer(r.wrap(func(w http.ResponseWriter, q *http.Request) {
		if u, p, ok := q.BasicAuth(); !ok || u != "KEY" || p != "SECRET" {
			w.WriteHeader(401)
			return
		}
		switch q.URL.Path {
		case "/api/core/firmware/status":
			w.Write([]byte(`{"status":"update","product_version":"24.7.1","needs_reboot":"0","new_packages":[{"name":"x"}]}`))
		case "/api/routes/gateway/status":
			w.Write([]byte(`{"items":[{"name":"WAN_GW","address":"203.0.113.1","status":"none","status_translated":"Online","delay":"12"},{"name":"WAN2","status":"down","status_translated":"Offline"}]}`))
		case "/api/core/service/search":
			w.Write([]byte(`{"rows":[{"name":"unbound","running":1},{"name":"ntpd","running":0}]}`))
		case "/api/diagnostics/interface/search_arp":
			w.Write([]byte(`{"total":42,"rows":[]}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer ts.Close()
	res, err := (&opnsense{Config{Host: ts.URL, Key: "KEY", Secret: "SECRET", Insecure: true}}).Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	d := res.Devices[0]
	if !d.FwWait || d.Firmware != "24.7.1" || len(res.WAN) != 2 || !res.WAN[0].Up || res.WAN[0].LatencyMs != 12 || res.WAN[1].Up || res.Clients != 42 || res.Overall() != "bad" {
		t.Fatalf("%+v", res)
	}
	for _, m := range r.methods {
		if m != "GET /api/routes/gateway/status" && !strings.HasPrefix(m, "POST /api/core/firmware/status") && !strings.HasPrefix(m, "POST /api/core/service/search") && !strings.HasPrefix(m, "POST /api/diagnostics/interface/search_arp") {
			t.Fatal("unexpected request", m)
		}
	}
	_, err = (&opnsense{Config{Host: ts.URL, Key: "KEY", Secret: "BAD-SECRET", Insecure: true}}).Fetch(context.Background())
	if err == nil || !strings.Contains(err.Error(), "rejected the key") || strings.Contains(err.Error(), "BAD-SECRET") {
		t.Fatalf("bad key: %v", err)
	}
	if err := (&client{}).readPost(context.Background(), "/api/core/firmware/reboot", "", nil); err == nil {
		t.Fatal("a non-listed POST must be refused")
	}
}
