package server

import (
	"embed"
	"encoding/json"
	"net/http"
	"sort"
)

// Starter flows (slice 6): plain JSON shipped in the binary. "Use template" opens one in the editor as an unsaved, switched-off flow;
// saving goes through validateFlow like any flow, so the Ask first rule and every other check still apply.

//go:embed flowtemplates
var flowTplFS embed.FS

type flowTemplate struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	About string  `json:"about"`
	Doc   flowDoc `json:"doc"`
}

func (s *Server) flowTemplates() []flowTemplate {
	files, _ := flowTplFS.ReadDir("flowtemplates")
	out := []flowTemplate{}
	for _, f := range files {
		var t flowTemplate
		b, _ := flowTplFS.ReadFile("flowtemplates/" + f.Name())
		if json.Unmarshal(b, &t) != nil {
			continue
		}
		for i := range t.Doc.Nodes {
			// a script named in the template is looked up here, because script ids differ on every server
			if n := &t.Doc.Nodes[i]; n.Cfg["scriptName"] != nil {
				n.Cfg["script"] = ""
				if sc := s.loadScripts(`WHERE name=?`, cfgStr(n.Cfg, "scriptName")); len(sc) > 0 {
					n.Cfg["script"] = sc[0].ID
				}
				delete(n.Cfg, "scriptName")
			}
		}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (s *Server) handleFlowTemplates(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.flowTemplates())
}
