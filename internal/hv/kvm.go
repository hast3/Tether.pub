package hv

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// KVM / libvirt (group 8). Tether signs in over SSH (password or a private key) and runs fixed virsh commands.
// The host's SSH key is pinned on first use through Config.Pin (the server stores it); a changed key is refused.
// A VM or snapshot name is only ever used after it matches kvmName AND exists in virsh's own list, so it is never shell text.
type kvm struct {
	cfg Config
	run func(ctx context.Context, c Config, cmd string) (string, error) // replaced in tests
}

var kvmName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

const kvmV = "virsh -c qemu:///system "

// One round trip: host name, host CPU/memory, then one line per VM: name, state, cpus, max memory (KiB).
const kvmListCmd = `hostname; ` + kvmV + `nodeinfo; echo ---; ` + kvmV + `list --all --name | while IFS= read -r n; do [ -n "$n" ] || continue; printf '%s\t%s\t' "$n" "$(` + kvmV + `domstate "$n" | head -n1)"; ` + kvmV + `dominfo "$n" | awk '/^CPU\(s\)/{c=$2} /^Max memory/{m=$3} END{print c "\t" m}'; done`

func kvmAddr(host string) string {
	h := host
	if u, err := url.Parse(host); err == nil && u.Host != "" {
		h = u.Host
	}
	if _, _, err := net.SplitHostPort(h); err == nil {
		return h
	}
	return net.JoinHostPort(strings.Trim(h, "[]"), "22")
}

func kvmSSH(ctx context.Context, c Config, cmd string) (string, error) {
	if c.Pin == nil {
		return "", errors.New("no place to keep the host's SSH key")
	}
	var auth ssh.AuthMethod = ssh.Password(c.Secret)
	if strings.Contains(c.Secret, "PRIVATE KEY") {
		k, err := ssh.ParsePrivateKey([]byte(c.Secret))
		if err != nil {
			return "", fmt.Errorf("the saved SSH key could not be read: %v", err)
		}
		auth = ssh.PublicKeys(k)
	}
	cfg := &ssh.ClientConfig{User: c.User, Auth: []ssh.AuthMethod{auth}, Timeout: 15 * time.Second,
		HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error { return c.Pin(ssh.FingerprintSHA256(k)) }}
	cl, err := ssh.Dial("tcp", kvmAddr(c.Host), cfg)
	if err != nil {
		return "", err
	}
	defer cl.Close()
	sess, err := cl.NewSession()
	if err != nil {
		return "", err
	}
	defer sess.Close()
	var out, errb bytes.Buffer
	sess.Stdout, sess.Stderr = &out, &errb
	done := make(chan error, 1)
	go func() { done <- sess.Run(cmd) }()
	select {
	case err = <-done:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	if err != nil {
		return "", fmt.Errorf("%v: %s", err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

func kvmPower(s string) string {
	switch strings.TrimSpace(s) {
	case "running", "idle", "in shutdown":
		return "on"
	case "shut off", "crashed":
		return "off"
	case "paused", "pmsuspended":
		return "suspended"
	}
	return "unknown"
}

func (k *kvm) List(ctx context.Context) (Result, error) {
	out, err := k.run(ctx, k.cfg, kvmListCmd)
	if err != nil {
		return Result{}, errText(err, k.cfg.Secret)
	}
	head, vms, ok := strings.Cut(out, "---\n")
	if !ok {
		return Result{}, errors.New("unexpected answer from the host (is libvirt installed and is this login allowed to use virsh?)")
	}
	lines := strings.Split(strings.TrimSpace(head), "\n")
	h := HostInfo{Name: strings.TrimSpace(lines[0]), Health: "ok", CPUPct: -1}
	for _, l := range lines[1:] {
		if a, b, ok := strings.Cut(l, ":"); ok && strings.HasPrefix(a, "Memory size") {
			kib, _ := strconv.ParseInt(strings.Fields(b)[0], 10, 64)
			h.MemTotal = kib / 1024
		}
	}
	r := Result{Hosts: []HostInfo{h}, VMs: []VM{}}
	for _, l := range strings.Split(strings.TrimSpace(vms), "\n") {
		f := strings.Split(l, "\t")
		if len(f) < 4 || f[0] == "" {
			continue
		}
		cpus, _ := strconv.Atoi(strings.TrimSpace(f[2]))
		kib, _ := strconv.ParseInt(strings.TrimSpace(f[3]), 10, 64)
		r.VMs = append(r.VMs, VM{Name: f[0], Host: h.Name, Power: kvmPower(f[1]), CPUPct: -1, CPUs: cpus, MemTotal: kib / 1024})
	}
	return r, nil
}

// vmName returns name only if it is a safe name that virsh itself lists.
func (k *kvm) vmName(ctx context.Context, name string) error {
	if !kvmName.MatchString(name) {
		return errors.New("that VM name is not usable (letters, digits, . _ - only)")
	}
	out, err := k.run(ctx, k.cfg, kvmV+"list --all --name")
	if err != nil {
		return errText(err, k.cfg.Secret)
	}
	if !slices.Contains(strings.Fields(out), name) {
		return errors.New("no such VM on this host")
	}
	return nil
}

func (k *kvm) Info(ctx context.Context, name string) (VMInfo, error) {
	if err := k.vmName(ctx, name); err != nil {
		return VMInfo{}, err
	}
	out, err := k.run(ctx, k.cfg, kvmV+"domstate '"+name+"' | head -n1; "+kvmV+"dominfo '"+name+"' | awk '/^CPU\\(s\\)/{c=$2} /^Max memory/{m=$3} END{print c, m}'; echo ---; "+kvmV+"snapshot-list '"+name+"' --name")
	if err != nil {
		return VMInfo{}, errText(err, k.cfg.Secret)
	}
	head, snaps, _ := strings.Cut(out, "---\n")
	hl := strings.Split(strings.TrimSpace(head), "\n")
	i := VMInfo{Power: kvmPower(hl[0]), Disks: []DiskInfo{}, Snapshots: []string{}, Snaps: []SnapInfo{}, Nets: []NetInfo{}, Networks: []string{},
		Caps: []string{"restart", "power", "poweroff", "reset", "snap", "suspend"}}
	if len(hl) > 1 {
		f := strings.Fields(hl[1])
		if len(f) == 2 {
			c, _ := strconv.Atoi(f[0])
			kib, _ := strconv.ParseInt(f[1], 10, 64)
			i.CPUs, i.MemMB = int32(c), kib/1024
		}
	}
	for _, s := range strings.Fields(snaps) {
		i.Snapshots = append(i.Snapshots, s)
		i.Snaps = append(i.Snaps, SnapInfo{Name: s})
	}
	return i, nil
}

func (k *kvm) Do(ctx context.Context, name string, a Action) (string, error) {
	i, err := k.Info(ctx, name)
	if err != nil {
		return "", err
	}
	var cmd, done string
	need := func(power, msg string) error {
		if i.Power != power {
			return errors.New(msg)
		}
		return nil
	}
	v := kvmV
	switch a.Kind {
	case "poweron":
		if i.Power == "on" {
			return "", errors.New("it is already on")
		}
		cmd, done = v+"start '"+name+"'", "started"
	case "shutdown":
		if err := need("on", "it is not on"); err != nil {
			return "", err
		}
		cmd, done = v+"shutdown '"+name+"'", "guest shut down requested (the guest must react to ACPI)"
	case "restart":
		if err := need("on", "it is not on"); err != nil {
			return "", err
		}
		cmd, done = v+"reboot '"+name+"'", "restart requested"
	case "poweroff":
		if i.Power == "off" {
			return "", errors.New("it is already off")
		}
		cmd, done = v+"destroy '"+name+"'", "powered off now (not a clean shut down)"
	case "reset":
		if err := need("on", "it is not on"); err != nil {
			return "", err
		}
		cmd, done = v+"reset '"+name+"'", "hard reset"
	case "suspend":
		if err := need("on", "it is not on"); err != nil {
			return "", err
		}
		cmd, done = v+"suspend '"+name+"'", "paused in memory (use Power on to resume it)"
	case "snap-create":
		if !kvmName.MatchString(a.Name) {
			return "", errors.New("snapshot name: letters, digits, . _ - only")
		}
		if slices.Contains(i.Snapshots, a.Name) {
			return "", errors.New("a snapshot with that name exists")
		}
		cmd, done = v+"snapshot-create-as '"+name+"' '"+a.Name+"'", "snapshot "+a.Name+" created"
	case "snap-revert", "snap-delete":
		if !slices.Contains(i.Snapshots, a.Name) {
			return "", errors.New("no snapshot with that name")
		}
		if a.Kind == "snap-delete" {
			cmd, done = v+"snapshot-delete '"+name+"' '"+a.Name+"'", "snapshot "+a.Name+" deleted"
		} else {
			cmd, done = v+"snapshot-revert '"+name+"' '"+a.Name+"'", "reverted to "+a.Name+" (everything since is gone)"
		}
	default:
		return "", errors.New("this action is not available on KVM")
	}
	if i.Power == "suspended" && a.Kind == "poweron" {
		cmd, done = v+"resume '"+name+"'", "resumed"
	}
	if _, err := k.run(ctx, k.cfg, cmd); err != nil {
		return "", errText(err, k.cfg.Secret)
	}
	return done, nil
}
