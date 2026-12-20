package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/hast3/tether/internal/proto"
)

// Flow nodes for machines (slice 2): services, power, wake-on-LAN, updates, and triggers/conditions from machine state.
// Every command still goes through dispatch (never-run list, rate limit, audit); this file never writes to commands.

const schemaFlowState = `CREATE TABLE IF NOT EXISTS flow_state(key TEXT PRIMARY KEY, val TEXT NOT NULL DEFAULT '', aux TEXT NOT NULL DEFAULT '');`

var svcNameRe = regexp.MustCompile(`^[A-Za-z0-9_.@:-]{1,100}$`)
var macRe = regexp.MustCompile(`^([0-9A-Fa-f]{2}[:-]){5}[0-9A-Fa-f]{2}$`)

func init() {
	for t, p := range map[string][]string{"trigger.machine": {"next"}, "trigger.service": {"next"}, "action.service": {"ok", "fail"},
		"action.power": {"ok", "fail"}, "action.wake": {"ok", "fail"}, "action.updates": {"ok", "fail"}, "logic.machine": {"true", "false"}} {
		flowPorts[t] = p
	}
}

func inList(v string, l ...string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}

// dangerous steps need cfg.confirmed (the editor asks the person and sets it): reboot, shutdown, disabling a service.
func dangerous(typ string, c map[string]any) bool {
	return (typ == "action.power" && inList(cfgStr(c, "op"), "reboot", "shutdown")) ||
		(typ == "action.service" && cfgStr(c, "op") == "startup" && cfgStr(c, "mode") == "disabled")
}

func (s *Server) targetsOK(c map[string]any) string {
	ts := cfgStrs(c, "targets")
	if len(ts) == 0 || len(ts) > 100 {
		return "this step needs 1 to 100 machines"
	}
	for _, mid := range ts {
		var cnt int
		if strings.HasPrefix(mid, groupPrefix) {
			if !s.groupExists(strings.TrimPrefix(mid, groupPrefix)) {
				return "no such group"
			}
		} else if s.db.QueryRow(`SELECT COUNT(*) FROM machines WHERE id=? AND revoked=0`, mid).Scan(&cnt) != nil || cnt == 0 {
			return "no such machine"
		}
	}
	return ""
}

// validateMachineNode checks the slice 2 node types; "" means fine.
func (s *Server) validateMachineNode(n flowNode) string {
	c := n.Cfg
	if dangerous(n.Type, c) && c["confirmed"] != true {
		return "Reboot, Shut down and Disable need your confirm in the editor (open the step and save again)"
	}
	if b := s.targetsOK(c); b != "" && n.Type != "logic.machine" {
		return b
	}
	switch n.Type {
	case "action.service", "trigger.service":
		if !svcNameRe.MatchString(cfgStr(c, "name")) {
			return "a service step needs the service, unit or container name (letters, digits . _ @ : -)"
		}
		if !inList(cfgStr(c, "kind"), "service", "docker") {
			return "pick Windows service / systemd unit, or Docker container"
		}
	}
	switch n.Type {
	case "action.compose":
		return validateCompose(c)
	case "action.service":
		if !inList(cfgStr(c, "op"), "start", "stop", "restart", "startup") ||
			(cfgStr(c, "op") == "startup" && !inList(cfgStr(c, "mode"), "automatic", "delayed", "manual", "disabled")) {
			return "pick what to do with the service"
		}
	case "trigger.service":
		if !inList(cfgStr(c, "event"), "stopped", "started", "failed", "flapping") {
			return "pick when the service trigger fires"
		}
		if e := cfgInt(c, "every"); e < 1 || e > 60 {
			return "check the service every 1 to 60 minutes"
		}
	case "trigger.machine":
		if !inList(cfgStr(c, "event"), "online", "offline", "booted", "reboot_pending") {
			return "pick when the machine trigger fires"
		}
	case "action.power":
		if !inList(cfgStr(c, "op"), "reboot", "shutdown") {
			return "pick Reboot or Shut down"
		}
	case "action.wake":
		if !macRe.MatchString(cfgStr(c, "mac")) {
			return "Wake needs the MAC address of the machine to wake, like AA:BB:CC:DD:EE:FF"
		}
	case "action.updates":
		switch cfgStr(c, "op") {
		case "check", "install_all", "install_security":
		case "docker_pull":
			if !svcNameRe.MatchString(cfgStr(c, "name")) {
				return "pull needs the container name"
			}
		default:
			return "pick what to do about updates"
		}
	case "logic.machine":
		if !inList(cfgStr(c, "test"), "online", "offline", "reboot_pending", "updates_over", "uptime_over") {
			return "pick a machine test"
		}
		if inList(cfgStr(c, "test"), "updates_over", "uptime_over") && cfgInt(c, "value") < 0 {
			return "the number must be 0 or more"
		}
		if cfgStr(c, "machine") == "" {
			return "an If machine step needs a machine"
		}
		var cnt int
		if s.db.QueryRow(`SELECT COUNT(*) FROM machines WHERE id=? AND revoked=0`, cfgStr(c, "machine")).Scan(&cnt) != nil || cnt == 0 {
			return "no such machine"
		}
	}
	return ""
}

// machineCmd builds the command one machine-action node sends to one machine: command, timeout, shell, and a plain refusal.
func (s *Server) machineCmd(typ string, c map[string]any, mid, osn string) (cmd string, timeout int, bad string) {
	win, name := strings.EqualFold(osn, "windows"), cfgStr(c, "name")
	op, mode := cfgStr(c, "op"), cfgStr(c, "mode")
	switch typ {
	case "action.compose":
		if win {
			return "", 0, "Deploy stack works on Linux machines only for now"
		}
		cmd, timeout = composeCmd(c)
		return cmd, timeout, ""
	case "action.service":
		timeout = 120
		if cfgStr(c, "kind") == "docker" {
			switch {
			case op != "startup":
				return "docker " + op + " " + name, timeout, ""
			case mode == "automatic":
				return "docker update --restart unless-stopped " + name, timeout, ""
			case mode == "manual":
				return "docker update --restart no " + name, timeout, ""
			case mode == "disabled":
				return "docker update --restart no " + name + "; docker stop " + name, timeout, ""
			}
			return "", 0, "Docker has no delayed start (use Automatic)"
		}
		if win {
			switch {
			case op == "start":
				return "Start-Service -Name '" + name + "'", timeout, ""
			case op == "stop":
				return "Stop-Service -Name '" + name + "' -Force", timeout, ""
			case op == "restart":
				return "Restart-Service -Name '" + name + "' -Force", timeout, ""
			case mode == "delayed":
				return "sc.exe config " + name + " start= delayed-auto", timeout, ""
			}
			return "Set-Service -Name '" + name + "' -StartupType " + strings.ToUpper(mode[:1]) + mode[1:], timeout, ""
		}
		switch {
		case op != "startup":
			return "systemctl " + op + " " + name, timeout, ""
		case mode == "automatic":
			return "systemctl unmask " + name + "; systemctl enable " + name, timeout, ""
		case mode == "manual":
			return "systemctl unmask " + name + "; systemctl disable " + name, timeout, ""
		case mode == "disabled":
			return "systemctl disable " + name + "; systemctl mask " + name, timeout, ""
		}
		return "", 0, "Linux has no delayed start (use Automatic)"
	case "action.power":
		// a short delay so the answer gets back before the machine goes down
		flag, verb := "-r", "reboot"
		if op == "shutdown" {
			flag, verb = "-s", "poweroff"
		}
		if win {
			return "shutdown " + flag + " /t 20 /c \"Tether flow\"; 'going down in 20 s'", 30, ""
		}
		return "nohup sh -c 'sleep 10; systemctl " + verb + "' >/dev/null 2>&1 & echo 'going down in 10 s'", 30, ""
	case "action.wake":
		mac := strings.NewReplacer(":", "", "-", "").Replace(cfgStr(c, "mac"))
		if win {
			return "$m=[byte[]]('" + mac + "' -split '(..)' -ne '' | % {[Convert]::ToByte($_,16)}); $p=[byte[]](@(255)*6+$m*16); $u=New-Object Net.Sockets.UdpClient; $u.EnableBroadcast=$true; $u.Connect([Net.IPAddress]::Broadcast,9); [void]$u.Send($p,$p.Length); $u.Close(); 'magic packet sent'", 30, ""
		}
		return "python3 -c \"import socket;s=socket.socket(2,2);s.setsockopt(1,6,1);s.sendto(b'\\xff'*6+bytes.fromhex('" + mac + "')*16,('255.255.255.255',9));print('magic packet sent')\"", 30, ""
	case "action.updates":
		if op == "docker_pull" {
			if win {
				return "$i=docker inspect -f '{{.Config.Image}}' " + name + "; docker pull $i", 600, ""
			}
			return "docker pull \"$(docker inspect -f '{{.Config.Image}}' " + name + ")\"", 600, ""
		}
		p, _ := s.loadPatches(mid)
		if p == nil || p.Manager == "" || p.Err != "" {
			return "", 0, "no update information for this machine yet (run Check for updates first)"
		}
		cmd, why := installCommand(p, strings.TrimPrefix(op, "install_"))
		return cmd, 600, why
	}
	return "", 0, "unknown step"
}

// startMachineAction runs a service / power / wake / updates node on its machines. A dry run only says what it would do.
func (s *Server) startMachineAction(f flowRow, n flowNode, dry bool) *nodeRun {
	c := n.Cfg
	targets := s.expandTargets(cfgStrs(c, "targets"))
	if len(targets) == 0 {
		if !dry {
			s.flowAlert(f, "global", "no machines (the group is empty or gone)", true)
		}
		return failNode("no machines (the group is empty or gone)")
	}
	label := strings.TrimSpace(strings.TrimPrefix(n.Type, "action.") + " " + cfgStr(c, "op"))
	run := &nodeRun{State: "running", Started: now()}
	for _, mid := range targets {
		name := s.machineName(mid)
		if dry {
			run.Out.Machines = append(run.Out.Machines, machRes{ID: mid, Name: name, State: "would run"})
			continue
		}
		var osn string
		s.db.QueryRow(`SELECT os FROM machines WHERE id=?`, mid).Scan(&osn)
		cmd, to, bad := s.machineCmd(n.Type, c, mid, osn)
		mr := machRes{ID: mid, Name: name, State: "running"}
		switch {
		case bad != "":
			mr.State, mr.Exit, mr.Detail = "refused", -1, bad
		case n.Type == "action.updates" && cfgStr(c, "op") == "check":
			if s.sendPatchCheck(mid) {
				mr.State = "done"
			} else {
				mr.State, mr.Exit, mr.Detail = "refused", -1, "machine is offline"
			}
		default:
			id, code, msg := s.dispatch("flow:"+f.Name, "", mid, cmd, "", to, "flow "+label)
			if code != 200 {
				mr.State, mr.Exit, mr.Detail = "refused", -1, msg
			}
			mr.Cmd = id
		}
		if mr.State == "refused" {
			s.flowAlert(f, mid, mr.Detail, true)
		}
		run.Out.Machines = append(run.Out.Machines, mr)
	}
	if dry {
		r := okNode("ok", fmt.Sprintf("TEST: would %s on %d machine(s)", label, len(targets)))
		r.Out.Machines = run.Out.Machines
		return r
	}
	s.pollNode(f, run, dry) // settles at once when nothing is running (all refused, or a check)
	return run
}

func (s *Server) stateGet(key string) (val, aux string, ok bool) {
	ok = s.db.QueryRow(`SELECT val,aux FROM flow_state WHERE key=?`, key).Scan(&val, &aux) == nil
	return
}
func (s *Server) stateSet(key, val, aux string) {
	s.db.Exec(`INSERT INTO flow_state(key,val,aux) VALUES(?,?,?) ON CONFLICT(key) DO UPDATE SET val=excluded.val,aux=excluded.aux`, key, val, aux)
}

// machineValue reads one machine fact from data the server already has.
func (s *Server) machineValue(mid, what string) string {
	switch what {
	case "online", "offline":
		var seen int64
		s.db.QueryRow(`SELECT last_seen FROM machines WHERE id=?`, mid).Scan(&seen)
		s.mu.Lock()
		l := s.liveState[mid]
		s.mu.Unlock()
		if (l != nil && l.send != nil) || now()-seen < 120 {
			return "up"
		}
		return "down"
	case "booted":
		var data string
		var inv struct{ Boot int64 }
		if s.db.QueryRow(`SELECT data FROM inventory WHERE machine=?`, mid).Scan(&data) == nil && json.Unmarshal([]byte(data), &inv) == nil {
			return strconv.FormatInt(inv.Boot, 10)
		}
	case "reboot_pending":
		if p, _ := s.loadPatches(mid); p != nil && p.Reboot {
			return "yes"
		}
		return "no"
	case "updates_over":
		if p, _ := s.loadPatches(mid); p != nil {
			return strconv.Itoa(p.Pending)
		}
	case "uptime_over":
		s.mu.Lock()
		l := s.liveState[mid]
		s.mu.Unlock()
		if l != nil {
			return strconv.FormatUint(l.stats.Uptime/3600, 10)
		}
	}
	return ""
}

// evalMachine answers an If machine step: ok, the plain text, and true/false.
func (s *Server) evalMachine(c map[string]any) (bool, string) {
	mid, t := cfgStr(c, "machine"), cfgStr(c, "test")
	v, num := s.machineValue(mid, t), cfgInt(c, "value")
	n, _ := strconv.Atoi(v)
	res := false
	switch t {
	case "online":
		res = v == "up"
	case "offline":
		res = v == "down"
	case "reboot_pending":
		res = v == "yes"
	case "updates_over", "uptime_over":
		res = v != "" && n > num
	}
	return res, fmt.Sprintf("%s %s: %v", s.machineName(mid), t, res)
}

// fireFlow starts a run from an event trigger, with the flow's loop guard (5 automatic runs an hour, then it is turned off).
func (s *Server) fireFlow(f flowRow, node, why string) {
	var recent int
	s.db.QueryRow(`SELECT COUNT(*) FROM flow_runs WHERE flow=? AND test=0 AND actor LIKE 'flow:%' AND started>?`, f.ID, now()-3600).Scan(&recent)
	if recent >= 5 {
		s.db.Exec(`UPDATE flows SET enabled=0 WHERE id=?`, f.ID)
		s.db.Exec(`DELETE FROM flow_sched WHERE flow=?`, f.ID)
		s.raise("global", f.Name, cond{Kind: "flowguard:" + f.ID, Label: "flow turned off", Detail: "it fired 5 times in an hour", Firing: true, Known: true}, now())
		return
	}
	s.startFlowRun(f, node, "flow:"+f.Name, false, why) // still running: this firing is skipped
}

// serviceStatusCmd prints running, stopped, failed or missing.
func serviceStatusCmd(c map[string]any, win bool) string {
	n := cfgStr(c, "name")
	switch {
	case cfgStr(c, "kind") == "docker" && win:
		return strings.ReplaceAll(`$s=docker inspect -f '{{.State.Status}} {{.State.ExitCode}}' NAME 2>$null; if(-not $s){'missing'}elseif($s -like 'running*'){'running'}elseif($s -eq 'exited 0'){'stopped'}elseif($s -like 'exited*' -or $s -like 'dead*'){'failed'}else{'stopped'}`, "NAME", n)
	case cfgStr(c, "kind") == "docker":
		return strings.ReplaceAll(`s=$(docker inspect -f '{{.State.Status}} {{.State.ExitCode}}' NAME 2>/dev/null); case "$s" in running*) echo running;; "") echo missing;; "exited 0") echo stopped;; exited*|dead*) echo failed;; *) echo stopped;; esac`, "NAME", n)
	case win:
		return strings.ReplaceAll(`$s=Get-Service -Name 'NAME' -ErrorAction SilentlyContinue; if(-not $s){'missing'}elseif($s.Status -eq 'Running'){'running'}else{'stopped'}`, "NAME", n)
	}
	return strings.ReplaceAll(`s=$(systemctl is-active NAME 2>/dev/null); case "$s" in active) echo running;; failed) echo failed;; "") echo missing;; *) echo stopped;; esac`, "NAME", n)
}

// pollFlowTriggers watches machine and service state for event triggers in every enabled flow. The first look at a
// machine only records a baseline, so turning a flow on never fires it for something that was already true.
func (s *Server) pollFlowTriggers() {
	var ids []string
	rows, _ := s.db.Query(`SELECT id FROM flows WHERE enabled=1`)
	for rows != nil && rows.Next() {
		var id string
		rows.Scan(&id)
		ids = append(ids, id)
	}
	if rows != nil {
		rows.Close()
	}
	for _, id := range ids {
		f, ok := s.loadFlow(id)
		var d flowDoc
		if !ok || json.Unmarshal([]byte(f.Doc), &d) != nil {
			continue
		}
		for _, n := range d.Nodes {
			if inList(n.Type, "trigger.disk", "trigger.alert", "trigger.agent") {
				s.pollEventTrigger(f, n)
			}
			if n.Type != "trigger.machine" && n.Type != "trigger.service" {
				continue
			}
			for _, mid := range s.expandTargets(cfgStrs(n.Cfg, "targets")) {
				if n.Type == "trigger.machine" {
					s.pollMachineTrigger(f, n, mid)
				} else {
					s.pollServiceTrigger(f, n, mid)
				}
			}
		}
	}
}

func (s *Server) pollMachineTrigger(f flowRow, n flowNode, mid string) {
	ev, key := cfgStr(n.Cfg, "event"), "m|"+f.ID+"|"+n.ID+"|"+mid
	cur := s.machineValue(mid, ev)
	prev, _, seen := s.stateGet(key)
	if cur == "" || prev == cur {
		return
	}
	s.stateSet(key, cur, "")
	if !seen {
		return
	}
	pn, cn := 0, 0
	pn, _ = strconv.Atoi(prev)
	cn, _ = strconv.Atoi(cur)
	name := s.machineName(mid)
	switch {
	case ev == "online" && cur == "up":
		s.fireFlow(f, n.ID, name+" came online")
	case ev == "offline" && cur == "down":
		s.fireFlow(f, n.ID, name+" went offline")
	case ev == "booted" && cn > pn+60:
		s.fireFlow(f, n.ID, name+" booted")
	case ev == "reboot_pending" && cur == "yes":
		s.fireFlow(f, n.ID, name+" is waiting for a restart")
	}
}

// pollServiceTrigger: every N minutes ask the machine for the service state (a read-only command through dispatch),
// then compare with the last answer. Flapping = 3 changes inside 30 minutes, then quiet for 30 minutes.
func (s *Server) pollServiceTrigger(f flowRow, n flowNode, mid string) {
	key := "s|" + f.ID + "|" + n.ID + "|" + mid
	cmdID, nextAt, _ := s.stateGet(key + "|cmd")
	if cmdID != "" {
		var st, out string
		var exit int
		var created int64
		var timeout int
		if s.db.QueryRow(`SELECT state,exit,stdout,created,timeout FROM commands WHERE id=?`, cmdID).Scan(&st, &exit, &out, &created, &timeout) == nil && st == "running" && now()-created <= int64(timeout)+30 {
			return
		}
		s.stateSet(key+"|cmd", "", nextAt)
		if st == "done" && exit == 0 {
			s.serviceSeen(f, n, mid, strings.TrimSpace(strings.SplitN(strings.TrimSpace(out), "\n", 2)[0]))
		}
		return
	}
	if due, _ := strconv.ParseInt(nextAt, 10, 64); now() < due {
		return
	}
	var osn string
	s.db.QueryRow(`SELECT os FROM machines WHERE id=?`, mid).Scan(&osn)
	id, code, _ := s.dispatch("flow:"+f.Name, "", mid, serviceStatusCmd(n.Cfg, strings.EqualFold(osn, "windows")), "", 30, "flow service check")
	if code != 200 { // offline or rate limited: try again next time
		id = ""
	}
	s.stateSet(key+"|cmd", id, strconv.FormatInt(now()+int64(cfgInt(n.Cfg, "every"))*60, 10))
}

func (s *Server) serviceSeen(f flowRow, n flowNode, mid, cur string) {
	if !inList(cur, "running", "stopped", "failed", "missing") {
		return
	}
	key, ev, name := "s|"+f.ID+"|"+n.ID+"|"+mid, cfgStr(n.Cfg, "event"), s.machineName(mid)
	prev, changes, seen := s.stateGet(key)
	if prev == cur {
		return
	}
	var times []string
	for _, x := range strings.Fields(changes) {
		if t, _ := strconv.ParseInt(x, 10, 64); t > now()-1800 {
			times = append(times, x)
		}
	}
	times = append(times, strconv.FormatInt(now(), 10))
	s.stateSet(key, cur, strings.Join(times, " "))
	if !seen {
		return
	}
	what := fmt.Sprintf("%s on %s is %s", cfgStr(n.Cfg, "name"), name, cur)
	switch {
	case ev == "stopped" && cur != "running":
		s.fireFlow(f, n.ID, what)
	case ev == "started" && cur == "running":
		s.fireFlow(f, n.ID, what)
	case ev == "failed" && cur == "failed":
		s.fireFlow(f, n.ID, what)
	case ev == "flapping" && len(times) >= 3:
		s.fireFlow(f, n.ID, fmt.Sprintf("%s on %s keeps changing (%d times in 30 minutes)", cfgStr(n.Cfg, "name"), name, len(times)))
		s.stateSet(key, cur, "") // quiet until it changes 3 more times
	}
}

// Event triggers for disks, alerts, new agents and webhooks. Each one only starts a run through fireFlow, so the
// loop guard, the one-run-at-a-time rule and dispatch's safety checks apply to everything the flow then does.

func init() {
	for _, t := range []string{"trigger.disk", "trigger.alert", "trigger.agent", "trigger.webhook"} {
		flowPorts[t] = []string{"next"}
	}
}

func (s *Server) validateEventTrigger(n flowNode) string {
	c := n.Cfg
	switch n.Type {
	case "trigger.disk":
		if p := cfgInt(c, "pct"); p < 1 || p > 100 {
			return "a Disk trigger needs a percentage from 1 to 100"
		}
		return s.targetsOK(c)
	case "trigger.alert":
		if k := cfgStr(c, "kind"); k != "" && !inList(k, "offline", "disk", "rollback", "outofdate") {
			return "pick which alert starts the flow"
		}
	}
	return ""
}

// pollEventTriggers handles the triggers that watch the whole server (alerts, new agents) and disks.
func (s *Server) pollEventTrigger(f flowRow, n flowNode) {
	key := "e|" + f.ID + "|" + n.ID
	switch n.Type {
	case "trigger.disk":
		for _, mid := range s.expandTargets(cfgStrs(n.Cfg, "targets")) {
			s.mu.Lock()
			l := s.liveState[mid]
			var disks []proto.Disk
			if l != nil {
				disks = append(disks, l.stats.Disks...)
			}
			s.mu.Unlock()
			if l == nil {
				continue
			}
			cur, worst := "under", ""
			for _, d := range s.visibleDisks(mid, disks) {
				if d.Total > 0 && int64(d.Used*100/d.Total) >= int64(cfgInt(n.Cfg, "pct")) {
					cur, worst = "over", fmt.Sprintf("%s is %d%% full", d.Mount, d.Used*100/d.Total)
					break
				}
			}
			prev, _, seen := s.stateGet(key + "|" + mid)
			s.stateSet(key+"|"+mid, cur, "")
			if seen && prev == "under" && cur == "over" {
				s.fireFlow(f, n.ID, s.machineName(mid)+": "+worst)
			}
		}
	case "trigger.alert":
		var max int64
		s.db.QueryRow(`SELECT COALESCE(MAX(id),0) FROM alert_log`).Scan(&max)
		prev, _, seen := s.stateGet(key)
		s.stateSet(key, strconv.FormatInt(max, 10), "")
		if !seen {
			return
		}
		last, _ := strconv.ParseInt(prev, 10, 64)
		rows, err := s.db.Query(`SELECT kind,msg FROM alert_log WHERE id>? AND id<=? ORDER BY id`, last, max)
		for err == nil && rows.Next() {
			var kind, msg string
			rows.Scan(&kind, &msg)
			// a flow's own failures (flow:, flowguard:) never start flows, and recoveries are not alerts
			if strings.HasPrefix(kind, "flow") || strings.Contains(msg, " recovered - ") || (cfgStr(n.Cfg, "kind") != "" && kind != cfgStr(n.Cfg, "kind")) {
				continue
			}
			rows.Close()
			s.fireFlow(f, n.ID, msg)
			return
		}
		if rows != nil {
			rows.Close()
		}
	case "trigger.agent":
		var max int64
		s.db.QueryRow(`SELECT COALESCE(MAX(rowid),0) FROM machines`).Scan(&max)
		prev, _, seen := s.stateGet(key)
		s.stateSet(key, strconv.FormatInt(max, 10), "")
		if !seen {
			return
		}
		last, _ := strconv.ParseInt(prev, 10, 64)
		var name string
		if s.db.QueryRow(`SELECT name FROM machines WHERE rowid>? AND revoked=0 ORDER BY rowid LIMIT 1`, last).Scan(&name) == nil {
			s.fireFlow(f, n.ID, "new agent "+name)
		}
	}
}

var hookCalls = struct {
	sync.Mutex
	at map[string][]int64
}{at: map[string][]int64{}}

// hookAllowed: 10 calls a minute per webhook.
func hookAllowed(hash string) bool {
	hookCalls.Lock()
	defer hookCalls.Unlock()
	var keep []int64
	for _, t := range hookCalls.at[hash] {
		if t > now()-60 {
			keep = append(keep, t)
		}
	}
	ok := len(keep) < 10
	if ok {
		keep = append(keep, now())
	}
	hookCalls.at[hash] = keep
	return ok
}

// handleHook is the public webhook door: a long random token in the URL, only its hash is stored, nothing echoed back.
func (s *Server) handleHook(w http.ResponseWriter, r *http.Request) {
	ip, h := clientIP(r), hashToken(r.PathValue("token"))
	if s.locked("hook:" + ip) {
		http.Error(w, "too many attempts", http.StatusTooManyRequests)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	ref, _, ok := s.stateGet("whh|" + h)
	parts := strings.SplitN(ref, "|", 2)
	if !ok || len(parts) != 2 {
		s.fail("hook:" + ip)
		http.Error(w, "not found", 404)
		return
	}
	if !hookAllowed(h) {
		http.Error(w, "too many calls", http.StatusTooManyRequests)
		return
	}
	f, fok := s.loadFlow(parts[0])
	if !fok || !f.Enabled || !strings.Contains(f.Doc, `"trigger.webhook"`) {
		http.Error(w, "not found", 404)
		return
	}
	var d flowDoc
	json.Unmarshal([]byte(f.Doc), &d)
	for _, n := range d.Nodes {
		if n.ID == parts[1] && n.Type == "trigger.webhook" {
			s.fireFlow(f, n.ID, "webhook")
			writeJSON(w, 200, map[string]bool{"ok": true})
			return
		}
	}
	http.Error(w, "not found", 404)
}

// handleHookToken makes (or replaces) the webhook token of one trigger node; DELETE-style revoke is op=revoke.
func (s *Server) handleHookToken(w http.ResponseWriter, r *http.Request) {
	f, ok := s.loadFlow(r.PathValue("id"))
	node := r.PathValue("node")
	if !ok || !flowIDRe.MatchString(node) || !strings.Contains(f.Doc, `"trigger.webhook"`) {
		http.Error(w, "not found", 404)
		return
	}
	k := "wh|" + f.ID + "|" + node
	if old, _, had := s.stateGet(k); had && old != "" {
		s.db.Exec(`DELETE FROM flow_state WHERE key=?`, "whh|"+old)
	}
	if r.URL.Query().Get("op") == "revoke" {
		s.db.Exec(`DELETE FROM flow_state WHERE key=?`, k)
		s.audit(user(r), "flow.webhook.revoke", f.Name, clientIP(r))
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	tok := randToken(24)
	s.stateSet(k, hashToken(tok), "")
	s.stateSet("whh|"+hashToken(tok), f.ID+"|"+node, "")
	s.audit(user(r), "flow.webhook.new", f.Name, clientIP(r))
	writeJSON(w, 200, map[string]string{"path": "/api/hook/" + tok}) // shown once; only the hash is kept
}
