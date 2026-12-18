package network

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// unifi reads the official Network integration API (API key in X-API-KEY; Network 9.0 or newer) and, with
// the same key, two legacy read-only GETs for WAN health and PoE. Field names were checked against a real
// controller (Network 11.1, Dream Router) on 2026-12-17.
type unifi struct{ c Config }

type uDevice struct {
	ID, MacAddress, IPAddress, Name, Model, State, FirmwareVersion string
	FirmwareUpdatable                                              bool
	Features                                                       []string
}

func (u *unifi) Fetch(ctx context.Context) (Result, error) {
	key := u.c.Secret
	c := newClient(u.c.Host, u.c.Insecure, func(r *http.Request) { r.Header.Set("X-API-KEY", key) }, key)
	res := Result{Clients: -1}

	var info struct{ ApplicationVersion string }
	if err := c.get(ctx, "/proxy/network/integration/v1/info", &info); err != nil {
		return res, plain(err, "The UniFi controller")
	}
	res.Version = info.ApplicationVersion
	if major, _ := strconv.Atoi(strings.SplitN(info.ApplicationVersion, ".", 2)[0]); major < 9 {
		return res, fmt.Errorf("This UniFi Network is version %s; Tether needs 9.0 or newer (API keys arrived in 9.0)", info.ApplicationVersion)
	}

	var sites struct {
		Data []struct{ ID, InternalReference, Name string }
	}
	if err := c.get(ctx, "/proxy/network/integration/v1/sites", &sites); err != nil {
		return res, plain(err, "The UniFi controller")
	}
	site, ref := "", ""
	for _, s := range sites.Data {
		if u.c.Site == "" || strings.EqualFold(u.c.Site, s.Name) || u.c.Site == s.InternalReference || u.c.Site == s.ID {
			site, ref = s.ID, s.InternalReference
			break
		}
	}
	if site == "" {
		return res, fmt.Errorf("No UniFi site called %q (leave the site empty for the first one)", u.c.Site)
	}
	base := "/proxy/network/integration/v1/sites/" + site

	var devs []uDevice
	for off := 0; off < 2000; {
		var page struct {
			Data       []uDevice
			TotalCount int
		}
		if err := c.get(ctx, fmt.Sprintf("%s/devices?limit=200&offset=%d", base, off), &page); err != nil {
			return res, plain(err, "The UniFi controller")
		}
		devs = append(devs, page.Data...)
		off += len(page.Data)
		if len(page.Data) == 0 || off >= page.TotalCount {
			break
		}
	}

	var cl struct{ TotalCount int }
	if c.get(ctx, base+"/clients?limit=1", &cl) == nil {
		res.Clients = cl.TotalCount
	}

	// Legacy read-only GETs with the same key. If the controller refuses, WAN and PoE are just "not available".
	legacy := "/proxy/network/api/s/" + url.PathEscape(ref)
	type lPort struct {
		PoEPower string `json:"poe_power"`
		PoEOn    bool   `json:"poe_enable"`
	}
	var sd struct {
		Data []struct {
			Mac, Type     string
			TotalMaxPower float64 `json:"total_max_power"`
			PortTable     []lPort `json:"port_table"`
		}
	}
	lmac := map[string]int{}
	c.get(ctx, legacy+"/stat/device", &sd)
	for i, d := range sd.Data {
		lmac[strings.ToLower(d.Mac)] = i
	}
	var health struct {
		Data []struct {
			Subsystem, Status string
			WANIP             string `json:"wan_ip"`
			IspName           string `json:"isp_name"`
			UptimeStats       map[string]struct {
				LatencyAverage float64 `json:"latency_average"`
			} `json:"uptime_stats"`
		}
	}
	if c.get(ctx, legacy+"/stat/health", &health) == nil {
		for _, h := range health.Data {
			if h.Subsystem != "wan" {
				continue
			}
			w := WAN{Name: "WAN", Up: h.Status == "ok", IP: h.WANIP, Detail: h.IspName}
			if h.Status != "ok" {
				w.Detail = "status " + h.Status
			}
			w.LatencyMs = int(h.UptimeStats["WAN"].LatencyAverage)
			res.WAN = append(res.WAN, w)
		}
	}
	if len(res.WAN) == 0 {
		res.WANNote = "WAN status is not available on this controller with this key"
	}

	n := 0
	for _, d := range devs {
		o := Device{ID: strings.ToLower(d.MacAddress), Name: d.Name, Model: d.Model, IP: d.IPAddress, Firmware: d.FirmwareVersion, FwWait: d.FirmwareUpdatable, Health: "ok"}
		kind := ""
		if i, ok := lmac[o.ID]; ok {
			l := sd.Data[i]
			kind = map[string]string{"udm": "gateway", "ugw": "gateway", "uxg": "gateway", "usw": "switch", "uap": "ap"}[l.Type]
			o.PoEMax = l.TotalMaxPower
			for _, p := range l.PortTable {
				if w, err := strconv.ParseFloat(p.PoEPower, 64); err == nil && p.PoEOn {
					o.PoEUsed += w
				}
			}
		}
		if kind == "" {
			kind = "switch"
			for _, f := range d.Features {
				if f == "accessPoint" {
					kind = "ap"
				}
			}
			if m := strings.ToUpper(d.Model); strings.HasPrefix(m, "UDR") || strings.HasPrefix(m, "UDM") || strings.HasPrefix(m, "UCG") || strings.HasPrefix(m, "UXG") || strings.HasPrefix(m, "USG") || strings.HasPrefix(m, "UDW") {
				kind = "gateway"
			}
		}
		o.Kind = kind
		switch d.State {
		case "ONLINE":
			o.State = "online"
		case "UPDATING", "ADOPTING", "GETTING_READY":
			o.State, o.Health, o.Detail = "updating", "warn", "updating or restarting"
		case "PENDING_ADOPTION":
			o.State, o.Health, o.Detail = "pending", "warn", "waiting to be adopted"
		default:
			o.State, o.Health, o.Detail = "offline", "bad", "offline"
		}
		if o.State == "online" {
			if n++; n <= 40 { // one small call per online device, capped
				var st struct{ UptimeSec int64 }
				if c.get(ctx, base+"/devices/"+d.ID+"/statistics/latest", &st) == nil {
					o.Uptime = st.UptimeSec
				}
			}
			if o.FwWait {
				o.Health, o.Detail = "warn", "firmware update waiting"
			}
			if o.PoEMax > 0 && o.PoEUsed >= o.PoEMax*0.9 {
				o.Health, o.Detail = "warn", fmt.Sprintf("PoE nearly full: %.0f of %.0f W", o.PoEUsed, o.PoEMax)
			}
		}
		res.Devices = append(res.Devices, o)
	}
	return res, nil
}
