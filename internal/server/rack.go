package server

import (
	"encoding/json"
	"net/http"
)

// The Overview rack diagram: one imported Rackwright .rack.json, kept whole in the settings table.
const rackKey = "rack_doc"

func (s *Server) handleRackGet(w http.ResponseWriter, r *http.Request) {
	var v string
	if s.db.QueryRow(`SELECT v FROM settings WHERE k=?`, rackKey).Scan(&v) != nil {
		v = "null"
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(v))
}

func (s *Server) handleRackSave(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	var doc struct {
		Racks, Devices, Cables []json.RawMessage
	}
	var raw json.RawMessage
	if json.NewDecoder(r.Body).Decode(&raw) != nil || json.Unmarshal(raw, &doc) != nil || doc.Racks == nil || doc.Devices == nil {
		http.Error(w, "that is not a Rackwright .rack.json file (needs racks and devices)", 400)
		return
	}
	s.db.Exec(`INSERT INTO settings(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, rackKey, string(raw))
	s.audit(user(r), "rack.import", "racks and devices imported", clientIP(r))
	writeJSON(w, 200, map[string]int{"racks": len(doc.Racks), "devices": len(doc.Devices)})
}
