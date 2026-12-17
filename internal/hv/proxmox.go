package hv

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

// proxmox uses an API token (user@realm!tokenid) with the built-in PVEAuditor role: read-only.
type proxmox struct{ c Config }

func (p *proxmox) List(ctx context.Context) (Result, error) {
	base := p.c.Host
	if !strings.Contains(base, "://") {
		base = "https://" + base
	}
	if !strings.Contains(base[strings.Index(base, "://")+3:], ":") {
		base = strings.TrimRight(base, "/") + ":8006"
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(base, "/")+"/api2/json/cluster/resources", nil)
	req.Header.Set("Authorization", "PVEAPIToken="+p.c.User+"="+p.c.Secret)
	cl := &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: p.c.Insecure}}}
	resp, err := cl.Do(req)
	if err != nil {
		return Result{}, errText(err, p.c.Secret)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return Result{}, fmt.Errorf("Proxmox refused the API token (%d): check the token id, the secret and that it has the PVEAuditor role", resp.StatusCode)
	}
	if resp.StatusCode != 200 {
		return Result{}, fmt.Errorf("Proxmox answered %d", resp.StatusCode)
	}
	return parseProxmox(body)
}

func parseProxmox(body []byte) (Result, error) {
	var in struct {
		Data []struct {
			Type, Name, Node, Status string
			Cpu                      float64
			Maxcpu                   int
			Mem, Maxmem              float64
			Template                 int
		}
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return Result{}, fmt.Errorf("not a Proxmox answer: %v", err)
	}
	var r Result
	for _, d := range in.Data {
		switch d.Type {
		case "node":
			h := HostInfo{Name: d.Node, CPUPct: d.Cpu * 100, MemUsed: int64(d.Mem) >> 20, MemTotal: int64(d.Maxmem) >> 20}
			if d.Status != "online" {
				h.Health, h.Detail = "bad", "node "+d.Status
			} else {
				h.Health, h.Detail = health(h.CPUPct, h.MemUsed, h.MemTotal)
			}
			r.Hosts = append(r.Hosts, h)
		case "qemu", "lxc":
			if d.Template == 1 {
				continue
			}
			power := map[string]string{"running": "on", "stopped": "off", "paused": "suspended"}[d.Status]
			if power == "" {
				power = "unknown"
			}
			r.VMs = append(r.VMs, VM{Name: d.Name, Host: d.Node, Power: power, CPUPct: d.Cpu * 100, CPUs: d.Maxcpu, MemUsed: int64(d.Mem) >> 20, MemTotal: int64(d.Maxmem) >> 20})
		}
	}
	// Proxmox answers 200 with an empty list when the token has no rights (privilege separation on), not 403.
	if len(r.Hosts) == 0 {
		return r, fmt.Errorf("Proxmox gave the token an empty list: give the API token itself the PVEAuditor role on path / (Datacenter > Permissions > Add > API Token Permission), or untick Privilege Separation on the token")
	}
	return r, nil
}
