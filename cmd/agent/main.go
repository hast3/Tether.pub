// tether-agent: enrolls with a Tether server, then streams live stats over an outbound WebSocket.
package main

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/hast3/tether/internal/proto"
	tetherversion "github.com/hast3/tether/internal/version"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
	gnet "github.com/shirou/gopsutil/v4/net"
)

var version = tetherversion.V

//go:embed rustdesk_install.sh
var rustdeskInstall string

//go:embed rustdesk_install.ps1
var rustdeskInstallWin string

type config struct {
	Server  string `json:"server"`
	AgentID string `json:"agentId"`
	Key     string `json:"key"`
}

func main() {
	cfgPath := flag.String("config", defaultConfig(), "config file")
	serverURL := flag.String("server", "", "server URL, e.g. https://tether.example (enroll)")
	token := flag.String("token", "", "one-time enroll token (enroll)")
	rdPass := flag.String("rustdesk-password", "", "permanent RustDesk password to set at enrol (or env TETHER_RUSTDESK_PASSWORD, or typed at the prompt)")
	install := flag.Bool("install", false, "register as a service (Windows service manager, or systemd) and start it; with --token it enrols first")
	uninstall := flag.Bool("uninstall", false, "stop and remove the service")
	showStorage := flag.Bool("storage-report", false, "print the storage report this host would send, and exit (read-only; for checking a host)")
	flag.Parse()
	if *showStorage {
		out, _ := json.MarshalIndent(storageReport(), "", "  ")
		fmt.Println(string(out))
		return
	}

	if *uninstall {
		if err := uninstallService(); err != nil {
			log.Fatal("uninstall failed: ", err)
		}
		log.Print("service removed (config and binary left in place)")
		return
	}
	updateStartup()
	migrateStartup()
	if *token != "" {
		if err := enroll(*cfgPath, *serverURL, *token); err != nil {
			log.Fatal("enroll failed: ", err)
		}
		log.Print("enrolled; config saved to ", *cfgPath)
		setRustDeskPassword(*rdPass)
	}
	raw, err := os.ReadFile(*cfgPath)
	if err != nil {
		log.Fatalf("no config at %s: run with --server and --token first", *cfgPath)
	}
	var cfg config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		log.Fatal(err)
	}
	if *install {
		if err := installService(); err != nil {
			log.Fatal("install failed: ", err)
		}
		log.Print("service installed and started")
		return
	}
	loop := func() {
		for backoff := time.Second; ; {
			start := time.Now()
			err := run(cfg)
			log.Print("disconnected: ", err)
			if time.Since(start) > time.Minute {
				backoff = time.Second
			}
			time.Sleep(backoff)
			if backoff *= 2; backoff > time.Minute {
				backoff = time.Minute
			}
		}
	}
	if !runAsService(loop) {
		loop()
	}
}

// defaultConfig sits beside the executable so a service install needs no extra paths.
func defaultConfig() string {
	exe, err := os.Executable()
	if err != nil {
		return "tether-agent.json"
	}
	return filepath.Join(filepath.Dir(exe), "tether-agent.json")
}

func enroll(path, server, token string) error {
	server = strings.TrimRight(server, "/")
	hn, _ := os.Hostname()
	body, _ := json.Marshal(proto.EnrollRequest{Token: token, Hostname: hn, OS: runtime.GOOS})
	resp, err := http.Post(server+"/api/agent/enroll", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("server said %s", resp.Status)
	}
	var er proto.EnrollResponse
	if err := json.NewDecoder(resp.Body).Decode(&er); err != nil {
		return err
	}
	out, _ := json.Marshal(config{Server: server, AgentID: er.AgentID, Key: er.Key})
	return os.WriteFile(path, out, 0o600)
}

func run(cfg config) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	url := strings.Replace(cfg.Server, "http", "ws", 1) + "/api/agent/ws" // https->wss, http->ws
	c, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": {"Bearer " + cfg.AgentID + "." + cfg.Key}},
	})
	if err != nil {
		return err
	}
	defer c.CloseNow()
	if err := wsjson.Write(ctx, c, helloMsg()); err != nil {
		return err
	}
	var wmu sync.Mutex // the stats loop and the install task both write
	send := func(m proto.Msg) error { wmu.Lock(); defer wmu.Unlock(); return wsjson.Write(ctx, c, m) }
	go func() { // reads tasks, and notices the server closing the connection (e.g. revoked)
		defer cancel()
		for {
			var m proto.Msg
			if err := wsjson.Read(ctx, c, &m); err != nil {
				return
			}
			if m.Type == "watch" {
				watchMu.Lock()
				watches = m.Watch
				watchMu.Unlock()
				go func() { send(proto.Msg{Type: "backup", Backup: checkWatches()}) }()
			}
			if m.Type == "patchcheck" {
				go sendPatches(send)
			}
			if m.Type == "storagecheck" {
				go func() { send(*storageReport()) }()
			}
			if m.Type == "migrate" {
				migrateAllowed.Store(int32(m.Level))
			}
			if m.Type == "task" && m.Task != nil && m.Task.Kind == "exec" {
				t := *m.Task
				go func() { send(proto.Msg{Type: "taskresult", Result: runCommand(t)}) }()
			}
			if m.Type == "task" && m.Task != nil && m.Task.Kind == "rdpassword" {
				t := *m.Task
				go func() { send(proto.Msg{Type: "taskresult", Result: takeoverRustDesk(t)}) }()
			}
			if m.Type == "task" && m.Task != nil && m.Task.Kind == "rustdesk" {
				t := *m.Task
				go func() { send(proto.Msg{Type: "taskresult", Result: installRustDesk(t, send)}) }()
			}
		}
	}()
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	sentHost, _ := os.Hostname()
	send(proto.Msg{Type: "inventory", Inv: inventory()})
	go selfUpdate(cfg.Server)
	go sendPatches(send)
	for n := 1; ; n++ {
		if n%4320 == 0 { // every 6 h
			go sendPatches(send)
			send(proto.Msg{Type: "inventory", Inv: inventory()})
			go selfUpdate(cfg.Server)
		}
		if n%12 == 0 { // every minute: a renamed machine tells the server now
			if hn, _ := os.Hostname(); hn != sentHost {
				sentHost = hn
				send(helloMsg())
			}
		}
		if n%60 == 0 { // every 5 min
			send(proto.Msg{Type: "backup", Backup: checkWatches()})
			go selfUpdate(cfg.Server) // connect + 6 h alone missed a deploy that came right after a reconnect check
		}
		if err := send(proto.Msg{Type: "stats", Stats: collect()}); err != nil {
			return err
		}
		updateCommit()
		if n == 1 { // first good check-in of this run: a switch of account is confirmed
			migrateCommit()
		}
		if lv := int(migrateAllowed.Swap(0)); lv > 0 {
			runMigrations(send, lv)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}

// rustdeskID returns this machine's RustDesk ID (digits), or "" if the client is missing.
// setRustDeskPassword applies the password the admin gives at install time. It is never
// generated, stored, logged or sent anywhere; if none is given the step is skipped.
func setRustDeskPassword(pw string) {
	if pw == "" {
		pw = os.Getenv("TETHER_RUSTDESK_PASSWORD")
	}
	path := rustdeskPath()
	if path == "" {
		log.Print("RustDesk not installed: skipping RustDesk password")
		return
	}
	if pw == "" {
		if fi, err := os.Stdin.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
			fmt.Print("RustDesk permanent password for this machine (Enter to skip; typing is visible): ")
			pw, _ = bufio.NewReader(os.Stdin).ReadString('\n')
			pw = strings.TrimSpace(pw)
		}
	}
	if pw == "" {
		log.Print("no RustDesk password given: skipped (set one later with: rustdesk --password <password>)")
		return
	}
	if err := command(context.Background(), path, "--password", pw).Run(); err != nil {
		log.Print("rustdesk --password failed: ", err)
		return
	}
	log.Print("RustDesk permanent password set")
}

// rustdeskPath finds an existing client. Windows: the installer does not use PATH, so try Program Files,
// Program Files (x86), then the exe the RustDesk service runs. Linux: PATH, then the usual package dirs.
func rustdeskPath() string {
	var c []string
	if runtime.GOOS == "windows" {
		c = []string{filepath.Join(os.Getenv("ProgramFiles"), "RustDesk", "rustdesk.exe"), filepath.Join(os.Getenv("ProgramFiles(x86)"), "RustDesk", "rustdesk.exe"), rustdeskServiceExe()}
	} else {
		p, _ := exec.LookPath("rustdesk")
		c = []string{p, "/usr/bin/rustdesk", "/usr/lib/rustdesk/rustdesk", "/opt/rustdesk/rustdesk"}
	}
	for _, p := range c {
		if fi, err := os.Stat(p); p != "" && err == nil && !fi.IsDir() {
			return p
		}
	}
	return ""
}

// takeoverRustDesk sets Tether's permanent password on an existing install. It never reinstalls or
// touches the ID; it checks the ID is unchanged and the command succeeded (RustDesk cannot read a password back).
func takeoverRustDesk(t proto.Task) *proto.TaskResult {
	path, fail := rustdeskPath(), func(d string) *proto.TaskResult {
		return &proto.TaskResult{State: "pwfailed", Detail: strings.ReplaceAll(d, t.Password, "***")}
	}
	if path == "" {
		return fail("RustDesk not found (checked Program Files, Program Files (x86), the service exe, PATH)")
	}
	if runtime.GOOS == "linux" && os.Geteuid() != 0 && !useSudo {
		return fail("agent must run as root (or the tether account with sudo) on Linux")
	}
	before := rustdeskID()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if out, err := command(ctx, path, "--password", t.Password).CombinedOutput(); err != nil {
		return fail("rustdesk --password failed: " + strings.TrimSpace(string(out)) + " " + err.Error())
	}
	if after := rustdeskID(); after != before {
		return fail("ID changed from " + before + " to " + after + " (unexpected)")
	}
	return &proto.TaskResult{State: "pwset", Detail: "ID " + before}
}

func helloMsg() proto.Msg {
	hn, _ := os.Hostname()
	return proto.Msg{Type: "hello", Hello: &proto.Hello{Hostname: hn, OS: runtime.GOOS, Arch: runtime.GOARCH, Version: version, RustDesk: rustdeskID(), RDInstalled: rustdeskPath() != "", RolledBack: rolledBackFrom(), RunAs: runAsName(), Virt: virtName(), Kind: machineKind()}}
}

var installing sync.Mutex

// installRustDesk runs the embedded install script as root. The script itself does nothing
// if RustDesk already exists. The password (from the server task) goes in the environment, never logged.
func installRustDesk(t proto.Task, send func(proto.Msg) error) *proto.TaskResult {
	if !installing.TryLock() {
		return &proto.TaskResult{State: "running"}
	}
	defer installing.Unlock()
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" || (runtime.GOOS == "linux" && os.Geteuid() != 0 && !useSudo) {
		return &proto.TaskResult{State: "failed", Detail: "agent must run as root (or the tether account with sudo) on Linux"}
	}
	running.Add(1) // a self-update waits for this, so it cannot kill the install half way
	defer running.Add(-1)
	send(proto.Msg{Type: "taskresult", Result: &proto.TaskResult{State: "running"}})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	rd := []string{"RD_SERVER=" + t.Server, "RD_KEY=" + t.Key, "RD_PW=" + t.Password}
	cmd := command(ctx, "env", append(rd, "sh", "-c", rustdeskInstall)...) // env, because sudo drops the environment
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", rustdeskInstallWin)
	}
	cmd.Env = append(os.Environ(), rd...)
	cmd.WaitDelay = 10 * time.Second // else a child that outlives the timeout holds the pipe open and wedges the install lock for good
	out, err := cmd.CombinedOutput()
	tail := strings.TrimSpace(string(out))
	if t.Password != "" {
		tail = strings.ReplaceAll(tail, t.Password, "***")
	}
	if err != nil {
		if ctx.Err() != nil {
			tail = "timed out after 20 minutes. " + tail
		}
		return &proto.TaskResult{State: "failed", Detail: tail}
	}
	for i := 0; i < 12 && rustdeskID() == ""; i++ { // the ID appears a few seconds after the service starts
		time.Sleep(5 * time.Second)
	}
	send(helloMsg()) // so the ID reaches Tether now, not at the next retry
	return &proto.TaskResult{State: "installed"}
}

func rustdeskID() string {
	path := rustdeskPath()
	if path == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--get-id").Output()
	f := strings.Fields(string(out))
	if err != nil || len(f) == 0 || strings.Trim(f[len(f)-1], "0123456789") != "" {
		return ""
	}
	return f[len(f)-1]
}

func collect() *proto.Stats {
	s := &proto.Stats{}
	if p, err := cpu.Percent(0, false); err == nil && len(p) > 0 {
		s.CPU = p[0]
	}
	if m, err := mem.VirtualMemory(); err == nil {
		s.MemUsed, s.MemTotal = m.Used, m.Total
	}
	if up, err := host.Uptime(); err == nil {
		s.Uptime = up
	}
	s.Disks = disksNow()
	if n, ok := outsideClients(); ok {
		s.Players = &n
	}
	return s
}

// outsideClients counts established connections to a local listening port from a non-private address;
// the server uses it to refuse stopping a game server VM while players are connected.
func outsideClients() (int, bool) {
	cs, err := gnet.Connections("tcp")
	if err != nil {
		return 0, false // unreadable: report nothing, so the server refuses rather than assume nobody
	}
	listen := map[uint32]bool{}
	for _, c := range cs {
		if c.Status == "LISTEN" {
			listen[c.Laddr.Port] = true
		}
	}
	n := 0
	for _, c := range cs {
		if ip, err := netip.ParseAddr(c.Raddr.IP); err == nil && c.Status == "ESTABLISHED" && listen[c.Laddr.Port] &&
			!ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() && !ip.IsUnspecified() {
			n++
		}
	}
	return n, true
}
