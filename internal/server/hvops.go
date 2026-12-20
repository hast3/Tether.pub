package server

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/hast3/tether/internal/hv"
)

// VM actions (power, snapshots, memory, disk) go through a second, optional login, "tether-ops",
// saved as credential "ops" under the connection. Without it Tether stays read-only. ESXi and Proxmox.

// realmVM: VMs (e.g. game servers) only restarted, stopped or resized while their agent reports no players.
// TETHER_PLAYER_GATE (a pattern); empty = no VM is gated.
var realmVM = envPattern("TETHER_PLAYER_GATE", "")

// opsProvider returns the write-capable provider for a connection, or writes the error.
func (s *Server) opsProvider(w http.ResponseWriter, r *http.Request) (hvConn, hv.Ops, bool) {
	c, ok := s.hvLoad(r.PathValue("id"))
	if !ok {
		http.Error(w, "not found", 404)
		return c, nil, false
	}
	if !hvOps(c.Type) {
		http.Error(w, "VM actions are available for ESXi, Proxmox, Hyper-V and KVM only", 400)
		return c, nil, false
	}
	u, sec, ok := s.credential("hv:"+c.ID, "ops")
	if !ok {
		http.Error(w, "No tether-ops login is saved for this connection, so Tether is read-only here. See docs/hypervisors.md.", 400)
		return c, nil, false
	}
	newProvider := s.hvNew
	if newProvider == nil {
		newProvider = hv.New
	}
	p, err := newProvider(s.hvConfig(c, u, sec))
	o, isOps := p.(hv.Ops)
	if err != nil || !isOps {
		http.Error(w, "this connection cannot do VM actions", 400)
		return c, nil, false
	}
	return c, o, true
}

// handleOpsLogin saves (or with clear:true removes) the tether-ops login. Never returned or logged.
func (s *Server) handleOpsLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username, Secret string
		Clear, Reuse     bool // Reuse: the connection's own login is also the VM actions login
	}
	c, ok := s.hvLoad(r.PathValue("id"))
	if !ok || !readJSON(r, &in) {
		http.Error(w, "bad request", 400)
		return
	}
	if in.Reuse && !in.Clear {
		if u, sec, ok := s.credential("hv:"+c.ID, "login"); ok && hvOps(c.Type) {
			in.Username, in.Secret = u, sec
		}
	}
	vmMapCache.Lock()
	vmMapCache.val = nil // the Machines cards must notice the change now, not in a minute
	vmMapCache.Unlock()
	if in.Clear {
		s.db.Exec(`DELETE FROM credentials WHERE machine=? AND name='ops'`, "hv:"+c.ID)
		s.audit(user(r), "hypervisor.ops-remove", c.Name, clientIP(r))
	} else {
		if (!hvOps(c.Type)) || in.Username == "" || in.Secret == "" || len(in.Secret) > 500 || len(in.Username) > 200 || strings.ContainsAny(in.Secret+in.Username, "\r\n\x00") {
			http.Error(w, "ESXi or Proxmox only; username and password (or API token id and secret) are required, without line breaks", 400)
			return
		}
		ue, _ := s.seal(in.Username)
		se, _ := s.seal(in.Secret)
		s.db.Exec(`INSERT OR REPLACE INTO credentials(machine,name,user_enc,secret_enc,updated) VALUES(?,?,?,?,?)`, "hv:"+c.ID, "ops", ue, se, now())
		s.audit(user(r), "hypervisor.ops-save", c.Name, clientIP(r))
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleVMInfo(w http.ResponseWriter, r *http.Request) {
	var in struct{ VM string }
	if !readJSON(r, &in) || in.VM == "" {
		http.Error(w, "bad request", 400)
		return
	}
	_, o, ok := s.opsProvider(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	i, err := o.Info(ctx, in.VM)
	if err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	writeJSON(w, 200, map[string]any{"info": i, "gated": realmVM.MatchString(in.VM)})
}

// realmGate refuses a disruptive action on a player-gated VM while players may be connected. It asks the
// agent on the machine of the same name, and refuses when that cannot be answered.
func (s *Server) realmGate(vm string) error {
	var id string
	if s.db.QueryRow(`SELECT id FROM machines WHERE lower(name)=lower(?) AND revoked=0`, vm).Scan(&id) != nil {
		return fmt.Errorf("%s is a player-gated VM and no Tether agent with that name reports players, so it is not touched", vm)
	}
	s.mu.Lock()
	l := s.liveState[id]
	var n *int
	if l != nil {
		n = l.stats.Players
	}
	s.mu.Unlock()
	switch {
	case l == nil:
		return fmt.Errorf("%s is a player-gated VM and its agent is offline, so players cannot be ruled out", vm)
	case n == nil:
		return fmt.Errorf("%s is a player-gated VM and its agent does not report players (upgrade the agent)", vm)
	case *n > 0:
		return fmt.Errorf("%s has %d player connection(s) right now; try again when it is empty", vm, *n)
	}
	return nil
}

// vmKinds: every action the page may ask for. All but four stay LAN only (remoteVMAction). gatedKinds: refused on a player-gated VM
// while players are connected, and noSafetySnap: of those, the ones that get no safety snapshot first (it would block them or not undo them).
var vmKinds = map[string]bool{}
var gatedKinds = map[string]bool{}
var noSafetySnap = map[string]bool{}

// opsViews: read-only views answered with the tether-ops login (they need a privilege beyond the read-only role).
var opsViews = map[string]bool{"isos": true}

func init() {
	for _, k := range strings.Fields("restart poweron shutdown snap-create snap-delete snap-revert memory cpu disk-grow disk-add net-set poweroff reset net-connect net-add iso-attach iso-detach to-template from-template snap-delete-all suspend rename notes cores-per-socket hotadd disk-remove unregister vm-delete") {
		vmKinds[k] = true
	}
	for _, k := range strings.Fields("restart shutdown poweroff reset snap-revert memory cpu disk-grow disk-add net-set net-connect net-add to-template snap-delete-all suspend cores-per-socket hotadd disk-remove unregister vm-delete") {
		gatedKinds[k] = true
	}
	for _, k := range strings.Fields("disk-grow net-set net-connect net-add to-template snap-delete-all suspend cores-per-socket hotadd disk-remove unregister vm-delete") {
		noSafetySnap[k] = true
	}
}

// handleHVView answers the read-only host pictures (networking, health...) with the connection's read login (opsViews: the tether-ops login).
// LAN only (not in remoteMay); a read-only viewer login may not ask (not in viewerMay).
func (s *Server) handleHVView(w http.ResponseWriter, r *http.Request) {
	var in struct{ Kind, Arg string }
	c, ok := s.hvLoad(r.PathValue("id"))
	if !ok || !readJSON(r, &in) || in.Kind == "" || len(in.Arg) > 200 {
		http.Error(w, "bad request", 400)
		return
	}
	login := "login"
	if opsViews[in.Kind] { // these need a privilege only the tether-ops role has
		login = "ops"
	}
	u, sec, ok := s.credential("hv:"+c.ID, login)
	if !ok {
		http.Error(w, "The saved login cannot be read (or no tether-ops login is saved, for the views that need it). See docs/hypervisors.md.", 400)
		return
	}
	newProvider := s.hvNew
	if newProvider == nil {
		newProvider = hv.New
	}
	p, err := newProvider(s.hvConfig(c, u, sec))
	v, isV := p.(hv.Viewer)
	if err != nil || !isV {
		http.Error(w, "this kind of host has no such view", 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	out, err := v.View(ctx, in.Kind, in.Arg)
	if err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) handleVMAction(w http.ResponseWriter, r *http.Request) {
	var in struct {
		VM, Action, Confirm, Name, Net, Arg, Arg2 string
		MB, GB, Num, Num2                         int64
		CPUs                                      int32
		Disk                                      int
		Flag, Flag2                               bool
	}
	if !readJSON(r, &in) || in.VM == "" {
		http.Error(w, "bad request", 400)
		return
	}
	if in.Confirm != in.VM {
		http.Error(w, "Type the VM's name exactly to confirm.", 400)
		return
	}
	kind := in.Action
	if !vmKinds[kind] {
		http.Error(w, "unknown action", 400)
		return
	}
	if isRemote(r) && !remoteVMAction(kind) {
		s.audit(user(r), "vm.refused", in.VM+" / "+kind+": LAN only", clientIP(r))
		http.Error(w, "this VM action works only on the LAN", http.StatusForbidden)
		return
	}
	if strings.HasPrefix(kind, "snap-") && kind != "snap-delete-all" {
		in.Name = strings.TrimSpace(in.Name)
		if in.Name == "" || len(in.Name) > 80 {
			http.Error(w, "A snapshot name is required (up to 80 characters)", 400)
			return
		}
	}
	c, o, ok := s.opsProvider(w, r)
	if !ok {
		return
	}
	detail := c.Name + " / " + in.VM + " / " + kind
	switch kind {
	case "cpu":
		detail += fmt.Sprintf(" %d CPUs", in.CPUs)
	case "memory":
		detail += fmt.Sprintf(" %d MB", in.MB)
	case "disk-grow":
		detail += fmt.Sprintf(" disk %d to %d GB", in.Disk, in.GB)
	case "disk-add":
		detail += fmt.Sprintf(" new %d GB disk", in.GB)
	case "net-set", "net-add", "net-connect":
		detail += fmt.Sprintf(" card %d %s %v", in.Disk, in.Net, in.Flag)
	case "iso-attach":
		detail += " " + in.Arg
	case "snap-create", "snap-delete", "snap-revert":
		detail += " " + in.Name
	}
	fail := func(code int, err error) {
		s.audit(user(r), "vm.refused", detail+": "+err.Error(), clientIP(r))
		http.Error(w, err.Error(), code)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Minute)
	defer cancel()
	note := ""
	if realmVM.MatchString(in.VM) && gatedKinds[kind] {
		if err := s.realmGate(in.VM); err != nil {
			fail(409, err)
			return
		}
		if !noSafetySnap[kind] { // a disk cannot grow with a snapshot present, and a snapshot does not undo a network change
			snap := "tether-before-" + kind + "-" + time.Now().Format("20060102-1504")
			if _, err := o.Do(ctx, in.VM, hv.Action{Kind: "snap-create", Name: snap}); err != nil {
				fail(502, fmt.Errorf("the safety snapshot failed, so nothing was changed: %w", err))
				return
			}
			s.audit(user(r), "vm.snapshot", c.Name+" / "+in.VM+": "+snap+" (before the action)", clientIP(r))
			note = " (safety snapshot " + snap + " taken first)"
		}
	}
	out, err := o.Do(ctx, in.VM, hv.Action{Kind: kind, Name: in.Name, MB: in.MB, CPUs: in.CPUs, GB: in.GB, Disk: in.Disk, Net: in.Net, Arg: in.Arg, Arg2: in.Arg2, Flag: in.Flag, Flag2: in.Flag2, Num: in.Num, Num2: in.Num2})
	if err != nil {
		s.audit(user(r), "vm.error", detail+": "+err.Error(), clientIP(r))
		http.Error(w, err.Error()+note, 502)
		return
	}
	s.audit(user(r), "vm.action", detail+": "+out, clientIP(r))
	writeJSON(w, 200, map[string]string{"result": out + note})
}

// vmMap says which Tether machines are ESXi VMs that can be controlled: machine name (veeamKey) to its
// connection and VM. It asks each connection with a tether-ops login, and keeps the answer for a minute.
type vmRef struct {
	HV    string `json:"hv"`
	VM    string `json:"vm"`
	Power string `json:"power"`
	MemMB int64  `json:"memMB"`
	Ops   bool   `json:"ops"` // false: the VM matches but VM actions are off on its Hypervisor
	Type  string `json:"type"`
}

var vmMapCache struct {
	sync.Mutex
	at  time.Time
	val map[string]vmRef
}

func (s *Server) handleVMMap(w http.ResponseWriter, r *http.Request) {
	vmMapCache.Lock()
	defer vmMapCache.Unlock()
	if vmMapCache.val != nil && time.Since(vmMapCache.at) < time.Minute {
		writeJSON(w, 200, vmMapCache.val)
		return
	}
	out := map[string]vmRef{}
	var ids []string
	rows, _ := s.db.Query(`SELECT id FROM hypervisors WHERE type IN ('esxi','proxmox') ORDER BY name`)
	for rows != nil && rows.Next() {
		var id string
		rows.Scan(&id)
		ids = append(ids, id)
	}
	if rows != nil {
		rows.Close()
	}
	for _, id := range ids {
		c, _ := s.hvLoad(id)
		_, ops := s.credentialSet("hv:"+id, "ops")
		u, sec, ok := s.credential("hv:"+id, "login")
		newProvider := s.hvNew
		if newProvider == nil {
			newProvider = hv.New
		}
		p, err := newProvider(s.hvConfig(c, u, sec))
		if !ok || err != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		res, err := p.List(ctx)
		cancel()
		if err != nil {
			continue
		}
		for _, v := range res.VMs {
			if _, dup := out[veeamKey(v.Name)]; !dup {
				out[veeamKey(v.Name)] = vmRef{HV: id, VM: v.Name, Power: v.Power, MemMB: v.MemTotal, Ops: ops, Type: c.Type}
			}
		}
	}
	// A machine named like a VM without the TETHER_VM_NAME_PREFIX ("web" / "LAB-WEB") gets that VM too, unless another
	// machine already owns the VM's name.
	var names []string
	mrows, _ := s.db.Query(`SELECT name FROM machines WHERE revoked=0`)
	for mrows != nil && mrows.Next() {
		var n string
		mrows.Scan(&n)
		names = append(names, veeamKey(n))
	}
	if mrows != nil {
		mrows.Close()
	}
	have := map[string]bool{}
	for _, n := range names {
		have[n] = true
	}
	for _, n := range names {
		if _, ok := out[n]; ok {
			continue
		}
		if k, ok := aliasKey(out, n); ok && !have[k] {
			out[n] = out[k]
		}
	}
	vmMapCache.at, vmMapCache.val = time.Now(), out
	writeJSON(w, 200, out)
}

// handleVMTemplates lists the template VMs of an ESXi connection (for the "New VM from template" form).
func (s *Server) handleVMTemplates(w http.ResponseWriter, r *http.Request) {
	_, o, ok := s.opsProvider(w, r)
	if !ok {
		return
	}
	cl, isCl := o.(hv.Cloner)
	if !isCl {
		http.Error(w, "this connection cannot clone VMs", 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	t, err := cl.Templates(ctx)
	if err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	writeJSON(w, 200, map[string]any{"templates": t})
}

// handleVMClone makes a new VM from a template: LAN only (not in remoteMay), typed new name, one audit line per outcome.
func (s *Server) handleVMClone(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Template, Name, Confirm, Datastore string
		Hostname, IP, Netmask, Gateway, DNS string
		MB                                 int64
		CPUs                               int32
		PowerOn, Live                      bool
	}
	if !readJSON(r, &in) || in.Template == "" || in.Name == "" {
		http.Error(w, "bad request", 400)
		return
	}
	if in.Confirm != in.Name {
		http.Error(w, "Type the new VM's name exactly to confirm.", 400)
		return
	}
	c, o, ok := s.opsProvider(w, r)
	if !ok {
		return
	}
	detail := fmt.Sprintf("%s / %s from %s (mem %d MB, cpus %d, datastore %q, power on %v, live %v, hostname %q, ip %q)", c.Name, in.Name, in.Template, in.MB, in.CPUs, in.Datastore, in.PowerOn, in.Live, in.Hostname, in.IP)
	cl, isCl := o.(hv.Cloner)
	if !isCl {
		http.Error(w, "this connection cannot clone VMs", 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Minute)
	defer cancel()
	out, err := cl.Clone(ctx, hv.CloneSpec{Template: in.Template, Name: in.Name, Datastore: strings.TrimSpace(in.Datastore), MB: in.MB, CPUs: in.CPUs, PowerOn: in.PowerOn, Live: in.Live,
		Hostname: strings.TrimSpace(in.Hostname), IP: strings.TrimSpace(in.IP), Netmask: strings.TrimSpace(in.Netmask), Gateway: strings.TrimSpace(in.Gateway), DNS: strings.TrimSpace(in.DNS)})
	if err != nil {
		s.audit(user(r), "vm.clone-error", detail+": "+err.Error(), clientIP(r))
		http.Error(w, err.Error(), 502)
		return
	}
	vmMapCache.Lock()
	vmMapCache.val = nil
	vmMapCache.Unlock()
	s.audit(user(r), "vm.clone", detail+": "+out, clientIP(r))
	writeJSON(w, 200, map[string]string{"result": out})
}

// handleVMScreen returns the VM's console picture (ESXi host only). Read-only, but a screen can show secrets, so LAN only
// (it is not in remoteMay) and it needs the VM actions login.
func (s *Server) handleVMScreen(w http.ResponseWriter, r *http.Request) {
	var in struct{ VM string }
	if !readJSON(r, &in) || in.VM == "" {
		http.Error(w, "bad request", 400)
		return
	}
	_, o, ok := s.opsProvider(w, r)
	if !ok {
		return
	}
	sc, isSc := o.(hv.Screener)
	if !isSc {
		http.Error(w, "this connection has no console picture", 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	img, err := sc.Screenshot(ctx, in.VM)
	if err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(img))
	w.Header().Set("Cache-Control", "no-store")
	w.Write(img)
}

// handleISOUpload streams a request body (the ISO file) to a datastore's ISO folder. LAN only (not in remoteMay), never overwrites,
// the file name is typed back as the confirmation, one audit line.
func (s *Server) handleISOUpload(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	ds, name := q.Get("datastore"), q.Get("name")
	if ds == "" || name == "" || r.ContentLength <= 0 || q.Get("confirm") != name {
		http.Error(w, "A datastore, the file name typed again to confirm, and a file are required.", 400)
		return
	}
	c, o, ok := s.opsProvider(w, r)
	if !ok {
		return
	}
	up, isUp := o.(hv.Uploader)
	if !isUp {
		http.Error(w, "this connection cannot take ISO uploads", 400)
		return
	}
	detail := fmt.Sprintf("%s / %s on %s (%d MB)", c.Name, name, ds, r.ContentLength>>20)
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Hour)
	defer cancel()
	p, err := up.UploadISO(ctx, ds, name, r.Body, r.ContentLength)
	if err != nil {
		s.audit(user(r), "iso.upload-error", detail+": "+err.Error(), clientIP(r))
		http.Error(w, err.Error(), 502)
		return
	}
	s.audit(user(r), "iso.upload", detail+": "+p, clientIP(r))
	writeJSON(w, 200, map[string]string{"result": "uploaded to " + p})
}

func hvOps(t string) bool { return t == "esxi" || t == "proxmox" || t == "hyperv" || t == "kvm" }

// hvConfig builds a provider config; for KVM it also pins the host's SSH key (same store the Community Scripts use).
func (s *Server) hvConfig(c hvConn, u, sec string) hv.Config {
	cfg := hv.Config{Type: c.Type, Host: c.Host, User: u, Secret: sec, Insecure: c.Insecure}
	if c.Type == "kvm" {
		cfg.Pin = func(fp string) error {
			if _, old, ok := s.credential("hv:"+c.ID, "sshkey"); ok {
				if old != fp {
					return fmt.Errorf("the host's SSH key changed (was %s, now %s): refusing. Remove the host and add it again if you reinstalled it", old, fp)
				}
				return nil
			}
			ue, _ := s.seal("sshkey")
			se, _ := s.seal(fp)
			s.db.Exec(`INSERT OR REPLACE INTO credentials(machine,name,user_enc,secret_enc,updated) VALUES(?,?,?,?,?)`, "hv:"+c.ID, "sshkey", ue, se, now())
			return nil
		}
	}
	return cfg
}
