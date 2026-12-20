package hv

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
)

var pveVMName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,61}[A-Za-z0-9])?$`) // Proxmox wants a DNS-style name

// Templates lists the template VMs (qemu only; containers are cloned in Proxmox).
func (p *proxmox) Templates(ctx context.Context) ([]string, error) {
	b, err := p.call(ctx, "GET", "/cluster/resources?type=vm", nil)
	if err != nil {
		return nil, err
	}
	var in []struct {
		Type, Name string
		Template   int
	}
	if err := pveData(b, &in); err != nil {
		return nil, err
	}
	out := []string{}
	for _, d := range in {
		if d.Type == "qemu" && d.Template == 1 {
			out = append(out, d.Name)
		}
	}
	sort.Strings(out)
	return out, nil
}

// Clone makes a full copy of a template (Live: any qemu VM) under a new id. Hostname and IP are not set:
// that needs cloud-init in the template, so those fields are refused rather than silently ignored.
func (p *proxmox) Clone(ctx context.Context, s CloneSpec) (string, error) {
	if !pveVMName.MatchString(s.Name) {
		return "", errors.New("a Proxmox VM name uses letters, digits, - and . only (up to 63 characters)")
	}
	if s.Hostname != "" || s.IP != "" {
		return "", errors.New("Proxmox cannot set a hostname or IP on first boot from here (leave those empty; use cloud-init in the template)")
	}
	b, err := p.call(ctx, "GET", "/cluster/resources?type=vm", nil)
	if err != nil {
		return "", err
	}
	var in []struct {
		Type, Name, Node string
		VMID, Template   int
	}
	if err := pveData(b, &in); err != nil {
		return "", err
	}
	var src pveVM
	for _, d := range in {
		if d.Type == "qemu" && d.Name == s.Template && (s.Live || d.Template == 1) {
			src = pveVM{d.Node, "qemu", d.Name, d.VMID}
		}
		if d.Name == s.Name {
			return "", errors.New("a VM with that name already exists")
		}
	}
	if src.ID == 0 {
		return "", fmt.Errorf("no template named %q", s.Template)
	}
	nb, err := p.call(ctx, "GET", "/cluster/nextid", nil)
	if err != nil {
		return "", err
	}
	var next string
	if err := pveData(nb, &next); err != nil {
		var n int
		if pveData(nb, &n) != nil {
			return "", err
		}
		next = strconv.Itoa(n)
	}
	form := url.Values{"newid": {next}, "name": {s.Name}, "full": {"1"}}
	if s.Datastore != "" {
		if !regexp.MustCompile(`^[\w.-]+$`).MatchString(s.Datastore) {
			return "", errors.New("bad storage name")
		}
		form.Set("storage", s.Datastore)
	}
	if err := p.do(ctx, src, "POST", "clone", form); err != nil {
		return "", err
	}
	id, _ := strconv.Atoi(next)
	nv := pveVM{src.Node, "qemu", s.Name, id}
	cfg := url.Values{}
	if s.MB > 0 {
		cfg.Set("memory", strconv.FormatInt(s.MB, 10))
	}
	if s.CPUs > 0 {
		cfg.Set("cores", strconv.Itoa(int(s.CPUs)))
	}
	if len(cfg) > 0 {
		if err := p.do(ctx, nv, "PUT", "config", cfg); err != nil {
			return "", fmt.Errorf("cloned as VM %d, but setting memory/CPUs failed: %w", id, err)
		}
	}
	if s.PowerOn {
		if err := p.do(ctx, nv, "POST", "status/start", nil); err != nil {
			return "", fmt.Errorf("cloned as VM %d, but it did not start: %w", id, err)
		}
	}
	return fmt.Sprintf("created %s (VM %d) as a full copy of %s", s.Name, id, s.Template), nil
}

// View: read-only pictures. "status" = per node uptime, version, load, swap plus cluster quorum; "network" = per node interfaces;
// "tasks" = the last tasks per node (who did what, with what result).
func (p *proxmox) View(ctx context.Context, kind, arg string) (any, error) {
	b, err := p.call(ctx, "GET", "/nodes", nil)
	if err != nil {
		return nil, err
	}
	var nodes []struct{ Node string }
	if err := pveData(b, &nodes); err != nil {
		return nil, err
	}
	type row = map[string]any
	out := []row{}
	for _, n := range nodes {
		if !regexp.MustCompile(`^[\w-]+$`).MatchString(n.Node) {
			continue
		}
		x := row{"node": n.Node}
		switch kind {
		case "pve-status":
			var st map[string]any
			if sb, err := p.call(ctx, "GET", "/nodes/"+n.Node+"/status", nil); err == nil && pveData(sb, &st) == nil {
				x["status"] = st
			}
		case "pve-network":
			var l []map[string]any
			if nb, err := p.call(ctx, "GET", "/nodes/"+n.Node+"/network", nil); err == nil && pveData(nb, &l) == nil {
				x["interfaces"] = l
			}
		case "pve-tasks":
			var l []map[string]any
			if tb, err := p.call(ctx, "GET", "/nodes/"+n.Node+"/tasks?limit=30", nil); err == nil && pveData(tb, &l) == nil {
				x["tasks"] = l
			}
		default:
			return nil, errors.New("unknown view")
		}
		out = append(out, x)
	}
	res := map[string]any{"nodes": out}
	if kind == "pve-status" { // quorum: a one-node host has no cluster entry
		var cs []map[string]any
		if cb, err := p.call(ctx, "GET", "/cluster/status", nil); err == nil && pveData(cb, &cs) == nil {
			res["cluster"] = cs
		}
	}
	return res, nil
}
