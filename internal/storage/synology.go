package storage

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// synology talks to the DSM web API (SYNO.API.Auth, then SYNO.Storage.CGI.Storage load_info). Read-only:
// the only calls are login, load_info and logout. Credentials go in the POST body, never the URL.
// Untested on a real NAS: written from the DSM API as documented and seen in public clients.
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
	case 105, 119:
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
	d, err := s.call(ctx, cl, base, "auth.cgi", url.Values{"api": {"SYNO.API.Auth"}, "version": {"6"}, "method": {"login"},
		"account": {s.c.User}, "passwd": {s.c.Secret}, "session": {"Tether"}, "format": {"sid"}})
	if err != nil {
		return Result{}, err
	}
	var sid struct{ Sid string }
	if json.Unmarshal(d, &sid) != nil || sid.Sid == "" {
		return Result{}, fmt.Errorf("the Synology login gave no session")
	}
	defer s.call(context.Background(), cl, base, "auth.cgi", url.Values{"api": {"SYNO.API.Auth"}, "version": {"6"}, "method": {"logout"}, "session": {"Tether"}, "_sid": {sid.Sid}})
	d, err = s.call(ctx, cl, base, "entry.cgi", url.Values{"api": {"SYNO.Storage.CGI.Storage"}, "version": {"1"}, "method": {"load_info"}, "_sid": {sid.Sid}})
	if err != nil {
		return Result{}, err
	}
	return parseSynology(d)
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
			Temp                    num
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
		r.Disks = append(r.Disks, Disk{Name: first(k.Name, k.ID), Model: strings.TrimSpace(k.Model), Health: h, Detail: d, TempC: int(k.Temp), Size: int64(k.SizeTotal)})
	}
	return r, nil
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
