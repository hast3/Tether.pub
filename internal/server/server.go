// Package server is the Tether server: auth, agent hub, API and embedded UI.
package server

import (
	"database/sql"
	"embed"
	"encoding/json"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/hast3/tether/internal/hv"
	"github.com/hast3/tether/internal/network"
	"github.com/hast3/tether/internal/proto"
	"github.com/hast3/tether/internal/storage"
	"github.com/hast3/tether/internal/version"
)

//go:embed web
var webFS embed.FS

const (
	sessionIdle = 30 * time.Minute
	sessionMax  = 8 * time.Hour
	cookieName  = "tether_session"
)

type live struct {
	hello      proto.Hello
	stats      proto.Stats
	seen       time.Time
	lastSample int64  // minute (unix) of the last stored history sample
	disconn    func() // closes the agent connection (used on revoke)
	send       func(proto.Msg) error
}

type Server struct {
	db        *sql.DB
	dir       string // data folder (next to the database)
	secure    bool // cookies get the Secure flag when serving TLS
	mu        sync.Mutex
	tickets   map[string]ticket // password-ok, waiting for TOTP
	fails     map[string]*failure
	liveState map[string]*live
	key       []byte                                         // encrypts saved credentials
	wmu       sync.Mutex
	npm       npmState // Nginx Proxy Manager read-only link (npm.go)
	wstate    map[string]*wstat // last result of each watched service or certificate
	pollMiss  map[string]int    // storage/network polls in a row that failed, by "st:id" / "nw:id" (poll loop only)
	notify    func(string) string                            // replaces the Telegram send (tests)
	hostID    string                                         // the machine whose agent runs on the server host (see sameHost)
	hvNew     func(hv.Config) (hv.Provider, error)           // replaces hv.New (tests)
	stNew     func(storage.Config) (storage.Provider, error) // replaces storage.New (tests)
	stWait    map[string]chan proto.Msg                      // agent storage polls waiting for an answer, by machine id (guarded by mu)
	stAgent   sync.Mutex                                     // one agent storage poll at a time
	nwNew     func(network.Config) (network.Source, error)   // replaces network.New (tests)
	nwCache   map[string]nwSnap                              // latest network poll per controller (guarded by mu)
	stCache   map[string]stSnap                              // latest storage poll per NAS (guarded by mu)
	veeam     veeamData                                      // latest Veeam poll (guarded by mu)
	veeamExec func(mid string) (string, error)               // replaces veeamRead (tests)
	imp       *importPending                                 // an uploaded export waiting for Apply (guarded by mu)
	impID     string
}

func New(dbPath string, secure bool) (*Server, error) {
	db, err := openDB(dbPath)
	if err != nil {
		return nil, err
	}
	key, err := loadSecretKey(filepath.Dir(dbPath))
	if err != nil {
		return nil, err
	}
	s := &Server{dir: filepath.Dir(dbPath), key: key, db: db, secure: secure, tickets: map[string]ticket{}, fails: map[string]*failure{}, liveState: map[string]*live{}, wstate: map[string]*wstat{}, pollMiss: map[string]int{}}
	if err := s.bootstrapAdmin(); err != nil {
		return nil, err
	}
	s.seedScripts()
	s.migrateTelegram()
	s.migrateAutomations()
	return s, nil
}

// bootstrapAdmin creates the first user with a random password, printed once to the log.
func (s *Server) bootstrapAdmin() error {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n); err != nil || n > 0 {
		return err
	}
	pw := randToken(12)
	if _, err := s.db.Exec(`INSERT INTO users(name,pass_hash,created) VALUES('admin',?,?)`, hashPassword(pw), now()); err != nil {
		return err
	}
	log.Printf("FIRST RUN: created user 'admin' with password: %s  (you will set up MFA at first login)", pw)
	s.audit("system", "bootstrap", "created admin user", "")
	return nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	// public
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("POST /api/login/totp", s.handleLoginTOTP)
	mux.HandleFunc("POST /api/agent/enroll", s.handleAgentEnroll)
	mux.HandleFunc("GET /api/agent/ws", s.handleAgentWS)
	// session-protected
	mux.HandleFunc("GET /api/me", s.authed(s.handleMe))
	mux.HandleFunc("POST /api/logout", s.authed(s.handleLogout))
	mux.HandleFunc("POST /api/password", s.authed(s.handleChangePassword))
	mux.HandleFunc("GET /api/recovery-codes", s.authed(s.handleRecoveryStatus))
	mux.HandleFunc("POST /api/recovery-codes", s.authed(s.handleRecoveryNew))
	mux.HandleFunc("GET /api/version", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]string{"version": version.V})
	})
	mux.HandleFunc("GET /api/updater", s.authed(s.handleUpdaterGet))
	mux.HandleFunc("POST /api/updater/run", s.authed(s.handleUpdaterRun))
	mux.HandleFunc("GET /api/machines", s.authedOrToken(s.handleMachines))
	mux.HandleFunc("POST /api/machines/{id}/exec", s.authedOrToken(s.handleExec))
	mux.HandleFunc("GET /api/commands/{id}", s.authedOrToken(s.handleCommand))
	mux.HandleFunc("GET /api/tokens", s.authed(s.handleTokens))
	mux.HandleFunc("POST /api/tokens", s.authed(s.handleNewToken))
	mux.HandleFunc("POST /api/tokens/{id}/revoke", s.authed(s.handleRevokeToken))
	mux.HandleFunc("POST /api/machines/{id}/revoke", s.authed(s.handleRevoke))
	mux.HandleFunc("POST /api/machines/{id}/roles", s.authed(s.handleRoles))
	mux.HandleFunc("POST /api/machines/{id}/kind", s.authed(s.handleKind))
	mux.HandleFunc("POST /api/machines/{id}/remote", s.authed(s.handleRemote))
	mux.HandleFunc("POST /api/enroll-tokens", s.authedOrScope("enroll",s.handleNewEnrollToken))
	mux.HandleFunc("GET /api/enroll-tokens", s.authed(s.handleEnrollTokens))
	mux.HandleFunc("POST /api/enroll-tokens/{id}/revoke", s.authed(s.handleRevokeEnrollToken))
	mux.HandleFunc("GET /install.ps1", s.handleInstallScript("install.ps1"))
	mux.HandleFunc("GET /install.sh", s.handleInstallScript("install.sh"))
	mux.HandleFunc("GET /i", s.installScript("install.sh", true))
	mux.HandleFunc("GET /i.ps1", s.installScript("install.ps1", true))
	mux.HandleFunc("GET /dl/{name}", s.handleDownload)
	mux.HandleFunc("GET /setup", s.handleSetupPage)
	mux.HandleFunc("GET /setup/tether-setup.exe", s.handleSetupFile)
	mux.HandleFunc("GET /api/setup-installer", s.authed(s.handleSetupDownload))
	mux.HandleFunc("/api/lan-key", s.authed(s.handleLanKey))
	mux.HandleFunc("GET /api/machines/{id}/history", s.authed(s.handleHistory))
	mux.HandleFunc("GET /api/machines/{id}/inventory", s.authed(s.handleInventory))
	mux.HandleFunc("GET /api/machines/{id}/commands", s.authed(s.handleMachineCommands))
	mux.HandleFunc("GET /api/machines/{id}/alerts", s.authed(s.handleAlerts))
	mux.HandleFunc("POST /api/machines/{id}/alerts", s.authed(s.handleAlertsToggle))
	mux.HandleFunc("POST /api/machines/{id}/alertcfg", s.authed(s.handleAlertCfg))
	mux.HandleFunc("GET /api/machines/{id}/patches", s.authed(s.handlePatches))
	mux.HandleFunc("POST /api/machines/{id}/patches/check", s.authed(s.handlePatchCheck))
	mux.HandleFunc("POST /api/machines/{id}/patches/install", s.authedOrToken(s.handlePatchInstall))
	mux.HandleFunc("GET /api/machines/{id}/backups", s.authed(s.handleBackups))
	mux.HandleFunc("POST /api/machines/{id}/backups", s.authed(s.handleBackupSave))
	mux.HandleFunc("GET /api/settings", s.authed(s.handleSettings))
	mux.HandleFunc("POST /api/settings", s.authed(s.handleSaveSettings))
	mux.HandleFunc("GET /api/rack", s.authed(s.handleRackGet))
	mux.HandleFunc("POST /api/rack", s.authed(s.handleRackSave))
	mux.HandleFunc("GET /api/overview", s.authed(s.handleOverviewGet))
	mux.HandleFunc("POST /api/overview", s.authed(s.handleOverviewSave))
	mux.HandleFunc("POST /api/alerts/test", s.authed(s.handleTestAlert))
	mux.HandleFunc("GET /api/channels", s.authed(s.handleChannels))
	mux.HandleFunc("POST /api/channels", s.authed(s.handleSaveChannel))
	mux.HandleFunc("POST /api/channels/routes", s.authed(s.handleSaveRoutes))
	mux.HandleFunc("POST /api/channels/{id}/delete", s.authed(s.handleDeleteChannel))
	mux.HandleFunc("POST /api/channels/{id}/test", s.authed(s.handleTestChannel))
	mux.HandleFunc("POST /api/watches", s.authed(s.handleSaveWatch))
	mux.HandleFunc("POST /api/watches/{id}/delete", s.authed(s.handleDeleteWatch))
	mux.HandleFunc("GET /api/credentials", s.authedOrScope("read", s.handleCredentials))
	mux.HandleFunc("POST /api/credentials", s.authedOrScope("docs", s.handleSaveCredential))
	mux.HandleFunc("POST /api/credentials/reveal", s.authed(s.handleRevealCredential))
	mux.HandleFunc("POST /api/credentials/delete", s.authed(s.handleDeleteCredential))
	mux.HandleFunc("GET /api/audit", s.authed(s.handleAudit))
	mux.HandleFunc("GET /api/alerts", s.authed(s.handleAllAlerts))
	mux.HandleFunc("POST /api/alerts/dismiss", s.authed(s.handleAlertDismiss))
	mux.HandleFunc("POST /api/alerts/mute", s.authed(s.handleAlertMute))
	mux.HandleFunc("GET /api/scripts", s.authed(s.handleScripts))
	mux.HandleFunc("POST /api/scripts", s.authed(s.handleSaveScript))
	mux.HandleFunc("POST /api/scripts/{id}/delete", s.authed(s.handleDeleteScript))
	mux.HandleFunc("POST /api/scripts/{id}/run", s.authed(s.handleRunScript))
	mux.HandleFunc("GET /api/scripts/{id}/runs", s.authed(s.handleScriptRuns))
	mux.HandleFunc("GET /api/updates/schedule", s.authed(s.handleUpdSchedule))
	mux.HandleFunc("POST /api/updates/windows", s.authed(s.handleSaveUpdWindow))
	mux.HandleFunc("POST /api/updates/windows/{id}/delete", s.authed(s.handleDeleteUpdWindow))
	mux.HandleFunc("POST /api/updates/off", s.authed(s.handleUpdOff))
	mux.HandleFunc("POST /api/updates/tonight", s.authed(s.handleRestartTonight))
	mux.HandleFunc("POST /api/updates/cancel-tonight", s.authed(s.handleCancelTonight))
	mux.HandleFunc("GET /api/automations", s.authed(s.handleAutomations))
	mux.HandleFunc("POST /api/automations", s.authed(s.handleSaveAutomation))
	mux.HandleFunc("POST /api/automations/{id}/toggle", s.authed(s.handleToggleAutomation))
	mux.HandleFunc("POST /api/automations/{id}/run", s.authed(s.handleRunAutomation))
	mux.HandleFunc("POST /api/automations/{id}/delete", s.authed(s.handleDeleteAutomation))
	mux.HandleFunc("GET /api/flows", s.authed(s.handleFlows))
	mux.HandleFunc("POST /api/flows", s.authed(s.handleSaveFlow))
	mux.HandleFunc("GET /api/flow-templates", s.authed(s.handleFlowTemplates))
	mux.HandleFunc("POST /api/flows/{id}/toggle", s.authed(s.handleToggleFlow))
	mux.HandleFunc("POST /api/flows/{id}/run", s.authed(s.handleRunFlow))
	mux.HandleFunc("POST /api/flows/{id}/test", s.authed(s.handleTestFlow))
	mux.HandleFunc("POST /api/flows/{id}/stop", s.authed(s.handleStopFlow))
	mux.HandleFunc("POST /api/flows/{id}/webhook/{node}", s.authed(s.handleHookToken))
	mux.HandleFunc("POST /api/hook/{token}", s.handleHook)
	mux.HandleFunc("POST /api/flows/{id}/delete", s.authed(s.handleDeleteFlow))
	mux.HandleFunc("GET /api/flows/{id}/runs", s.authed(s.handleFlowRuns))
	mux.HandleFunc("GET /api/flow-runs/{run}", s.authed(s.handleFlowRun))
	mux.HandleFunc("POST /api/flow-runs/{run}/answer", s.authed(s.handleAnswerApproval))
	mux.HandleFunc("GET /api/hypervisors", s.authed(s.handleHypervisors))
	mux.HandleFunc("POST /api/hypervisors", s.authed(s.handleSaveHypervisor))
	mux.HandleFunc("POST /api/hypervisors/{id}/delete", s.authed(s.handleDeleteHypervisor))
	mux.HandleFunc("GET /api/hypervisors/{id}/vms", s.authed(s.handleHypervisorVMs))
	mux.HandleFunc("POST /api/hypervisors/{id}/ops-login", s.authed(s.handleOpsLogin))
	mux.HandleFunc("GET /api/storage", s.authed(s.handleStorages))
	mux.HandleFunc("POST /api/storage", s.authed(s.handleSaveStorage))
	mux.HandleFunc("POST /api/storage/{id}/delete", s.authed(s.handleDeleteStorage))
	mux.HandleFunc("GET /api/storage/{id}/data", s.authed(s.handleStorageData))
	mux.HandleFunc("GET /api/network", s.authed(s.handleNetworks))
	mux.HandleFunc("POST /api/network", s.authed(s.handleSaveNetwork))
	mux.HandleFunc("POST /api/network/{id}/delete", s.authed(s.handleDeleteNetwork))
	mux.HandleFunc("GET /api/network/{id}/data", s.authed(s.handleNetworkData))
	mux.HandleFunc("POST /api/network/{id}/allow-actions", s.authed(s.handleNetworkAllow))
	mux.HandleFunc("POST /api/network/{id}/action", s.authed(s.handleNetworkAction))
	mux.HandleFunc("GET /api/backups/proxmox", s.authed(s.handleBackupsProxmox))
	mux.HandleFunc("GET /api/backups/veeam", s.authed(s.handleVeeamState))
	mux.HandleFunc("GET /api/vm-map", s.authed(s.handleVMMap))
	mux.HandleFunc("POST /api/hypervisors/{id}/vm-info", s.authed(s.handleVMInfo))
	mux.HandleFunc("POST /api/hypervisors/{id}/vm-action", s.authed(s.handleVMAction))
	mux.HandleFunc("POST /api/hypervisors/{id}/view", s.authed(s.handleHVView))
	mux.HandleFunc("POST /api/hypervisors/{id}/vm-screen", s.authed(s.handleVMScreen))
	mux.HandleFunc("POST /api/hypervisors/{id}/iso-upload", s.authed(s.handleISOUpload))
	mux.HandleFunc("POST /api/hypervisors/{id}/vm-templates", s.authed(s.handleVMTemplates))
	mux.HandleFunc("POST /api/hypervisors/{id}/vm-clone", s.authed(s.handleVMClone))
	mux.HandleFunc("POST /api/hypervisors/{id}/community", s.authed(s.handleCommunity))
	mux.HandleFunc("GET /api/community/scripts", s.authed(s.handleCommunityList))
	mux.HandleFunc("GET /api/community/script", s.authed(s.handleCommunityDetail))
	mux.HandleFunc("GET /api/groups", s.authed(s.handleGroups))
	mux.HandleFunc("POST /api/groups", s.authed(s.handleSaveGroup))
	mux.HandleFunc("POST /api/groups/{id}/delete", s.authed(s.handleDeleteGroup))
	mux.HandleFunc("POST /api/groups/{id}/member", s.authed(s.handleGroupMember))
	mux.HandleFunc("GET /api/links", s.authed(s.handleLinks))
	mux.HandleFunc("POST /api/links", s.authed(s.handleSaveLink))
	mux.HandleFunc("GET /api/certs", s.authed(s.handleCerts))
	mux.HandleFunc("POST /api/links/layout", s.authed(s.handleLinksLayout))
	mux.HandleFunc("POST /api/links/layout/reset", s.authed(s.handleLinksLayoutReset))
	mux.HandleFunc("POST /api/links/{id}/delete", s.authed(s.handleDeleteLink))
	mux.HandleFunc("POST /api/npm", s.authed(s.handleSaveNPM))
	mux.HandleFunc("POST /api/npm/test", s.authed(s.handleTestNPM))
	mux.HandleFunc("POST /api/npm/refresh", s.authed(s.handleRefreshNPM))
	mux.HandleFunc("POST /api/npm/delete", s.authed(s.handleDeleteNPM))
	mux.HandleFunc("POST /api/export", s.authed(s.handleExport))
	mux.HandleFunc("GET /api/fresh", s.handleFresh)
	mux.HandleFunc("POST /api/import/preview", s.authedOrFresh(s.handleImportPreview))
	mux.HandleFunc("POST /api/import/apply", s.authedOrFresh(s.handleImportApply))
	mux.HandleFunc("GET /api/kb", s.authedOrScope("read", s.handleKB))
	mux.HandleFunc("POST /api/kb", s.authedOrScope("docs", s.handleSaveKB))
	mux.HandleFunc("POST /api/kb/{id}/reviewed", s.authed(s.handleReviewKB))
	mux.HandleFunc("POST /api/kb/{id}/delete", s.authed(s.handleDeleteKB))
	mux.HandleFunc("GET /api/status", s.handleStatus) // own bearer key, for dashboard tiles
	sub, _ := fs.Sub(webFS, "web")
	files := http.FileServer(http.FS(sub))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache") // revalidate every time so a reload brings the new files
		files.ServeHTTP(w, r)
	})
	return s.headers(mux)
}

// headers adds security headers and a CSRF guard: state-changing requests must carry
// a custom header, which browsers will not send cross-site without a CORS preflight.
func (s *Server) headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; frame-ancestors 'none'")
		if s.remoteGate(w, r) {
			return
		}
		if r.Method == http.MethodPost && r.URL.Path != "/api/agent/enroll" && r.Header.Get("X-Tether") != "1" {
			http.Error(w, "missing X-Tether header", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// trustedProxies: peers (e.g. Nginx Proxy Manager) whose X-Forwarded-For we believe.
// Set TETHER_TRUSTED_PROXIES to comma-separated IPs/CIDRs; empty = trust nobody.
var trustedProxies = parseProxies(os.Getenv("TETHER_TRUSTED_PROXIES"))

func parseProxies(list string) (out []*net.IPNet) {
	for _, f := range strings.Split(list, ",") {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if !strings.Contains(f, "/") {
			f += "/32"
			if strings.Contains(f, ":") {
				f = strings.TrimSuffix(f, "/32") + "/128"
			}
		}
		if _, n, err := net.ParseCIDR(f); err == nil {
			out = append(out, n)
		} else {
			log.Printf("TETHER_TRUSTED_PROXIES: ignoring %q", f)
		}
	}
	return
}

func clientIP(r *http.Request) string {
	if isRemote(r) {
		return remoteIP(r)
	}
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	if p := net.ParseIP(h); p != nil {
		for _, n := range trustedProxies {
			if n.Contains(p) {
				// proxies append, so the last entry is what the proxy itself saw
				xs := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
				if v := net.ParseIP(strings.TrimSpace(xs[len(xs)-1])); v != nil {
					return v.String()
				}
			}
		}
	}
	return h
}

// isHTTPS: the browser used TLS, directly or through a proxy that says so.
func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func readJSON(r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(nil, r.Body, 1<<16)
	return json.NewDecoder(r.Body).Decode(v) == nil
}
