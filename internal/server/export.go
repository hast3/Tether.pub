package server

import (
	"archive/zip"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"

	"github.com/hast3/tether/internal/version"
)

// Server export / import: one password-protected file (zip inside, AES-256-GCM, key from the password with argon2id)
// holding the whole database (a consistent snapshot), secret.key and the server's environment settings. Nothing in it
// is tied to an operating system; the same file restores on Windows, Linux, Docker or not.

const (
	exportMagic  = "TETHEREXP"
	exportFormat = 1
	envFileName  = "tether.env" // in the data folder; read at start, its values win over the environment
)

// exportTables are copied by export and import. Add a table to the schema and TestExportCoversEveryTable fails until it
// is listed here (or in exportSkip, with the reason).
var exportTables = []string{
	"users", "recovery_codes", "audit", "enroll_tokens", "machines", "api_tokens", "commands",
	"settings", "credentials", "scripts", "samples", "inventory", "alert_state", "alert_log", "alert_mute",
	"automations", "automation_runs", "flows", "flow_state", "flow_runs", "flow_node_runs", "flow_approvals", "flow_sched",
	"channels", "watches", "backup_watch", "hypervisors", "storages", "networks", "patches", "update_windows", "update_runs",
	"update_log", "groups", "group_members", "links", "kb", "agent_behind",
}

var exportSkip = map[string]string{"sessions": "sign-ins are not carried over; everyone signs in again on the new server"}

type exportManifest struct {
	Format  int            `json:"format"`
	Version string         `json:"version"`
	OS      string         `json:"os"`
	Created int64          `json:"created"`
	Counts  map[string]int `json:"counts"`
}

type envItem struct {
	Name     string `json:"name"`
	Value    string `json:"value,omitempty"` // blank in the summary when secret
	Secret   bool   `json:"secret"`
	Current  string `json:"current,omitempty"`
	Specific bool   `json:"specific"` // tied to this machine's address or folders: default is keep
	Apply    bool   `json:"apply"`
}

// machine-specific settings are listed with "keep / change" and default to keep.
var envSpecific = map[string]bool{"PORT": true, "TETHER_PUBLIC_URL": true, "TETHER_TRUSTED_PROXIES": true, "TETHER_REMOTE_HOST": true,
	"TETHER_SERVER_MACHINE": true, "TETHER_DL_DIR": true, "TETHER_ACCESS_TEAM": true, "TETHER_ACCESS_AUD": true, "TETHER_ACCESS_EMAILS": true}

func envSecret(n string) bool {
	return strings.Contains(n, "PASSWORD") || strings.Contains(n, "KEY") || strings.Contains(n, "TOKEN")
}

func exportEnv() map[string]string {
	out := map[string]string{}
	for _, kv := range os.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		if (strings.HasPrefix(k, "TETHER_") && k != "TETHER_SECRET_KEY" && k != "TETHER_EXPORT_PASSWORD" && !strings.HasPrefix(k, "TETHER_MIGRATE_") || k == "PORT") && v != "" && !strings.ContainsAny(v, "\r\n") {
			out[k] = v
		}
	}
	return out
}

// LoadEnvFile reads data/tether.env (KEY=VALUE lines written by an import) into the environment. Call it before reading settings.
func LoadEnvFile(path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, ln := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(strings.TrimRight(ln, "\r"), "="); ok && strings.TrimSpace(k) != "" && !strings.HasPrefix(k, "#") {
			os.Setenv(strings.TrimSpace(k), v)
		}
	}
	trustedProxies = parseProxies(os.Getenv("TETHER_TRUSTED_PROXIES"))
}

func exportKey(pw string, salt []byte) []byte {
	return argon2.IDKey([]byte(pw), salt, argonTime, argonMemKiB, argonThreads, 32)
}

func sealExport(plain []byte, pw string) ([]byte, error) {
	salt, nonce := make([]byte, 16), make([]byte, 12)
	rand.Read(salt)
	rand.Read(nonce)
	blk, _ := aes.NewCipher(exportKey(pw, salt))
	g, _ := cipher.NewGCM(blk)
	hdr := append(append([]byte(exportMagic), exportFormat), append(salt, nonce...)...)
	return g.Seal(hdr, nonce, plain, hdr), nil // header is authenticated; the ciphertext follows it
}

var errBadExport = errors.New("this is not a Tether export file, or the password is wrong")

func openExport(file []byte, pw string) ([]byte, error) {
	n := len(exportMagic) + 1 + 16 + 12
	if len(file) < n+16 || string(file[:len(exportMagic)]) != exportMagic {
		return nil, errBadExport
	}
	if f := int(file[len(exportMagic)]); f > exportFormat {
		return nil, fmt.Errorf("this export was made by a newer Tether (file format %d). Update this server first, then import again", f)
	}
	hdr, salt, nonce := file[:n], file[len(exportMagic)+1:len(exportMagic)+17], file[len(exportMagic)+17:n]
	blk, _ := aes.NewCipher(exportKey(pw, salt))
	g, _ := cipher.NewGCM(blk)
	b, err := g.Open(nil, nonce, file[n:], hdr)
	if err != nil {
		return nil, errBadExport
	}
	return b, nil
}

// buildExport returns the encrypted file for the current state of the server.
func (s *Server) buildExport(pw string) ([]byte, error) {
	tmp := filepath.Join(s.dir, fmt.Sprintf("export-%d.db", time.Now().UnixNano()))
	defer os.Remove(tmp)
	if _, err := s.db.Exec(`VACUUM INTO ?`, tmp); err != nil { // a consistent snapshot while the server keeps running
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:"+tmp)
	if err != nil {
		return nil, err
	}
	m := exportManifest{Format: exportFormat, Version: version.V, OS: runtime.GOOS, Created: now(), Counts: map[string]int{}}
	for _, t := range exportTables {
		var n int
		db.QueryRow(`SELECT COUNT(*) FROM "` + t + `"`).Scan(&n)
		m.Counts[t] = n
	}
	db.Close()
	dbBytes, err := os.ReadFile(tmp)
	if err != nil {
		return nil, err
	}
	env, _ := json.Marshal(exportEnv())
	mj, _ := json.Marshal(m)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range []struct {
		n string
		b []byte
	}{{"manifest.json", mj}, {"tether.db", dbBytes}, {"secret.key", s.key}, {"env.json", env}} {
		w, _ := zw.Create(f.n)
		w.Write(f.b)
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return sealExport(buf.Bytes(), pw)
}

// Export is the command-line route (tether-server --export): the same file the Settings button makes.
func (s *Server) Export(pw string) ([]byte, error) {
	if len(pw) < 8 {
		return nil, errors.New("set TETHER_EXPORT_PASSWORD to a password of at least 8 characters")
	}
	return s.buildExport(pw)
}

func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	var in struct{ Password string }
	if !readJSON(r, &in) || len(in.Password) < 8 {
		http.Error(w, "choose a password of at least 8 characters", 400)
		return
	}
	b, err := s.buildExport(in.Password)
	if err != nil {
		http.Error(w, "export failed: "+err.Error(), 500)
		return
	}
	s.audit(user(r), "export", fmt.Sprintf("%d bytes", len(b)), clientIP(r))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="tether-export-`+time.Now().Format("2006-01-02")+`.tether"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b)
}

// ---- import ----

type importPending struct {
	db      string // the export's database, already migrated to this version
	key     []byte
	env     map[string]string
	pw      string
	man     exportManifest
	expires time.Time
}

func verParts(v string) (p [3]int) {
	for i, f := range strings.SplitN(v, ".", 3) {
		p[i], _ = strconv.Atoi(f)
	}
	return
}

func newerThan(a, b string) bool {
	x, y := verParts(a), verParts(b)
	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	return false
}

// isFresh: a server nobody has used yet (the bootstrap admin, no two-step sign-in, no machines). Only then may import run without signing in.
func (s *Server) isFresh() bool {
	var users, mfa, machines int
	s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(totp_confirmed),0) FROM users`).Scan(&users, &mfa)
	s.db.QueryRow(`SELECT COUNT(*) FROM machines`).Scan(&machines)
	return users == 1 && mfa == 0 && machines == 0
}

func (s *Server) handleFresh(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]bool{"fresh": s.isFresh()})
}

// authedOrFresh: signed-in admin, or anyone while the server is brand new (the first-run "Restore from an export").
func (s *Server) authedOrFresh(h http.HandlerFunc) http.HandlerFunc {
	signed := s.authed(h)
	return func(w http.ResponseWriter, r *http.Request) {
		if s.isFresh() {
			h(w, r)
			return
		}
		signed(w, r)
	}
}

func (s *Server) handleImportPreview(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<30)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		http.Error(w, "could not read the file", 400)
		return
	}
	defer r.MultipartForm.RemoveAll()
	f, _, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "choose an export file", 400)
		return
	}
	defer f.Close()
	file, _ := io.ReadAll(f)
	pw := r.FormValue("password")
	plain, err := openExport(file, pw)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	zr, err := zip.NewReader(bytes.NewReader(plain), int64(len(plain)))
	if err != nil {
		http.Error(w, errBadExport.Error(), 400)
		return
	}
	files := map[string][]byte{}
	for _, zf := range zr.File {
		rc, _ := zf.Open()
		files[zf.Name], _ = io.ReadAll(rc)
		rc.Close()
	}
	var man exportManifest
	if json.Unmarshal(files["manifest.json"], &man) != nil || len(files["tether.db"]) == 0 || len(files["secret.key"]) != 32 {
		http.Error(w, "the export file is incomplete", 400)
		return
	}
	if newerThan(man.Version, version.V) {
		http.Error(w, fmt.Sprintf("this export is from Tether %s, newer than this server (%s). Update this server first, then import again", man.Version, version.V), 400)
		return
	}
	if k := os.Getenv("TETHER_SECRET_KEY"); k != "" && subtle.ConstantTimeCompare(s.key, files["secret.key"]) != 1 {
		http.Error(w, "this server takes its key from TETHER_SECRET_KEY, which differs from the export's key. Remove that setting (the export carries the key), restart, then import again", 400)
		return
	}
	tmp := filepath.Join(s.dir, fmt.Sprintf("import-%d.db", time.Now().UnixNano()))
	if os.WriteFile(tmp, files["tether.db"], 0o600) != nil {
		http.Error(w, "could not write to the data folder", 500)
		return
	}
	db, err := openDB(tmp) // an older export gets this version's tables and columns
	if err != nil {
		os.Remove(tmp)
		http.Error(w, "the export's database could not be opened: "+err.Error(), 400)
		return
	}
	counts := map[string]int{}
	for _, t := range exportTables {
		var n int
		db.QueryRow(`SELECT COUNT(*) FROM "` + t + `"`).Scan(&n)
		counts[t] = n
	}
	var winPaths int
	db.QueryRow(`SELECT COUNT(*) FROM backup_watch`).Scan(&winPaths)
	db.Close()
	var srcEnv map[string]string
	json.Unmarshal(files["env.json"], &srcEnv)
	var items []envItem
	names := make([]string, 0, len(srcEnv))
	for n := range srcEnv {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		it := envItem{Name: n, Secret: envSecret(n), Specific: envSpecific[n], Apply: !envSpecific[n]}
		cur := os.Getenv(n)
		if !it.Secret {
			it.Value, it.Current = srcEnv[n], cur
		}
		if cur == srcEnv[n] {
			continue // nothing to decide
		}
		items = append(items, it)
	}
	var notes []string
	if man.OS != runtime.GOOS && winPaths > 0 {
		notes = append(notes, fmt.Sprintf("%d backup folder setting(s) were written for %s and may point at paths that do not exist here. Check them on each machine's Backups tab.", winPaths, man.OS))
	}
	if man.OS != runtime.GOOS {
		for _, it := range items {
			if it.Name == "TETHER_DL_DIR" {
				notes = append(notes, "TETHER_DL_DIR is a folder on "+man.OS+"; keep this server's own.")
			}
		}
	}
	id := randToken(12)
	s.mu.Lock()
	if old := s.imp; old != nil {
		os.Remove(old.db)
	}
	s.imp = &importPending{db: tmp, key: files["secret.key"], env: srcEnv, pw: pw, man: man, expires: time.Now().Add(30 * time.Minute)}
	s.impID = id
	s.mu.Unlock()
	writeJSON(w, 200, map[string]any{"id": id, "version": man.Version, "os": man.OS, "created": man.Created, "counts": counts,
		"env": items, "notes": notes, "fresh": s.isFresh(), "thisOS": runtime.GOOS})
}

func (s *Server) handleImportApply(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID    string
		Apply []string
	}
	if !readJSON(r, &in) {
		http.Error(w, "bad request", 400)
		return
	}
	s.mu.Lock()
	p := s.imp
	if p == nil || in.ID != s.impID || time.Now().After(p.expires) {
		s.mu.Unlock()
		http.Error(w, "that import has expired; choose the file again", 400)
		return
	}
	s.imp, s.impID = nil, ""
	s.mu.Unlock()
	defer os.Remove(p.db)
	fresh := s.isFresh()
	extra := ""
	if !fresh { // take a restore point first, with the same password
		b, err := s.buildExport(p.pw)
		if err != nil {
			http.Error(w, "could not save the current state first: "+err.Error(), 500)
			return
		}
		extra = "pre-import-" + time.Now().Format("20060102-150405") + ".tether"
		if err := os.WriteFile(filepath.Join(s.dir, extra), b, 0o600); err != nil {
			http.Error(w, "could not save the current state first: "+err.Error(), 500)
			return
		}
	}
	if err := s.replaceFrom(p.db); err != nil {
		http.Error(w, "import failed, nothing was changed: "+err.Error(), 500)
		return
	}
	if os.WriteFile(filepath.Join(s.dir, "secret.key"), p.key, 0o600) == nil {
		s.key = p.key
	}
	var lines []string
	for _, n := range in.Apply {
		if v, ok := p.env[n]; ok && !strings.ContainsAny(n+v, "\r\n=") {
			lines = append(lines, n+"="+v)
			os.Setenv(n, v)
		}
	}
	if len(lines) > 0 {
		os.WriteFile(filepath.Join(s.dir, envFileName), []byte(strings.Join(lines, "\n")+"\n"), 0o600)
		trustedProxies = parseProxies(os.Getenv("TETHER_TRUSTED_PROXIES"))
	}
	s.audit("system", "import", fmt.Sprintf("from Tether %s on %s, %d setting(s) applied", p.man.Version, p.man.OS, len(lines)), clientIP(r))
	s.mu.Lock()
	for _, l := range s.liveState {
		l.disconn() // agents reconnect and are checked against the imported machines
	}
	s.mu.Unlock()
	writeJSON(w, 200, map[string]any{"ok": true, "savedAs": extra, "envApplied": len(lines)})
}

// replaceFrom swaps every exported table's rows for the ones in the file, in one transaction (nothing changes on failure).
func (s *Server) replaceFrom(path string) error {
	if _, err := s.db.Exec(`ATTACH DATABASE ? AS imp`, path); err != nil {
		return err
	}
	defer s.db.Exec(`DETACH DATABASE imp`)
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	tx.Exec(`PRAGMA defer_foreign_keys=ON`)
	for _, t := range append([]string{"sessions"}, exportTables...) {
		if _, err := tx.Exec(`DELETE FROM main."` + t + `"`); err != nil {
			return err
		}
		if t == "sessions" {
			continue
		}
		cols, err := commonColumns(tx, t)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(fmt.Sprintf(`INSERT INTO main."%s"(%s) SELECT %s FROM imp."%s"`, t, cols, cols, t)); err != nil {
			return fmt.Errorf("%s: %w", t, err)
		}
	}
	return tx.Commit()
}

func commonColumns(tx *sql.Tx, t string) (string, error) {
	names := func(schema string) (map[string]bool, []string, error) {
		rows, err := tx.Query(fmt.Sprintf(`PRAGMA %s.table_info("%s")`, schema, t))
		if err != nil {
			return nil, nil, err
		}
		defer rows.Close()
		m, order := map[string]bool{}, []string{}
		for rows.Next() {
			var cid, nn, pk int
			var n, ty string
			var d any
			rows.Scan(&cid, &n, &ty, &nn, &d, &pk)
			m[n] = true
			order = append(order, n)
		}
		return m, order, nil
	}
	_, live, err := names("main")
	if err != nil {
		return "", err
	}
	imp, _, err := names("imp")
	if err != nil {
		return "", err
	}
	var out []string
	for _, c := range live {
		if imp[c] {
			out = append(out, `"`+c+`"`)
		}
	}
	if len(out) == 0 {
		return "", errors.New("no columns for " + t)
	}
	return strings.Join(out, ","), nil
}
