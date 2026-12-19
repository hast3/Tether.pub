package server

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
)

const recoveryCount = 8

// normCode lets people type a recovery code with or without dashes, spaces or capitals.
func normCode(c string) string {
	return strings.NewReplacer("-", "", " ", "").Replace(strings.ToLower(strings.TrimSpace(c)))
}

// newRecoveryCodes replaces the user's codes with fresh ones. Only hashes are stored; the plain codes
// are returned once, shown once.
func (s *Server) newRecoveryCodes(userID int64) ([]string, error) {
	if _, err := s.db.Exec(`DELETE FROM recovery_codes WHERE user_id=?`, userID); err != nil {
		return nil, err
	}
	codes := make([]string, recoveryCount)
	for i := range codes {
		b := make([]byte, 8)
		if _, err := rand.Read(b); err != nil {
			panic(err)
		}
		h := hex.EncodeToString(b)
		codes[i] = h[0:4] + "-" + h[4:8] + "-" + h[8:12] + "-" + h[12:16]
		if _, err := s.db.Exec(`INSERT INTO recovery_codes(user_id,code_hash) VALUES(?,?)`, userID, hashToken(normCode(codes[i]))); err != nil {
			return nil, err
		}
	}
	return codes, nil
}

// useRecoveryCode burns one unused code; the single UPDATE makes "once" hold even for two parallel tries.
func (s *Server) useRecoveryCode(userID int64, code string) bool {
	res, err := s.db.Exec(`UPDATE recovery_codes SET used=1 WHERE user_id=? AND code_hash=? AND used=0`, userID, hashToken(normCode(code)))
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n == 1
}

func (s *Server) recoveryLeft(userID int64) (n int) {
	s.db.QueryRow(`SELECT COUNT(*) FROM recovery_codes WHERE user_id=? AND used=0`, userID).Scan(&n)
	return
}

func (s *Server) handleRecoveryStatus(w http.ResponseWriter, r *http.Request) {
	var id int64
	var role string
	s.db.QueryRow(`SELECT id,role FROM users WHERE name=?`, user(r)).Scan(&id, &role)
	left := s.recoveryLeft(id)
	if role == "viewer" {
		left = -1 // the read-only login has no codes; the page hides the card
	}
	writeJSON(w, 200, map[string]int{"left": left, "of": recoveryCount})
}

// handleRecoveryNew makes a fresh set (the old ones stop working). Asks for the password again.
func (s *Server) handleRecoveryNew(w http.ResponseWriter, r *http.Request) {
	var in struct{ Password string }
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
	if !checkPassword(in.Password, hash) {
		s.fail(keys...)
		s.audit(name, "recovery.fail", "wrong password", ip)
		http.Error(w, "password is wrong", http.StatusForbidden)
		return
	}
	codes, err := s.newRecoveryCodes(id)
	if err != nil {
		http.Error(w, "could not save", 500)
		return
	}
	s.clearFails(keys...)
	s.audit(name, "recovery.new", "new recovery codes made", ip)
	writeJSON(w, 200, map[string]any{"codes": codes})
}

// ResetAdminMFA is the lost-phone recovery (tether-server --reset-admin-mfa): the password is kept, the
// authenticator and recovery codes are cleared, sessions end, and the next sign-in sets up MFA again.
func (s *Server) ResetAdminMFA() error {
	var id int64
	if err := s.db.QueryRow(`SELECT id FROM users WHERE name='admin'`).Scan(&id); err != nil {
		return err
	}
	if _, err := s.db.Exec(`UPDATE users SET totp_secret='',totp_confirmed=0,totp_last_step=0 WHERE id=?`, id); err != nil {
		return err
	}
	s.db.Exec(`DELETE FROM recovery_codes WHERE user_id=?`, id)
	s.db.Exec(`DELETE FROM sessions WHERE user_id=?`, id)
	s.audit("system", "mfa.reset", "admin two-step sign-in reset from the command line", "")
	return nil
}
