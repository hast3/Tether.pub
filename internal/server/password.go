package server

import (
	"net/http"
)

const minPassword = 12

// setPassword stores a new argon2 hash and ends the user's sessions (callers re-add their own if needed).
func (s *Server) setPassword(userID int64, pw string) error {
	if _, err := s.db.Exec(`UPDATE users SET pass_hash=? WHERE id=?`, hashPassword(pw), userID); err != nil {
		return err
	}
	_, err := s.db.Exec(`DELETE FROM sessions WHERE user_id=?`, userID)
	return err
}

// ResetAdminPassword is the recovery path (tether-server --reset-admin-password): new random password, MFA untouched.
func (s *Server) ResetAdminPassword() (string, error) {
	var id int64
	if err := s.db.QueryRow(`SELECT id FROM users WHERE name='admin'`).Scan(&id); err != nil {
		return "", err
	}
	pw := randToken(12)
	if err := s.setPassword(id, pw); err != nil {
		return "", err
	}
	s.audit("system", "password.reset", "admin password reset from the command line", "")
	return pw, nil
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var in struct{ Current, New, Confirm string }
	if !readJSON(r, &in) {
		http.Error(w, "bad request", 400)
		return
	}
	name, ip := user(r), clientIP(r)
	keys := []string{"ip:" + ip, "user:" + name}
	if s.locked(keys...) {
		http.Error(w, "too many attempts, try again later", http.StatusTooManyRequests)
		return
	}
	var id int64
	var hash string
	if err := s.db.QueryRow(`SELECT id,pass_hash FROM users WHERE name=?`, name).Scan(&id, &hash); err != nil {
		http.Error(w, "unauthorized", 401)
		return
	}
	if !checkPassword(in.Current, hash) {
		s.fail(keys...)
		s.audit(name, "password.fail", "wrong current password", ip)
		http.Error(w, "current password is wrong", http.StatusForbidden)
		return
	}
	if in.New != in.Confirm {
		http.Error(w, "the two new passwords differ", 400)
		return
	}
	if len([]rune(in.New)) < minPassword {
		http.Error(w, "new password must be at least 12 characters", 400)
		return
	}
	if err := s.setPassword(id, in.New); err != nil {
		http.Error(w, "could not save", 500)
		return
	}
	s.clearFails(keys...)
	s.audit(name, "password.change", "", ip)
	// All sessions ended (including this one): the user signs in again with the new password.
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// SetupViewer creates (or re-passwords) the read-only "viewer" login with a random password and a
// ready MFA secret, so a service can sign in with a computed code. Returns password and MFA secret.
func (s *Server) SetupViewer() (pw, secret string, err error) {
	pw = randToken(12)
	var id int64
	if e := s.db.QueryRow(`SELECT id,totp_secret FROM users WHERE name='viewer' AND role='viewer'`).Scan(&id, &secret); e == nil {
		return pw, secret, s.setPassword(id, pw)
	}
	secret = newTOTPSecret()
	_, err = s.db.Exec(`INSERT INTO users(name,pass_hash,totp_secret,totp_confirmed,role,created) VALUES('viewer',?,?,1,'viewer',?)`, hashPassword(pw), secret, now())
	if err == nil {
		s.audit("system", "viewer.setup", "read-only viewer login created or reset", "")
	}
	return
}
