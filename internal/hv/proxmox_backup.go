package hv

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Proxmox backup status (docs/proxmox-backup-spec.md): newest restore point per VM from the backup storages
// (this also covers a Proxmox Backup Server added as a storage) plus the last vzdump run from task history.
// Every call is a GET; nothing is written to Proxmox.

// BackupItem is one VM or container. Result: Success, Warning, Failed or "" (no run seen). Days: the last 7 days,
// oldest first: "ok" restore point, "warn", "bad" or "" (nothing).
type BackupItem struct {
	VMID    int       `json:"vmid"`
	Name    string    `json:"name"`
	Node    string    `json:"node"`
	Where   string    `json:"where"`  // storage that holds the newest restore point
	Newest  int64     `json:"newest"` // unix seconds, 0 = none found
	Result  string    `json:"result"`
	LastRun int64     `json:"lastRun"`
	Days    [7]string `json:"days"`
}

type BackupResult struct {
	Items    []BackupItem `json:"items"`
	Storages []string     `json:"storages"` // backup storages that were read
	Notes    []string     `json:"notes"`    // things that make the answer less sure ("cannot tell" cases)
}

// BackupReader is implemented by a provider that can report backups.
type BackupReader interface {
	Backups(ctx context.Context, now time.Time) (BackupResult, error)
}

func (p *proxmox) baseURL() string {
	base := p.c.Host
	if !strings.Contains(base, "://") {
		base = "https://" + base
	}
	if !strings.Contains(base[strings.Index(base, "://")+3:], ":") {
		base = strings.TrimRight(base, "/") + ":8006"
	}
	return strings.TrimRight(base, "/")
}

// get returns the "data" part of a Proxmox answer.
func (p *proxmox) get(ctx context.Context, path string, out any) error {
	req, _ := http.NewRequestWithContext(ctx, "GET", p.baseURL()+"/api2/json"+path, nil)
	req.Header.Set("Authorization", "PVEAPIToken="+p.c.User+"="+p.c.Secret)
	cl := &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: p.c.Insecure}}}
	resp, err := cl.Do(req)
	if err != nil {
		return errText(err, p.c.Secret)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return fmt.Errorf("Proxmox refused the API token (%d) for %s: it needs the PVEAuditor role on path /", resp.StatusCode, strings.SplitN(path, "?", 2)[0])
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("Proxmox answered %d for %s", resp.StatusCode, strings.SplitN(path, "?", 2)[0])
	}
	var w struct{ Data json.RawMessage }
	if err := json.Unmarshal(body, &w); err != nil {
		return fmt.Errorf("not a Proxmox answer: %v", err)
	}
	return json.Unmarshal(w.Data, out)
}

// pveDay: calendar days ago (server time zone) of t, -1 outside the last 7 days.
func pveDay(t, now int64) int {
	y, m, d := time.Unix(now, 0).Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, time.Local)
	y, m, d = time.Unix(t, 0).Date()
	n := int(today.Sub(time.Date(y, m, d, 0, 0, 0, 0, time.Local)).Hours()/24 + 0.5)
	if t == 0 || n < 0 || n > 6 {
		return -1
	}
	return n
}

var (
	logDone = regexp.MustCompile(`Finished Backup of (?:VM|CT) (\d+)`)
	logFail = regexp.MustCompile(`Backup of (?:VM|CT) (\d+) failed`)
	// A finished task never changes, so its per-guest outcome is read once.
	logCache = struct {
		sync.Mutex
		m map[string]map[int]string
	}{m: map[string]map[int]string{}}
)

// parseVzdumpLog: guest id -> Success / Failed from a multi-guest vzdump log.
func parseVzdumpLog(lines []string) map[int]string {
	out := map[int]string{}
	for _, l := range lines {
		if m := logFail.FindStringSubmatch(l); m != nil {
			n, _ := strconv.Atoi(m[1])
			out[n] = "Failed"
		} else if m := logDone.FindStringSubmatch(l); m != nil {
			n, _ := strconv.Atoi(m[1])
			if out[n] != "Failed" {
				out[n] = "Success"
			}
		}
	}
	return out
}

func taskResult(status string) string {
	switch {
	case status == "OK":
		return "Success"
	case strings.HasPrefix(status, "WARNINGS"):
		return "Warning"
	}
	return "Failed"
}

type pveRun struct {
	t      int64
	result string
}

func (p *proxmox) Backups(ctx context.Context, now time.Time) (BackupResult, error) {
	var res []struct {
		Type, Node, Name, Status, Storage, Content string
		VMID                                       int
		Template                                   int
		Shared                                     int
	}
	if err := p.get(ctx, "/cluster/resources", &res); err != nil {
		return BackupResult{}, err
	}
	var r BackupResult
	items := map[int]*BackupItem{}
	var nodes []string
	type stor struct{ name, node string }
	var stores []stor
	seen := map[string]bool{}
	for _, d := range res {
		switch d.Type {
		case "node":
			if d.Status == "online" {
				nodes = append(nodes, d.Node)
			}
		case "qemu", "lxc":
			if d.Template != 1 && d.VMID > 0 {
				items[d.VMID] = &BackupItem{VMID: d.VMID, Name: d.Name, Node: d.Node}
			}
		case "storage":
			// a shared storage (NFS, PBS) is listed once per node: read it from the first online node only
			if strings.Contains(d.Content, "backup") && d.Status == "available" && !seen[d.Storage] {
				seen[d.Storage] = true
				stores = append(stores, stor{d.Storage, d.Node})
			}
		}
	}
	if len(nodes) == 0 {
		return r, fmt.Errorf("Proxmox gave the token an empty list: give the API token itself the PVEAuditor role on path /")
	}
	nowU := now.Unix()
	for _, st := range stores {
		var c []struct {
			VMID  int
			Ctime int64
		}
		if err := p.get(ctx, "/nodes/"+url.PathEscape(st.node)+"/storage/"+url.PathEscape(st.name)+"/content?content=backup", &c); err != nil {
			r.Notes = append(r.Notes, "Could not read backup storage "+st.name+": "+err.Error())
			continue
		}
		r.Storages = append(r.Storages, st.name)
		for _, e := range c {
			it := items[e.VMID] // a backup of a VM that no longer exists is ignored
			if it == nil {
				continue
			}
			if e.Ctime > it.Newest {
				it.Newest, it.Where = e.Ctime, st.name
			}
			if n := pveDay(e.Ctime, nowU); n >= 0 {
				it.Days[6-n] = "ok"
			}
		}
	}
	// last run per guest from the vzdump task history
	last, seenTasks := map[int]pveRun{}, 0
	for _, node := range nodes {
		var tasks []struct {
			UPID, ID, Status string
			Start            int64 `json:"starttime"`
			End              int64 `json:"endtime"`
		}
		q := fmt.Sprintf("/nodes/%s/tasks?typefilter=vzdump&source=archive&limit=500&since=%d", url.PathEscape(node), nowU-8*86400)
		if err := p.get(ctx, q, &tasks); err != nil {
			r.Notes = append(r.Notes, "Could not read backup tasks on "+node+": "+err.Error())
			continue
		}
		sort.Slice(tasks, func(i, j int) bool { return tasks[i].Start < tasks[j].Start })
		for _, t := range tasks {
			if t.End == 0 {
				continue // still running
			}
			seenTasks++
			per := map[int]string{}
			if id, err := strconv.Atoi(t.ID); err == nil {
				per[id] = taskResult(t.Status)
			} else {
				logCache.Lock()
				per, ok := logCache.m[t.UPID]
				logCache.Unlock()
				if !ok {
					var lg []struct{ T string }
					if err := p.get(ctx, "/nodes/"+url.PathEscape(node)+"/tasks/"+url.PathEscape(t.UPID)+"/log?limit=5000", &lg); err != nil {
						r.Notes = append(r.Notes, "Could not read a backup log on "+node+": "+err.Error())
						continue
					}
					lines := make([]string, len(lg))
					for i, l := range lg {
						lines[i] = l.T
					}
					per = parseVzdumpLog(lines)
					logCache.Lock()
					logCache.m[t.UPID] = per
					logCache.Unlock()
				}
				applyRun(items, last, per, t.End, t.Status)
				continue
			}
			applyRun(items, last, per, t.End, t.Status)
		}
	}
	if len(stores) > 0 && seenTasks == 0 {
		r.Notes = append(r.Notes, "No backup runs are visible. If backups do run here, the token is missing Sys.Audit (PVEAuditor on path /): Tether cannot tell")
	}
	for id, it := range items {
		if lr, ok := last[id]; ok {
			it.LastRun, it.Result = lr.t, lr.result
			// a failed run only counts while no newer restore point exists
			if lr.result == "Failed" && it.Newest > lr.t {
				it.Result = "Success"
			}
			if n := pveDay(lr.t, nowU); n >= 0 && lr.result != "Success" && it.Days[6-n] != "ok" {
				it.Days[6-n] = map[string]string{"Failed": "bad", "Warning": "warn"}[lr.result]
			}
		}
		r.Items = append(r.Items, *it)
	}
	sort.Slice(r.Items, func(i, j int) bool { return r.Items[i].VMID < r.Items[j].VMID })
	return r, nil
}

// applyRun records one finished task's outcome for each guest in it (a task's overall WARNINGS applies to its guests that succeeded).
func applyRun(items map[int]*BackupItem, last map[int]pveRun, per map[int]string, end int64, status string) {
	for id, rs := range per {
		if items[id] == nil {
			continue
		}
		if rs == "Success" && strings.HasPrefix(status, "WARNINGS") {
			rs = "Warning"
		}
		if end >= last[id].t {
			last[id] = pveRun{end, rs}
		}
	}
}
