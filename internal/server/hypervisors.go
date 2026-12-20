package server

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/hast3/tether/internal/hv"
)

// Hypervisor connections (Proxmox, ESXi/vCenter, Hyper-V). Read-only: Tether only lists VMs and
// host health. The login is saved in the encrypted credentials table under machine "hv:<id>",
// name "login" (user = username or token id, secret = password or token secret), and is never returned.

const schemaHV = `
CREATE TABLE IF NOT EXISTS hypervisors(
  id TEXT PRIMARY KEY, name TEXT NOT NULL, type TEXT NOT NULL, host TEXT NOT NULL,
  insecure INTEGER NOT NULL DEFAULT 0, created INTEGER NOT NULL);
`

var hvHost = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.:/_\[\]-]{0,199}$`)

type hvConn struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Host     string `json:"host"`
	Insecure bool   `json:"insecure"`
	Created  int64  `json:"created"`
	Ops      bool   `json:"ops"` // a tether-ops login is saved, so VM actions are available
}

func (s *Server) hvLoad(id string) (c hvConn, ok bool) {
	return c, s.db.QueryRow(`SELECT id,name,type,host,insecure,created FROM hypervisors WHERE id=?`, id).Scan(&c.ID, &c.Name, &c.Type, &c.Host, &c.Insecure, &c.Created) == nil
}

func (s *Server) handleHypervisors(w http.ResponseWriter, r *http.Request) {
	out := []hvConn{}
	rows, err := s.db.Query(`SELECT id,name,type,host,insecure,created FROM hypervisors ORDER BY name`)
	if err == nil {
		for rows.Next() {
			var c hvConn
			rows.Scan(&c.ID, &c.Name, &c.Type, &c.Host, &c.Insecure, &c.Created)
			out = append(out, c)
		}
		rows.Close() // one database connection: read the credential only after the rows are closed
		for i := range out {
			_, out[i].Ops = s.credentialSet("hv:"+out[i].ID, "ops")
		}
	}
	writeJSON(w, 200, out)
}

func (s *Server) handleSaveHypervisor(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name, Type, Host, Username, Secret string
		Insecure                           bool
	}
	if !readJSON(r, &in) {
		http.Error(w, "bad request", 400)
		return
	}
	in.Name, in.Host = strings.TrimSpace(in.Name), strings.TrimSpace(in.Host)
	known := false
	for _, t := range hv.Types {
		known = known || t == in.Type
	}
	switch {
	case !known:
		http.Error(w, "Type must be proxmox, esxi, hyperv, kvm or snmp", 400)
	case in.Name == "" || len(in.Name) > 60:
		http.Error(w, "Name is required (up to 60 characters)", 400)
	case !hvHost.MatchString(in.Host):
		http.Error(w, "Host: a name or address such as pve.example.org or 192.0.2.10:8006", 400)
	case (in.Username == "" && in.Type != "snmp") || in.Secret == "" || len(in.Secret) > 500 || len(in.Username) > 200 || strings.ContainsAny(in.Secret+in.Username, "\r\n\x00"):
		http.Error(w, "Username and secret are required, without line breaks", 400)
	default:
		id := randToken(6)
		s.db.Exec(`INSERT INTO hypervisors(id,name,type,host,insecure,created) VALUES(?,?,?,?,?,?)`, id, in.Name, in.Type, in.Host, in.Insecure, now())
		ue, _ := s.seal(in.Username)
		se, _ := s.seal(in.Secret)
		s.db.Exec(`INSERT INTO credentials(machine,name,user_enc,secret_enc,updated) VALUES(?,?,?,?,?)`, "hv:"+id, "login", ue, se, now())
		s.audit(user(r), "hypervisor.add", in.Type+" / "+in.Name+" / "+in.Host, clientIP(r)) // never the login
		writeJSON(w, 200, map[string]string{"id": id})
	}
}

func (s *Server) handleDeleteHypervisor(w http.ResponseWriter, r *http.Request) {
	c, ok := s.hvLoad(r.PathValue("id"))
	if !ok {
		http.Error(w, "not found", 404)
		return
	}
	s.db.Exec(`DELETE FROM hypervisors WHERE id=?`, c.ID)
	s.db.Exec(`DELETE FROM credentials WHERE machine=?`, "hv:"+c.ID)
	s.audit(user(r), "hypervisor.delete", c.Type+" / "+c.Name, clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// handleHypervisorVMs asks the platform live (nothing is cached) and returns hosts and VMs.
func (s *Server) handleHypervisorVMs(w http.ResponseWriter, r *http.Request) {
	c, ok := s.hvLoad(r.PathValue("id"))
	if !ok {
		http.Error(w, "not found", 404)
		return
	}
	u, sec, ok := s.credential("hv:"+c.ID, "login")
	if !ok {
		http.Error(w, "The saved login cannot be read. Delete this connection and add it again.", 500)
		return
	}
	newProvider := s.hvNew
	if newProvider == nil {
		newProvider = hv.New
	}
	p, err := newProvider(s.hvConfig(c, u, sec))
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	res, err := p.List(ctx)
	if err != nil {
		s.audit(user(r), "hypervisor.error", c.Name+": "+err.Error(), clientIP(r))
		http.Error(w, err.Error(), 502)
		return
	}
	if res.Hosts == nil {
		res.Hosts = []hv.HostInfo{}
	}
	if res.VMs == nil {
		res.VMs = []hv.VM{}
	}
	if res.Datastores == nil {
		res.Datastores = []hv.Datastore{}
	}
	writeJSON(w, 200, res)
}
