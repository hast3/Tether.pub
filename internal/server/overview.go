package server

import (
	"encoding/json"
	"net/http"
)

// The Overview canvas layout, one for the whole site (the viewer login sees it, only an admin can change it).
// Kept whole in the settings table as JSON: {"nodes":{"<node id>":{"x":..,"y":..}},"zones":[{id,name,x,y,w,h,c}]}.
const overviewKey = "overview_layout"

func (s *Server) handleOverviewGet(w http.ResponseWriter, r *http.Request) {
	var v string
	if s.db.QueryRow(`SELECT v FROM settings WHERE k=?`, overviewKey).Scan(&v) != nil {
		v = "null"
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(v))
}

func (s *Server) handleOverviewSave(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var doc struct {
		Nodes map[string]struct {
			X float64 `json:"x"`
			Y float64 `json:"y"`
		} `json:"nodes"`
		Zones []struct {
			ID   string  `json:"id"`
			Name string  `json:"name"`
			X    float64 `json:"x"`
			Y    float64 `json:"y"`
			W    float64 `json:"w"`
			H    float64 `json:"h"`
			C    int     `json:"c"`
		} `json:"zones,omitempty"`
	}
	if json.NewDecoder(r.Body).Decode(&doc) != nil || doc.Nodes == nil {
		http.Error(w, "that is not an Overview layout (needs nodes)", 400)
		return
	}
	b, _ := json.Marshal(doc) // re-encoded so only known fields are stored
	s.db.Exec(`INSERT INTO settings(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, overviewKey, string(b))
	s.audit(user(r), "overview.layout", "layout saved", clientIP(r))
	writeJSON(w, 200, map[string]int{"nodes": len(doc.Nodes)})
}
