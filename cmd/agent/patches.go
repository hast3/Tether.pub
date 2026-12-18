package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/hast3/tether/internal/proto"
)

// Patching: the agent reports which updates are waiting (count, security ones apart, reboot pending).
// Installing is done by the server sending a normal command, so the never-run list, rate limit and audit apply.

const maxListed = 200 // updates listed per machine; the counts are always complete

var patchMu sync.Mutex

// checkPatches finds the machine's package manager and asks it what is pending. Only one check runs at a time.
func checkPatches() *proto.Patches {
	if !patchMu.TryLock() {
		return nil
	}
	defer patchMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	p := &proto.Patches{}
	if runtime.GOOS == "windows" {
		p.Manager = "windows"
		out, err := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", winListScript).Output()
		if err != nil {
			p.Err = "Windows Update search failed: " + err.Error()
			return p
		}
		p.Updates, p.Reboot = parseWindows(string(out))
	} else {
		m := findManager()
		if m == nil {
			p.Err = "no supported package manager found"
			return p
		}
		p.Manager = m.name
		if m.refresh != nil {
			command(ctx, m.refresh[0], m.refresh[1:]...).Run() // best effort: a stale list is still a list
		}
		out, err := m.run(ctx, m.list)
		if err != nil {
			p.Err = m.name + " could not list updates: " + err.Error()
			return p
		}
		p.Updates = m.parse(out)
		if m.secList != nil { // dnf/yum: a second listing of only the security updates
			if sout, err := m.run(ctx, m.secList); err == nil {
				sec := map[string]bool{}
				for _, u := range m.parse(sout) {
					sec[u.Name] = true
				}
				for i := range p.Updates {
					p.Updates[i].Security = sec[p.Updates[i].Name]
				}
			}
		}
		_, e1 := os.Stat("/var/run/reboot-required")
		_, e2 := os.Stat("/run/reboot-required")
		p.Reboot = e1 == nil || e2 == nil
		if _, err := exec.LookPath("needs-restarting"); err == nil && (m.name == "dnf" || m.name == "yum") {
			p.Reboot = p.Reboot || command(ctx, "needs-restarting", "-r").Run() != nil // exit 1 = a restart is needed
		}
	}
	p.Users = loggedInUsers(ctx)
	for _, u := range p.Updates {
		p.Pending++
		if u.Security {
			p.Security++
		}
	}
	if len(p.Updates) > maxListed {
		p.Updates = p.Updates[:maxListed]
	}
	return p
}

func sendPatches(send func(proto.Msg) error) {
	if p := checkPatches(); p != nil {
		send(proto.Msg{Type: "patches", Patches: p})
	}
}

// loggedInUsers counts interactive sessions (Windows: console and RDP via quser; Linux: who). nil = could not tell.
func loggedInUsers(ctx context.Context) *int {
	name := "who"
	if runtime.GOOS == "windows" {
		name = "quser"
	}
	out, err := exec.CommandContext(ctx, name).Output()
	if _, isExit := err.(*exec.ExitError); err != nil && !(isExit && len(strings.TrimSpace(string(out))) == 0) {
		return nil // quser exits 1 with nothing on stdout when nobody is logged in
	}
	n := countUsers(string(out), runtime.GOOS == "windows")
	return &n
}

// countUsers: one line per session; quser has a header line first.
func countUsers(out string, header bool) int {
	n := 0
	for _, l := range strings.Split(out, "\n") {
		if strings.TrimSpace(l) != "" {
			n++
		}
	}
	if header && n > 0 {
		n--
	}
	return n
}

func short(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		s = s[:n]
	}
	return s
}

// ---- Linux ----

type linuxManager struct {
	name, bin string
	refresh   []string // optional: refresh the package lists (needs root, goes through sudo)
	list      []string // lists what would be upgraded
	secList   []string // optional: lists only the security updates (parsed the same way)
	parse     func(string) []proto.Update
	okExit    int // an exit code that is not an error (dnf/yum: 100 = updates available)
}

// run executes a listing as root (through sudo when the agent runs as tether) and returns stdout.
func (m linuxManager) run(ctx context.Context, args []string) (string, error) {
	out, err := command(ctx, args[0], args[1:]...).Output()
	if ee, ok := err.(*exec.ExitError); ok {
		if m.okExit != 0 && ee.ExitCode() == m.okExit {
			return string(out), nil
		}
		return "", errors.New(short(string(ee.Stderr)+" "+string(out), 200))
	}
	return string(out), err
}

func findManager() *linuxManager {
	for i := range linuxManagers {
		if _, err := exec.LookPath(linuxManagers[i].bin); err == nil {
			return &linuxManagers[i]
		}
	}
	return nil
}

// Order matters: dnf before yum (newer systems have yum as a link to dnf).
var linuxManagers = []linuxManager{
	{name: "apt", bin: "apt-get", refresh: []string{"apt-get", "update", "-qq"}, list: []string{"apt-get", "-s", "upgrade"}, parse: parseApt},
	{name: "dnf", bin: "dnf", list: []string{"dnf", "-q", "check-update"}, secList: []string{"dnf", "-q", "check-update", "--security"}, parse: parseDnf, okExit: 100},
	{name: "yum", bin: "yum", list: []string{"yum", "-q", "check-update"}, secList: []string{"yum", "-q", "check-update", "--security"}, parse: parseDnf, okExit: 100},
	{name: "zypper", bin: "zypper", refresh: []string{"zypper", "-n", "-q", "refresh"}, list: []string{"zypper", "-n", "-q", "list-patches"}, parse: parseZypper},
	{name: "pacman", bin: "pacman", list: []string{"pacman", "-Qu"}, parse: parsePacman},
}

var aptInst = regexp.MustCompile(`^Inst (\S+) \[([^\]]*)\] \((\S+) ([^)]*)\)`)
var aptInstNew = regexp.MustCompile(`^Inst (\S+) \((\S+) ([^)]*)\)`)

// parseApt reads "apt-get -s upgrade": "Inst name [old] (new suite [arch])". Security = the suite name has "security".
func parseApt(out string) []proto.Update {
	var us []proto.Update
	for _, l := range strings.Split(out, "\n") {
		var name, ver, suite string
		if m := aptInst.FindStringSubmatch(l); m != nil {
			name, ver, suite = m[1], m[3], m[4]
		} else if m := aptInstNew.FindStringSubmatch(l); m != nil {
			name, ver, suite = m[1], m[2], m[3]
		} else {
			continue
		}
		us = append(us, proto.Update{Name: name, Version: ver, Security: strings.Contains(strings.ToLower(suite), "security")})
	}
	return us
}

// ---- Windows ----

// Lists updates not yet installed. Output: one line per update, "KB<TAB>title<TAB>categories", then "REBOOT=1/0".
const winListScript = `$ErrorActionPreference='Stop'
$s=New-Object -ComObject Microsoft.Update.Session
$r=$s.CreateUpdateSearcher().Search('IsInstalled=0 and IsHidden=0')
foreach($u in $r.Updates){ $c=($u.Categories|ForEach-Object{$_.Name}) -join ','; "{0}` + "`t" + `{1}` + "`t" + `{2}" -f ($u.KBArticleIDs -join ','),$u.Title,$c }
$rb=(Test-Path 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\WindowsUpdate\Auto Update\RebootRequired') -or (Test-Path 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Component Based Servicing\RebootPending')
"REBOOT=$([int]$rb)"`

// parseWindows: Security = categories include Security Updates or Critical Updates.
func parseWindows(out string) ([]proto.Update, bool) {
	var us []proto.Update
	reboot := false
	for _, l := range strings.Split(strings.ReplaceAll(out, "\r", ""), "\n") {
		if l == "REBOOT=1" {
			reboot = true
			continue
		}
		f := strings.Split(l, "\t")
		if len(f) != 3 {
			continue
		}
		cat := strings.ToLower(f[2])
		name := f[1]
		if f[0] != "" {
			name = "KB" + strings.ReplaceAll(f[0], ",", ", KB") + " " + name
		}
		us = append(us, proto.Update{Name: name, Security: strings.Contains(cat, "security updates") || strings.Contains(cat, "critical updates")})
	}
	return us, reboot
}

// parseDnf reads "dnf check-update": "name.arch  version  repo" lines; it stops at the obsoleting section.
func parseDnf(out string) []proto.Update {
	var us []proto.Update
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "Obsoleting") {
			break
		}
		f := strings.Fields(l)
		if len(f) != 3 || strings.HasPrefix(l, " ") {
			continue
		}
		i := strings.LastIndex(f[0], ".")
		if i <= 0 {
			continue // not a "name.arch" word: a message line
		}
		us = append(us, proto.Update{Name: f[0][:i], Version: f[1]})
	}
	return us
}

// parseZypper reads "zypper list-patches": Repository | Name | Category | Severity | Interactive | Status | Summary.
// It counts patches (zypper's unit of update), not packages.
func parseZypper(out string) []proto.Update {
	var us []proto.Update
	for _, l := range strings.Split(out, "\n") {
		f := strings.Split(l, "|")
		if len(f) < 7 || strings.TrimSpace(f[5]) != "needed" {
			continue
		}
		us = append(us, proto.Update{Name: strings.TrimSpace(f[1]), Version: strings.TrimSpace(f[3]), Security: strings.TrimSpace(f[2]) == "security"})
	}
	return us
}

// parsePacman reads "pacman -Qu": "name old -> new". Arch does not mark security updates.
func parsePacman(out string) []proto.Update {
	var us []proto.Update
	for _, l := range strings.Split(out, "\n") {
		if f := strings.Fields(l); len(f) == 4 && f[2] == "->" {
			us = append(us, proto.Update{Name: f[0], Version: f[3]})
		}
	}
	return us
}
