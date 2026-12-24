package storage

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// synology talks to the DSM web API (SYNO.API.Auth, then SYNO.Storage.CGI.Storage load_info, then read-only
// list/get calls for shares, packages, containers, system load, update and UPS). Never changes anything. Credentials go in the POST body, never the URL.
// Probed against a real RS422+ on DSM 7.4 (scratch/2026-12-18-synology). Hyper Backup and Snapshot Replication are not read: not installed there.
type synology struct{ c Config }

// num reads a byte count that DSM sends as a number or as a string.
type num int64

func (n *num) UnmarshalJSON(b []byte) error {
	f, err := strconv.ParseFloat(strings.Trim(string(b), `"`), 64)
	if err != nil {
		f = 0
	}
	*n = num(f)
	return nil
}

func (s *synology) call(ctx context.Context, cl *http.Client, base, cgi string, form url.Values) (json.RawMessage, error) {
	req, _ := http.NewRequestWithContext(ctx, "POST", base+"/webapi/"+cgi, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := cl.Do(req)
	if err != nil {
		return nil, errText(err, s.c.Secret)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("the Synology answered %d (is %s the DSM address and port, normally 5001?)", resp.StatusCode, s.c.Host)
	}
	var out struct {
		Success bool
		Data    json.RawMessage
		Error   struct{ Code int }
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("not a Synology DSM answer: %v", err)
	}
	if !out.Success {
		return nil, fmt.Errorf("%s", synoError(out.Error.Code))
	}
	return out.Data, nil
}

func synoError(code int) string {
	switch code {
	case 400:
		return "Synology refused the login: wrong user name or password"
	case 401:
		return "Synology says that account is disabled"
	case 402:
		return "Synology denied the login (permission, or blocked by its firewall or auto-block)"
	case 403, 404, 406:
		return "That Synology account needs a 2-step verification code, so Tether cannot sign in with it. Use an account without 2-step"
	case 119:
		return "The Synology did not accept the session it just gave (error 119, usually a one-off; Tether asks again)"
	case 105:
		return "That Synology account may not read storage. DSM only gives the storage data to an account in the Administrators group"
	}
	return fmt.Sprintf("the Synology returned error %d", code)
}

func (s *synology) List(ctx context.Context) (Result, error) {
	base := s.c.Host
	if !strings.Contains(base, "://") {
		base = "https://" + base
	}
	if !strings.Contains(base[strings.Index(base, "://")+3:], ":") {
		base = strings.TrimRight(base, "/") + ":5001"
	}
	base = strings.TrimRight(base, "/")
	cl := &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: s.c.Insecure}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	sess := "Tether" + strconv.FormatInt(time.Now().UnixNano(), 36) // own session per poll: one poll logging out must not end another
	d, err := s.call(ctx, cl, base, "auth.cgi", url.Values{"api": {"SYNO.API.Auth"}, "version": {"6"}, "method": {"login"},
		"account": {s.c.User}, "passwd": {s.c.Secret}, "session": {sess}, "format": {"sid"}})
	if err != nil {
		return Result{}, err
	}
	var sid struct{ Sid string }
	if json.Unmarshal(d, &sid) != nil || sid.Sid == "" {
		return Result{}, fmt.Errorf("the Synology login gave no session")
	}
	defer s.call(context.Background(), cl, base, "auth.cgi", url.Values{"api": {"SYNO.API.Auth"}, "version": {"6"}, "method": {"logout"}, "session": {sess}, "_sid": {sid.Sid}})
	d, err = s.call(ctx, cl, base, "entry.cgi", url.Values{"api": {"SYNO.Storage.CGI.Storage"}, "version": {"1"}, "method": {"load_info"}, "_sid": {sid.Sid}})
	if err != nil {
		return Result{}, err
	}
	res, err := parseSynology(d)
	if err != nil {
		return res, err
	}
	// Everything below is a bonus: an API that is missing or refuses this account just leaves its part out.
	get := func(api string, v int, method string, extra url.Values) json.RawMessage {
		f := url.Values{"api": {api}, "version": {strconv.Itoa(v)}, "method": {method}, "_sid": {sid.Sid}}
		for k, x := range extra {
			f[k] = x
		}
		d, err := s.call(ctx, cl, base, "entry.cgi", f)
		if err != nil {
			return nil
		}
		return d
	}
	synoExtras(&res, get)
	return res, nil
}

// synoExtras fills shares, packages, containers and the system block from read-only DSM calls.
func synoExtras(r *Result, get func(api string, v int, method string, extra url.Values) json.RawMessage) {
	if d := get("SYNO.Core.Share", 1, "list", url.Values{"additional": {`["recyclebin","share_quota","encryption"]`}}); d != nil {
		var in struct {
			Shares []struct {
				Name       string
				VolPath    string  `json:"vol_path"`
				Encryption int
				Recycle    bool    `json:"enable_recycle_bin"`
				UsedMB     float64 `json:"share_quota_used"`
			}
		}
		json.Unmarshal(d, &in)
		for _, x := range in.Shares {
			r.Shares = append(r.Shares, Share{Name: x.Name, Volume: strings.TrimPrefix(x.VolPath, "/"), Used: int64(x.UsedMB * 1048576), Recycle: x.Recycle, Encrypted: x.Encryption != 0})
		}
	}
	if d := get("SYNO.Core.Package", 2, "list", url.Values{"additional": {`["status"]`}}); d != nil {
		var in struct {
			Packages []struct {
				ID, Name, Version string
				Additional        struct{ Status string }
			}
		}
		json.Unmarshal(d, &in)
		for _, x := range in.Packages {
			r.Services = append(r.Services, Service{Name: first(x.Name, x.ID), Kind: "package", Version: x.Version, Running: x.Additional.Status == "running"})
		}
	}
	if d := get("SYNO.Docker.Container", 1, "list", url.Values{"limit": {"-1"}, "offset": {"0"}, "type": {"all"}}); d != nil {
		var in struct{ Containers []struct{ Name, Status, Image string } }
		json.Unmarshal(d, &in)
		for _, x := range in.Containers {
			r.Services = append(r.Services, Service{Name: strings.TrimPrefix(x.Name, "/"), Kind: "container", Version: x.Image, Running: x.Status == "running"})
		}
	}
	sys := &System{}
	if d := get("SYNO.Core.System", 3, "info", nil); d != nil {
		var in struct {
			Model string
			FW    string `json:"firmware_ver"`
			Temp  num    `json:"sys_temp"`
			Up    string `json:"up_time"` // hours:minutes:seconds
		}
		json.Unmarshal(d, &in)
		sys.Model, sys.Version, sys.TempC = in.Model, in.FW, int(in.Temp)
		var h, m, sec int64
		fmt.Sscanf(in.Up, "%d:%d:%d", &h, &m, &sec)
		sys.UptimeSec = h*3600 + m*60 + sec
	}
	if d := get("SYNO.Core.System.Utilization", 1, "get", nil); d != nil {
		var in struct {
			CPU struct {
				User num `json:"user_load"`
				Sys  num `json:"system_load"`
			} `json:"cpu"`
			Mem struct {
				Usage num `json:"real_usage"`
			} `json:"memory"`
			Net []struct {
				Device string
				Rx, Tx num
			} `json:"network"`
		}
		json.Unmarshal(d, &in)
		sys.CPUPct, sys.MemPct = int(in.CPU.User+in.CPU.Sys), int(in.Mem.Usage)
		for _, n := range in.Net {
			if n.Device == "total" {
				sys.NetRx, sys.NetTx = int64(n.Rx), int64(n.Tx)
			}
		}
	}
	if d := get("SYNO.Core.CurrentConnection", 1, "list", nil); d != nil {
		var in struct{ Items []json.RawMessage }
		json.Unmarshal(d, &in)
		sys.Connections = len(in.Items)
	}
	if d := get("SYNO.Core.Upgrade.Server", 4, "check", nil); d != nil {
		var in struct{ Update struct{ Available bool } }
		json.Unmarshal(d, &in)
		sys.UpdateWaiting = in.Update.Available
	}
	if d := get("SYNO.Core.ExternalDevice.UPS", 1, "get", nil); d != nil {
		var in struct {
			Enable bool
			Status string
			Charge num
		}
		json.Unmarshal(d, &in)
		if in.Enable && !strings.Contains(in.Status, "unknown") {
			st := strings.ToLower(in.Status)
			sys.UPS = &UPS{Status: in.Status, ChargePct: int(in.Charge), OnBattery: strings.Contains(st, "battery") || strings.HasPrefix(st, "ob")}
		}
	}
	if sys.Model != "" || sys.Version != "" {
		r.System = sys
	}
}

// synoHealth maps a DSM pool or volume status word.
func synoHealth(status string) (string, string) {
	switch strings.ToLower(status) {
	case "normal", "background", "":
		return "ok", ""
	case "crashed", "failed", "deleting":
		return "bad", status
	}
	return "warn", status // degraded, repairing, attention and anything new: look at it
}

func parseSynology(body []byte) (Result, error) {
	type size struct{ Total, Used num }
	var in struct {
		Disks []struct {
			ID, Name, Model, Status string
			SmartStatus             string `json:"smart_status"`
			Temp, Order, NumID      num
			SizeTotal               num  `json:"size_total"`
			BadSector               bool `json:"exceed_bad_sector_thr"`
			LowLife                 bool `json:"below_remain_life_thr"`
		}
		Volumes []struct {
			ID, Status string
			FSType     string `json:"fs_type"`
			PoolPath   string `json:"pool_path"`
			Display    string `json:"display_name"`
			Size       size
		}
		StoragePools []struct {
			ID, Status, Desc string
			DeviceType       string `json:"device_type"`
			Size             size
		} `json:"storagePools"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return Result{}, fmt.Errorf("not a Synology storage answer: %v", err)
	}
	r := Result{Pools: []Pool{}, Volumes: []Volume{}, Disks: []Disk{}}
	for _, p := range in.StoragePools {
		h, d := synoHealth(p.Status)
		r.Pools = append(r.Pools, Pool{Name: first(p.Desc, p.ID), Kind: p.DeviceType, Status: p.Status, Health: h, Detail: d, Total: int64(p.Size.Total), Used: int64(p.Size.Used)})
	}
	for _, v := range in.Volumes {
		h, d := synoHealth(v.Status)
		r.Volumes = append(r.Volumes, Volume{Name: first(v.Display, v.ID), Pool: v.PoolPath, FS: v.FSType, Status: v.Status, Health: h, Detail: d, Total: int64(v.Size.Total), Used: int64(v.Size.Used)})
	}
	for _, k := range in.Disks {
		h, d := "ok", ""
		st, sm := strings.ToLower(k.Status), strings.ToLower(k.SmartStatus)
		switch {
		case st == "crashed" || st == "critical" || sm == "failing" || sm == "critical":
			h, d = "bad", "status "+k.Status+", SMART "+k.SmartStatus
		case st == "warning" || sm == "warning" || k.BadSector || k.LowLife:
			h, d = "warn", "needs a look (status "+k.Status+", SMART "+k.SmartStatus+")"
		case st == "not_use":
			d = "not in a pool"
		}
		slot := int(k.Order) // the NAS's own slot; else num_id; else the number in "Drive 3" / "sata3"
		if slot == 0 {
			slot = int(k.NumID)
		}
		if slot == 0 {
			slot = trailingNum(first(k.Name, k.ID))
		}
		r.Disks = append(r.Disks, Disk{Name: first(k.Name, k.ID), Slot: slot, Model: strings.TrimSpace(k.Model), Health: h, Detail: d, TempC: int(k.Temp), Size: int64(k.SizeTotal)})
	}
	sort.SliceStable(r.Disks, func(i, j int) bool { // numeric slot order; unnumbered disks last, in DSM's order
		a, b := r.Disks[i].Slot, r.Disks[j].Slot
		return a > 0 && (b == 0 || a < b)
	})
	return r, nil
}

func trailingNum(s string) int {
	i := len(s)
	for i > 0 && s[i-1] >= '0' && s[i-1] <= '9' {
		i--
	}
	n, _ := strconv.Atoi(s[i:])
	return n
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
