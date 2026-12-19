package server

import (
	"context"
	"database/sql"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/skip2/go-qrcode"
)

type ticket struct {
	userID  int64
	name    string
	expires time.Time
	tries   int
}

type failure struct {
	count int
	until time.Time
}

const (
	maxFails = 5
	lockFor  = 15 * time.Minute
)

// locked reports whether any key is locked out.
func (s *Server) locked(keys ...string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, k := range keys {
		if f := s.fails[k]; f != nil && time.Now().Before(f.until) {
			return true
		}
	}
	return false
}

func (s *Server) fail(keys ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, k := range keys {
		f := s.fails[k]
		if f == nil {
			f = &failure{}
			s.fails[k] = f
		}
		if f.count++; f.count >= maxFails {
			f.until = time.Now().Add(lockFor)
			f.count = 0
		}
	}
}

func (s *Server) clearFails(keys ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, k := range keys {
		delete(s.fails, k)
	}
}

// dummyHash makes unknown-user logins cost the same as real ones.
var dummyHash = hashPassword("not-a-real-password")

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var in struct{ Username, Password string }
	if !readJSON(r, &in) {
		http.Error(w, "bad request", 400)
		return
	}
	ip := clientIP(r)
	keys := []string{"ip:" + ip, "user:" + in.Username}
	if s.locked(keys...) {
		s.audit(in.Username, "login.locked", "", ip)
		http.Error(w, "too many attempts, try again later", http.StatusTooManyRequests)
		return
	}
	var id int64
	var hash, secret string
	var confirmed int
	err := s.db.QueryRow(`SELECT id,pass_hash,totp_secret,totp_confirmed FROM users WHERE name=?`, in.Username).Scan(&id, &hash, &secret, &confirmed)
	if err == sql.ErrNoRows {
		hash = dummyHash
	}
	ok := checkPassword(in.Password, hash) && err == nil
	if !ok {
		s.fail(keys...)
		s.audit(in.Username, "login.fail", "bad password", ip)
		http.Error(w, "invalid credentials", http.StatusUnauthorized)
		return
	}
	if confirmed == 0 && secret == "" {
		secret = newTOTPSecret()
		s.db.Exec(`UPDATE users SET totp_secret=? WHERE id=?`, secret, id)
	}
	tk := randToken(24)
	s.mu.Lock()
	s.tickets[tk] = ticket{userID: id, name: in.Username, expires: time.Now().Add(5 * time.Minute)}
	s.mu.Unlock()
	resp := map[string]any{"ticket": tk, "enroll": confirmed == 0}
	if confirmed == 0 {
		resp["secret"] = secret
		uri := "otpauth://totp/Tether:" + url.PathEscape(in.Username) + "?secret=" + secret + "&issuer=Tether"
		resp["uri"] = uri
		// Drawn here so the secret never goes to an outside QR service.
		if png, err := qrcode.Encode(uri, qrcode.Medium, 256); err == nil {
			resp["qr"] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
		}
	}
	writeJSON(w, 200, resp)
}

func (s *Server) handleLoginTOTP(w http.ResponseWriter, r *http.Request) {
	var in struct{ Ticket, Code string }
	if !readJSON(r, &in) {
		http.Error(w, "bad request", 400)
		return
	}
	ip := clientIP(r)
	s.mu.Lock()
	t, found := s.tickets[in.Ticket]
	if found && (time.Now().After(t.expires) || t.tries >= 5) {
		delete(s.tickets, in.Ticket)
		found = false
	}
	if found {
		t.tries++
		s.tickets[in.Ticket] = t
	}
	s.mu.Unlock()
	if !found {
		http.Error(w, "login expired, start again", http.StatusUnauthorized)
		return
	}
	keys := []string{"ip:" + ip, "user:" + t.name}
	if s.locked(keys...) {
		http.Error(w, "too many attempts, try again later", http.StatusTooManyRequests)
		return
	}
	var secret string
	var last int64
	var wasConfirmed int
	s.db.QueryRow(`SELECT totp_secret,totp_last_step,totp_confirmed FROM users WHERE id=?`, t.userID).Scan(&secret, &last, &wasConfirmed)
	step, ok := verifyTOTP(secret, in.Code, last)
	viaCode := false
	if !ok && wasConfirmed == 1 && s.useRecoveryCode(t.userID, in.Code) { // a recovery code stands in for the phone, once
		ok, viaCode = true, true
	}
	if !ok {
		s.fail(keys...)
		s.audit(t.name, "login.fail", "bad MFA code", ip)
		http.Error(w, "invalid code", http.StatusUnauthorized)
		return
	}
	resp := map[string]any{"user": t.name}
	if !viaCode {
		s.db.Exec(`UPDATE users SET totp_confirmed=1,totp_last_step=? WHERE id=?`, step, t.userID)
		if wasConfirmed == 0 { // first set-up: hand out the recovery codes, shown once
			if codes, err := s.newRecoveryCodes(t.userID); err == nil {
				resp["codes"] = codes
			}
		}
	} else {
		resp["recovery_left"] = s.recoveryLeft(t.userID)
		s.audit(t.name, "login.recovery", "signed in with a recovery code", ip)
	}
	s.mu.Lock()
	delete(s.tickets, in.Ticket)
	s.mu.Unlock()
	s.clearFails(keys...)
	tok := randToken(32)
	s.db.Exec(`INSERT INTO sessions(token_hash,user_id,created,last_seen) VALUES(?,?,?,?)`, hashToken(tok), t.userID, now(), now())
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: tok, Path: "/", HttpOnly: true, Secure: s.secure || isHTTPS(r),
		SameSite: http.SameSiteStrictMode, MaxAge: int(sessionMax.Seconds())})
	s.audit(t.name, "login.ok", "", ip)
	writeJSON(w, 200, resp)
}

type ctxKey struct{}

// authed wraps a handler with session checking: 30 min idle, 8 h absolute.
func (s *Server) authed(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(cookieName)
		if err != nil {
			http.Error(w, "unauthorized", 401)
			return
		}
		th := hashToken(c.Value)
		var created, seen int64
		var name, role string
		err = s.db.QueryRow(`SELECT s.created,s.last_seen,u.name,u.role FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.token_hash=?`, th).Scan(&created, &seen, &name, &role)
		n := time.Now()
		if err != nil || n.Sub(time.Unix(seen, 0)) > sessionIdle || n.Sub(time.Unix(created, 0)) > sessionMax {
			s.db.Exec(`DELETE FROM sessions WHERE token_hash=?`, th)
			http.Error(w, "unauthorized", 401)
			return
		}
		if role == "viewer" && !viewerMay(r) {
			s.audit(name, "viewer.refused", r.Method+" "+r.URL.Path, clientIP(r))
			http.Error(w, "the viewer account is read-only", http.StatusForbidden)
			return
		}
		s.db.Exec(`UPDATE sessions SET last_seen=? WHERE token_hash=?`, now(), th)
		h(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, name)))
	}
}

// viewerMay: a read-only login may GET pages' data, except secrets-bearing paths and command output;
// the only POSTs it may make are logout and the read-only VM detail lookup.
func viewerMay(r *http.Request) bool {
	p := r.URL.Path
	if r.Method == http.MethodPost {
		return p == "/api/logout" || (strings.HasPrefix(p, "/api/hypervisors/") && strings.HasSuffix(p, "/vm-info"))
	}
	if r.Method != http.MethodGet {
		return false
	}
	for _, bad := range []string{"/api/credentials", "/api/tokens", "/api/enroll-tokens", "/api/lan-key", "/api/setup-installer", "/api/commands/", "/api/flow-runs/"} {
		if strings.HasPrefix(p, bad) {
			return false
		}
	}
	return !strings.HasSuffix(p, "/commands")
}

func user(r *http.Request) string { n, _ := r.Context().Value(ctxKey{}).(string); return n }

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	var role string
	s.db.QueryRow(`SELECT role FROM users WHERE name=?`, user(r)).Scan(&role) // the pages hide edit buttons from the read-only viewer
	writeJSON(w, 200, map[string]string{"user": user(r), "base": baseURL(r), "role": role})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		s.db.Exec(`DELETE FROM sessions WHERE token_hash=?`, hashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Path: "/", MaxAge: -1})
	s.audit(user(r), "logout", "", clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}
