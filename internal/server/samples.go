package server

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hast3/tether/internal/proto"
)

// schema2: tracking history, inventory, settings, encrypted credentials, alerts and backup watches.
const schema2 = `
CREATE TABLE IF NOT EXISTS samples(
  machine TEXT NOT NULL, ts INTEGER NOT NULL, cpu REAL NOT NULL, mem REAL NOT NULL, disk REAL NOT NULL, PRIMARY KEY(machine,ts));
CREATE TABLE IF NOT EXISTS inventory(machine TEXT PRIMARY KEY, data TEXT NOT NULL, updated INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS settings(k TEXT PRIMARY KEY, v TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS credentials(
  machine TEXT NOT NULL, name TEXT NOT NULL, user_enc TEXT NOT NULL, secret_enc TEXT NOT NULL, updated INTEGER NOT NULL, PRIMARY KEY(machine,name));
CREATE TABLE IF NOT EXISTS alert_state(machine TEXT NOT NULL, kind TEXT NOT NULL, firing INTEGER NOT NULL, since INTEGER NOT NULL, PRIMARY KEY(machine,kind));
CREATE TABLE IF NOT EXISTS alert_mute(machine TEXT NOT NULL, kind TEXT NOT NULL, until INTEGER NOT NULL, PRIMARY KEY(machine,kind)); -- until = unix time; 0 = until it recovers
CREATE TABLE IF NOT EXISTS alert_log(id INTEGER PRIMARY KEY, ts INTEGER NOT NULL, machine TEXT NOT NULL, kind TEXT NOT NULL, msg TEXT NOT NULL, sent TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS agent_behind(machine TEXT PRIMARY KEY, since INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS scripts(
  id TEXT PRIMARY KEY, name TEXT UNIQUE NOT NULL, descr TEXT NOT NULL DEFAULT '', param TEXT NOT NULL DEFAULT '', risky INTEGER NOT NULL DEFAULT 0,
  linux_shell TEXT NOT NULL DEFAULT 'sh', linux_cmd TEXT NOT NULL DEFAULT '', win_shell TEXT NOT NULL DEFAULT 'powershell', win_cmd TEXT NOT NULL DEFAULT '',
  created INTEGER NOT NULL, updated INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS kb(
  id TEXT PRIMARY KEY, title TEXT NOT NULL, tags TEXT NOT NULL DEFAULT '', machine TEXT NOT NULL DEFAULT '', body TEXT NOT NULL DEFAULT '',
  reviewed INTEGER NOT NULL, author TEXT NOT NULL, created INTEGER NOT NULL, updated INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS backup_watch(
  machine TEXT NOT NULL, path TEXT NOT NULL, newest INTEGER NOT NULL DEFAULT 0, files INTEGER NOT NULL DEFAULT 0,
  err TEXT NOT NULL DEFAULT '', checked INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(machine,path));
`

// settingDefaults are the only keys the Settings page may change.
var settingDefaults = map[string]string{
	"offline_min":      "5",  // alert when a machine has been offline this long
	"disk_pct":         "90", // alert when a disk is this full
	"backup_max_hours": "36", // alert when the newest backup file is older than this
	"retention_days":   "30", // history kept this long
	"agent_old_days":   "3",  // alert when an agent has been out of date this long
	"telegram_chat":    "",   // chat id alerts go to (the bot token is a credential)
	"exec_block":       "",   // machine names where Commands are refused, comma separated
	"hidden_drives":    "",   // "machineid|mount" entries, comma separated: drives hidden on the cards and left out of disk alerts
	"card_layout":      "",   // JSON {g:[fields],m:{machineid:[fields]}}: which parts each Endpoints card shows, and their order
	"backup_omit":     "",  // machine ids left out of backups: no backup dot, info or alerts (set from the Backups tab)
	"patch_ignore":     "",  // machine ids whose pending updates are shown grey, not as warnings (set from the Patching tab)
}

func (s *Server) setting(k string) string {
	var v string
	if s.db.QueryRow(`SELECT v FROM settings WHERE k=?`, k).Scan(&v) == nil {
		return v
	}
	return settingDefaults[k]
}

func (s *Server) settingInt(k string) int64 {
	n, err := strconv.ParseInt(s.setting(k), 10, 64)
	if err != nil {
		n, _ = strconv.ParseInt(settingDefaults[k], 10, 64)
	}
	return n
}

// visibleDisks drops the drives hidden for this machine (setting hidden_drives).
func (s *Server) visibleDisks(id string, ds []proto.Disk) []proto.Disk {
	hid := strings.ReplaceAll(s.setting("hidden_drives"), " ", "")
	if hid == "" {
		return ds
	}
	var out []proto.Disk
	for _, d := range ds {
		if !strings.Contains(","+hid+",", ","+id+"|"+d.Mount+",") {
			out = append(out, d)
		}
	}
	return out
}

// recordSample stores one row per machine per minute (the primary key drops repeats).
func (s *Server) recordSample(id string, st proto.Stats) {
	mem, disk := 0.0, 0.0
	if st.MemTotal > 0 {
		mem = float64(st.MemUsed) / float64(st.MemTotal) * 100
	}
	for _, d := range s.visibleDisks(id, st.Disks) {
		if d.Total > 0 {
			disk = max(disk, float64(d.Used)/float64(d.Total)*100)
		}
	}
	s.db.Exec(`INSERT OR IGNORE INTO samples(machine,ts,cpu,mem,disk) VALUES(?,?,?,?,?)`, id, now()/60*60, st.CPU, mem, disk)
}

// prune drops history past the retention setting.
func (s *Server) prune() {
	s.db.Exec(`DELETE FROM samples WHERE ts<?`, now()-s.settingInt("retention_days")*86400)
	s.db.Exec(`DELETE FROM alert_log WHERE ts<?`, now()-90*86400)
}

// uptimePct is the share of minutes in the window that have a sample, counted from the
// first sample if that is newer than the window. -1 = no data yet.
func (s *Server) uptimePct(id string, window int64) float64 {
	var first sql.NullInt64
	s.db.QueryRow(`SELECT MIN(ts) FROM samples WHERE machine=? AND ts>=?`, id, now()-window).Scan(&first)
	if !first.Valid {
		return -1
	}
	var got int64
	s.db.QueryRow(`SELECT COUNT(*) FROM samples WHERE machine=? AND ts>=?`, id, first.Int64).Scan(&got)
	want := (now()-first.Int64)/60 + 1
	return min(100, float64(got)/float64(want)*100)
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	hours, _ := strconv.Atoi(r.URL.Query().Get("hours"))
	if hours < 1 || hours > 24*30 {
		hours = 24
	}
	bucket := int64(hours) * 3600 / 240 // at most ~240 points per chart
	bucket = max(bucket/60*60, 60)
	rows, err := s.db.Query(`SELECT ts/?*?, AVG(cpu), AVG(mem), MAX(disk) FROM samples WHERE machine=? AND ts>=? GROUP BY 1 ORDER BY 1`,
		bucket, bucket, id, now()-int64(hours)*3600)
	if err != nil {
		http.Error(w, "error", 500)
		return
	}
	defer rows.Close()
	pts := [][]float64{}
	for rows.Next() {
		var ts int64
		var c, m, d float64
		rows.Scan(&ts, &c, &m, &d)
		pts = append(pts, []float64{float64(ts), c, m, d})
	}
	writeJSON(w, 200, map[string]any{"points": pts, "hours": hours, "bucket": bucket,
		"uptime": map[string]float64{"day": s.uptimePct(id, 86400), "week": s.uptimePct(id, 7*86400), "month": s.uptimePct(id, 30*86400)}})
}

func (s *Server) storeInventory(id string, inv *proto.Inventory) {
	b, err := json.Marshal(inv)
	if err != nil {
		return
	}
	s.db.Exec(`INSERT INTO inventory(machine,data,updated) VALUES(?,?,?) ON CONFLICT(machine) DO UPDATE SET data=excluded.data,updated=excluded.updated`, id, string(b), now())
}

func (s *Server) handleInventory(w http.ResponseWriter, r *http.Request) {
	var data string
	var updated int64
	out := map[string]any{"inv": nil, "updated": 0}
	if s.db.QueryRow(`SELECT data,updated FROM inventory WHERE machine=?`, r.PathValue("id")).Scan(&data, &updated) == nil {
		out["inv"], out["updated"] = json.RawMessage(data), updated
		// the agent re-sends inventory only every 6 h, but disks get grown or added: show the live ones
		id := r.PathValue("id")
		s.mu.Lock()
		var live []proto.Disk
		l := s.liveState[id]
		if l != nil {
			live = s.visibleDisks(id, l.stats.Disks)
		}
		s.mu.Unlock()
		var inv map[string]json.RawMessage
		if b, err := json.Marshal(live); l != nil && err == nil && json.Unmarshal([]byte(data), &inv) == nil {
			inv["disks"] = b
			out["inv"] = inv
		}
	}
	writeJSON(w, 200, out)
}

// ---- settings API ----

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{}
	for k := range settingDefaults {
		out[k] = s.setting(k)
	}
	_, out["telegramToken"] = s.credentialSet("global", "telegram-bot-token")
	writeJSON(w, 200, out)
}

func (s *Server) handleSaveSettings(w http.ResponseWriter, r *http.Request) {
	var in map[string]string
	if !readJSON(r, &in) {
		http.Error(w, "bad request", 400)
		return
	}
	ranges := map[string][2]int64{"offline_min": {1, 1440}, "disk_pct": {50, 100}, "backup_max_hours": {1, 24 * 90}, "retention_days": {1, 365}, "agent_old_days": {1, 90}}
	var changed []string
	for k, v := range in {
		if _, ok := settingDefaults[k]; !ok {
			http.Error(w, "unknown setting "+k, 400)
			return
		}
		v = strings.TrimSpace(v)
		if rg, ok := ranges[k]; ok {
			if n, err := strconv.ParseInt(v, 10, 64); err != nil || n < rg[0] || n > rg[1] {
				http.Error(w, k+" must be a number from "+strconv.FormatInt(rg[0], 10)+" to "+strconv.FormatInt(rg[1], 10), 400)
				return
			}
		} else if len(v) > map[bool]int{true: 20000, false: 300}[k == "card_layout"] || strings.ContainsAny(v, "\r\n\x00") {
			http.Error(w, k+" is too long or has line breaks", 400)
			return
		}
		s.db.Exec(`INSERT INTO settings(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, k, v)
		changed = append(changed, k+"="+short(v, 40))
	}
	s.audit(user(r), "settings.change", strings.Join(changed, ", "), clientIP(r))
	s.handleSettings(w, r)
}

// Start runs the background jobs (history pruning, alert checks). Call once after New.
func (s *Server) Start() {
	go func() {
		s.prune()
		var lastVeeam, lastStorage, lastNetwork time.Time
		for range time.Tick(30 * time.Second) {
			if every := s.veeamInterval(); time.Since(lastVeeam) >= every { // the poll runs inside this loop, so polls never overlap
				lastVeeam = time.Now()
				s.pollVeeam()
			}
			if time.Since(lastStorage) >= storagePollEvery {
				lastStorage = time.Now()
				s.pollStorage()
			}
			if time.Since(lastNetwork) >= networkPollEvery {
				lastNetwork = time.Now()
				s.pollNetwork()
			}
			s.checkAlerts()
			s.runDueAutomations()
			s.advanceFlows()
			s.runDueUpdateWindows()
			if time.Now().Minute() == 0 && time.Now().Second() < 30 {
				s.prune()
			}
		}
	}()
}
