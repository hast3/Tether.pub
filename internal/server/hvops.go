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
// saved as credential "ops" under the connection. Without it Tether stays read-only. Only ESXi so far.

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
	if c.Type != "esxi" {
		http.Error(w, "VM actions are available for ESXi only", 400)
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
	p, err := newProvider(hv.Config{Type: c.Type, Host: c.Host, User: u, Secret: sec, Insecure: c.Insecure})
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
		if u, sec, ok := s.credential("hv:"+c.ID, "login"); ok && c.Type == "esxi" {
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
		if c.Type != "esxi" || in.Username == "" || in.Secret == "" || len(in.Secret) > 500 || len(in.Username) > 200 || strings.ContainsAny(in.Secret+in.Username, "\r\n\x00") {
			http.Error(w, "ESXi only; username and password are required, without line breaks", 400)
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

func (s *Server) handleVMAction(w http.ResponseWriter, r *http.Request) {
	var in struct {
		VM, Action, Confirm, Name string
		MB, GB                    int64
		CPUs                      int32
		Disk                      int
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
	switch kind {
	case "restart", "poweron", "shutdown", "snap-create", "snap-delete", "memory", "cpu", "disk-grow", "disk-add":
	default:
		http.Error(w, "unknown action", 400)
		return
	}
	if isRemote(r) && !remoteVMAction(kind) {
		s.audit(user(r), "vm.refused", in.VM+" / "+kind+": LAN only", clientIP(r))
		http.Error(w, "this VM action works only on the LAN", http.StatusForbidden)
		return
	}
	if strings.HasPrefix(kind, "snap-") {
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
	case "snap-create", "snap-delete":
		detail += " " + in.Name
	}
	fail := func(code int, err error) {
		s.audit(user(r), "vm.refused", detail+": "+err.Error(), clientIP(r))
		http.Error(w, err.Error(), code)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Minute)
	defer cancel()
	note := ""
	if realmVM.MatchString(in.VM) && (kind == "restart" || kind == "shutdown" || kind == "memory" || kind == "cpu" || kind == "disk-grow" || kind == "disk-add") {
		if err := s.realmGate(in.VM); err != nil {
			fail(409, err)
			return
		}
		if kind != "disk-grow" { // a disk cannot grow with a snapshot present, so that one goes without
			snap := "tether-before-" + kind + "-" + time.Now().Format("20060102-1504")
			if _, err := o.Do(ctx, in.VM, hv.Action{Kind: "snap-create", Name: snap}); err != nil {
				fail(502, fmt.Errorf("the safety snapshot failed, so nothing was changed: %w", err))
				return
			}
			s.audit(user(r), "vm.snapshot", c.Name+" / "+in.VM+": "+snap+" (before the action)", clientIP(r))
			note = " (safety snapshot " + snap + " taken first)"
		}
	}
	out, err := o.Do(ctx, in.VM, hv.Action{Kind: kind, Name: in.Name, MB: in.MB, CPUs: in.CPUs, GB: in.GB, Disk: in.Disk})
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
		p, err := newProvider(hv.Config{Type: c.Type, Host: c.Host, User: u, Secret: sec, Insecure: c.Insecure})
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
				out[veeamKey(v.Name)] = vmRef{HV: id, VM: v.Name, Power: v.Power, MemMB: v.MemTotal, Ops: ops && c.Type == "esxi", Type: c.Type}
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
