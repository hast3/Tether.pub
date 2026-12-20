package server

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/hast3/tether/internal/proto"
)

// Running a command is remote code execution as the agent's user. Only a signed-in admin
// (session cookie) or an API token that an admin created may do it; every run is audited.

// authedOrToken accepts either a session or "Authorization: Bearer <api token>".
func (s *Server) authedOrToken(h http.HandlerFunc) http.HandlerFunc { return s.authedOrScope("", h) }

// authedOrScope: a token passes only on routes of its own scope ("" = the normal command tokens), so an
// "enroll" token can make enroll tokens and nothing else, and cannot run commands.
func (s *Server) authedOrScope(scope string, h http.HandlerFunc) http.HandlerFunc {
	session := s.authed(h)
	return func(w http.ResponseWriter, r *http.Request) {
		tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			session(w, r)
			return
		}
		var name string
		err := s.db.QueryRow(`SELECT name FROM api_tokens WHERE token_hash=? AND revoked=0 AND scope=?`, hashToken(tok), scope).Scan(&name)
		if err != nil {
			var n int
			if s.db.QueryRow(`SELECT 1 FROM api_tokens WHERE token_hash=? AND revoked=0 AND scope='read'`, hashToken(tok)).Scan(&n) == nil {
				http.Error(w, "this token is read-only", 403)
				return
			}
			s.audit("token", "token.fail", "bad or revoked token", clientIP(r))
			http.Error(w, "unauthorized", 401)
			return
		}
		s.db.Exec(`UPDATE api_tokens SET last_used=? WHERE token_hash=?`, now(), hashToken(tok))
		h(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, "token:"+name)))
	}
}

func short(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		s = strings.ToValidUTF8(s[:n], "") + "…"
	}
	return s
}

func (s *Server) handleExec(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Cmd     string `json:"cmd"`
		Timeout int    `json:"timeout"`
		Confirm bool   `json:"confirm"` // the page sends true after the person confirms this exact run
	}
	if !readJSON(r, &in) || strings.TrimSpace(in.Cmd) == "" || len(in.Cmd) > 8000 || !utf8.ValidString(in.Cmd) {
		http.Error(w, "bad request: need a non-empty cmd (max 8000 characters)", 400)
		return
	}
	if !strings.HasPrefix(user(r), "token:") && !in.Confirm { // API tokens are exempt: an admin made them on purpose
		http.Error(w, "this run needs confirming in the page", 400)
		return
	}
	if in.Timeout <= 0 {
		in.Timeout = 60
	}
	in.Timeout = min(in.Timeout, 600)
	id, code, msg := s.dispatch(user(r), clientIP(r), r.PathValue("id"), in.Cmd, "", in.Timeout, "command")
	if code != 200 {
		http.Error(w, msg, code)
		return
	}
	writeJSON(w, 200, map[string]string{"id": id})
}

// hardBlocked: machines no command or script ever runs on, whatever the Settings say.
// TETHER_ALWAYS_BLOCK (a pattern) replaces the default, which covers Home Assistant.
var hardBlocked = envPattern("TETHER_ALWAYS_BLOCK", `home.?assistant|hassio|haos`)

// envPattern compiles env var k as a case-insensitive pattern, def when it is empty. Empty both = matches
// nothing. A bad pattern stops the server with a clear message rather than running without the rule.
func envPattern(k, def string) *regexp.Regexp {
	p := strings.TrimSpace(os.Getenv(k))
	if p == "" {
		p = def
	}
	if p == "" {
		p = `[^\x00-\x{10FFFF}]`
	}
	re, err := regexp.Compile("(?i)" + p)
	if err != nil {
		log.Fatalf("%s in .env is not a valid pattern (%v). Fix or empty it, then restart.", k, err)
	}
	return re
}

// neverRun: the built-in never-run names plus the Settings list.
func (s *Server) neverRun(name string) bool {
	if hardBlocked.MatchString(name) {
		return true
	}
	for _, b := range strings.Split(s.setting("exec_block"), ",") {
		if b = strings.TrimSpace(b); b != "" && strings.EqualFold(b, name) {
			return true
		}
	}
	return false
}

// dispatch queues one command on one machine after the shared checks (never-run list, rate limit, online).
// kind is the audit label ("command", or "script <name>"). It returns the command id, or an HTTP status and message.
func (s *Server) dispatch(actor, ip, mid, cmd, shell string, timeout int, kind string) (string, int, string) {
	var name string
	if s.db.QueryRow(`SELECT name FROM machines WHERE id=? AND revoked=0`, mid).Scan(&name) != nil {
		return "", 404, "no such machine"
	}
	if s.neverRun(name) {
		s.audit(actor, kind+".blocked", name+" ("+mid+"): "+short(cmd, 100), ip)
		return "", http.StatusForbidden, "commands are switched off for this machine (never-run list)"
	}
	var recent int
	s.db.QueryRow(`SELECT COUNT(*) FROM commands WHERE machine=? AND created>?`, mid, now()-60).Scan(&recent)
	if recent >= 10 {
		return "", http.StatusTooManyRequests, "too many commands on this machine in the last minute"
	}
	s.mu.Lock()
	l := s.liveState[mid]
	s.mu.Unlock()
	if l == nil || l.send == nil {
		return "", http.StatusConflict, "machine is offline"
	}
	if shell != "" && versionBefore(l.hello.Version, "0.0.9") {
		return "", http.StatusConflict, "this machine's agent is too old for this script's shell (needs v0.0.9; it updates itself)"
	}
	id := randToken(9)
	s.db.Exec(`INSERT INTO commands(id,machine,actor,cmd,timeout,state,created) VALUES(?,?,?,?,?,'running',?)`, id, mid, actor, cmd, timeout, now())
	acct := l.hello.RunAs
	if acct == "" {
		acct = "unknown (old agent)"
	}
	s.audit(actor, strings.Fields(kind)[0]+".run", name+" ("+mid+") as "+acct+": "+kind+": "+short(cmd, 200), ip)
	if err := l.send(proto.Msg{Type: "task", Task: &proto.Task{Kind: "exec", ID: id, Cmd: cmd, Timeout: timeout, Shell: shell}}); err != nil {
		s.finishCommand(mid, &proto.TaskResult{ID: id, State: "failed", Exit: -1, Detail: "could not send to the machine: " + err.Error()})
	}
	return id, 200, ""
}

// finishCommand stores a result. The agent id must match, so one agent cannot answer another's command.
func (s *Server) finishCommand(machine string, res *proto.TaskResult) {
	var actor string
	cut := func(x string) string { return strings.ToValidUTF8(x[:min(len(x), 20000)], "") }
	r, _ := s.db.Exec(`UPDATE commands SET state=?,exit=?,stdout=?,stderr=?,detail=?,finished=? WHERE id=? AND machine=? AND state='running'`,
		res.State, res.Exit, cut(res.Stdout), cut(res.Stderr), short(res.Detail, 300), now(), res.ID, machine)
	if n, _ := r.RowsAffected(); n != 1 {
		return
	}
	s.db.QueryRow(`SELECT actor FROM commands WHERE id=?`, res.ID).Scan(&actor)
	s.audit(actor, "command.done", fmt.Sprintf("%s %s exit %d %s | %s", machine, res.State, res.Exit, short(res.Detail, 60), short(res.Stdout+" "+res.Stderr, 120)), "")
}

func (s *Server) handleCommand(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var machine, actor, cmd, state, so, se, detail string
	var exit, timeout int
	var created, finished int64
	err := s.db.QueryRow(`SELECT machine,actor,cmd,timeout,state,exit,stdout,stderr,detail,created,finished FROM commands WHERE id=?`, id).
		Scan(&machine, &actor, &cmd, &timeout, &state, &exit, &so, &se, &detail, &created, &finished)
	if err != nil {
		http.Error(w, "not found", 404)
		return
	}
	if state == "running" && now()-created > int64(timeout)+30 { // agent never answered (offline, restarted)
		s.finishCommand(machine, &proto.TaskResult{ID: id, State: "failed", Exit: -1, Detail: "no answer from the machine"})
		state, exit, detail = "failed", -1, "no answer from the machine"
	}
	writeJSON(w, 200, map[string]any{"id": id, "machine": machine, "actor": actor, "cmd": cmd, "state": state, "exit": exit,
		"stdout": so, "stderr": se, "detail": detail, "created": created, "finished": finished})
}

// API tokens: created and revoked by a signed-in admin; the value is shown once, only its hash is kept.

func (s *Server) handleNewToken(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name, Scope string }
	if !readJSON(r, &in) || strings.TrimSpace(in.Name) == "" || len(in.Name) > 40 || (in.Scope != "" && in.Scope != "enroll" && in.Scope != "docs" && in.Scope != "read") {
		http.Error(w, `bad request: need a short name (scope is empty, "enroll", "docs" or "read")`, 400)
		return
	}
	tok, id := "tth_"+randToken(32), randToken(6)
	s.db.Exec(`INSERT INTO api_tokens(id,name,token_hash,created,scope) VALUES(?,?,?,?,?)`, id, strings.TrimSpace(in.Name), hashToken(tok), now(), in.Scope)
	s.audit(user(r), "token.create", in.Name+" ("+id+") scope "+in.Scope, clientIP(r))
	writeJSON(w, 200, map[string]string{"id": id, "name": in.Name, "token": tok})
}

func (s *Server) handleTokens(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query(`SELECT id,name,created,last_used,scope FROM api_tokens WHERE revoked=0 ORDER BY created`)
	if err != nil {
		http.Error(w, "error", 500)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, name, scope string
		var c, u int64
		rows.Scan(&id, &name, &c, &u, &scope)
		out = append(out, map[string]any{"id": id, "name": name, "created": c, "lastUsed": u, "scope": scope})
	}
	writeJSON(w, 200, out)
}

func (s *Server) handleRevokeToken(w http.ResponseWriter, r *http.Request) {
	res, _ := s.db.Exec(`UPDATE api_tokens SET revoked=1 WHERE id=? AND revoked=0`, r.PathValue("id"))
	if n, _ := res.RowsAffected(); n == 0 {
		http.Error(w, "not found", 404)
		return
	}
	s.audit(user(r), "token.revoke", r.PathValue("id"), clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// handleMachineCommands lists the last runs on one machine (what was run, by whom, the output).
func (s *Server) handleMachineCommands(w http.ResponseWriter, r *http.Request) {
	out := []map[string]any{}
	rows, _ := s.db.Query(`SELECT id,actor,cmd,state,exit,stdout,stderr,detail,created,finished FROM commands WHERE machine=? ORDER BY created DESC,rowid DESC LIMIT 20`, r.PathValue("id"))
	for rows != nil && rows.Next() {
		var id, actor, cmd, state, so, se, detail string
		var exit int
		var created, finished int64
		rows.Scan(&id, &actor, &cmd, &state, &exit, &so, &se, &detail, &created, &finished)
		cut := func(x string) string { return strings.ToValidUTF8(x[:min(len(x), 4000)], "") }
		out = append(out, map[string]any{"id": id, "actor": actor, "cmd": cmd, "state": state, "exit": exit, "stdout": cut(so), "stderr": cut(se), "detail": detail, "created": created, "finished": finished})
	}
	if rows != nil {
		rows.Close()
	}
	writeJSON(w, 200, out)
}
