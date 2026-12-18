// Package network reads routers, switches and access points from a network controller, read-only.
// One Source per vendor; adding a vendor means adding a file here and one line in New (same shape as
// internal/storage and internal/hv). Every request goes through get or readPost, so a bug cannot write.
package network

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Config is one saved connection. Key and Secret come from Tether's encrypted credential store:
// UniFi uses only Secret (the API key); OPNsense uses Key (API key) and Secret (API secret).
type Config struct {
	Type, Host, Site, Key, Secret string
	Insecure                      bool // accept a self-signed certificate
}

// Device is one box. State is online, offline, updating or pending. Health is ok, warn or bad.
type Device struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Model    string  `json:"model,omitempty"`
	Kind     string  `json:"kind"` // gateway, switch, ap
	IP       string  `json:"ip,omitempty"`
	State    string  `json:"state"`
	Health   string  `json:"health"`
	Firmware string  `json:"firmware,omitempty"`
	FwWait   bool    `json:"fwWait"`
	Uptime   int64   `json:"uptime"`           // seconds, 0 = unknown
	PoEUsed  float64 `json:"poeUsed"`          // watts drawn
	PoEMax   float64 `json:"poeMax"`           // watts the switch can give, 0 = no PoE
	Detail   string  `json:"detail,omitempty"` // plain words about a problem
}

// WAN is one internet connection of the gateway.
type WAN struct {
	Name      string `json:"name"`
	Up        bool   `json:"up"`
	IP        string `json:"ip,omitempty"`
	LatencyMs int    `json:"latencyMs"` // 0 = unknown
	Detail    string `json:"detail,omitempty"`
}

type Result struct {
	Version string   `json:"version,omitempty"`
	Devices []Device `json:"devices"`
	WAN     []WAN    `json:"wan"`
	WANNote string   `json:"wanNote,omitempty"` // why WAN is empty ("not available on this controller")
	Clients int      `json:"clients"`           // -1 = not offered
}

type Source interface {
	Fetch(ctx context.Context) (Result, error)
}

// Action is one named thing a source can do besides reading. Risk is low, medium or high; Confirm = the page asks first.
type Action struct {
	Name    string `json:"name"`
	Label   string `json:"label"`
	Risk    string `json:"risk"`
	Confirm bool   `json:"confirm"`
}

// Actor is the optional second half of a Source. No source has actions yet. Calls reach it only through the
// server's one gate (internal/server/network.go nwAct), which checks the per-source "Allow actions" switch.
type Actor interface {
	Actions() []Action
	Do(ctx context.Context, action, target string) error
}

// Untested lists types never tried on a real device: their actions switch stays off and none are built.
var Untested = map[string]bool{"opnsense": true}

var Types = []string{"unifi", "opnsense"}

func New(c Config) (Source, error) {
	switch c.Type {
	case "unifi":
		return &unifi{c}, nil
	case "opnsense":
		return &opnsense{c}, nil
	}
	return nil, fmt.Errorf("unknown type %q", c.Type)
}

// Overall is the worst health among devices, and bad when a WAN is down.
func (r Result) Overall() string {
	h := "ok"
	rank := map[string]int{"ok": 1, "warn": 2, "bad": 3}
	for _, d := range r.Devices {
		if rank[d.Health] > rank[h] {
			h = d.Health
		}
	}
	for _, w := range r.WAN {
		if !w.Up {
			h = "bad"
		}
	}
	return h
}

// readPost lists the only POST requests ever sent: OPNsense answers some read-only questions to POST.
var readPost = map[string]bool{"/api/core/firmware/status": true, "/api/core/service/search": true, "/api/diagnostics/interface/search_arp": true}

type apiErr struct{ code int }

func (e apiErr) Error() string { return fmt.Sprintf("the device answered %d", e.code) }

// client is the one HTTP helper. secrets are scrubbed from any error text.
type client struct {
	base    string
	cl      *http.Client
	auth    func(*http.Request)
	secrets []string
}

func newClient(host string, insecure bool, auth func(*http.Request), secrets ...string) *client {
	base := strings.TrimRight(host, "/")
	if !strings.Contains(base, "://") {
		base = "https://" + base
	}
	tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: insecure}}
	return &client{base: base, cl: &http.Client{Transport: tr, Timeout: 20 * time.Second}, auth: auth, secrets: secrets}
}

func (c *client) scrub(err error) error {
	s := err.Error()
	for _, x := range c.secrets {
		if x != "" {
			s = strings.ReplaceAll(s, x, "***")
		}
	}
	return fmt.Errorf("%s", s)
}

func (c *client) do(ctx context.Context, method, path string, body string, out any) error {
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return c.scrub(err)
	}
	req.Header.Set("Accept", "application/json")
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	c.auth(req)
	resp, err := c.cl.Do(req)
	if err != nil {
		return c.scrub(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != 200 {
		return apiErr{resp.StatusCode}
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("not the answer expected from this device (%v)", err)
	}
	return nil
}

func (c *client) get(ctx context.Context, path string, out any) error {
	return c.do(ctx, "GET", path, "", out)
}

func (c *client) readPost(ctx context.Context, path, body string, out any) error {
	if !readPost[path] {
		return fmt.Errorf("refused: %s is not a read-only call", path)
	}
	return c.do(ctx, "POST", path, body, out)
}

// plain turns a failed call into words that say what to fix.
func plain(err error, what string) error {
	if e, ok := err.(apiErr); ok {
		if e.code == 401 || e.code == 403 {
			return fmt.Errorf("%s rejected the key (wrong key, or the key is not allowed to read this)", what)
		}
		return fmt.Errorf("%s answered %d (is the address right?)", what, e.code)
	}
	return fmt.Errorf("%s did not answer: %v", what, err)
}

func isAuth(err error) bool {
	e, ok := err.(apiErr)
	return ok && (e.code == 401 || e.code == 403)
}
