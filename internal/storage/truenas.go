package storage

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// truenas reads TrueNAS CORE and SCALE over the REST API (/api/v2.0) with an API key sent as a Bearer token.
// Read-only: only GET calls, plus one POST that asks for disk temperatures. Secret is the API key; User is unused.
// UNTESTED on a real box: written from the documented API. Newer SCALE releases are dropping REST for a websocket
// API; if /api/v2.0 answers 404 the error says so.
type truenas struct{ c Config }

// tnum reads a size that TrueNAS sends as a number, a string, or {"parsed": n, ...} (SCALE datasets).
type tnum int64

func (n *tnum) UnmarshalJSON(b []byte) error {
	var o struct{ Parsed json.RawMessage }
	if len(b) > 0 && b[0] == '{' && json.Unmarshal(b, &o) == nil {
		b = o.Parsed
	}
	var x num
	x.UnmarshalJSON(b) // never fails: unreadable means 0
	*n = tnum(x)
	return nil
}

func (t *truenas) get(ctx context.Context, cl *http.Client, base, path string, body any, out any) error {
	method, rd := "GET", io.Reader(nil)
	if body != nil {
		b, _ := json.Marshal(body)
		method, rd = "POST", strings.NewReader(string(b))
	}
	req, _ := http.NewRequestWithContext(ctx, method, base+"/api/v2.0/"+path, rd)
	req.Header.Set("Authorization", "Bearer "+t.c.Secret)
	req.Header.Set("Content-Type", "application/json")
	resp, err := cl.Do(req)
	if err != nil {
		return errText(err, t.c.Secret)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	switch {
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		return fmt.Errorf("TrueNAS refused the API key (create one under the user menu > API Keys; it must belong to an admin user)")
	case resp.StatusCode == 404:
		return fmt.Errorf("TrueNAS has no /api/v2.0/%s (newer SCALE releases removed the REST API)", path)
	case resp.StatusCode/100 == 3:
		return fmt.Errorf("TrueNAS redirected the request: use the https:// address")
	case resp.StatusCode != 200:
		return fmt.Errorf("TrueNAS answered %d for %s", resp.StatusCode, path)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("not a TrueNAS answer for %s: %v", path, err)
	}
	return nil
}

func (t *truenas) List(ctx context.Context) (Result, error) {
	base := t.c.Host
	if !strings.Contains(base, "://") {
		base = "https://" + base
	}
	base = strings.TrimRight(base, "/")
	cl := &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: t.c.Insecure}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var in tnIn
	if err := t.get(ctx, cl, base, "pool", nil, &in.Pools); err != nil {
		return Result{}, err
	}
	if err := t.get(ctx, cl, base, "pool/dataset", nil, &in.Datasets); err != nil {
		return Result{}, err
	}
	if err := t.get(ctx, cl, base, "disk", nil, &in.Disks); err != nil {
		return Result{}, err
	}
	t.get(ctx, cl, base, "alert/list", nil, &in.Alerts) // alerts and temperatures are extras: a failure leaves them out
	var names []string
	for _, d := range in.Disks {
		names = append(names, d.Name)
	}
	t.get(ctx, cl, base, "disk/temperatures", map[string]any{"names": names}, &in.Temps)
	return buildTrueNAS(in), nil
}

type tnIn struct {
	Pools []struct {
		Name, Status string
		Healthy      bool
		Size         tnum
		Allocated    tnum
		Scan         struct{ Function, State string }
	}
	Datasets []struct {
		Name, Type, Pool string
		Used, Available  tnum
	}
	Disks []struct {
		Name, Model, Pool string
		Size              tnum
	}
	Alerts []struct {
		Level, Formatted string
		Dismissed        bool
	}
	Temps map[string]*float64
}

func buildTrueNAS(in tnIn) Result {
	r := Result{Pools: []Pool{}, Volumes: []Volume{}, Disks: []Disk{}}
	for _, p := range in.Pools {
		h, d := "ok", ""
		switch strings.ToUpper(p.Status) {
		case "ONLINE":
			if !p.Healthy {
				h, d = "warn", "online but not healthy"
			}
		case "DEGRADED":
			h, d = "warn", "degraded"
		default:
			h, d = "bad", strings.ToLower(p.Status)
		}
		if strings.EqualFold(p.Scan.State, "SCANNING") {
			h, d = Worse(h, "warn"), strings.TrimSpace(d+" "+strings.ToLower(p.Scan.Function)+" running")
		}
		r.Pools = append(r.Pools, Pool{Name: p.Name, Kind: "zfs", Status: p.Status, Health: h, Detail: d, Total: int64(p.Size), Used: int64(p.Allocated)})
	}
	for _, v := range in.Datasets { // first level under a pool, plus zvols; the pool's own root dataset is the pool row
		if strings.Count(v.Name, "/") != 1 {
			continue
		}
		r.Volumes = append(r.Volumes, Volume{Name: v.Name, Pool: v.Pool, FS: "zfs", Status: "online", Health: "ok", Total: int64(v.Used + v.Available), Used: int64(v.Used)})
	}
	for _, k := range in.Disks {
		d := Disk{Name: k.Name, Model: strings.TrimSpace(k.Model), Health: "ok", Size: int64(k.Size)}
		if k.Pool == "" {
			d.Detail = "not in a pool"
		}
		if t := in.Temps[k.Name]; t != nil {
			d.TempC = int(*t)
		}
		r.Disks = append(r.Disks, d)
	}
	// Alerts: warning and worse, not dismissed. One that names a pool or disk goes on it; the rest become one "TrueNAS alerts" pool row.
	var rest []string
	worst := "ok"
	sort.SliceStable(in.Alerts, func(i, j int) bool { return in.Alerts[i].Formatted < in.Alerts[j].Formatted })
	for _, a := range in.Alerts {
		h := map[string]string{"WARNING": "warn", "ERROR": "bad", "CRITICAL": "bad", "ALERT": "bad", "EMERGENCY": "bad"}[strings.ToUpper(a.Level)]
		if h == "" || a.Dismissed {
			continue
		}
		hit := false
		for i := range r.Pools {
			if strings.Contains(a.Formatted, r.Pools[i].Name) && r.Pools[i].Name != "" {
				r.Pools[i].Health, r.Pools[i].Detail, hit = Worse(r.Pools[i].Health, h), strings.Trim(r.Pools[i].Detail+"; "+short(a.Formatted), "; "), true
			}
		}
		for i := range r.Disks {
			if hasWord(a.Formatted, r.Disks[i].Name) {
				r.Disks[i].Health, r.Disks[i].Detail, hit = Worse(r.Disks[i].Health, h), short(a.Formatted), true
			}
		}
		if !hit {
			rest, worst = append(rest, short(a.Formatted)), Worse(worst, h)
		}
	}
	if len(rest) > 0 {
		r.Pools = append(r.Pools, Pool{Name: "TrueNAS alerts", Status: "alerts", Health: worst, Detail: strings.Join(rest, "; ")})
	}
	return r
}

// hasWord reports whether name appears in s as a whole word (so "da1" does not match "da10").
func hasWord(s, name string) bool {
	if name == "" {
		return false
	}
	for i := 0; ; {
		j := strings.Index(s[i:], name)
		if j < 0 {
			return false
		}
		a, b := i+j, i+j+len(name)
		if (a == 0 || !isAlnum(s[a-1])) && (b == len(s) || !isAlnum(s[b])) {
			return true
		}
		i = a + 1
	}
}

func isAlnum(c byte) bool { return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// short trims an alert text (they can carry HTML-ish line breaks) to one line.
func short(s string) string {
	s = strings.Join(strings.Fields(strings.NewReplacer("<br>", " ", "<br/>", " ").Replace(s)), " ")
	if len(s) > 200 {
		s = strings.ToValidUTF8(s[:200], "") + "…"
	}
	return s
}

