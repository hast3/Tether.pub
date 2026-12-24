package server

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

// Veeam status: Tether runs read-only Veeam PowerShell (Get-VBR*) on the Veeam machine through its
// agent, every 15 minutes. It never starts or changes a job and needs no Veeam login or REST service.

type veeamItem struct {
	Job    string `json:"job"`
	Result string `json:"result"` // the job's last result: Success, Warning, Failed, None
	Newest int64  `json:"newest"` // newest restore point of this machine, unix seconds
	Days   [7]string // last 7 days, oldest first, today last: "ok", "warn", "bad" or "" (no backup)
	pt     [7]int64  // newest restore point per day, to tell a retried failure from a real one
	Live   string    // this machine's task in a running job: "run" (Pct), "wait", "ok", "warn", "bad"; "" = no running job
	Pct    int
	LiveAt int64 // when a finished task ended, unix seconds
}

// veeamDay: how many calendar days ago (server time zone) a time was; -1 when outside the last 7 days.
func veeamDay(t, nowT int64) int {
	y, m, d := time.Unix(nowT, 0).Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, time.Local)
	y, m, d = time.Unix(t, 0).Date()
	n := int(today.Sub(time.Date(y, m, d, 0, 0, 0, 0, time.Local)).Hours()/24 + 0.5)
	if t == 0 || n < 0 || n > 6 {
		return -1
	}
	return n
}

// rank: a worse colour wins when one day has several results.
func veeamWorse(a, b string) string {
	r := map[string]int{"": 0, "ok": 1, "warn": 2, "bad": 3}
	if r[b] > r[a] {
		return b
	}
	return a
}

// veeamRepo: where Veeam keeps its backups (path on Host; sizes in bytes, 0 when Veeam has not measured).
type veeamRepo struct {
	Name, Path, Host, Type string
	Cap, Free              int64
}

type veeamData struct {
	name    string // its machine name
	repos   []veeamRepo
	machine string               // Tether machine id of the Veeam server
	at      int64                // last poll (0 = never)
	err     string               // why the last poll failed ("" = fine)
	busy    bool                 // a job is running: poll every minute instead of every 15
	items   map[string]veeamItem // machine name by veeamKey -> newest restore point and its job
}

// veeamKey: lower case, without the domain part, so "PC-A.lan" and "pc-a" are the same machine.
func veeamKey(n string) string {
	n, _, _ = strings.Cut(strings.ToLower(n), ".")
	return n
}

// aliasKey finds a machine's entry in m: its own name, else the same name with the TETHER_VM_NAME_PREFIX
// (e.g. "lab-") added or removed, but only when that gives exactly one entry ("web" finds the VM "LAB-WEB").
func aliasKey[T any](m map[string]T, name string) (string, bool) {
	k := veeamKey(name)
	if _, ok := m[k]; ok {
		return k, true
	}
	p := strings.ToLower(strings.TrimSpace(os.Getenv("TETHER_VM_NAME_PREFIX")))
	if p == "" {
		return "", false
	}
	a, b := p+k, strings.TrimPrefix(k, p)
	_, okA := m[a]
	_, okB := m[b]
	if okA != (okB && b != k) {
		if okA {
			return a, true
		}
		return b, true
	}
	return "", false
}

var lastCfg, lastItems string

const veeamEvery, veeamEveryBusy = 15 * time.Minute, time.Minute

// veeamScript prints one JSON object: jobs, newest restore point per machine and day, and the job runs
// that matter (every non-Success run in 8 days plus each job's newest run).
const veeamScript = `$ErrorActionPreference='Stop'
Import-Module Veeam.Backup.PowerShell -DisableNameChecking -WarningAction SilentlyContinue
function T($d){[int64]([DateTimeOffset]$d).ToUnixTimeSeconds()}
$since=(Get-Date).AddDays(-8)
$jobs=@(Get-VBRJob | %{@{id=[string]$_.Id;name=$_.Name}})
try{$jobs+=@(Get-VBRComputerBackupJob | %{@{id=[string]$_.Id;name=$_.Name}})}catch{}
$all=@(Get-VBRBackupSession | ?{$_.CreationTime -ge $since})
$live=@(try{$all | ?{!$_.IsCompleted} | %{$j=[string]$_.JobId;foreach($t in $_.GetTaskSessions()){$st=[string]$t.Status;$e=0;if($st -in 'Success','Warning','Failed'){$e=T $t.Progress.StopTimeLocal};@{job=$j;name=$t.Name;status=$st;pct=[int]$t.Progress.Percents;end=$e}}}}catch{})
$sess=@($all | sort CreationTime -Descending | group JobId | %{$g=$_.Group;$first=$true;foreach($x in $g){if($first -or [string]$x.Result -ne 'Success'){foreach($t in $x.GetTaskSessions()){@{job=[string]$x.JobId;time=(T $x.CreationTime);name=$t.Name;status=[string]$t.Status}}};$first=$false}})
$pts=@(Get-VBRBackup | %{$b=$_;Get-VBRRestorePoint -Backup $b | group Name | %{$s=@($_.Group | sort CreationTime -Descending);$k=@($s | ?{$_.CreationTime -ge $since} | group {$_.CreationTime.Date} | %{$_.Group[0]});if(!$k){$k=@($s[0])};foreach($r in $k){@{name=$r.Name;time=(T $r.CreationTime);job=[string]$b.JobId}}}})
$repos=@(try{Get-VBRBackupRepository | %{$c=$null;try{$c=$_.GetContainer()}catch{};@{name=$_.Name;path=[string]$_.Path;host=[string]$_.Host.Name;type=[string]$_.Type;cap=[int64]$(try{$c.CachedTotalSpace.InBytes}catch{0});free=[int64]$(try{$c.CachedFreeSpace.InBytes}catch{0})}}}catch{})
$srv=@(try{Get-VBRServer | %{@{name=$_.Name;type=[string]$_.Type}}}catch{})
$cfg=@(try{Get-VBRConfigurationBackupJob | %{@{enabled=[bool]$_.Enabled;repo=[string]$_.Repository;last=[string]$_.LastResult;state=[string]$_.LastState;keep=[int]$_.RestorePointsToKeep}}}catch{@{err=[string]$_}})
@{jobs=$jobs;sessions=$sess;points=$pts;repos=$repos;servers=$srv;live=$live;config=$cfg} | ConvertTo-Json -Depth 4 -Compress`

// veeamRead runs veeamScript on the Veeam machine through its agent and returns what it printed.
func (s *Server) veeamRead(mid string) (string, error) {
	id, code, msg := s.dispatch("tether-veeam", "", mid, veeamScript, "", 120, "veeam status read")
	if code != 200 {
		return "", fmt.Errorf("cannot ask the Veeam machine: %s", msg)
	}
	for i := 0; i < 140; i++ {
		time.Sleep(time.Second)
		var state, so, se, detail string
		var exit int
		if s.db.QueryRow(`SELECT state,exit,stdout,stderr,detail FROM commands WHERE id=?`, id).Scan(&state, &exit, &so, &se, &detail) != nil {
			return "", fmt.Errorf("lost the Veeam answer")
		}
		if state == "running" {
			continue
		}
		s.db.Exec(`DELETE FROM commands WHERE id=?`, id) // a poll every 15 min must not fill the machine's command list
		if state != "done" || exit != 0 {
			return "", fmt.Errorf("Veeam PowerShell failed: %s", short(strings.TrimSpace(se+" "+detail+" "+so), 200))
		}
		return so, nil
	}
	return "", fmt.Errorf("no answer from the Veeam machine")
}

// veeamPoll turns veeamScript's JSON into the newest restore point and 7 days of dots per machine.
func veeamPoll(out string) (map[string]veeamItem, []veeamRepo, bool, error) {
	i := strings.Index(out, "{")
	var d struct {
		Jobs     []struct{ ID, Name string }
		Sessions []struct {
			Name, Status string // one machine's task in a job run
			Time         int64
		}
		Live []struct {
			Name, Status string
			Pct          int
			End          int64
		}
		Repos   []veeamRepo
		Servers []struct{ Name, Type string }
		Config  []map[string]any // Veeam's own configuration backup; only logged when it changes
		Points []struct {
			Name string
			Time int64
			Job  string
		}
	}
	if i < 0 || json.Unmarshal([]byte(out[i:]), &d) != nil {
		return nil, nil, false, fmt.Errorf("Veeam PowerShell gave an answer Tether cannot read (%d bytes, the agent keeps only 20000): %s", len(out), short(out, 100))
	}
	jobName := map[string]string{}
	for _, j := range d.Jobs {
		jobName[j.ID] = j.Name
	}
	if c := fmt.Sprint(d.Config); c != lastCfg {
		lastCfg = c
		log.Printf("veeam config backup: %s", c)
	}
	items := map[string]veeamItem{}
	for _, p := range d.Points {
		k := veeamKey(p.Name)
		it := items[k]
		if p.Time > it.Newest {
			name := jobName[p.Job]
			if name == "" {
				name = "(unknown job)"
			}
			it.Job, it.Newest = name, p.Time
		}
		if n := veeamDay(p.Time, now()); n >= 0 {
			it.Days[6-n] = "ok" // a restore point exists that day
			it.pt[6-n] = max(it.pt[6-n], p.Time)
		}
		items[k] = it
	}
	// Result and dots come from each machine's own task in a run, not the whole job's result: one
	// machine failing or warning must not colour the other machines in the same job.
	latest, cur := map[string]int64{}, map[string]string{}
	res := map[string]string{"ok": "Success", "warn": "Warning", "bad": "Failed"}
	for _, x := range d.Sessions {
		k := veeamKey(x.Name)
		lvl := map[string]string{"Success": "ok", "Warning": "warn", "Failed": "bad"}[x.Status] // not queued or running
		it, ok := items[k]
		if !ok || lvl == "" {
			continue
		}
		cl := lvl
		if cl == "bad" && it.Newest > x.Time { // a newer restore point exists: the retry worked
			cl = "ok"
		}
		if x.Time > latest[k] || x.Time == latest[k] && veeamWorse(cur[k], cl) == cl {
			latest[k], cur[k], it.Result = x.Time, cl, res[cl]
		}
		if n := veeamDay(x.Time, now()); n >= 0 && lvl != "ok" && !(lvl == "bad" && it.pt[6-n] > x.Time) {
			it.Days[6-n] = veeamWorse(it.Days[6-n], lvl)
		}
		items[k] = it
	}
	if c := fmt.Sprint(items); c != lastItems { // when a machine's result or dots change
		lastItems = c
		log.Printf("veeam machines: %s", c)
	}
	for _, x := range d.Live { // the running job's per-machine task, shown on today's dot
		k := veeamKey(x.Name)
		it, ok := items[k]
		if !ok { // shortcut: a machine with no restore point yet gets no live dot, add one if new VMs matter
			continue
		}
		it.Live, it.Pct, it.LiveAt = map[string]string{"Success": "ok", "Warning": "warn", "Failed": "bad", "InProgress": "run"}[x.Status], x.Pct, x.End
		if it.Live == "" {
			it.Live = "wait"
		}
		if it.Live == "ok" || it.Live == "warn" || it.Live == "bad" {
			it.Days[6] = veeamWorse(it.Days[6], it.Live)
		}
		items[k] = it
	}
	return items, d.Repos, len(d.Live) > 0, nil
}

func (s *Server) pollVeeam() {
	var id, name string
	var err error
	if s.db.QueryRow(`SELECT id,name FROM machines WHERE revoked=0 AND lower(name) LIKE '%veeam%' ORDER BY name LIMIT 1`).Scan(&id, &name) != nil {
		err = fmt.Errorf("no machine with \"veeam\" in its name is in Tether")
	}
	d := veeamData{machine: id, name: name, at: now()}
	if err == nil {
		read := s.veeamExec
		if read == nil {
			read = s.veeamRead
		}
		var out string
		if out, err = read(id); err == nil {
			d.items, d.repos, d.busy, err = veeamPoll(out)
		}
	}
	if !s.pollConfirmed("veeam", err != nil) { // one failed read keeps the last good answer, like the NAS polls
		log.Printf("veeam poll: one failed read ignored: %v", err)
		return
	}
	if err != nil {
		d.err = err.Error()
	}
	if old := s.veeamSnap(); d.err != old.err || old.at == 0 { // log only when the answer changes
		log.Printf("veeam poll: err=%q items=%d repos=%+v", d.err, len(d.items), d.repos)
	}
	s.mu.Lock()
	s.veeam = d
	s.mu.Unlock()
}

func (s *Server) veeamInterval() time.Duration {
	if s.veeamSnap().busy {
		return veeamEveryBusy
	}
	return veeamEvery
}

func (s *Server) veeamSnap() veeamData {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.veeam
}

// veeamView is what a machine's card and Backups tab show; nil when Veeam is not set up at all.
func (s *Server) veeamView(d veeamData, name string, t int64) map[string]any {
	if d.at == 0 {
		return nil
	}
	if d.err != "" {
		return map[string]any{"level": "bad", "err": d.err}
	}
	key, ok := aliasKey(d.items, name)
	it := d.items[key]
	if !ok {
		return map[string]any{"level": "", "none": true, "repos": d.reposFor(name)}
	}
	lim := s.settingInt("backup_max_hours") * 3600
	age := t - it.Newest
	level := "ok"
	switch {
	case it.Result == "Failed" || it.Newest == 0 || age > lim:
		level = "bad"
	case it.Result == "Warning" || age > lim*3/4:
		level = "warn"
	}
	return map[string]any{"level": level, "job": it.Job, "result": it.Result, "newest": it.Newest, "days": it.Days, "live": it.Live, "pct": it.Pct, "liveAt": it.LiveAt, "at": d.at, "maxHours": s.settingInt("backup_max_hours"), "repos": d.reposFor(name)}
}

// veeamReason says in plain words why the Backups page has no Veeam data; "" when it has some.
func (s *Server) veeamReason(d veeamData) string {
	switch {
	case d.at == 0:
		return "Tether has not read Veeam yet: the first read comes about a minute after Tether starts. Refresh shortly."
	case d.err != "":
		return "The last Veeam read failed: " + d.err
	case s.backupOmitted(d.machine):
		return d.name + " is on the backup omit list, so its Veeam data is hidden. Remove it from the omit list in Settings."
	}
	return ""
}

func (s *Server) handleVeeamState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]string{"reason": s.veeamReason(s.veeamSnap())})
}

// reposFor: the backup repositories, shown on the Veeam machine only.
func (d veeamData) reposFor(name string) []veeamRepo {
	if veeamKey(name) != veeamKey(d.name) {
		return nil
	}
	return d.repos
}

// veeamConds: a machine in a Veeam job is bad when its last run failed or its newest restore point is
// too old; the Veeam server itself is bad when it cannot be asked.
func (s *Server) veeamConds(id, name string, t int64) []cond {
	d := s.veeamSnap()
	var out []cond
	if d.at == 0 {
		return nil
	}
	if id == d.machine {
		c := cond{Kind: "veeam-api", Label: "Veeam cannot be asked for backup status", Known: true, Detail: "answering"}
		if d.err != "" {
			c.Firing, c.Detail = true, d.err
		}
		out = append(out, c)
	}
	if v := s.veeamView(d, name, t); d.err == "" && v != nil && v["job"] != nil {
		c := cond{Kind: "veeam", Label: fmt.Sprintf("Veeam: last run failed or newest backup older than %d h", s.settingInt("backup_max_hours")), Known: true,
			Detail: fmt.Sprintf("%v, %v, newest %s old", v["job"], v["result"], fmtAge(t-v["newest"].(int64)))}
		c.Firing = v["level"] == "bad"
		out = append(out, c)
	}
	return out
}
