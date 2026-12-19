package server

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Nginx Proxy Manager, read-only. NPM has no API key: the login is POST /api/tokens (email + password), then Bearer.
// This client makes that one POST and GET on exactly two lists (npmPaths); nothing else is ever sent to NPM.
// The login (user = email, secret = password) is sealed in the credentials table under machine "npm", name "login" and never returned.
// Unconfirmed on a real NPM (see docs/link-library-design.md): token lifetime, view-only user permissions.

var npmPaths = map[string]bool{"/nginx/certificates": true, "/nginx/proxy-hosts": true}

const (
	npmEvery   = 30 * time.Minute
	npmBackoff = 10 * time.Minute // after a failed login or read, stop retrying so a wrong password cannot lock the NPM user out
)

type npmCert struct {
	ID       int      `json:"id"`
	Provider string   `json:"provider"`
	Name     string   `json:"name"`
	Domains  []string `json:"domains"`
	Expires  int64    `json:"expires"` // unix, 0 = unknown
}

type npmHost struct {
	ID      int      `json:"id"`
	Domains []string `json:"domains"`
	Forward string   `json:"forward"`
	Scheme  string   `json:"scheme"`
	Cert    int      `json:"cert"` // certificate id, 0 = none
	Enabled bool     `json:"enabled"`
}

type npmState struct {
	mu      sync.Mutex
	token   string
	expires time.Time
	certs   []npmCert
	hosts   []npmHost
	checked int64 // last successful read (unix)
	tried   int64 // last attempt (unix)
	fails   int
	err     string
}

type npmCfg struct {
	url, email, pass string
	insecure         bool
}

func (s *Server) npmConfig() (c npmCfg, ok bool) {
	c.url = s.setting("npm_url")
	c.insecure = s.setting("npm_insecure") == "1"
	c.email, c.pass, ok = s.credential("npm", "login")
	return c, ok && c.url != ""
}

func (c npmCfg) client() *http.Client {
	return &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: c.insecure}}}
}

// npmLogin: the only non-GET call.
func (c npmCfg) login() (string, time.Time, error) {
	b, _ := json.Marshal(map[string]string{"identity": c.email, "secret": c.pass, "scope": "user"})
	res, err := c.client().Post(c.url+"/api/tokens", "application/json", bytes.NewReader(b))
	if err != nil {
		return "", time.Time{}, err
	}
	defer res.Body.Close()
	var out struct {
		Token     string `json:"token"`
		Expires   string `json:"expires"`
		Challenge string `json:"challenge_token"`
		Error     struct{ Message string }
	}
	json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out)
	switch {
	case out.Challenge != "":
		return "", time.Time{}, errors.New("this NPM user has two-factor on; Tether needs a view-only user with two-factor off")
	case res.StatusCode != 200 || out.Token == "":
		m := out.Error.Message
		if m == "" {
			m = res.Status
		}
		return "", time.Time{}, errors.New("NPM login refused: " + m)
	}
	exp, err := time.Parse(time.RFC3339, out.Expires)
	if err != nil {
		exp = time.Now().Add(30 * time.Minute) // unknown lifetime: re-login early
	}
	return out.Token, exp, nil
}

func (c npmCfg) get(token, path string) ([]byte, int, error) {
	if !npmPaths[path] {
		return nil, 0, errors.New("path not allowed")
	}
	req, _ := http.NewRequest("GET", c.url+"/api"+path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := c.client().Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	return b, res.StatusCode, nil
}

func npmTime(v string) int64 {
	for _, f := range []string{time.RFC3339, "2006-01-02 15:04:05"} {
		if t, err := time.Parse(f, v); err == nil {
			return t.Unix()
		}
	}
	return 0
}

// npmRead logs in when needed and reads both lists. one=true reads only certificates (the Test button).
func (s *Server) npmRead(one bool) error {
	c, ok := s.npmConfig()
	if !ok {
		return errors.New("NPM is not set up")
	}
	st := &s.npm
	st.mu.Lock()
	defer st.mu.Unlock()
	st.tried = now()
	fetch := func(path string) ([]byte, error) {
		for try := 0; try < 2; try++ {
			if st.token == "" || time.Until(st.expires) < time.Minute {
				t, e, err := c.login()
				if err != nil {
					return nil, err
				}
				st.token, st.expires = t, e
			}
			b, code, err := c.get(st.token, path)
			if err != nil {
				return nil, err
			}
			if code == 401 {
				st.token = ""
				continue
			}
			if code != 200 {
				return nil, fmt.Errorf("NPM answered %d for %s (does the Tether user have view access?)", code, path)
			}
			return b, nil
		}
		return nil, errors.New("NPM keeps refusing the token")
	}
	fail := func(err error) error {
		st.fails++
		st.err = redact(err.Error())
		return err
	}
	cb, err := fetch("/nginx/certificates")
	if err != nil {
		return fail(err)
	}
	var rc []struct {
		ID       int      `json:"id"`
		Provider string   `json:"provider"`
		Nice     string   `json:"nice_name"`
		Domains  []string `json:"domain_names"`
		Expires  string   `json:"expires_on"`
	}
	if json.Unmarshal(cb, &rc) != nil {
		return fail(errors.New("NPM certificate list was not readable"))
	}
	certs := []npmCert{}
	for _, x := range rc {
		certs = append(certs, npmCert{x.ID, x.Provider, x.Nice, x.Domains, npmTime(x.Expires)})
	}
	hosts := st.hosts
	if !one {
		hb, err := fetch("/nginx/proxy-hosts")
		if err != nil {
			return fail(err)
		}
		var rh []struct {
			ID      int      `json:"id"`
			Domains []string `json:"domain_names"`
			Scheme  string   `json:"forward_scheme"`
			Host    string   `json:"forward_host"`
			Port    int      `json:"forward_port"`
			Cert    any      `json:"certificate_id"` // a number, or "new" while NPM is still requesting one
			Enabled any      `json:"enabled"`
		}
		if json.Unmarshal(hb, &rh) != nil {
			return fail(errors.New("NPM proxy host list was not readable"))
		}
		hosts = []npmHost{}
		for _, x := range rh {
			cid, _ := x.Cert.(float64)
			en := x.Enabled == true || x.Enabled == float64(1)
			hosts = append(hosts, npmHost{x.ID, x.Domains, fmt.Sprintf("%s:%d", x.Host, x.Port), x.Scheme, int(cid), en})
		}
	}
	st.certs, st.hosts, st.checked, st.fails, st.err = certs, hosts, now(), 0, ""
	return nil
}

// checkNPM is called from the alert loop: poll every 30 minutes, back off 10 minutes after a failure, then raise alerts.
func (s *Server) checkNPM(t int64) {
	if _, ok := s.npmConfig(); !ok {
		return
	}
	st := &s.npm
	st.mu.Lock()
	due := t-st.tried >= int64(npmEvery/time.Second) || (st.fails > 0 && t-st.tried >= int64(npmBackoff/time.Second))
	st.mu.Unlock()
	if due {
		s.npmRead(false)
	}
	for _, c := range s.npmConds(t) {
		s.raise("global", "NPM", c, t)
	}
}

func (s *Server) npmConds(t int64) []cond {
	st := &s.npm
	st.mu.Lock()
	defer st.mu.Unlock()
	out := []cond{}
	if st.checked == 0 && st.fails == 0 {
		return out
	}
	rd := cond{Kind: "npm:err", Label: "NPM cannot be read", Known: st.fails != 1 && st.fails != 2, Detail: "Nginx Proxy Manager read"}
	if st.fails >= 3 {
		rd.Firing, rd.Detail = true, st.err
	}
	out = append(out, rd)
	days := certDays(s.setting("npm_days"))
	for _, c := range st.certs {
		if c.Expires == 0 {
			continue
		}
		name := c.Name
		if len(c.Domains) > 0 {
			name = c.Domains[0]
		}
		when := fmt.Sprintf("expires %s, %d days left", time.Unix(c.Expires, 0).Format("2006-01-02"), (c.Expires-t)/86400)
		if c.Expires < t {
			when = "expired " + time.Unix(c.Expires, 0).Format("2006-01-02")
		}
		for _, d := range days {
			out = append(out, cond{Kind: fmt.Sprintf("npmcert:%d:%d", c.ID, d), Label: fmt.Sprintf("Certificate for %s (NPM) expires within %d days", name, d), Known: st.fails == 0, Firing: c.Expires-t < int64(d)*86400, Detail: when})
		}
	}
	return out
}

func (s *Server) npmView() map[string]any {
	c, ok := s.npmConfig()
	v := map[string]any{"configured": ok}
	if !ok {
		return v
	}
	st := &s.npm
	st.mu.Lock()
	defer st.mu.Unlock()
	v["url"], v["email"], v["insecure"], v["days"] = c.url, c.email, c.insecure, s.setting("npm_days")
	v["checked"], v["fails"], v["err"], v["certs"], v["hosts"] = st.checked, st.fails, st.err, st.certs, st.hosts
	return v
}

func (s *Server) handleSaveNPM(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL, Email, Password, Days string
		Insecure                   bool
	}
	if !readJSON(r, &in) {
		http.Error(w, "bad request", 400)
		return
	}
	in.URL, in.Email = strings.TrimRight(strings.TrimSpace(in.URL), "/"), strings.TrimSpace(in.Email)
	u, err := url.Parse(in.URL)
	_, _, haveOld := s.credential("npm", "login")
	switch {
	case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Path != "" || u.User != nil:
		http.Error(w, "Address: the NPM admin page, like http://192.0.2.5:81 (no path, no user name)", 400)
	case in.Email == "" || len(in.Email) > 200 || len(in.Password) > 500 || (in.Password == "" && !haveOld) || strings.ContainsAny(in.Email+in.Password, "\r\n\x00"):
		http.Error(w, "Email and password are required, without line breaks", 400)
	default:
		if in.Password == "" { // Replace was not used: keep the saved password
			_, in.Password, _ = s.credential("npm", "login")
		}
		ue, _ := s.seal(in.Email)
		se, _ := s.seal(in.Password)
		s.db.Exec(`INSERT INTO credentials(machine,name,user_enc,secret_enc,updated) VALUES('npm','login',?,?,?)
			ON CONFLICT(machine,name) DO UPDATE SET user_enc=excluded.user_enc,secret_enc=excluded.secret_enc,updated=excluded.updated`, ue, se, now())
		ins := "0"
		if in.Insecure {
			ins = "1"
		}
		days := []string{}
		for _, d := range certDays(in.Days) {
			days = append(days, fmt.Sprint(d))
		}
		for k, v := range map[string]string{"npm_url": in.URL, "npm_insecure": ins, "npm_days": strings.Join(days, ",")} {
			s.db.Exec(`INSERT INTO settings(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, k, v)
		}
		s.npm.mu.Lock()
		s.npm.token, s.npm.fails, s.npm.err = "", 0, ""
		s.npm.mu.Unlock()
		s.audit(user(r), "npm.save", in.URL+" / "+in.Email, clientIP(r)) // never the password
		writeJSON(w, 200, map[string]bool{"ok": true})
	}
}

// handleTestNPM: login plus one read (certificates). A person pressed it, so it ignores the back-off.
func (s *Server) handleTestNPM(w http.ResponseWriter, r *http.Request) {
	if err := s.npmRead(true); err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	s.npm.mu.Lock()
	n := len(s.npm.certs)
	s.npm.mu.Unlock()
	writeJSON(w, 200, map[string]any{"ok": true, "certs": n})
}

func (s *Server) handleRefreshNPM(w http.ResponseWriter, r *http.Request) {
	if err := s.npmRead(false); err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleDeleteNPM(w http.ResponseWriter, r *http.Request) {
	s.db.Exec(`DELETE FROM credentials WHERE machine='npm'`)
	s.db.Exec(`DELETE FROM settings WHERE k IN ('npm_url','npm_insecure','npm_days')`)
	s.db.Exec(`DELETE FROM alert_state WHERE machine='global' AND (kind LIKE 'npmcert:%' OR kind='npm:err')`)
	s.npm.mu.Lock()
	s.npm.token, s.npm.certs, s.npm.hosts, s.npm.checked, s.npm.fails, s.npm.err = "", nil, nil, 0, 0, ""
	s.npm.mu.Unlock()
	s.audit(user(r), "npm.delete", "", clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}
