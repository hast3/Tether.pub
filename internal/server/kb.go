package server

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Knowledge base: how-to notes, global or linked to one machine. Notes hold where a secret lives, never its value.

type kbEntry struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Tags     string `json:"tags"`    // lower-case words, space separated
	Category string `json:"category"` // one per entry; the list is these defaults plus whatever entries use
	Machine  string `json:"machine"` // "" = global
	Body     string `json:"body"`
	Reviewed int64  `json:"reviewed"`
	Author   string `json:"author"`
	Updated  int64  `json:"updated"`
	Confirm  bool   `json:"confirm,omitempty"` // save anyway after the secret warning
}

// secretLike is a speed bump, not a guarantee.
var secretLike = regexp.MustCompile(`(?i)password|passwd|token|secret|api[ _-]?key|bearer |-----BEGIN|[A-Za-z0-9+/_-]{32,}`)

func (s *Server) handleKB(w http.ResponseWriter, r *http.Request) {
	out := []kbEntry{}
	q := `SELECT id,title,tags,category,machine,body,reviewed,author,updated FROM kb`
	args := []any{}
	if m := r.URL.Query().Get("machine"); m != "" {
		q += ` WHERE machine=?`
		args = append(args, m)
	}
	rows, _ := s.db.Query(q+` ORDER BY title`, args...)
	for rows != nil && rows.Next() {
		var e kbEntry
		rows.Scan(&e.ID, &e.Title, &e.Tags, &e.Category, &e.Machine, &e.Body, &e.Reviewed, &e.Author, &e.Updated)
		out = append(out, e)
	}
	if rows != nil {
		rows.Close()
	}
	writeJSON(w, 200, out)
}

func (s *Server) handleSaveKB(w http.ResponseWriter, r *http.Request) {
	var in kbEntry
	if !readJSON(r, &in) {
		http.Error(w, "bad request", 400)
		return
	}
	s.db.QueryRow(`SELECT id FROM machines WHERE name=? AND revoked=0`, in.Machine).Scan(&in.Machine) // agents may pass the machine name
	in.Title, in.Tags = strings.TrimSpace(in.Title), strings.ToLower(strings.Join(strings.Fields(in.Tags), " "))
	if in.Category = strings.Join(strings.Fields(in.Category), " "); in.Category == "" {
		in.Category = "How-to"
	}
	switch {
	case in.Title == "" || len(in.Title) > 120 || len(in.Tags) > 200 || len(in.Category) > 30 || len(in.Body) > 20000 || !utf8.ValidString(in.Title+in.Tags+in.Category+in.Body):
		http.Error(w, "need a title (max 120 characters); tags max 200, text max 20000", 400)
		return
	case !in.Confirm && secretLike.MatchString(in.Title+" "+in.Body):
		http.Error(w, "SECRET? Looks like a secret. Put it in Credentials and write where it is kept. Save again to keep it as written.", 409)
		return
	}
	id := in.ID
	if id == "" {
		id = randToken(6)
	}
	_, err := s.db.Exec(`INSERT INTO kb(id,title,tags,category,machine,body,reviewed,author,created,updated) VALUES(?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET title=excluded.title,tags=excluded.tags,category=excluded.category,machine=excluded.machine,body=excluded.body,updated=excluded.updated`,
		id, in.Title, in.Tags, in.Category, in.Machine, in.Body, now(), user(r), now(), now())
	if err != nil {
		http.Error(w, "could not save", 500)
		return
	}
	s.audit(user(r), "kb.save", fmt.Sprintf("%s (%s)", in.Title, id), clientIP(r))
	writeJSON(w, 200, map[string]string{"id": id})
}

func (s *Server) handleReviewKB(w http.ResponseWriter, r *http.Request) {
	s.db.Exec(`UPDATE kb SET reviewed=? WHERE id=?`, now(), r.PathValue("id"))
	s.audit(user(r), "kb.reviewed", r.PathValue("id"), clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleDeleteKB(w http.ResponseWriter, r *http.Request) {
	var t string
	if s.db.QueryRow(`SELECT title FROM kb WHERE id=?`, r.PathValue("id")).Scan(&t) != nil {
		http.Error(w, "not found", 404)
		return
	}
	s.db.Exec(`DELETE FROM kb WHERE id=?`, r.PathValue("id"))
	s.audit(user(r), "kb.delete", t, clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}
