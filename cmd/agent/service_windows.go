//go:build windows

package main

import (
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const svcName = "TetherAgent"

var logonUserW = windows.NewLazySystemDLL("advapi32.dll").NewProc("LogonUserW")

//go:embed account.ps1
var accountScript string

type svcHandler struct{ loop func() }

func (h svcHandler) Execute(_ []string, req <-chan svc.ChangeRequest, st chan<- svc.Status) (bool, uint32) {
	go h.loop()
	st <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for c := range req {
		if c.Cmd == svc.Stop || c.Cmd == svc.Shutdown {
			st <- svc.Status{State: svc.StopPending}
			return false, 0
		}
	}
	return false, 0
}

// runAsService hands control to the service manager when started by it; false when run from a console.
func runAsService(loop func()) bool {
	if ok, err := svc.IsWindowsService(); err != nil || !ok {
		return false
	}
	svc.Run(svcName, svcHandler{loop})
	return true
}

// setupAccount creates or refreshes the tether account with a new random password, which it returns (it is
// never written anywhere: the caller hands it to the service manager). ok=false and no error: a domain controller.
func setupAccount() (pw string, ok bool, err error) {
	b := make([]byte, 32)
	rand.Read(b)
	pw = base64.StdEncoding.EncodeToString(b) + "aA1!"
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", accountScript)
	cmd.Env = append(os.Environ(), "TETHER_PW="+pw)
	out, err := cmd.CombinedOutput()
	if ee, isExit := err.(*exec.ExitError); isExit && ee.ExitCode() == 3 {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("account setup: %v: %s", err, strings.TrimSpace(string(out)))
	}
	// The account must really be able to start a service before anything is switched to it.
	var tok windows.Token
	u, d, p := windows.StringToUTF16Ptr("tether"), windows.StringToUTF16Ptr("."), windows.StringToUTF16Ptr(pw)
	const logonService = 5 // LOGON32_LOGON_SERVICE: fails unless the account has the "log on as a service" right
	if r, _, e := logonUserW.Call(uintptr(unsafe.Pointer(u)), uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(p)), logonService, 0, uintptr(unsafe.Pointer(&tok))); r == 0 {
		return "", false, fmt.Errorf("the tether account cannot log on as a service: %w", e)
	}
	tok.Close()
	return pw, true, nil
}

func installService() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	pw, ok, err := setupAccount()
	if err != nil {
		return err
	}
	cfg := mgr.Config{StartType: mgr.StartAutomatic, DisplayName: "Tether agent", Description: "Reports this machine to the Tether server"}
	if ok { // not a domain controller: run as the dedicated account instead of LocalSystem
		cfg.ServiceStartName, cfg.Password = `.\tether`, pw
	}
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("need an administrator: %w", err)
	}
	defer m.Disconnect()
	s, err := m.CreateService(svcName, exe, cfg)
	if err != nil {
		return err
	}
	defer s.Close()
	// Restart after a crash; the self-updater also ends the process on purpose to be restarted.
	s.SetRecoveryActions([]mgr.RecoveryAction{{Type: mgr.ServiceRestart, Delay: 5 * time.Second}}, 86400)
	return s.Start()
}

const agentDir = `C:\Program Files\Tether` // where install.ps1 puts it; an agent anywhere else is left alone

// migrateAccount (level 1) moves a SYSTEM agent onto the tether account and turns on 4688 auditing.
func migrateAccount() (string, bool, error) {
	exe, _ := os.Executable()
	if strings.HasSuffix(strings.ToLower(runAsName()), `\tether`) {
		return "already runs as tether", false, nil
	}
	if !strings.EqualFold(exe, agentDir+`\tether-agent.exe`) {
		return "skipped: agent is not in " + agentDir, false, nil
	}
	m, err := mgr.Connect()
	if err != nil {
		return "", false, err
	}
	defer m.Disconnect()
	s, err := m.OpenService(svcName)
	if err != nil {
		return "skipped: not running as the TetherAgent service", false, nil
	}
	defer s.Close()
	pw, ok, err := setupAccount()
	if err != nil {
		return "", false, err
	}
	if !ok {
		return "skipped: domain controller (no local accounts)", false, nil
	}
	c, err := s.Config()
	if err != nil {
		return "", false, err
	}
	c.ServiceStartName, c.Password = `.\tether`, pw
	writeMigrating()
	if err := s.UpdateConfig(c); err != nil {
		os.Remove(exePath + ".migrating")
		return "", false, err
	}
	return "now runs as tether", true, nil // the caller exits; the recovery rule restarts the service under the new account
}

// revertAccount puts the service back on LocalSystem (the tether account never checked in). Runs as tether, an admin.
func revertAccount() {
	m, err := mgr.Connect()
	if err != nil {
		return
	}
	defer m.Disconnect()
	s, err := m.OpenService(svcName)
	if err != nil {
		return
	}
	defer s.Close()
	c, err := s.Config()
	if err != nil {
		return
	}
	c.ServiceStartName, c.Password = "LocalSystem", ""
	if s.UpdateConfig(c) == nil {
		os.Remove(exePath + ".migrating")
		os.Exit(1)
	}
}

func uninstallService() error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("need an administrator: %w", err)
	}
	defer m.Disconnect()
	s, err := m.OpenService(svcName)
	if err != nil {
		return nil // not installed
	}
	defer s.Close()
	if st, err := s.Control(svc.Stop); err == nil {
		for i := 0; i < 20 && st.State != svc.Stopped; i++ {
			time.Sleep(500 * time.Millisecond)
			if st, err = s.Query(); err != nil {
				break
			}
		}
	}
	return s.Delete()
}
