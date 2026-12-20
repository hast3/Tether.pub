package server

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// Proxmox VE Community Scripts (the tteck-style helper scripts). Third-party code that runs as root on the host, so:
// the only source is the official repo (csRaw, pinned), the list comes from the library's own site (csSite) or the
// snapshot shipped here, a run needs the exact command echoed back (a tap or a typed confirm in the page) and is audited.
// Proxmox's API token cannot run shell, so a run goes over SSH with a login saved as credential "ssh" under the connection.

var (
	csRaw  = "https://raw.githubusercontent.com/community-scripts/ProxmoxVE/main"
	csSite = "https://community-scripts.org"
)

//go:embed communityscripts.json
var csSnapshot []byte

type csScript struct {
	Slug string   `json:"s"`
	Name string   `json:"n"`
	Desc string   `json:"d"`
	Cats []string `json:"c"`
	Type string   `json:"t"` // lxc, vm, pve (host tools), addon
}

var csSSHPort = "22" // a test points it at a mock host

var csSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,80}$`)
var csDir = map[string]string{"lxc": "ct/", "vm": "vm/", "pve": "tools/pve/", "addon": "tools/addon/"}

var csCache struct {
	sync.Mutex
	list []csScript
	at   time.Time
}

// csList returns the library list: a refresh from the site when asked (kept 12 h), else the last refresh, else the snapshot.
func csList(refresh bool) ([]csScript, string, error) {
	csCache.Lock()
	defer csCache.Unlock()
	if refresh {
		l, err := csFetchList()
		if err != nil {
			return nil, "", err
		}
		csCache.list, csCache.at = l, time.Now()
	}
	if csCache.list != nil && time.Since(csCache.at) < 12*time.Hour {
		return csCache.list, "site, " + csCache.at.Format("2006-01-02 15:04"), nil
	}
	var snap struct {
		Date    string
		Scripts []csScript
	}
	if err := json.Unmarshal(csSnapshot, &snap); err != nil {
		return nil, "", err
	}
	return snap.Scripts, "snapshot " + snap.Date, nil
}

func csGet(u string) ([]byte, error) {
	cl := &http.Client{Timeout: 30 * time.Second}
	r, err := cl.Get(u)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return nil, fmt.Errorf("%s answered %d", u, r.StatusCode)
	}
	return io.ReadAll(io.LimitReader(r.Body, 16<<20))
}

var rscPush = regexp.MustCompile(`self\.__next_f\.push\(\[1,("(?:[^"\\]|\\.)*")\]\)`)

// csRSC joins the data a Next.js page embeds in its HTML (the site's own list and script records).
func csRSC(page []byte) string {
	var sb strings.Builder
	for _, m := range rscPush.FindAllSubmatch(page, -1) {
		var s string
		if json.Unmarshal(m[1], &s) == nil {
			sb.WriteString(s)
		}
	}
	return sb.String()
}

// csDecodeAt decodes the JSON value that follows key in text; look is what must come right after key (so the right occurrence is used), last picks the last one.
func csDecodeAt(text, key, look string, last bool, v any) bool {
	i := strings.Index(text, key+look)
	if last {
		i = strings.LastIndex(text, key+look)
	}
	return i >= 0 && json.NewDecoder(strings.NewReader(text[i+len(key):])).Decode(v) == nil
}

func csFetchList() ([]csScript, error) {
	page, err := csGet(csSite + "/scripts")
	if err != nil {
		return nil, err
	}
	t := csRSC(page)
	var cats []struct{ ID, Name string }
	var raw []struct {
		Slug, Name, Description string
		Categories              []string
		Type                    struct{ Type string }
	}
	at := strings.Index(t, `"scripts":[{`)
	if at < 0 || !csDecodeAt(t[:at], `"categories":`, `[{`, true, &cats) || !csDecodeAt(t, `"scripts":`, `[{`, false, &raw) || len(raw) < 50 {
		return nil, fmt.Errorf("the library page changed shape; keeping the shipped list")
	}
	cn := map[string]string{}
	for _, c := range cats {
		cn[c.ID] = c.Name
	}
	var out []csScript
	for _, a := range raw {
		if csDir[a.Type.Type] == "" || !csSlugRe.MatchString(a.Slug) {
			continue
		}
		x := csScript{Slug: a.Slug, Name: a.Name, Desc: short(a.Description, 400), Type: a.Type.Type}
		for _, id := range a.Categories {
			if n := cn[id]; n != "" {
				x.Cats = append(x.Cats, n)
			}
		}
		if len(x.Cats) == 0 {
			x.Cats = []string{"Miscellaneous"}
		}
		out = append(out, x)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

// csCommand is the library's official one-line install command for a script, with the library's own "no questions" switch.
func csCommand(slug, typ string) (string, bool) {
	d := csDir[typ]
	if d == "" || !csSlugRe.MatchString(slug) {
		return "", false
	}
	return fmt.Sprintf(`PHS_SILENT=1 bash -c "$(curl -fsSL %s/%s%s.sh)"`, csRaw, d, slug), true
}

func csFind(slug string) (csScript, bool) {
	l, _, _ := csList(false)
	for _, x := range l {
		if x.Slug == slug {
			return x, true
		}
	}
	return csScript{}, false
}

// handleCommunityList: GET /api/community/scripts[?refresh=1]
func (s *Server) handleCommunityList(w http.ResponseWriter, r *http.Request) {
	l, src, err := csList(r.URL.Query().Get("refresh") == "1")
	if err != nil {
		http.Error(w, "could not read the library: "+err.Error(), 502)
		return
	}
	writeJSON(w, 200, map[string]any{"scripts": l, "source": src, "site": csSite, "raw": csRaw})
}

// handleCommunityDetail: GET /api/community/script?slug= : default resources, notes and ports from the script's page on the library site.
func (s *Server) handleCommunityDetail(w http.ResponseWriter, r *http.Request) {
	slug := r.URL.Query().Get("slug")
	if _, ok := csFind(slug); !ok {
		http.Error(w, "not in the library", 404)
		return
	}
	out := map[string]any{"slug": slug, "page": csSite + "/scripts/" + url.PathEscape(slug)}
	if page, err := csGet(csSite + "/scripts/" + url.PathEscape(slug)); err == nil {
		var rec struct {
			Script map[string]any `json:"script"`
		}
		if csDecodeAt(csRSC(page), `"scriptData":`, `{"script":`, false, &rec) && rec.Script != nil {
			for _, k := range []string{"install_methods", "notes", "default_user", "default_passwd", "port", "privileged", "documentation", "website"} {
				out[k] = rec.Script[k]
			}
		}
	}
	if _, ok := out["install_methods"]; !ok {
		out["unavailable"] = "The library page could not be read just now; the script's own page has the details."
	}
	writeJSON(w, 200, out)
}

// ---- running

type csJob struct {
	sync.Mutex
	ID, Host, Slug, Cmd string
	Out                 []byte
	Done                bool
	Exit                int
	Err                 string
	Started             int64
	cancel              func()
}

func (j *csJob) Write(p []byte) (int, error) {
	j.Lock()
	defer j.Unlock()
	if len(j.Out) < 400000 {
		j.Out = append(j.Out, p...)
	}
	return len(p), nil
}

var csJobs = struct {
	sync.Mutex
	m map[string]*csJob
}{m: map[string]*csJob{}}

func csJobGet(id string) *csJob {
	csJobs.Lock()
	defer csJobs.Unlock()
	return csJobs.m[id]
}

func sshHostAddr(host string) string {
	h := host
	if u, err := url.Parse(host); err == nil && u.Host != "" {
		h = u.Host
	}
	if hh, _, err := net.SplitHostPort(h); err == nil {
		h = hh
	}
	return net.JoinHostPort(strings.Trim(h, "[]"), csSSHPort)
}

// csStart runs a script on a connection's host over SSH and returns the job id. The caller has checked the confirm.
func (s *Server) csStart(actor, ip string, c hvConn, x csScript) (string, error) {
	cmd, ok := csCommand(x.Slug, x.Type)
	if !ok || c.Type != "proxmox" {
		return "", fmt.Errorf("not a Proxmox host or not a library script")
	}
	u, sec, ok := s.credential("hv:"+c.ID, "ssh")
	if !ok {
		return "", fmt.Errorf("no SSH login is saved for this host: save one on the Community Scripts page first")
	}
	csJobs.Lock()
	for _, j := range csJobs.m {
		if j.Host == c.ID && !j.Done {
			csJobs.Unlock()
			return "", fmt.Errorf("a script is already running on this host")
		}
	}
	id := randToken(6)
	j := &csJob{ID: id, Host: c.ID, Slug: x.Slug, Cmd: cmd, Started: now()}
	csJobs.m[id] = j
	for k, o := range csJobs.m { // keep the last few finished jobs
		if o.Done && now()-o.Started > 6*3600 {
			delete(csJobs.m, k)
		}
	}
	csJobs.Unlock()
	s.audit(actor, "community-script.run", c.Name+": "+x.Slug+" ["+cmd+"]", ip)
	go func() {
		err := s.csSSH(j, c, u, sec, cmd)
		j.Lock()
		j.Done = true
		if err != nil {
			if ee, ok := err.(*ssh.ExitError); ok {
				j.Exit = ee.ExitStatus()
			} else {
				j.Exit, j.Err = -1, err.Error()
			}
		}
		exit, msg := j.Exit, j.Err
		j.Unlock()
		s.audit(actor, "community-script.done", fmt.Sprintf("%s: %s exit %d %s", c.Name, x.Slug, exit, msg), ip)
	}()
	return id, nil
}

// csSSH connects as the saved user (password, or a private key when the secret is a PEM block), pins the host key on first use, runs cmd with no terminal.
func (s *Server) csSSH(j *csJob, c hvConn, user, secret, cmd string) error {
	var auth ssh.AuthMethod = ssh.Password(secret)
	if strings.Contains(secret, "PRIVATE KEY") {
		k, err := ssh.ParsePrivateKey([]byte(secret))
		if err != nil {
			return fmt.Errorf("the saved SSH key could not be read: %v", err)
		}
		auth = ssh.PublicKeys(k)
	}
	cfg := &ssh.ClientConfig{User: user, Auth: []ssh.AuthMethod{auth}, Timeout: 15 * time.Second,
		HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
			fp := ssh.FingerprintSHA256(k)
			if _, old, ok := s.credential("hv:"+c.ID, "sshkey"); ok {
				if old != fp {
					return fmt.Errorf("the host's SSH key changed (was %s, now %s): refusing. Clear the SSH login and save it again if you reinstalled the host", old, fp)
				}
				return nil
			}
			ue, _ := s.seal("sshkey")
			se, _ := s.seal(fp)
			s.db.Exec(`INSERT OR REPLACE INTO credentials(machine,name,user_enc,secret_enc,updated) VALUES(?,?,?,?,?)`, "hv:"+c.ID, "sshkey", ue, se, now())
			fmt.Fprintf(j, "[tether] first connection: pinned this host's SSH key %s\n", fp)
			return nil
		}}
	cl, err := ssh.Dial("tcp", sshHostAddr(c.Host), cfg)
	if err != nil {
		return err
	}
	defer cl.Close()
	sess, err := cl.NewSession()
	if err != nil {
		return err
	}
	defer sess.Close()
	sess.Stdout, sess.Stderr = j, j
	t := time.AfterFunc(45*time.Minute, func() { cl.Close() })
	defer t.Stop()
	j.cancel = func() { cl.Close() }
	return sess.Run(cmd)
}

// handleCommunity: POST /api/hypervisors/{id}/community  {action: status|command|run|job|cancel|ssh-save|ssh-clear, ...}
func (s *Server) handleCommunity(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Action, Slug, Confirm, Job, Username, Secret string
		From                                          int
	}
	c, ok := s.hvLoad(r.PathValue("id"))
	if !ok || !readJSON(r, &in) || c.Type != "proxmox" {
		http.Error(w, "bad request: a Proxmox connection is needed", 400)
		return
	}
	switch in.Action {
	case "status":
		_, _, has := s.credential("hv:"+c.ID, "ssh")
		_, fp, pinned := s.credential("hv:"+c.ID, "sshkey")
		writeJSON(w, 200, map[string]any{"ssh": has, "pinned": pinned, "fingerprint": fp})
	case "ssh-save":
		if in.Username == "" || in.Secret == "" || len(in.Secret) > 8000 || len(in.Username) > 100 || strings.ContainsAny(in.Username, "\r\n\x00") {
			http.Error(w, "a user name and a password or private key are needed", 400)
			return
		}
		ue, _ := s.seal(in.Username)
		se, _ := s.seal(in.Secret)
		s.db.Exec(`INSERT OR REPLACE INTO credentials(machine,name,user_enc,secret_enc,updated) VALUES(?,?,?,?,?)`, "hv:"+c.ID, "ssh", ue, se, now())
		s.db.Exec(`DELETE FROM credentials WHERE machine=? AND name='sshkey'`, "hv:"+c.ID) // a new login may be a rebuilt host: pin again
		s.audit(user(r), "hypervisor.ssh-save", c.Name, clientIP(r))
		writeJSON(w, 200, map[string]any{"ok": true})
	case "ssh-clear":
		s.db.Exec(`DELETE FROM credentials WHERE machine=? AND name IN ('ssh','sshkey')`, "hv:"+c.ID)
		s.audit(user(r), "hypervisor.ssh-remove", c.Name, clientIP(r))
		writeJSON(w, 200, map[string]any{"ok": true})
	case "command", "run":
		x, ok := csFind(in.Slug)
		cmd, ok2 := csCommand(x.Slug, x.Type)
		if !ok || !ok2 {
			http.Error(w, "not in the library", 404)
			return
		}
		if in.Action == "command" {
			writeJSON(w, 200, map[string]any{"command": cmd, "host": c.Name, "script": x.Name})
			return
		}
		if in.Confirm != cmd {
			http.Error(w, "confirm the exact command first", 400)
			return
		}
		id, err := s.csStart(user(r), clientIP(r), c, x)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		writeJSON(w, 200, map[string]any{"job": id})
	case "job", "cancel":
		j := csJobGet(in.Job)
		if j == nil || j.Host != c.ID {
			http.Error(w, "no such run (the server may have restarted)", 404)
			return
		}
		if in.Action == "cancel" {
			if f := j.cancel; f != nil && !j.Done {
				f()
				s.audit(user(r), "community-script.cancel", c.Name+": "+j.Slug, clientIP(r))
			}
		}
		j.Lock()
		from := in.From
		if from < 0 || from > len(j.Out) {
			from = len(j.Out)
		}
		out := map[string]any{"out": string(bytes.ToValidUTF8(j.Out[from:], []byte("?"))), "next": len(j.Out), "done": j.Done, "exit": j.Exit, "err": j.Err}
		j.Unlock()
		writeJSON(w, 200, out)
	default:
		http.Error(w, "unknown action", 400)
	}
}

// ---- flow step: action.community {host, slug}

func init() { flowPorts["action.community"] = []string{"ok", "fail"} }

func (s *Server) validateCommunity(c map[string]any) string {
	h, ok := s.hvLoad(cfgStr(c, "host"))
	if !ok || h.Type != "proxmox" {
		return "a Community script step needs a Proxmox host"
	}
	if _, ok := csFind(cfgStr(c, "slug")); !ok {
		return "a Community script step needs a script from the library"
	}
	if _, _, ok := s.credential("hv:"+h.ID, "ssh"); !ok {
		return "save an SSH login for that Proxmox host first (Hosts, Proxmox, Community Scripts)"
	}
	return ""
}

// startCommunity runs the step; a Test run (dry) only says what would run.
func (s *Server) startCommunity(f flowRow, n flowNode, dry bool) *nodeRun {
	c := n.Cfg
	h, _ := s.hvLoad(cfgStr(c, "host"))
	x, ok := csFind(cfgStr(c, "slug"))
	if h.ID == "" || !ok {
		return failNode("the Proxmox host or the script is gone")
	}
	if dry {
		return okNode("ok", fmt.Sprintf("TEST: would run \"%s\" on %s", x.Name, h.Name))
	}
	id, err := s.csStart("flow:"+f.Name, "", h, x)
	if err != nil {
		s.flowAlert(f, "global", err.Error(), true)
		return failNode(err.Error())
	}
	return &nodeRun{State: "running", Started: now(), Out: nodeOut{Machines: []machRes{{ID: h.ID, Name: h.Name + ": " + x.Name, Cmd: "cs:" + id, State: "running"}}}}
}

// csJobState reports a running community script the way a command row does (state, exit, detail, output).
func csJobState(cmd string) (state string, exit int, detail, out string) {
	j := csJobGet(strings.TrimPrefix(cmd, "cs:"))
	if j == nil {
		return "failed", -1, "the run was lost (server restarted)", ""
	}
	j.Lock()
	defer j.Unlock()
	o := string(j.Out)
	if len(o) > 1500 {
		o = "..." + o[len(o)-1500:]
	}
	if !j.Done {
		return "running", 0, "", o
	}
	if j.Exit != 0 || j.Err != "" {
		return "failed", j.Exit, j.Err, o
	}
	return "done", 0, "", o
}
