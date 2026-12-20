package server

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Credentials are saved encrypted (AES-256-GCM). The list returns names and usernames only; the
// password comes back only from the admin-only POST /api/credentials/reveal (audited), one at a time. The key is TETHER_SECRET_KEY, or a random file "secret.key" beside the database.
// shortcut: the key file sits next to the database, so a copy of the whole data folder holds both;
// set TETHER_SECRET_KEY from outside the data folder to separate them.

func loadSecretKey(dir string) ([]byte, error) {
	if k := os.Getenv("TETHER_SECRET_KEY"); k != "" {
		h := sha256.Sum256([]byte(k))
		return h[:], nil
	}
	p := filepath.Join(dir, "secret.key")
	if b, err := os.ReadFile(p); err == nil && len(b) == 32 {
		return b, nil
	}
	b := make([]byte, 32)
	rand.Read(b)
	return b, os.WriteFile(p, b, 0o600)
}

func (s *Server) seal(plain string) (string, error) {
	blk, err := aes.NewCipher(s.key)
	if err != nil {
		return "", err
	}
	g, _ := cipher.NewGCM(blk)
	nonce := make([]byte, g.NonceSize())
	rand.Read(nonce)
	return base64.StdEncoding.EncodeToString(g.Seal(nonce, nonce, []byte(plain), nil)), nil
}

func (s *Server) unseal(enc string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(enc)
	blk, err2 := aes.NewCipher(s.key)
	if err != nil || err2 != nil {
		return "", errors.New("bad credential")
	}
	g, _ := cipher.NewGCM(blk)
	if len(raw) < g.NonceSize() {
		return "", errors.New("bad credential")
	}
	b, err := g.Open(nil, raw[:g.NonceSize()], raw[g.NonceSize():], nil)
	return string(b), err
}

func (s *Server) credentialSet(machine, name string) (int64, bool) {
	var t int64
	err := s.db.QueryRow(`SELECT updated FROM credentials WHERE machine=? AND name=?`, machine, name).Scan(&t)
	return t, err == nil
}

// credential returns the saved username and secret; for server-side use only.
func (s *Server) credential(machine, name string) (user, secret string, ok bool) {
	var ue, se string
	if s.db.QueryRow(`SELECT user_enc,secret_enc FROM credentials WHERE machine=? AND name=?`, machine, name).Scan(&ue, &se) != nil {
		return
	}
	u, e1 := s.unseal(ue)
	p, e2 := s.unseal(se)
	return u, p, e1 == nil && e2 == nil
}

var credName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)

// credSlots are always listed, as "not set" until saved.
var credSlots = []string{"login", "ssh", "remote-desktop"}

func (s *Server) handleCredentials(w http.ResponseWriter, r *http.Request) {
	type item struct {
		Name    string `json:"name"`
		Set     bool   `json:"set"`
		Updated int64  `json:"updated"`
		User    string `json:"username,omitempty"`
	}
	type group struct {
		Machine string `json:"machine"`
		Name    string `json:"name"`
		Items   []item `json:"items"`
	}
	groups := []group{{Machine: "global", Name: "All machines (shared)"}}
	rows, _ := s.db.Query(`SELECT id,name FROM machines WHERE revoked=0 ORDER BY name`)
	for rows != nil && rows.Next() {
		var g group
		rows.Scan(&g.Machine, &g.Name)
		groups = append(groups, g)
	}
	if rows != nil {
		rows.Close()
	}
	for i := range groups {
		g := &groups[i]
		seen := map[string]bool{}
		saved, _ := s.db.Query(`SELECT name,updated,user_enc FROM credentials WHERE machine=? ORDER BY name`, g.Machine)
		for saved != nil && saved.Next() {
			var it item
			var ue string
			saved.Scan(&it.Name, &it.Updated, &ue)
			it.User, _ = s.unseal(ue)
			it.Set, seen[it.Name] = true, true
			g.Items = append(g.Items, it)
		}
		if saved != nil {
			saved.Close()
		}
		if g.Machine != "global" {
			for _, n := range credSlots {
				if !seen[n] {
					g.Items = append(g.Items, item{Name: n})
				}
			}
		}
		if g.Items == nil {
			g.Items = []item{}
		}
	}
	writeJSON(w, 200, groups)
}

func (s *Server) machineOrGlobal(id string) (string, bool) {
	if id == "global" {
		return "All machines", true
	}
	var name string
	return name, s.db.QueryRow(`SELECT name FROM machines WHERE id=? AND revoked=0`, id).Scan(&name) == nil
}

func (s *Server) handleSaveCredential(w http.ResponseWriter, r *http.Request) {
	var in struct{ Machine, Name, Username, Secret string }
	if !readJSON(r, &in) {
		http.Error(w, "bad request", 400)
		return
	}
	in.Name = strings.ToLower(strings.TrimSpace(in.Name))
	s.db.QueryRow(`SELECT id FROM machines WHERE name=? AND revoked=0`, in.Machine).Scan(&in.Machine) // agents may pass the machine name; no match leaves it as given
	mname, ok := s.machineOrGlobal(in.Machine)
	switch {
	case !ok:
		http.Error(w, "no such machine", 404)
	case !credName.MatchString(in.Name):
		http.Error(w, "Name: lowercase letters, numbers, - and _ only (max 40)", 400)
	case in.Secret == "" || len(in.Secret) > 500 || len(in.Username) > 200 || strings.ContainsAny(in.Secret+in.Username, "\r\n\x00"):
		http.Error(w, "Secret is empty, too long, or has line breaks", 400)
	default:
		ue, _ := s.seal(in.Username)
		se, _ := s.seal(in.Secret)
		s.db.Exec(`INSERT INTO credentials(machine,name,user_enc,secret_enc,updated) VALUES(?,?,?,?,?)
			ON CONFLICT(machine,name) DO UPDATE SET user_enc=excluded.user_enc,secret_enc=excluded.secret_enc,updated=excluded.updated`, in.Machine, in.Name, ue, se, now())
		s.audit(user(r), "credential.set", mname+" / "+in.Name, clientIP(r)) // the name only, never the value
		writeJSON(w, 200, map[string]bool{"ok": true})
	}
}

func (s *Server) handleRevealCredential(w http.ResponseWriter, r *http.Request) {
	var in struct{ Machine, Name string }
	if !readJSON(r, &in) {
		http.Error(w, "bad request", 400)
		return
	}
	u, p, ok := s.credential(in.Machine, in.Name)
	if !ok {
		http.Error(w, "not found", 404)
		return
	}
	s.audit(user(r), "credential.reveal", in.Machine+" / "+in.Name, clientIP(r)) // the name only, never the value
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]string{"username": u, "secret": p})
}

func (s *Server) handleDeleteCredential(w http.ResponseWriter, r *http.Request) {
	var in struct{ Machine, Name string }
	if !readJSON(r, &in) {
		http.Error(w, "bad request", 400)
		return
	}
	res, _ := s.db.Exec(`DELETE FROM credentials WHERE machine=? AND name=?`, in.Machine, in.Name)
	if n, _ := res.RowsAffected(); n == 0 {
		http.Error(w, "not found", 404)
		return
	}
	s.audit(user(r), "credential.delete", in.Machine+" / "+in.Name, clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}
