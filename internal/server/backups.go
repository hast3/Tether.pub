package server

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/hast3/tether/internal/hv"
)

// Proxmox backup status for the Backups page (docs/proxmox-backup-spec.md). Read on request through the saved
// Proxmox connection and kept two minutes, so a page refresh does not ask Proxmox every time. Read-only.

type pveBackupItem struct {
	hv.BackupItem
	Level string `json:"level"` // ok, warn, bad (same rule as Veeam: failed, none or older than backup_max_hours = bad)
}

type pveBackup struct {
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Err      string          `json:"err,omitempty"`
	Storages []string        `json:"storages"`
	Notes    []string        `json:"notes"`
	Items    []pveBackupItem `json:"items"`
	MaxHours int             `json:"maxHours"`
	At       int64           `json:"at"`
}

var pveBackupCache = struct {
	sync.Mutex
	at  time.Time
	val []pveBackup
}{}

func backupLevel(it hv.BackupItem, now, limit int64) string {
	age := now - it.Newest
	switch {
	case it.Result == "Failed" || it.Newest == 0 || age > limit:
		return "bad"
	case it.Result == "Warning" || age > limit*3/4:
		return "warn"
	}
	return "ok"
}

func (s *Server) handleBackupsProxmox(w http.ResponseWriter, r *http.Request) {
	pveBackupCache.Lock()
	defer pveBackupCache.Unlock()
	if pveBackupCache.val != nil && time.Since(pveBackupCache.at) < 2*time.Minute {
		writeJSON(w, 200, pveBackupCache.val)
		return
	}
	out := []pveBackup{}
	var ids []string
	rows, _ := s.db.Query(`SELECT id FROM hypervisors WHERE type='proxmox' ORDER BY name`)
	for rows != nil && rows.Next() {
		var id string
		rows.Scan(&id)
		ids = append(ids, id)
	}
	if rows != nil {
		rows.Close()
	}
	maxH := s.settingInt("backup_max_hours")
	for _, id := range ids {
		c, _ := s.hvLoad(id)
		b := pveBackup{ID: id, Name: c.Name, Storages: []string{}, Notes: []string{}, Items: []pveBackupItem{}, MaxHours: int(maxH), At: now()}
		u, sec, ok := s.credential("hv:"+id, "login")
		newProvider := s.hvNew
		if newProvider == nil {
			newProvider = hv.New
		}
		p, err := newProvider(hv.Config{Type: c.Type, Host: c.Host, User: u, Secret: sec, Insecure: c.Insecure})
		switch br, isBR := p.(hv.BackupReader); {
		case !ok:
			b.Err = "The saved login cannot be read. Delete this connection on the Hosts page and add it again."
		case err != nil:
			b.Err = err.Error()
		case !isBR:
			b.Err = "This connection type cannot report backups."
		default:
			ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
			res, e := br.Backups(ctx, time.Now())
			cancel()
			if e != nil {
				b.Err = e.Error()
				break
			}
			b.Storages, b.Notes = append(b.Storages, res.Storages...), append(b.Notes, res.Notes...)
			for _, it := range res.Items {
				b.Items = append(b.Items, pveBackupItem{it, backupLevel(it, now(), maxH*3600)})
			}
		}
		out = append(out, b)
	}
	pveBackupCache.at, pveBackupCache.val = time.Now(), out
	writeJSON(w, 200, out)
}
