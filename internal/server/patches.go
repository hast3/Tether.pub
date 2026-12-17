package server

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/hast3/tether/internal/proto"
)

// Patching: agents report what is waiting (proto.Patches); installing sends a normal command through
// dispatch, so the never-run list, rate limit and audit log apply exactly as for any other command.

const schemaPatches = `CREATE TABLE IF NOT EXISTS patches(machine TEXT PRIMARY KEY, data TEXT NOT NULL, updated INTEGER NOT NULL);`

func (s *Server) storePatches(id string, p *proto.Patches) {
	if b, err := json.Marshal(p); err == nil {
		s.db.Exec(`INSERT INTO patches(machine,data,updated) VALUES(?,?,?) ON CONFLICT(machine) DO UPDATE SET data=excluded.data,updated=excluded.updated`, id, string(b), now())
	}
}

func (s *Server) loadPatches(id string) (*proto.Patches, int64) {
	var data string
	var updated int64
	p := &proto.Patches{}
	if s.db.QueryRow(`SELECT data,updated FROM patches WHERE machine=?`, id).Scan(&data, &updated) != nil || json.Unmarshal([]byte(data), p) != nil {
		return nil, 0
	}
	return p, updated
}

// patchSummaries is the small form shown on machine cards: counts only. Read before the machines query (one DB connection).
func (s *Server) patchSummaries() map[string]map[string]any {
	out := map[string]map[string]any{}
	rows, _ := s.db.Query(`SELECT machine,data,updated FROM patches`)
	for rows != nil && rows.Next() {
		var id, data string
		var updated int64
		var p proto.Patches
		rows.Scan(&id, &data, &updated)
		if json.Unmarshal([]byte(data), &p) == nil {
			out[id] = map[string]any{"pending": p.Pending, "security": p.Security, "reboot": p.Reboot, "err": p.Err != "", "updated": updated}
		}
	}
	if rows != nil {
		rows.Close()
	}
	return out
}

func (s *Server) sendPatchCheck(id string) bool {
	s.mu.Lock()
	l := s.liveState[id]
	s.mu.Unlock()
	if l == nil || l.send == nil {
		return false
	}
	l.send(proto.Msg{Type: "patchcheck"})
	return true
}

func (s *Server) handlePatches(w http.ResponseWriter, r *http.Request) {
	p, updated := s.loadPatches(r.PathValue("id"))
	writeJSON(w, 200, map[string]any{"patches": p, "updated": updated})
}

func (s *Server) handlePatchCheck(w http.ResponseWriter, r *http.Request) {
	if !s.sendPatchCheck(r.PathValue("id")) {
		http.Error(w, "machine is offline", http.StatusConflict)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

var pkgName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9+._:-]{0,100}$`)

// winInstall downloads and installs the updates found by a fresh search. SCOPE is replaced by "all" or "security".
// It never reboots the machine; it says whether a restart is needed.
const winInstall = `$ErrorActionPreference='Stop'
$scope='SCOPE'
$s=New-Object -ComObject Microsoft.Update.Session
$r=$s.CreateUpdateSearcher().Search('IsInstalled=0 and IsHidden=0')
$c=New-Object -ComObject Microsoft.Update.UpdateColl
foreach($u in $r.Updates){
  if($u.InstallationBehavior.CanRequestUserInput){ "Skipped (needs a person): " + $u.Title; continue }
  $cats=($u.Categories|ForEach-Object{$_.Name}) -join ','
  if($scope -eq 'security' -and $cats -notmatch 'Security Updates|Critical Updates'){ continue }
  if(-not $u.EulaAccepted){ $u.AcceptEula() }
  [void]$c.Add($u)
}
if($c.Count -eq 0){ 'Nothing to install'; exit 0 }
"Installing $($c.Count) update(s)"
$d=$s.CreateUpdateDownloader(); $d.Updates=$c; [void]$d.Download()
$i=$s.CreateUpdateInstaller(); $i.Updates=$c; $res=$i.Install()
for($k=0;$k -lt $c.Count;$k++){ "{0}: result {1}" -f $c.Item($k).Title,$res.GetUpdateResult($k).ResultCode }
"Overall result $($res.ResultCode) (2 = ok, 3 = ok with errors); restart needed: $($res.RebootRequired)"
if($res.ResultCode -ne 2 -and $res.ResultCode -ne 3){ exit 1 }`

// installCommand builds the command for this machine's package manager. scope is "all" or "security".
func installCommand(p *proto.Patches, scope string) (string, string) {
	sec := []string{}
	for _, u := range p.Updates {
		if u.Security && pkgName.MatchString(u.Name) {
			sec = append(sec, u.Name)
		}
	}
	switch p.Manager {
	case "windows":
		return strings.Replace(winInstall, "SCOPE", scope, 1), ""
	case "apt":
		const base = "DEBIAN_FRONTEND=noninteractive apt-get -y -o Dpkg::Options::=--force-confold "
		if scope == "security" {
			if len(sec) == 0 {
				return "", "no security updates are listed for this machine"
			}
			return base + "install --only-upgrade " + strings.Join(sec, " "), ""
		}
		return base + "upgrade", ""
	case "dnf", "yum": // dnf/yum mark security updates themselves
		if scope == "security" {
			return p.Manager + " -y " + map[string]string{"dnf": "upgrade", "yum": "update"}[p.Manager] + " --security", ""
		}
		return p.Manager + " -y " + map[string]string{"dnf": "upgrade", "yum": "update"}[p.Manager], ""
	case "zypper": // zypper updates by patch
		if scope == "security" {
			return "zypper -n patch --category security", ""
		}
		return "zypper -n patch", ""
	case "pacman":
		if scope == "security" {
			return "", "Arch does not say which updates are security updates; install all"
		}
		return "pacman -Syu --noconfirm", ""
	}
	return "", "installing is not supported for " + p.Manager
}

func (s *Server) handlePatchInstall(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Scope   string `json:"scope"`
		Confirm bool   `json:"confirm"`
	}
	if !readJSON(r, &in) || (in.Scope != "all" && in.Scope != "security") {
		http.Error(w, `bad request: scope must be "all" or "security"`, 400)
		return
	}
	if !strings.HasPrefix(user(r), "token:") && !in.Confirm {
		http.Error(w, "this run needs confirming in the page", 400)
		return
	}
	id := r.PathValue("id")
	p, _ := s.loadPatches(id)
	if p == nil || p.Manager == "" || p.Err != "" {
		http.Error(w, "no update information for this machine yet (check first)", http.StatusConflict)
		return
	}
	cmd, why := installCommand(p, in.Scope)
	if cmd == "" {
		http.Error(w, why, 400)
		return
	}
	cid, code, msg := s.dispatch(user(r), clientIP(r), id, cmd, "", 600, "patch install ("+in.Scope+")")
	if code != 200 {
		http.Error(w, msg, code)
		return
	}
	go func() { // when the install finishes, ask for a fresh count so the card is right without waiting 6 hours
		for i := 0; i < 130; i++ {
			time.Sleep(5 * time.Second)
			var state string
			if s.db.QueryRow(`SELECT state FROM commands WHERE id=?`, cid).Scan(&state) == nil && state != "running" {
				break
			}
		}
		s.sendPatchCheck(id)
	}()
	writeJSON(w, 200, map[string]string{"id": cid})
}
