//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

const unitPath = "/etc/systemd/system/tether-agent.service"

func runAsService(func()) bool { return false }

// unitText is the systemd unit; user "" runs as root, otherwise as that account with root-level work via sudo.
func unitText(exe, user string) string {
	svc := ""
	if user != "" {
		svc = "User=" + user + "\nEnvironment=TETHER_SUDO=1\n"
	}
	return "[Unit]\nDescription=Tether agent\nAfter=network-online.target\nWants=network-online.target\n[Service]\n" + svc + "ExecStart=" + exe + "\nRestart=always\nRestartSec=5\n[Install]\nWantedBy=multi-user.target\n"
}

// installService writes and starts the systemd unit (Restart=always also restarts the agent after a self-update).
func installService() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	u := os.Getenv("TETHER_SVC_USER") // set by install.sh: run as the dedicated account, not root
	if u != "" {
		if out, err := exec.Command("chown", "-R", u+":", filepath.Dir(exe)).CombinedOutput(); err != nil { // config, binary and self-update files
			return fmt.Errorf("chown: %s", out)
		}
	}
	if err := os.WriteFile(unitPath, []byte(unitText(exe, u)), 0o644); err != nil {
		return fmt.Errorf("need root: %w", err)
	}
	for _, a := range [][]string{{"daemon-reload"}, {"enable", "tether-agent"}, {"restart", "tether-agent"}} {
		if out, err := exec.Command("systemctl", a...).CombinedOutput(); err != nil {
			return fmt.Errorf("systemctl %v: %s", a, out)
		}
	}
	return nil
}

func uninstallService() error {
	exec.Command("systemctl", "disable", "--now", "tether-agent").Run()
	os.Remove(unitPath)
	return exec.Command("systemctl", "daemon-reload").Run()
}
