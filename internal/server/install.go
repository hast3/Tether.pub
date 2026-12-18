package server

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"sync"

	"github.com/hast3/tether/internal/version"
)

//go:embed scripts
var scriptFS embed.FS

// The agent binaries a machine may download. They sit beside the server binary (the Docker image keeps
// them in /app) or in TETHER_DL_DIR.
var agentFiles = []string{"tether-agent-linux-amd64", "tether-agent-linux-arm64", "tether-agent-windows-amd64.exe"}

type hashed struct {
	size, mod int64
	sum       string
}

var (
	hashMu    sync.Mutex
	hashCache = map[string]hashed{}
)

func dlDir() string {
	if d := os.Getenv("TETHER_DL_DIR"); d != "" {
		return d
	}
	exe, _ := os.Executable()
	return filepath.Dir(exe)
}

// agentHashes returns name -> sha256 for the agent files that exist; a file is re-hashed only when it changes.
func agentHashes() map[string]string {
	hashMu.Lock()
	defer hashMu.Unlock()
	out := map[string]string{}
	for _, n := range agentFiles {
		p := filepath.Join(dlDir(), n)
		fi, err := os.Stat(p)
		if err != nil {
			continue
		}
		c := hashCache[p]
		if c.sum == "" || c.size != fi.Size() || c.mod != fi.ModTime().UnixNano() {
			b, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			s := sha256.Sum256(b)
			c = hashed{fi.Size(), fi.ModTime().UnixNano(), hex.EncodeToString(s[:])}
			hashCache[p] = c
		}
		out[n] = c.sum
	}
	return out
}

// baseURL is the address agents and install lines use: TETHER_PUBLIC_URL if set, else how the caller reached us.
func baseURL(r *http.Request) string {
	if u := strings.TrimRight(strings.TrimSpace(os.Getenv("TETHER_PUBLIC_URL")), "/"); u != "" {
		return u
	}
	scheme := "http"
	if isHTTPS(r) {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func (s *Server) handleInstallScript(name string) http.HandlerFunc { return s.installScript(name, false) }

// directLAN: the real caller is on the LAN. Through a trusted proxy (TETHER_TRUSTED_PROXIES) the caller is the last
// X-Forwarded-For entry, which must be present and valid. From any other peer, forwarding headers mean "not direct".
func directLAN(r *http.Request) bool {
	if isRemote(r) { // through the tunnel the last hop can be a LAN address (cloudflared, or NPM after it)
		return false
	}
	h, _, _ := net.SplitHostPort(r.RemoteAddr)
	p := net.ParseIP(h)
	for _, n := range trustedProxies {
		if p != nil && n.Contains(p) {
			xs := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
			p = net.ParseIP(strings.TrimSpace(xs[len(xs)-1]))
			return p != nil && (p.IsPrivate() || p.IsLoopback())
		}
	}
	if r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("X-Forwarded-Proto") != "" || r.Header.Get("X-Real-IP") != "" || r.TLS != nil {
		return false
	}
	return p != nil && (p.IsPrivate() || p.IsLoopback())
}

// installScript: withKey is the short /i line typed on a console: LAN only, with a fresh single-use token valid 10 minutes baked in.
func (s *Server) installScript(name string, withKey bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok := ""
		if withKey {
			if !directLAN(r) {
				// 200 with a script that explains itself: curl -f turns a 403 into a bare "HTTP 403" with no text.
				msg := "Tether: the short install line only works on the LAN. Run it from a machine on the LAN: curl -fsS " + baseURL(r) + "/i | sudo sh, or use Add machine in the dashboard."
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				if name == "install.ps1" {
					w.Write([]byte("Write-Host '" + msg + "'\n"))
				} else {
					w.Write([]byte("echo '" + msg + "' >&2\nexit 1\n"))
				}
				return
			}
			tok = randToken(24)
			s.db.Exec(`INSERT INTO enroll_tokens(token_hash,expires,created_by,max_uses,label) VALUES(?,?,?,1,'short install line')`,
				hashToken(tok), time.Now().Add(10*time.Minute).Unix(), "lan "+clientIP(r))
			s.audit("lan "+clientIP(r), "enroll-token.create", "1 use, valid 10 min, short install line", clientIP(r))
		}
		h := agentHashes()
		b, _ := scriptFS.ReadFile("scripts/" + name)
		sha := map[string]string{"install.ps1": h["tether-agent-windows-amd64.exe"], "install.sh": h["tether-agent-linux-amd64"]}[name]
		if sha == "" {
			http.Error(w, "agent binary not available on this server", http.StatusNotFound)
			return
		}
		body := strings.NewReplacer("@@SERVER@@", baseURL(r), "@@TOKEN@@", tok, "@@SHA_WIN@@", strings.ToUpper(sha), "@@SHA_LINUX@@", sha, "@@SHA_LINUX_ARM64@@", h["tether-agent-linux-arm64"]).Replace(string(b))
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write([]byte(body))
	}
}

func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == "manifest.json" {
		writeJSON(w, 200, map[string]any{"version": version.V, "files": agentHashes()})
		return
	}
	for _, n := range agentFiles {
		if n == name {
			w.Header().Set("Cache-Control", "no-store")
			http.ServeFile(w, r, filepath.Join(dlDir(), n))
			return
		}
	}
	http.NotFound(w, r)
}
