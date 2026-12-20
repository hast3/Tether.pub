package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hast3/tether/internal/version"
)

// About page "Update now" (Docker install). The server and the updater service share the data folder:
// the server drops data/.update-now, the updater (tools/updater-loop.sh) picks it up within seconds, runs the
// same update as its timer, and writes the outcome to data/.update-status. data/.updater-alive is its heartbeat,
// so no heartbeat for a long while = no Docker updater = "manual update only".

func (s *Server) updFile(n string) string { return filepath.Join(s.dir, n) }

var startedAt = time.Now()

// updaterState: "yes" (heartbeat under 3 minutes old; it is written every 10 s, but a rebuild or restart of the
// updater pauses it), "checking" (no fresh heartbeat yet: this server just started, or the last one is under 15
// minutes old), "no" (none for long enough that there is no updater).
func (s *Server) updaterState() string {
	age := time.Duration(1<<62 - 1)
	if fi, err := os.Stat(s.updFile(".updater-alive")); err == nil {
		age = time.Since(fi.ModTime())
	}
	switch {
	case age < 3*time.Minute:
		return "yes"
	case age < 15*time.Minute || time.Since(startedAt) < 3*time.Minute:
		return "checking"
	}
	return "no"
}

func (s *Server) updaterAlive() bool { return s.updaterState() == "yes" }

func (s *Server) handleUpdaterGet(w http.ResponseWriter, r *http.Request) {
	st := ""
	if _, err := os.Stat(s.updFile(".update-now")); err == nil {
		st = "checking" // asked, not picked up yet
	} else if b, err := os.ReadFile(s.updFile(".update-status")); err == nil {
		st = strings.TrimSpace(string(b))
	}
	// state: "new" (latest is newer), "current", or "unknown" (the updater could not check, or has not for 3 minutes)
	state, latest := "unknown", ""
	if fi, err := os.Stat(s.updFile(".update-info")); err == nil && time.Since(fi.ModTime()) < 3*time.Minute {
		if b, err := os.ReadFile(s.updFile(".update-info")); err == nil {
			state, latest, _ = strings.Cut(strings.TrimSpace(string(b)), ":")
			if state != "new" && state != "current" {
				state, latest = "unknown", ""
			}
		}
	}
	writeJSON(w, 200, map[string]any{"docker": s.updaterAlive(), "updater": s.updaterState(), "version": version.V, "status": st, "state": state, "latest": latest})
}

func (s *Server) handleUpdaterRun(w http.ResponseWriter, r *http.Request) {
	if s.updaterState() == "no" {
		http.Error(w, "manual update only: the Docker updater is not running", 409)
		return
	}
	if err := os.WriteFile(s.updFile(".update-now"), []byte("1"), 0o644); err != nil {
		http.Error(w, "could not ask the updater", 500)
		return
	}
	s.audit(user(r), "server.update.now", "asked the updater to check and apply an update now", clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}
