package server

import (
	"net/http"
	"strings"
)

// Groups: named buckets of machines. A group is a target wherever a list of machines is accepted
// (script runs, automations) as the token "group:<id>"; it resolves to its members when the run happens.
// Deleting a group removes only the group and its memberships, never a machine.

const schemaGroups = `
CREATE TABLE IF NOT EXISTS groups(id TEXT PRIMARY KEY, name TEXT UNIQUE NOT NULL);
CREATE TABLE IF NOT EXISTS group_members(grp TEXT NOT NULL, machine TEXT NOT NULL, PRIMARY KEY(grp,machine));
`

// groupColors is the fixed palette a group can use; "" means no colour.
var groupColors = map[string]bool{"red": true, "orange": true, "yellow": true, "green": true, "teal": true, "blue": true, "purple": true, "pink": true}

const groupPrefix = "group:"

// groupMembers returns the live (not revoked) machine ids of a group.
func (s *Server) groupMembers(gid string) []string {
	out := []string{}
	rows, _ := s.db.Query(`SELECT g.machine FROM group_members g JOIN machines m ON m.id=g.machine WHERE g.grp=? AND m.revoked=0 ORDER BY m.name`, gid)
	for rows != nil && rows.Next() {
		var id string
		rows.Scan(&id)
		out = append(out, id)
	}
	if rows != nil {
		rows.Close()
	}
	return out
}

// expandTargets turns machine ids and "group:<id>" tokens into machine ids, without repeats, in order.
func (s *Server) expandTargets(in []string) []string {
	seen, out := map[string]bool{}, []string{}
	for _, t := range in {
		ids := []string{t}
		if strings.HasPrefix(t, groupPrefix) {
			ids = s.groupMembers(strings.TrimPrefix(t, groupPrefix))
		}
		for _, id := range ids {
			if !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	return out
}

func (s *Server) groupExists(id string) bool {
	var n int
	return s.db.QueryRow(`SELECT COUNT(*) FROM groups WHERE id=?`, id).Scan(&n) == nil && n > 0
}

// groupsByMachine maps machine id to the ids of its groups. Read before the machines query (one DB connection).
func (s *Server) groupsByMachine() map[string][]string {
	out := map[string][]string{}
	rows, _ := s.db.Query(`SELECT g.machine,g.grp FROM group_members g JOIN groups x ON x.id=g.grp ORDER BY x.name`)
	for rows != nil && rows.Next() {
		var m, g string
		rows.Scan(&m, &g)
		out[m] = append(out[m], g)
	}
	if rows != nil {
		rows.Close()
	}
	return out
}

func (s *Server) handleGroups(w http.ResponseWriter, r *http.Request) {
	type grp struct {
		ID       string   `json:"id"`
		Name     string   `json:"name"`
		Color    string   `json:"color"`
		Machines []string `json:"machines"`
	}
	out := []grp{}
	rows, _ := s.db.Query(`SELECT id,name,color FROM groups ORDER BY name COLLATE NOCASE`)
	for rows != nil && rows.Next() {
		var g grp
		rows.Scan(&g.ID, &g.Name, &g.Color)
		out = append(out, g)
	}
	if rows != nil {
		rows.Close()
	}
	for i := range out {
		out[i].Machines = s.groupMembers(out[i].ID)
	}
	writeJSON(w, 200, out)
}

// handleSaveGroup creates a group (no id) or renames one. A group has a name and an optional colour.
func (s *Server) handleSaveGroup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID, Name string
		Color    *string // nil = leave the colour as it is
	}
	if !readJSON(r, &in) {
		http.Error(w, "bad request", 400)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 40 || strings.ContainsAny(in.Name, ",\r\n\x00") {
		http.Error(w, "need a name (max 40 characters, no commas or line breaks)", 400)
		return
	}
	if in.Color != nil && *in.Color != "" && !groupColors[*in.Color] {
		http.Error(w, "unknown colour", 400)
		return
	}
	id := in.ID
	if id == "" {
		id = randToken(6)
	} else if !s.groupExists(id) {
		http.Error(w, "no such group", 404)
		return
	}
	col := ""
	if in.Color != nil {
		col = *in.Color
	}
	if _, err := s.db.Exec(`INSERT INTO groups(id,name,color) VALUES(?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name, color=CASE WHEN ? THEN excluded.color ELSE color END`, id, in.Name, col, in.Color != nil); err != nil {
		http.Error(w, "that name is already used by another group", 400)
		return
	}
	s.audit(user(r), "group.save", in.Name+" ("+id+")", clientIP(r))
	writeJSON(w, 200, map[string]string{"id": id})
}

func (s *Server) handleDeleteGroup(w http.ResponseWriter, r *http.Request) {
	var name string
	if s.db.QueryRow(`SELECT name FROM groups WHERE id=?`, r.PathValue("id")).Scan(&name) != nil {
		http.Error(w, "not found", 404)
		return
	}
	s.db.Exec(`DELETE FROM group_members WHERE grp=?`, r.PathValue("id"))
	s.db.Exec(`DELETE FROM groups WHERE id=?`, r.PathValue("id"))
	s.audit(user(r), "group.delete", name, clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// handleGroupMember puts one machine in a group or takes it out.
func (s *Server) handleGroupMember(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Machine string
		In      bool
	}
	var n int
	if !readJSON(r, &in) || !s.groupExists(r.PathValue("id")) || s.db.QueryRow(`SELECT COUNT(*) FROM machines WHERE id=? AND revoked=0`, in.Machine).Scan(&n) != nil || n == 0 {
		http.Error(w, "no such group or machine", 404)
		return
	}
	if in.In {
		s.db.Exec(`INSERT OR IGNORE INTO group_members(grp,machine) VALUES(?,?)`, r.PathValue("id"), in.Machine)
	} else {
		s.db.Exec(`DELETE FROM group_members WHERE grp=? AND machine=?`, r.PathValue("id"), in.Machine)
	}
	s.audit(user(r), "group.member", r.PathValue("id")+" "+in.Machine+" in="+map[bool]string{true: "yes", false: "no"}[in.In], clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}
