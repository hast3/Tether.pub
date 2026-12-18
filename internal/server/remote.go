package server

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

// Remote access (docs/remote-access.md): a request that came through the Cloudflare tunnel must carry a valid
// Cloudflare Access token for an allowed email, never reaches agent or installer routes, and gets a reduced
// profile: read the pages, sign in and out, VM details, and VM power or a new snapshot. Everything else is LAN only.
// With TETHER_ACCESS_* unset, every remote request is refused (fail closed).

// isRemote: the request came through Cloudflare. Faking these headers only makes a request more restricted.
func isRemote(r *http.Request) bool {
	if h := strings.TrimSpace(os.Getenv("TETHER_REMOTE_HOST")); h != "" {
		host := r.Host
		if hh, _, err := net.SplitHostPort(host); err == nil {
			host = hh
		}
		if strings.EqualFold(host, h) {
			return true
		}
	}
	return r.Header.Get("Cf-Connecting-Ip") != "" || r.Header.Get("Cf-Ray") != "" || r.Header.Get("Cf-Access-Jwt-Assertion") != ""
}

// remoteIP is what the audit log and lockout see for a remote caller ("remote" marks it in the log).
func remoteIP(r *http.Request) string {
	if ip := net.ParseIP(strings.TrimSpace(r.Header.Get("Cf-Connecting-Ip"))); ip != nil {
		return "remote " + ip.String()
	}
	return "remote"
}

// remoteMay is an allowlist, so a route added later stays LAN only until it is listed here.
func remoteMay(r *http.Request) bool {
	p := r.URL.Path
	if r.Header.Get("Authorization") != "" { // API tokens, agent keys and the status key are LAN only
		return false
	}
	switch r.Method {
	case http.MethodPost:
		return p == "/api/login" || p == "/api/login/totp" || p == "/api/logout" ||
			strings.HasPrefix(p, "/api/hypervisors/") && (strings.HasSuffix(p, "/vm-info") || strings.HasSuffix(p, "/vm-action"))
	case http.MethodGet, http.MethodHead:
		if p == "/i" || p == "/i.ps1" || p == "/setup" || strings.HasPrefix(p, "/setup/") || strings.HasPrefix(p, "/install.") || strings.HasPrefix(p, "/dl/") {
			return false
		}
		for _, bad := range []string{"/api/agent/", "/api/status", "/api/credentials", "/api/tokens", "/api/enroll-tokens", "/api/lan-key", "/api/setup-installer", "/api/commands/"} {
			if strings.HasPrefix(p, bad) {
				return false
			}
		}
		return !strings.HasSuffix(p, "/commands")
	}
	return false
}

// remoteVMAction: the VM actions a remote session may run (the type-the-name confirm still applies).
func remoteVMAction(kind string) bool {
	return kind == "restart" || kind == "poweron" || kind == "shutdown" || kind == "snap-create"
}

var lastRemoteAudit struct {
	sync.Mutex
	at time.Time
}

// remoteGate refuses a remote request without a good Access token or outside the remote profile. True = refused.
func (s *Server) remoteGate(w http.ResponseWriter, r *http.Request) bool {
	if !isRemote(r) {
		return false
	}
	reason := ""
	if _, err := checkAccess(r); err != nil {
		reason = err.Error()
	} else if !remoteMay(r) {
		reason = "not allowed from outside the LAN"
	} else {
		return false
	}
	lastRemoteAudit.Lock()
	quiet := time.Since(lastRemoteAudit.at) < time.Minute // a scan must not flood the audit log
	if !quiet {
		lastRemoteAudit.at = time.Now()
	}
	lastRemoteAudit.Unlock()
	if !quiet {
		s.audit("remote", "remote.refused", reason+": "+r.Method+" "+short(r.URL.Path, 100), remoteIP(r))
	}
	http.Error(w, "not available from outside the LAN", http.StatusForbidden)
	return true
}

func accessTeam() string {
	t := strings.TrimSpace(os.Getenv("TETHER_ACCESS_TEAM"))
	if t != "" && !strings.Contains(t, ".") {
		t += ".cloudflareaccess.com"
	}
	return t
}

// checkAccess verifies the Cloudflare Access token (RS256, team keys, issuer, audience, time, email) and returns the email.
func checkAccess(r *http.Request) (string, error) {
	team, aud := accessTeam(), strings.TrimSpace(os.Getenv("TETHER_ACCESS_AUD"))
	var emails []string
	for _, e := range strings.Split(os.Getenv("TETHER_ACCESS_EMAILS"), ",") {
		if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
			emails = append(emails, e)
		}
	}
	if team == "" || aud == "" || len(emails) == 0 {
		return "", errors.New("remote access is not set up")
	}
	parts := strings.Split(r.Header.Get("Cf-Access-Jwt-Assertion"), ".")
	if len(parts) != 3 {
		return "", errors.New("no Access token")
	}
	var hdr struct{ Alg, Kid string }
	var cl struct {
		Iss   string          `json:"iss"`
		Aud   json.RawMessage `json:"aud"`
		Exp   float64         `json:"exp"`
		Nbf   float64         `json:"nbf"`
		Email string          `json:"email"`
	}
	hb, e1 := base64.RawURLEncoding.DecodeString(parts[0])
	cb, e2 := base64.RawURLEncoding.DecodeString(parts[1])
	sig, e3 := base64.RawURLEncoding.DecodeString(parts[2])
	if e1 != nil || e2 != nil || e3 != nil || json.Unmarshal(hb, &hdr) != nil || json.Unmarshal(cb, &cl) != nil || hdr.Alg != "RS256" {
		return "", errors.New("bad Access token")
	}
	key, err := accessKey(team, hdr.Kid)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if rsa.VerifyPKCS1v15(key, crypto.SHA256, sum[:], sig) != nil {
		return "", errors.New("bad Access token signature")
	}
	var auds []string
	if json.Unmarshal(cl.Aud, &auds) != nil {
		var one string
		json.Unmarshal(cl.Aud, &one)
		auds = []string{one}
	}
	n := float64(time.Now().Unix())
	switch {
	case cl.Iss != "https://"+team:
		return "", errors.New("Access token from another team")
	case !slices.Contains(auds, aud):
		return "", errors.New("Access token for another app")
	case cl.Exp < n-30 || cl.Nbf > n+30:
		return "", errors.New("Access token expired")
	case !slices.Contains(emails, strings.ToLower(cl.Email)):
		return "", errors.New("Access token for an email not on the list")
	}
	return cl.Email, nil
}

var accessKeys struct {
	sync.Mutex
	team  string
	byKid map[string]*rsa.PublicKey
	at    time.Time
}

// accessKey returns the team's signing key; keys are cached an hour and re-read (at most once a minute) for a new key id.
func accessKey(team, kid string) (*rsa.PublicKey, error) {
	accessKeys.Lock()
	defer accessKeys.Unlock()
	fresh := accessKeys.team == team && accessKeys.byKid != nil
	age := time.Since(accessKeys.at)
	if k := accessKeys.byKid[kid]; fresh && k != nil && age < time.Hour {
		return k, nil
	}
	if !fresh || age >= time.Minute {
		keys, err := fetchAccessKeys(team)
		if err != nil {
			return nil, err
		}
		accessKeys.team, accessKeys.byKid, accessKeys.at = team, keys, time.Now()
	}
	if k := accessKeys.byKid[kid]; k != nil {
		return k, nil
	}
	return nil, errors.New("Access token signed with an unknown key")
}

// fetchAccessKeys reads the team's public keys (replaced in tests).
var fetchAccessKeys = func(team string) (map[string]*rsa.PublicKey, error) {
	c := &http.Client{Timeout: 8 * time.Second}
	resp, err := c.Get("https://" + team + "/cdn-cgi/access/certs")
	if err != nil {
		return nil, errors.New("could not read the Access keys")
	}
	defer resp.Body.Close()
	var body struct {
		Keys []struct{ Kid, Kty, N, E string } `json:"keys"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 1<<20)).Decode(&body) != nil {
		return nil, errors.New("could not read the Access keys")
	}
	out := map[string]*rsa.PublicKey{}
	for _, k := range body.Keys {
		n, e1 := base64.RawURLEncoding.DecodeString(k.N)
		e, e2 := base64.RawURLEncoding.DecodeString(k.E)
		if k.Kty != "RSA" || e1 != nil || e2 != nil || len(e) == 0 || len(e) > 4 {
			continue
		}
		out[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
	}
	return out, nil
}
