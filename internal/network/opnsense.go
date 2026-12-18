package network

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

// opnsense reads an OPNsense firewall with an API key and secret (HTTP basic auth: key as user name, secret as
// password). Calls: gateway status, firmware status, service list, interface list, ARP table (client count).
// CONFIRMED from docs.opnsense.org: basic-auth scheme, URL shape /api/<module>/<controller>/<command>, the paths
// below, that firmware/status and service/search are POST (they only read), gateway/status is GET.
// ASSUMED, from the OPNsense source and community clients and NOT checked on a real box: every response field
// name below. All parsing is tolerant; a field that is missing shows as unknown, never as a failure.
type opnsense struct{ c Config }

// flex reads a number or boolean that OPNsense sends as 1, "1", true or "0".
type flex bool

func (f *flex) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	*f = s == "1" || s == "true"
	return nil
}

func (o *opnsense) Fetch(ctx context.Context) (Result, error) {
	key, sec := o.c.Key, o.c.Secret
	c := newClient(o.c.Host, o.c.Insecure, func(r *http.Request) { r.SetBasicAuth(key, sec) }, key, sec)
	res := Result{Clients: -1}
	var first error
	ok := 0
	note := func(err error) bool {
		if err != nil {
			if first == nil || (isAuth(err) && !isAuth(first)) {
				first = err
			}
			return false
		}
		ok++
		return true
	}

	d := Device{ID: "firewall", Name: "OPNsense firewall", Kind: "gateway", IP: o.c.Host, State: "online", Health: "ok"}
	var fw struct {
		Status         string
		NeedsReboot    flex   `json:"needs_reboot"`
		ProductVersion string `json:"product_version"`
		Product        struct {
			ProductVersion string `json:"product_version"`
		}
		NewPackages []map[string]any `json:"new_packages"`
		UpgradePkgs []map[string]any `json:"upgrade_packages"`
	}
	if note(c.readPost(ctx, "/api/core/firmware/status", "", &fw)) {
		d.Firmware = fw.ProductVersion
		if d.Firmware == "" {
			d.Firmware = fw.Product.ProductVersion
		}
		res.Version = d.Firmware
		if fw.Status == "update" || fw.Status == "upgrade" || len(fw.NewPackages)+len(fw.UpgradePkgs) > 0 {
			d.FwWait, d.Health, d.Detail = true, "warn", "firmware update waiting"
		}
		if fw.NeedsReboot {
			d.Health, d.Detail = "warn", "restart needed"
		}
	}

	var gw struct {
		Items []struct {
			Name, Address, Status string
			StatusTranslated      string `json:"status_translated"`
			Delay                 string
		}
	}
	if note(c.get(ctx, "/api/routes/gateway/status", &gw)) {
		for _, g := range gw.Items {
			up := g.Status == "none" || g.Status == "delay" || g.Status == "loss" // dpinger words; "down" and "force_down" are down
			w := WAN{Name: g.Name, Up: up, IP: g.Address, Detail: g.StatusTranslated}
			fmt.Sscanf(g.Delay, "%d", &w.LatencyMs)
			res.WAN = append(res.WAN, w)
		}
	}
	if len(res.WAN) == 0 {
		res.WANNote = "No gateway status from this firewall (the key may not be allowed to read it)"
	}

	var sv struct {
		Rows []struct {
			Name, Description string
			Running           flex
		}
	}
	if note(c.readPost(ctx, "/api/core/service/search", `{"current":1,"rowCount":-1,"searchPhrase":""}`, &sv)) {
		var stopped []string
		for _, r := range sv.Rows {
			if !bool(r.Running) {
				stopped = append(stopped, r.Name)
			}
		}
		if len(stopped) > 0 && d.Health == "ok" {
			d.Health, d.Detail = "warn", short(strings.Join(stopped, ", "), 80)+" not running"
		}
	}

	var ar struct{ Total int }
	if c.readPost(ctx, "/api/diagnostics/interface/search_arp", `{"current":1,"rowCount":1,"searchPhrase":""}`, &ar) == nil && ar.Total > 0 {
		res.Clients = ar.Total
	}

	if ok == 0 { // nothing answered: say why in words
		return res, plain(first, "The OPNsense firewall")
	}
	res.Devices = []Device{d}
	return res, nil
}

func short(s string, n int) string {
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}
