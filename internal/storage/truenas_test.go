package storage

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func fakeTrueNAS(t *testing.T, key string) *httptest.Server {
	return httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/api/v2.0/pool":
			w.Write([]byte(`[{"name":"tank","status":"DEGRADED","healthy":false,"size":8000000000000,"allocated":"6000000000000","scan":{"function":"RESILVER","state":"SCANNING"}},
			 {"name":"fast","status":"ONLINE","healthy":true,"size":1000,"allocated":10,"scan":{"function":null,"state":null}}]`))
		case "/api/v2.0/pool/dataset":
			w.Write([]byte(`[{"name":"tank","type":"FILESYSTEM","pool":"tank","used":{"parsed":6000000000000},"available":{"parsed":2000000000000}},
			 {"name":"tank/media","type":"FILESYSTEM","pool":"tank","used":{"parsed":5000},"available":{"parsed":5000}},
			 {"name":"tank/media/tv","type":"FILESYSTEM","pool":"tank","used":{"parsed":1},"available":{"parsed":1}}]`))
		case "/api/v2.0/disk":
			w.Write([]byte(`[{"name":"da1","model":"WD40 ","size":4000787030016,"pool":"tank"},{"name":"da10","model":"X","size":1,"pool":null}]`))
		case "/api/v2.0/alert/list":
			w.Write([]byte(`[{"level":"CRITICAL","formatted":"Device da1 is causing slow I/O","dismissed":false},
			 {"level":"WARNING","formatted":"Pool tank state is DEGRADED","dismissed":false},
			 {"level":"INFO","formatted":"ignored","dismissed":false},
			 {"level":"ERROR","formatted":"old one","dismissed":true},
			 {"level":"WARNING","formatted":"Update available","dismissed":false}]`))
		case "/api/v2.0/disk/temperatures":
			w.Write([]byte(`{"da1":38,"da10":null}`))
		default:
			w.WriteHeader(404)
		}
	}))
}

func TestTrueNASList(t *testing.T) {
	ts := fakeTrueNAS(t, "key-1")
	defer ts.Close()
	p, _ := New(Config{Type: "truenas", Host: ts.URL, Secret: "key-1", Insecure: true})
	r, err := p.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Pools) != 3 || r.Pools[0].Health != "warn" || !strings.Contains(r.Pools[0].Detail, "resilver") || r.Pools[0].Used != 6000000000000 || r.Pools[1].Health != "ok" {
		t.Fatalf("pools: %+v", r.Pools)
	}
	if r.Pools[2].Name != "TrueNAS alerts" || r.Pools[2].Health != "warn" || r.Pools[2].Detail != "Update available" {
		t.Fatalf("unmatched alerts: %+v", r.Pools[2])
	}
	if len(r.Volumes) != 1 || r.Volumes[0].Name != "tank/media" || r.Volumes[0].Total != 10000 {
		t.Fatalf("volumes: %+v", r.Volumes)
	}
	d := r.Disks
	if d[0].Health != "bad" || d[0].TempC != 38 || d[1].Health != "ok" || d[1].Detail != "not in a pool" {
		t.Fatalf("disks (da1 alert must not hit da10): %+v", d)
	}
}

func TestTrueNASBadKey(t *testing.T) {
	ts := fakeTrueNAS(t, "key-1")
	defer ts.Close()
	p, _ := New(Config{Type: "truenas", Host: ts.URL, Secret: "wrong", Insecure: true})
	if _, err := p.List(context.Background()); err == nil || !strings.Contains(err.Error(), "refused the API key") || strings.Contains(err.Error(), "wrong") {
		t.Fatalf("got %v", err)
	}
}
