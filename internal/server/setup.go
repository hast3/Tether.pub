package server

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/hast3/tether/internal/proto"
)

// The Windows double-click installer: dist/tether-setup-windows-amd64.exe plus a trailer holding this server's
// address and an enrol token (see proto.SetupMagic). The file is built per download.
const setupExe = "tether-setup-windows-amd64.exe"

const lanLabel = "LAN key"

func setupFile(server, token string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(dlDir(), setupExe))
	if err != nil {
		return nil, err
	}
	p, _ := json.Marshal(map[string]string{"server": server, "token": token})
	n := make([]byte, 4)
	binary.LittleEndian.PutUint32(n, uint32(len(p)))
	return append(append(append(b, p...), n...), proto.SetupMagic...), nil
}

func sendSetup(w http.ResponseWriter, r *http.Request, token string) {
	b, err := setupFile(baseURL(r), token)
	if err != nil {
		http.Error(w, "the Windows installer is not available on this server", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="tether-setup.exe"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b)
}

// handleSetupDownload (signed in): an installer with a fresh single-use token, valid 1 hour.
func (s *Server) handleSetupDownload(w http.ResponseWriter, r *http.Request) {
	tok := randToken(24)
	s.db.Exec(`INSERT INTO enroll_tokens(token_hash,expires,created_by,max_uses,label) VALUES(?,?,?,1,'installer download')`,
		hashToken(tok), time.Now().Add(time.Hour).Unix(), user(r))
	s.audit(user(r), "enroll-token.create", "1 use(s), valid 1h, installer download", clientIP(r))
	sendSetup(w, r, tok)
}

func (s *Server) lanKey() string { return s.setting("lan_key") } // not in settingDefaults: the Settings page cannot read or set it

// handleLanKey: GET tells whether the reusable key is on; POST {on} turns it on (new key) or off (revokes it).
func (s *Server) handleLanKey(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var in struct{ On bool }
		readJSON(r, &in)
		s.db.Exec(`UPDATE enroll_tokens SET revoked=1 WHERE label=? AND revoked=0`, lanLabel)
		s.db.Exec(`DELETE FROM settings WHERE k='lan_key'`)
		if in.On {
			tok := randToken(24)
			s.db.Exec(`INSERT INTO enroll_tokens(token_hash,expires,created_by,max_uses,label) VALUES(?,?,?,100000,?)`,
				hashToken(tok), time.Now().Add(365*24*time.Hour).Unix(), user(r), lanLabel)
			s.db.Exec(`INSERT INTO settings(k,v) VALUES('lan_key',?)`, tok)
		}
		s.audit(user(r), "lan-key", fmt.Sprint("on=", in.On), clientIP(r))
	}
	writeJSON(w, 200, map[string]bool{"on": s.lanKey() != ""})
}

// handleSetupFile (public): the installer carrying the reusable key. 404 while the key is off.
func (s *Server) handleSetupFile(w http.ResponseWriter, r *http.Request) {
	k := s.lanKey()
	if k == "" {
		http.Error(w, "the shared installer is switched off", http.StatusNotFound)
		return
	}
	sendSetup(w, r, k)
}

const setupPage = `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Tether setup</title>
<style>body{font:18px system-ui,sans-serif;max-width:30em;margin:3em auto;padding:0 1em;text-align:center}
a.big{display:block;background:#2563eb;color:#fff;text-decoration:none;padding:1em;border-radius:10px;font-size:1.4em;margin:1em 0}
pre{background:#111;color:#eee;text-align:left;padding:.8em;border-radius:8px;font-size:.8em;white-space:pre-wrap;word-break:break-all}
button{font:inherit;padding:.5em 1.2em;border-radius:8px;border:0;background:#2563eb;color:#fff}
.off{padding:1em;border:1px solid #888;border-radius:10px}</style>
<h1>Tether</h1>
%s`

func (s *Server) handleSetupPage(w http.ResponseWriter, r *http.Request) {
	body := `<p>Windows PC, 64-bit.</p><a class="big" href="/setup/tether-setup.exe">Download for Windows</a>
<p>Open the file and answer <b>Yes</b> when Windows asks. A message tells you when it is done, and this PC appears in Tether.</p>
<hr><p>Linux (64-bit): paste this in a terminal. It needs sudo or root.</p>
<pre id="cmd">` + html.EscapeString("curl -fsSL "+baseURL(r)+"/install.sh | sudo sh -s -- --token "+s.lanKey()) + `</pre>
<button id="copy">Copy</button><script src="/copy.js"></script>`
	if s.lanKey() == "" {
		body = `<p class="off">The shared installer is switched off. Ask the Tether admin to switch it on, or to send you a personal installer.</p>`
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, setupPage, body)
}
