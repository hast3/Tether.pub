package server

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Saved scripts: a named command with one version per OS family (and a shell choice for each), run from a
// machine card or on several machines at once. Every run goes through dispatch, so the never-run list,
// the rate limit and the audit log apply exactly as for a typed command.

type script struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Descr      string `json:"descr"`
	Param      string `json:"param"` // "" = none; otherwise the label of the one value asked at run time, put in place of {{param}}
	Risky      bool   `json:"risky"`
	LinuxShell string `json:"linuxShell"` // sh or bash
	LinuxCmd   string `json:"linuxCmd"`
	WinShell   string `json:"winShell"` // powershell or cmd
	WinCmd     string `json:"winCmd"`
}

var paramOK = regexp.MustCompile(`^[A-Za-z0-9_.@:-]{1,64}$`) // no quotes, spaces or shell characters: safe in either shell

const scriptCols = `id,name,descr,param,risky,linux_shell,linux_cmd,win_shell,win_cmd`

// seedScripts adds the three routine scripts the first time (an empty table only).
func (s *Server) seedScripts() {
	var n int
	if s.db.QueryRow(`SELECT COUNT(*) FROM scripts`).Scan(&n); n > 0 {
		return
	}
	for _, x := range []script{
		{Name: "Show disk space", Descr: "Used and free space on every disk", LinuxShell: "sh", LinuxCmd: "df -h",
			WinShell: "powershell", WinCmd: `Get-PSDrive -PSProvider FileSystem | Where-Object Used -ne $null | ForEach-Object { '{0}: {1:N1} GB used, {2:N1} GB free' -f $_.Name, ($_.Used/1GB), ($_.Free/1GB) }`},
		{Name: "Clear temp files", Descr: "Deletes temporary files older than a day, then shows what is left", Risky: true, LinuxShell: "sh",
			LinuxCmd: `find /tmp -mindepth 1 -mtime +1 -delete 2>/dev/null; echo "Cleared /tmp files older than 1 day"; du -sh /tmp 2>/dev/null`,
			WinShell: "powershell", WinCmd: `$d=(Get-Date).AddDays(-1); Get-ChildItem $env:TEMP -Recurse -Force -ErrorAction SilentlyContinue | Where-Object LastWriteTime -lt $d | Remove-Item -Recurse -Force -ErrorAction SilentlyContinue; "Cleared $env:TEMP files older than 1 day"`},
		{Name: "Restart a service", Descr: "Restarts the named service and shows its state", Param: "Service name", Risky: true, LinuxShell: "sh",
			LinuxCmd: `systemctl restart {{param}} && systemctl is-active {{param}}`,
			WinShell: "powershell", WinCmd: `Restart-Service -Name '{{param}}' -ErrorAction Stop; (Get-Service -Name '{{param}}').Status`},
	} {
		s.db.Exec(`INSERT INTO scripts(id,name,descr,param,risky,linux_shell,linux_cmd,win_shell,win_cmd,created,updated) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
			randToken(6), x.Name, x.Descr, x.Param, b2i(x.Risky), x.LinuxShell, x.LinuxCmd, x.WinShell, x.WinCmd, now(), now())
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (s *Server) loadScripts(where string, args ...any) []script {
	out := []script{}
	rows, _ := s.db.Query(`SELECT `+scriptCols+` FROM scripts `+where+` ORDER BY name`, args...)
	for rows != nil && rows.Next() {
		var x script
		var r int
		rows.Scan(&x.ID, &x.Name, &x.Descr, &x.Param, &r, &x.LinuxShell, &x.LinuxCmd, &x.WinShell, &x.WinCmd)
		x.Risky = r == 1
		out = append(out, x)
	}
	if rows != nil {
		rows.Close()
	}
	return out
}

func (s *Server) handleScripts(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.loadScripts(""))
}

func (s *Server) handleSaveScript(w http.ResponseWriter, r *http.Request) {
	var in script
	if !readJSON(r, &in) {
		http.Error(w, "bad request", 400)
		return
	}
	in.Name, in.Descr, in.Param = strings.TrimSpace(in.Name), strings.TrimSpace(in.Descr), strings.TrimSpace(in.Param)
	bad := ""
	switch {
	case in.Name == "" || len(in.Name) > 60 || len(in.Descr) > 200 || len(in.Param) > 40:
		bad = "need a name (max 60 characters); description max 200, value label max 40"
	case strings.TrimSpace(in.LinuxCmd) == "" && strings.TrimSpace(in.WinCmd) == "":
		bad = "need a command for Linux, Windows or both"
	case len(in.LinuxCmd) > 4000 || len(in.WinCmd) > 4000 || !utf8.ValidString(in.LinuxCmd+in.WinCmd+in.Name+in.Descr):
		bad = "command too long (max 4000 characters)"
	case in.LinuxShell != "sh" && in.LinuxShell != "bash", in.WinShell != "powershell" && in.WinShell != "cmd":
		bad = "shell must be sh or bash on Linux, powershell or cmd on Windows"
	case in.Param == "" && strings.Contains(in.LinuxCmd+in.WinCmd, "{{param}}"):
		bad = "the command uses {{param}} but no value label is set"
	}
	if bad != "" {
		http.Error(w, bad, 400)
		return
	}
	id := in.ID
	if id == "" {
		id = randToken(6)
	}
	_, err := s.db.Exec(`INSERT INTO scripts(id,name,descr,param,risky,linux_shell,linux_cmd,win_shell,win_cmd,created,updated) VALUES(?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name,descr=excluded.descr,param=excluded.param,risky=excluded.risky,linux_shell=excluded.linux_shell,linux_cmd=excluded.linux_cmd,win_shell=excluded.win_shell,win_cmd=excluded.win_cmd,updated=excluded.updated`,
		id, in.Name, in.Descr, in.Param, b2i(in.Risky), in.LinuxShell, in.LinuxCmd, in.WinShell, in.WinCmd, now(), now())
	if err != nil {
		http.Error(w, "that name is already used by another script", 400)
		return
	}
	s.audit(user(r), "script.save", fmt.Sprintf("%s (%s) risky=%v", in.Name, id, in.Risky), clientIP(r))
	writeJSON(w, 200, map[string]string{"id": id})
}

func (s *Server) handleDeleteScript(w http.ResponseWriter, r *http.Request) {
	var name string
	if s.db.QueryRow(`SELECT name FROM scripts WHERE id=?`, r.PathValue("id")).Scan(&name) != nil {
		http.Error(w, "not found", 404)
		return
	}
	s.db.Exec(`DELETE FROM scripts WHERE id=?`, r.PathValue("id"))
	s.audit(user(r), "script.delete", name, clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// handleRunScript runs one script on one or more machines: one result row (a command id, or the reason) each.
func (s *Server) handleRunScript(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Machines []string `json:"machines"`
		Param    string   `json:"param"`
		Confirm  bool     `json:"confirm"`
	}
	if !readJSON(r, &in) || len(in.Machines) == 0 || len(in.Machines) > 100 {
		http.Error(w, "bad request: pick 1 to 100 machines", 400)
		return
	}
	if !in.Confirm {
		http.Error(w, "this run needs confirming in the page", 400)
		return
	}
	sc := s.loadScripts(`WHERE id=?`, r.PathValue("id"))
	if len(sc) == 0 {
		http.Error(w, "no such script", 404)
		return
	}
	x := sc[0]
	if x.Param != "" && !paramOK.MatchString(in.Param) {
		http.Error(w, x.Param+" must be 1 to 64 letters, digits or . _ @ : -", 400)
		return
	}
	res := []map[string]any{}
	for _, mid := range s.expandTargets(in.Machines) {
		name, id, errMsg := s.runScriptOn(user(r), clientIP(r), x, mid, in.Param)
		row := map[string]any{"machine": mid}
		if name != "" {
			row["name"] = name
		}
		if errMsg != "" {
			row["error"] = errMsg
		} else {
			row["id"] = id
		}
		res = append(res, row)
	}
	writeJSON(w, 200, res)
}

// runScriptOn queues one script on one machine through dispatch (never-run list, rate limit, audit).
// It returns the machine name, the command id, or the reason it did not run.
func (s *Server) runScriptOn(actor, ip string, x script, mid, param string) (name, id, errMsg string) {
	var osn string
	if s.db.QueryRow(`SELECT name,os FROM machines WHERE id=? AND revoked=0`, mid).Scan(&name, &osn) != nil {
		return "", "", "no such machine"
	}
	cmd, shell := x.LinuxCmd, ""
	if x.LinuxShell == "bash" {
		shell = "bash"
	}
	if strings.EqualFold(osn, "windows") {
		cmd, shell = x.WinCmd, ""
		if x.WinShell == "cmd" {
			shell = "cmd"
		}
	}
	if strings.TrimSpace(cmd) == "" {
		return name, "", "this script has no version for " + osn
	}
	id, code, msg := s.dispatch(actor, ip, mid, strings.ReplaceAll(cmd, "{{param}}", param), shell, 120, "script "+x.Name)
	if code != 200 {
		return name, "", msg
	}
	s.db.Exec(`UPDATE commands SET script=? WHERE id=?`, x.ID, id)
	return name, id, ""
}

// handleScriptRuns: the last 100 runs of one script, newest first, with machine name and result (no output text).
func (s *Server) handleScriptRuns(w http.ResponseWriter, r *http.Request) {
	rows, _ := s.db.Query(`SELECT c.id,c.machine,COALESCE(m.name,c.machine),c.actor,c.state,c.exit,c.created,c.finished FROM commands c LEFT JOIN machines m ON m.id=c.machine
		WHERE c.script=? ORDER BY c.created DESC LIMIT 100`, r.PathValue("id"))
	out := []map[string]any{}
	for rows != nil && rows.Next() {
		var id, mid, name, actor, state string
		var exit int
		var created, fin int64
		rows.Scan(&id, &mid, &name, &actor, &state, &exit, &created, &fin)
		out = append(out, map[string]any{"id": id, "machine": mid, "name": name, "actor": actor, "state": state, "exit": exit, "created": created, "finished": fin})
	}
	if rows != nil {
		rows.Close()
	}
	writeJSON(w, 200, out)
}
