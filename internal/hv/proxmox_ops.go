package hv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Proxmox VM actions. Every call is built here from a vmid and node found by name in the cluster list;
// nothing the user types goes into a path except a snapshot name, which must match pveSnapName and
// (for delete and revert) be in the VM's own snapshot list. There is no pass-through for other calls.
var (
	pveSnapName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,39}$`) // Proxmox's own rule
	pveDiskKey  = regexp.MustCompile(`^(scsi|virtio|sata|ide)\d+$|^rootfs$|^mp\d+$`)
	pveUPID     = regexp.MustCompile(`^UPID:[\w.:@!-]+$`)
)

type pveVM struct {
	Node, Kind, Name string
	ID               int
}

func (v pveVM) path(rest string) string {
	return fmt.Sprintf("/nodes/%s/%s/%d/%s", v.Node, v.Kind, v.ID, rest)
}

// find returns the one VM or container with this name. Two with the same name is refused: Tether keys by name.
func (p *proxmox) find(ctx context.Context, name string) (pveVM, error) {
	b, err := p.call(ctx, "GET", "/cluster/resources?type=vm", nil)
	if err != nil {
		return pveVM{}, err
	}
	var in []struct {
		Type, Name, Node string
		VMID             int
		Template         int
	}
	if err := pveData(b, &in); err != nil {
		return pveVM{}, err
	}
	var out []pveVM
	for _, d := range in {
		if (d.Type == "qemu" || d.Type == "lxc") && d.Template == 0 && d.Name == name && d.VMID > 0 {
			out = append(out, pveVM{d.Node, d.Type, d.Name, d.VMID})
		}
	}
	switch len(out) {
	case 0:
		return pveVM{}, fmt.Errorf("no VM named %q on this Proxmox", name)
	case 1:
		return out[0], nil
	}
	return pveVM{}, fmt.Errorf("%d VMs on this Proxmox are called %q; rename one first so Tether can tell them apart", len(out), name)
}

// pveData unwraps {"data": ...} into into (nil = just check the answer is JSON).
func pveData(b []byte, into any) error {
	var w struct{ Data json.RawMessage }
	if err := json.Unmarshal(b, &w); err != nil {
		return fmt.Errorf("not a Proxmox answer: %v", err)
	}
	if into == nil || len(w.Data) == 0 || string(w.Data) == "null" {
		return nil
	}
	return json.Unmarshal(w.Data, into)
}

// wait follows a Proxmox task (UPID) to its end. An answer without a task id is already done.
func (p *proxmox) wait(ctx context.Context, v pveVM, b []byte) error {
	var upid string
	if pveData(b, &upid) != nil || upid == "" {
		return nil
	}
	if !pveUPID.MatchString(upid) {
		return errors.New("Proxmox returned an unexpected task id")
	}
	for {
		var st struct{ Status, Exitstatus string }
		tb, err := p.call(ctx, "GET", "/nodes/"+v.Node+"/tasks/"+upid+"/status", nil)
		if err == nil {
			err = pveData(tb, &st)
		}
		if err != nil {
			return err
		}
		if st.Status == "stopped" {
			if st.Exitstatus != "OK" {
				return fmt.Errorf("Proxmox task failed: %s", st.Exitstatus)
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return errors.New("the Proxmox task did not finish in time (it may still be running)")
		case <-time.After(time.Second):
		}
	}
}

func (p *proxmox) do(ctx context.Context, v pveVM, method, rest string, form url.Values) error {
	b, err := p.call(ctx, method, v.path(rest), form)
	if err != nil {
		return err
	}
	return p.wait(ctx, v, b)
}

// pveGB reads "32G", "512M", "1T" from a disk line such as "local-lvm:vm-100-disk-0,size=32G".
func pveGB(line string) int64 {
	for _, f := range strings.Split(line, ",") {
		if s, ok := strings.CutPrefix(f, "size="); ok && len(s) > 1 {
			n, _ := strconv.ParseFloat(s[:len(s)-1], 64)
			switch s[len(s)-1] {
			case 'T':
				return int64(n * 1024)
			case 'G':
				return int64(n)
			case 'M':
				return int64(n) / 1024
			}
		}
	}
	return 0
}

func (p *proxmox) Info(ctx context.Context, name string) (VMInfo, error) {
	v, err := p.find(ctx, name)
	if err != nil {
		return VMInfo{}, err
	}
	return p.info(ctx, v)
}

func (p *proxmox) info(ctx context.Context, v pveVM) (VMInfo, error) {
	var cfg map[string]any
	var st struct{ Status string }
	var snaps []struct {
		Name, Description string
		Snaptime          int64
	}
	for _, g := range []struct {
		rest string
		into any
	}{{"config", &cfg}, {"status/current", &st}, {"snapshot", &snaps}} {
		b, err := p.call(ctx, "GET", v.path(g.rest), nil)
		if err == nil {
			err = pveData(b, g.into)
		}
		if err != nil {
			return VMInfo{}, err
		}
	}
	num := func(k string, def int64) int64 {
		if n, err := strconv.ParseInt(fmt.Sprint(cfg[k]), 10, 64); err == nil {
			return n
		}
		return def
	}
	i := VMInfo{Power: map[string]string{"running": "on", "stopped": "off", "paused": "suspended"}[st.Status], MemMB: num("memory", 0), CPUs: int32(num("cores", 1) * num("sockets", 1)),
		Disks: []DiskInfo{}, Snapshots: []string{}, Snaps: []SnapInfo{}, Nets: []NetInfo{}, Networks: []string{},
		Caps: []string{"restart", "power", "poweroff", "snap", "memory", "cpu", "disk-grow", "link"}, Link: p.base() + fmt.Sprintf("/#v1:0:=%s/%d:4", v.Kind, v.ID)}
	if v.Kind == "qemu" {
		i.Caps = append(i.Caps, "reset")
	}
	var keys []string
	for k, val := range cfg {
		if pveDiskKey.MatchString(k) && !strings.Contains(fmt.Sprint(val), "media=cdrom") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		i.Disks = append(i.Disks, DiskInfo{Label: k, GB: pveGB(fmt.Sprint(cfg[k]))})
	}
	for _, s := range snaps {
		if s.Name != "current" {
			i.Snapshots = append(i.Snapshots, s.Name)
			i.Snaps = append(i.Snaps, SnapInfo{Name: s.Name, Desc: s.Description, Created: s.Snaptime})
		}
	}
	return i, nil
}

func (p *proxmox) Do(ctx context.Context, name string, a Action) (string, error) {
	v, err := p.find(ctx, name)
	if err != nil {
		return "", err
	}
	i, err := p.info(ctx, v)
	if err != nil {
		return "", err
	}
	out, err := p.act(ctx, v, i, a)
	if err != nil {
		return "", errText(err, p.c.Secret)
	}
	return out, nil
}

func (p *proxmox) act(ctx context.Context, v pveVM, i VMInfo, a Action) (string, error) {
	post := func(rest string, f url.Values) error { return p.do(ctx, v, "POST", rest, f) }
	switch a.Kind {
	case "poweron":
		if i.Power == "on" {
			return "", errors.New("it is already on")
		}
		return "powered on", post("status/start", nil)
	case "shutdown":
		if i.Power != "on" {
			return "", errors.New("it is not on")
		}
		return "guest shut down", post("status/shutdown", url.Values{"timeout": {"120"}})
	case "restart":
		if i.Power != "on" {
			return "", errors.New("it is not on")
		}
		err := post("status/reboot", url.Values{"timeout": {"60"}})
		if err == nil {
			return "guest restart requested", nil
		}
		if v.Kind != "qemu" {
			return "", err
		}
		return "hard reset (the guest did not answer a restart)", post("status/reset", nil)
	case "poweroff":
		if i.Power == "off" {
			return "", errors.New("it is already off")
		}
		return "powered off now (not a clean shut down)", post("status/stop", nil)
	case "reset":
		if v.Kind != "qemu" || i.Power != "on" {
			return "", errors.New("a hard reset needs a running virtual machine (containers have no hard reset)")
		}
		return "hard reset", post("status/reset", nil)
	case "snap-create":
		if !pveSnapName.MatchString(a.Name) {
			return "", errors.New("Proxmox snapshot names start with a letter and use only letters, digits, - and _ (up to 40 characters)")
		}
		if slices.Contains(i.Snapshots, a.Name) {
			return "", errors.New("a snapshot with that name already exists")
		}
		return "snapshot " + a.Name + " created", post("snapshot", url.Values{"snapname": {a.Name}, "description": {"made by Tether"}})
	case "snap-revert", "snap-delete":
		if !slices.Contains(i.Snapshots, a.Name) || !pveSnapName.MatchString(a.Name) {
			return "", errors.New("no snapshot with that name")
		}
		if a.Kind == "snap-delete" {
			return "snapshot " + a.Name + " deleted", p.do(ctx, v, "DELETE", "snapshot/"+a.Name, nil)
		}
		return "rolled back to snapshot " + a.Name + " (everything since it was taken is gone)", post("snapshot/"+a.Name+"/rollback", nil)
	case "memory":
		if a.MB < 512 || a.MB%4 != 0 {
			return "", errors.New("memory must be at least 512 MB and a multiple of 4")
		}
		return p.cycle(ctx, v, i, url.Values{"memory": {strconv.FormatInt(a.MB, 10)}}, fmt.Sprintf("memory set to %d MB", a.MB))
	case "cpu":
		if a.CPUs < 1 || a.CPUs > 128 {
			return "", errors.New("CPU count must be 1 to 128")
		}
		if v.Kind == "qemu" { // cores is the CPU count only when there is one socket
			var cfg struct{ Sockets int }
			if b, err := p.call(ctx, "GET", v.path("config"), nil); err == nil && pveData(b, &cfg) == nil && cfg.Sockets > 1 {
				return "", fmt.Errorf("this VM has %d CPU sockets; change its CPUs in Proxmox", cfg.Sockets)
			}
		}
		return p.cycle(ctx, v, i, url.Values{"cores": {strconv.Itoa(int(a.CPUs))}}, fmt.Sprintf("CPU count set to %d", a.CPUs))
	case "disk-grow":
		if a.Disk < 0 || a.Disk >= len(i.Disks) {
			return "", errors.New("no such disk")
		}
		d := i.Disks[a.Disk]
		if a.GB <= d.GB {
			return "", fmt.Errorf("new size must be larger than %d GB (disks are never shrunk)", d.GB)
		}
		if err := p.do(ctx, v, "PUT", "resize", url.Values{"disk": {d.Label}, "size": {strconv.FormatInt(a.GB, 10) + "G"}}); err != nil {
			return "", err
		}
		return fmt.Sprintf("disk grown to %d GB; extend the partition inside the guest OS", a.GB), nil
	}
	return "", errors.New("that action is not available on Proxmox")
}

// cycle sets config fields. A running VM (not a container) takes memory and CPU changes only after a restart,
// so it is shut down (guest) first and started after, as on ESXi; a container takes them live.
func (p *proxmox) cycle(ctx context.Context, v pveVM, i VMInfo, f url.Values, done string) (string, error) {
	cycle := i.Power == "on" && v.Kind == "qemu"
	if cycle {
		if err := p.do(ctx, v, "POST", "status/shutdown", url.Values{"timeout": {"120"}}); err != nil {
			return "", fmt.Errorf("guest shut down failed, nothing changed: %w", err)
		}
	}
	if err := p.do(ctx, v, "PUT", "config", f); err != nil {
		return "", err
	}
	if cycle {
		if err := p.do(ctx, v, "POST", "status/start", nil); err != nil {
			return "", fmt.Errorf("changed but power on failed: %w", err)
		}
	}
	return done, nil
}
