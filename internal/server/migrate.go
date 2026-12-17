package server

import (
	"os"
	"strconv"
	"strings"

	"github.com/hast3/tether/internal/proto"
)

// Agent migrations ship inside the agent binary (see cmd/agent/migrate.go). This is the server's gate for them:
// TETHER_MIGRATE_LEVEL is the highest migration step agents may run (unset or 0: none), and TETHER_MIGRATE_ONLY
// (optional, comma separated machine names or ids) limits it to those machines, for a one-machine-first rollout.
func migrateLevel(id, hostname string) int {
	lv, _ := strconv.Atoi(strings.TrimSpace(os.Getenv("TETHER_MIGRATE_LEVEL")))
	only := strings.TrimSpace(os.Getenv("TETHER_MIGRATE_ONLY"))
	if only == "" {
		return lv
	}
	for _, n := range strings.Split(only, ",") {
		if n = strings.TrimSpace(n); strings.EqualFold(n, hostname) || n == id {
			return lv
		}
	}
	return 0
}

func (s *Server) sendMigrate(id string) {
	s.mu.Lock()
	l := s.liveState[id]
	var host string
	if l != nil {
		host = l.hello.Hostname
	}
	s.mu.Unlock()
	if lv := migrateLevel(id, host); l != nil && l.send != nil && lv > 0 {
		l.send(proto.Msg{Type: "migrate", Level: lv})
	}
}
