package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Links: one page of addresses, management interfaces and web UIs, grouped and searchable.
// Addresses only, never passwords (same secret scan as Knowledge). Admins edit; the viewer login only reads.
// shortcut: the group is a free-text name on each entry (no groups table, colours or sort order); upgrade if colours are wanted.

const schemaLinks = `
CREATE TABLE IF NOT EXISTS links(
  id TEXT PRIMARY KEY, name TEXT NOT NULL, url TEXT NOT NULL, kind TEXT NOT NULL DEFAULT 'Web UI', grp TEXT NOT NULL DEFAULT 'Other',
  tags TEXT NOT NULL DEFAULT '', machine TEXT NOT NULL DEFAULT '', notes TEXT NOT NULL DEFAULT '',
  author TEXT NOT NULL, created INTEGER NOT NULL, updated INTEGER NOT NULL);
`

var linkKinds = map[string]bool{"Web UI": true, "Management": true, "SSH": true, "Other": true}

// urlCreds catches https://user:pass@host.
var urlCreds = regexp.MustCompile(`://[^/\s]*@`)

type linkEntry struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	Kind    string `json:"kind"`
	Group   string `json:"group"`
	Tags    string `json:"tags"`
	Machine string `json:"machine"`
	Notes   string `json:"notes"`
	Icon    string `json:"icon"` // brand icon name chosen by hand; "" = picked from the name and address
	Updated int64  `json:"updated"`
	Confirm bool   `json:"confirm,omitempty"`
}

func (s *Server) handleLinks(w http.ResponseWriter, r *http.Request) {
	out := []linkEntry{}
	rows, _ := s.db.Query(`SELECT id,name,url,kind,grp,tags,machine,notes,icon,updated FROM links ORDER BY name`)
	for rows != nil && rows.Next() {
		var e linkEntry
		rows.Scan(&e.ID, &e.Name, &e.URL, &e.Kind, &e.Group, &e.Tags, &e.Machine, &e.Notes, &e.Icon, &e.Updated)
		out = append(out, e)
	}
	if rows != nil {
		rows.Close()
	}
	var lay string
	if s.db.QueryRow(`SELECT v FROM settings WHERE k=?`, linksLayoutKey).Scan(&lay) != nil {
		lay = "null"
	}
	writeJSON(w, 200, map[string]any{"links": out, "npm": s.npmView(), "layout": json.RawMessage(lay)})
}

func (s *Server) handleSaveLink(w http.ResponseWriter, r *http.Request) {
	var in linkEntry
	if !readJSON(r, &in) {
		http.Error(w, "bad request", 400)
		return
	}
	in.Name, in.URL, in.Notes = strings.TrimSpace(in.Name), strings.TrimSpace(in.URL), strings.TrimSpace(in.Notes)
	in.Tags = strings.ToLower(strings.Join(strings.Fields(in.Tags), " "))
	if in.Group = strings.Join(strings.Fields(in.Group), " "); in.Group == "" {
		in.Group = "Other"
	}
	if in.Kind == "" {
		in.Kind = "Web UI"
	}
	switch {
	case in.Name == "" || len(in.Name) > 80 || in.URL == "" || len(in.URL) > 300 || len(in.Tags) > 200 || len(in.Group) > 40 || len(in.Notes) > 2000 ||
		strings.ContainsAny(in.Name+in.URL, "\r\n\x00") || !utf8.ValidString(in.Name+in.URL+in.Tags+in.Group+in.Notes):
		http.Error(w, "need a name (max 80) and an address (max 300); notes max 2000", 400)
	case len(in.Icon) > 30 || strings.Trim(in.Icon, "abcdefghijklmnopqrstuvwxyz0123456789-") != "":
		http.Error(w, "unknown icon", 400)
	case !linkKinds[in.Kind]:
		http.Error(w, "kind must be Web UI, Management, SSH or Other", 400)
	case urlCreds.MatchString(in.URL):
		http.Error(w, "Addresses only: leave the user name and password out of the address.", 400)
	case !in.Confirm && secretLike.MatchString(in.Name+" "+in.Notes):
		http.Error(w, "SECRET? Looks like a secret. Put it in Credentials and write where it is kept. Save again to keep it as written.", 409)
	default:
		id := in.ID
		if id == "" {
			id = randToken(6)
		}
		_, err := s.db.Exec(`INSERT INTO links(id,name,url,kind,grp,tags,machine,notes,icon,author,created,updated) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(id) DO UPDATE SET name=excluded.name,url=excluded.url,kind=excluded.kind,grp=excluded.grp,tags=excluded.tags,machine=excluded.machine,notes=excluded.notes,icon=excluded.icon,updated=excluded.updated`,
			id, in.Name, in.URL, in.Kind, in.Group, in.Tags, in.Machine, in.Notes, in.Icon, user(r), now(), now())
		if err != nil {
			http.Error(w, "could not save", 500)
			return
		}
		s.audit(user(r), "link.save", fmt.Sprintf("%s (%s)", in.Name, id), clientIP(r))
		writeJSON(w, 200, map[string]string{"id": id})
	}
}

func (s *Server) handleDeleteLink(w http.ResponseWriter, r *http.Request) {
	var n string
	if s.db.QueryRow(`SELECT name FROM links WHERE id=?`, r.PathValue("id")).Scan(&n) != nil {
		http.Error(w, "not found", 404)
		return
	}
	s.db.Exec(`DELETE FROM links WHERE id=?`, r.PathValue("id"))
	s.audit(user(r), "link.delete", n, clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// The Links tile layout, one for the whole site: {"groups":[{"name":"Hypervisors","keys":["<link id>","npm:<host id>"]}],"p":{"<key>":[x,y]}}; p is the free-form canvas spot of each tile.
// A link missing from it shows at the end of its own group. Reset deletes it.
const linksLayoutKey = "links_layout"

func (s *Server) handleLinksLayout(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<18)
	var doc struct {
		Groups []struct {
			Name string   `json:"name"`
			Keys []string `json:"keys"`
		} `json:"groups"`
		P map[string][]int `json:"p,omitempty"` // free-form canvas spots {key:[x,y]}
	}
	if json.NewDecoder(r.Body).Decode(&doc) != nil || doc.Groups == nil {
		http.Error(w, "that is not a Links layout (needs groups)", 400)
		return
	}
	if len(doc.P) > 2000 {
		http.Error(w, "too many tile positions", 400)
		return
	}
	for _, v := range doc.P {
		if len(v) != 2 || v[0] < 0 || v[1] < 0 || v[0] > 20000 || v[1] > 100000 {
			http.Error(w, "a tile position must be [x,y] and not negative", 400)
			return
		}
	}
	b, _ := json.Marshal(doc) // re-encoded so only known fields are stored
	s.db.Exec(`INSERT INTO settings(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, linksLayoutKey, string(b))
	s.audit(user(r), "links.layout", "layout saved", clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleLinksLayoutReset(w http.ResponseWriter, r *http.Request) {
	s.db.Exec(`DELETE FROM settings WHERE k=?`, linksLayoutKey)
	s.audit(user(r), "links.layout", "layout reset", clientIP(r))
	writeJSON(w, 200, map[string]bool{"ok": true})
}
