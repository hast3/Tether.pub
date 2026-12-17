//go:build !windows

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const agentDir = "/opt/tether-agent" // where install.sh puts it; an agent anywhere else is left alone

func sh(args ...string) error {
	if out, err := exec.Command(args[0], args[1:]...).CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// migrateAccount (level 1) moves a root agent onto the dedicated tether account, like install.sh does. Runs as root.
func migrateAccount() (string, bool, error) {
	exe, _ := os.Executable()
	if useSudo {
		return "already runs as tether", false, nil
	}
	if os.Geteuid() != 0 {
		return "skipped: agent is not root and not the tether account", false, nil
	}
	if filepath.Dir(exe) != agentDir {
		return "skipped: agent is not in " + agentDir, false, nil
	}
	for _, t := range []string{"sudo", "visudo", "useradd", "systemctl"} {
		if _, err := exec.LookPath(t); err != nil {
			return "skipped: " + t + " is not installed", false, nil
		}
	}
	if exec.Command("id", "tether").Run() != nil {
		if err := sh("useradd", "--system", "--no-create-home", "--home-dir", agentDir, "--shell", "/usr/sbin/nologin", "--comment", "Tether agent", "tether"); err != nil {
			return "", false, err
		}
	}
	exec.Command("passwd", "-l", "tether").Run()
	tmp := "/etc/sudoers.d/.tether.tmp"
	if err := os.WriteFile(tmp, []byte("tether ALL=(ALL) NOPASSWD:ALL\n"), 0o440); err != nil {
		return "", false, err
	}
	if err := sh("visudo", "-cf", tmp); err != nil {
		os.Remove(tmp)
		return "", false, err
	}
	if err := os.Rename(tmp, "/etc/sudoers.d/tether"); err != nil {
		return "", false, err
	}
	if _, err := os.Stat("/etc/audit/rules.d"); err == nil {
		os.WriteFile("/etc/audit/rules.d/tether.rules", []byte("-a always,exit -F arch=b64 -S execve -F uid=tether -k tether-agent\n"), 0o640)
		exec.Command("augenrules", "--load").Run()
	}
	if err := sh("chown", "-R", "tether:", agentDir); err != nil {
		return "", false, err
	}
	if err := sh("sudo", "-n", "-u", "tether", "sudo", "-n", "true"); err != nil { // the account must work before the service is switched
		return "", false, err
	}
	writeMigrating()
	if err := os.WriteFile(unitPath, []byte(unitText(exe, "tether")), 0o644); err != nil {
		return "", false, err
	}
	if err := sh("systemctl", "daemon-reload"); err != nil {
		return "", false, err
	}
	return "now runs as tether", true, nil // the caller exits; systemd restarts us from the new unit
}

// revertAccount puts the service back to root (called when the tether account never checked in). Runs as tether, via sudo.
func revertAccount() {
	exe, _ := os.Executable()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := command(ctx, "tee", unitPath)
	cmd.Stdin = strings.NewReader(unitText(exe, ""))
	if cmd.Run() != nil {
		return
	}
	os.Remove(exe + ".migrating")
	command(ctx, "systemctl", "daemon-reload").Run()
	command(ctx, "systemctl", "restart", "tether-agent").Run()
}
