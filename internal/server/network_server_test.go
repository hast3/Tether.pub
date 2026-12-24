package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hast3/tether/internal/network"
)

type fakeNet struct {
	res *network.Result
	err error
}

func (f fakeNet) Fetch(context.Context) (network.Result, error) { return *f.res, f.err }

func TestNetworkConnectionsAndAlerts(t *testing.T) {
	s := testServer(t)
	res := &network.Result{Clients: 5, Devices: []network.Device{{ID: "aa", Name: "Switch", State: "online", Health: "ok", PoEMax: 100, PoEUsed: 10}}, WAN: []network.WAN{{Name: "WAN", Up: true}}}
	var fn fakeNet
	fn.res = res
	var got network.Config
	s.nwNew = func(c network.Config) (network.Source, error) { got = c; return fn, nil }
	var sent []string
	s.notify = func(m string) string { sent = append(sent, m); return "sent" }
	save := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		s.handleSaveNetwork(rec, httptest.NewRequest("POST", "/api/network", strings.NewReader(body)))
		return rec
	}
	if save(`{"name":"x","type":"omada","host":"h","secret":"s"}`).Code != 400 || save(`{"name":"x","type":"unifi","host":"h h","secret":"s"}`).Code != 400 ||
		save(`{"name":"x","type":"unifi","host":"h"}`).Code != 400 || save(`{"name":"x","type":"opnsense","host":"h","secret":"s"}`).Code != 400 {
		t.Fatal("bad input must be refused")
	}
	fn.err = context.DeadlineExceeded
	s.nwNew = func(c network.Config) (network.Source, error) { return fn, nil }
	if save(`{"name":"R","type":"unifi","host":"192.0.2.1","secret":"K"}`).Code != 400 || len(s.nwAll()) != 0 {
		t.Fatal("a failed test call must not save")
	}
	fn.err = nil
	s.nwNew = func(c network.Config) (network.Source, error) { got = c; return fn, nil }
	if rec := save(`{"name":"Router","type":"opnsense","host":"192.0.2.1","key":"THE-KEY","secret":"TOP-SECRET-VALUE"}`); rec.Code != 200 {
		t.Fatal(rec.Code, rec.Body)
	}
	rec := httptest.NewRecorder()
	s.handleNetworks(rec, httptest.NewRequest("GET", "/api/network", nil))
	if strings.Contains(rec.Body.String(), "TOP-SECRET") || strings.Contains(rec.Body.String(), "THE-KEY") || !strings.Contains(rec.Body.String(), "Router") {
		t.Fatalf("list wrong or leaks the key: %s", rec.Body)
	}
	s.pollNetwork()
	if got.Key != "THE-KEY" || got.Secret != "TOP-SECRET-VALUE" || len(sent) != 0 {
		t.Fatalf("%+v %v", got, sent)
	}
	res.Devices[0].State = "offline"
	res.WAN[0].Up = false
	s.pollNetwork()
	s.pollNetwork() // second poll: still firing, no repeat message
	if len(sent) != 2 {
		t.Fatalf("want device offline + WAN down once each: %v", sent)
	}
	fn.err = context.DeadlineExceeded
	s.pollNetwork() // one miss: no alert yet
	if len(sent) != 2 {
		t.Fatalf("a single failed poll must not alert: %v", sent)
	}
	for i := 1; i < missesToAlert; i++ {
		s.pollNetwork()
	}
	if len(sent) != 3 || !strings.Contains(sent[2], "cannot be reached") {
		t.Fatalf("unreachable must alert once: %v", sent)
	}
	fn.err = nil
	res.Devices[0].State, res.WAN[0].Up = "online", true
	s.pollNetwork()
	if len(sent) != 6 { // unreachable recovered + device recovered + WAN recovered
		t.Fatalf("%d %v", len(sent), sent)
	}
	var id string
	s.db.QueryRow(`SELECT id FROM networks`).Scan(&id)
	rec = httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/network/"+id+"/delete", nil)
	req.SetPathValue("id", id)
	s.handleDeleteNetwork(rec, req)
	if len(s.nwAll()) != 0 {
		t.Fatal("not deleted")
	}
	if _, _, ok := s.credential("nw:"+id, "login"); ok {
		t.Fatal("key must be deleted with the connection")
	}
}

type fakeActor struct {
	fakeNet
	did *[]string
}

func (fakeActor) Actions() []network.Action {
	return []network.Action{{Name: "reboot", Label: "Reboot", Risk: "low", Confirm: true}}
}
func (f fakeActor) Do(_ context.Context, a, t string) error { *f.did = append(*f.did, a+":"+t); return nil }

func TestNetworkActionsGate(t *testing.T) {
	s := testServer(t)
	var did []string
	fa := fakeActor{fakeNet{res: &network.Result{}}, &did}
	s.nwNew = func(network.Config) (network.Source, error) { return fa, nil }
	post := func(h http.HandlerFunc, id, body string) int {
		rec := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/x", strings.NewReader(body))
		r.SetPathValue("id", id)
		h(rec, r)
		return rec.Code
	}
	s.handleSaveNetwork(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/network", strings.NewReader(`{"name":"U","type":"unifi","host":"192.0.2.1","secret":"K"}`)))
	id := s.nwAll()[0].ID
	if s.nwAll()[0].Actions {
		t.Fatal("switch must default to off")
	}
	if post(s.handleNetworkAction, id, `{"action":"reboot","target":"aa"}`) != 403 || len(did) != 0 {
		t.Fatal("switch off must refuse")
	}
	post(s.handleNetworkAllow, id, `{"on":true}`)
	if post(s.handleNetworkAction, id, `{"action":"nuke"}`) != 400 || post(s.handleNetworkAction, id, `{"action":"reboot","target":"aa"}`) != 200 || len(did) != 1 {
		t.Fatalf("known action runs, unknown refused: %v", did)
	}
	s.handleSaveNetwork(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/network", strings.NewReader(`{"name":"O","type":"opnsense","host":"192.0.2.2","key":"a","secret":"b"}`)))
	for _, c := range s.nwAll() {
		if c.Type == "opnsense" && (!c.Untested || post(s.handleNetworkAllow, c.ID, `{"on":true}`) != 400) {
			t.Fatal("untested source must not switch on")
		}
	}
}
