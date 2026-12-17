//go:build windows

// tether-setup: the double-click Windows installer. The server appends its address and an enrol token to this
// file when you download it (see proto.SetupMagic). It asks for admin rights (UAC), then does what install.ps1 does.
package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/hast3/tether/internal/proto"
	"golang.org/x/sys/windows"
)

const title = "Tether setup"

var user32 = windows.NewLazySystemDLL("user32.dll")

func box(text, caption string, flags uint32) {
	windows.MessageBox(0, windows.StringToUTF16Ptr(text), windows.StringToUTF16Ptr(caption), flags|0x10000) // MB_SETFOREGROUND
}

func main() {
	self, _ := os.Executable()
	cfg, err := readTrailer(self)
	if err != nil {
		box("This installer has no server address in it. Download it again from your Tether page.", title, 0x10)
		return
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		if err := windows.ShellExecute(0, windows.StringToUTF16Ptr("runas"), windows.StringToUTF16Ptr(self), nil, nil, windows.SW_NORMAL); err != nil {
			box("Tether was not installed: administrator permission was not given.", title, 0x10)
		}
		return
	}
	// A "working" box stays up while installing; it is closed by its title when done.
	working := title + " - working"
	go box("Installing Tether. This takes about 20 seconds; this box closes by itself.", working, 0x40)
	err = install(cfg.Server, cfg.Token)
	if h, _, _ := user32.NewProc("FindWindowW").Call(0, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(working)))); h != 0 {
		user32.NewProc("PostMessageW").Call(h, 0x10, 0, 0) // WM_CLOSE
	}
	if err != nil {
		box("Tether was NOT installed.\n\n"+err.Error(), title, 0x10)
		os.Exit(1)
	}
	box("Tether is installed. This PC will show on the Tether Machines page in a few seconds.", title, 0x40)
}

type setupCfg struct{ Server, Token string }

func readTrailer(path string) (c setupCfg, err error) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	fi, _ := f.Stat()
	tail := make([]byte, 4+len(proto.SetupMagic))
	if fi.Size() < int64(len(tail)) {
		return c, errors.New("short")
	}
	f.ReadAt(tail, fi.Size()-int64(len(tail)))
	if string(tail[4:]) != proto.SetupMagic {
		return c, errors.New("no trailer")
	}
	n := int64(binary.LittleEndian.Uint32(tail[:4]))
	if n > 4096 || n > fi.Size() {
		return c, errors.New("bad trailer")
	}
	buf := make([]byte, n)
	if _, err = f.ReadAt(buf, fi.Size()-int64(len(tail))-n); err != nil {
		return
	}
	var j struct{ Server, Token string }
	if err = json.Unmarshal(buf, &j); err != nil || j.Server == "" || j.Token == "" {
		return c, errors.New("bad trailer")
	}
	return setupCfg(j), nil
}

func run(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	cmd.Stdin = strings.NewReader("")                                                     // an empty pipe: the agent must never wait at a RustDesk password prompt
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func install(server, token string) error {
	server = strings.TrimRight(server, "/")
	hc := &http.Client{Timeout: 2 * time.Minute}
	var mf struct{ Files map[string]string }
	resp, err := hc.Get(server + "/dl/manifest.json")
	if err != nil {
		return fmt.Errorf("cannot reach %s: %v", server, err)
	}
	err = json.NewDecoder(resp.Body).Decode(&mf)
	resp.Body.Close()
	want := mf.Files["tether-agent-windows-amd64.exe"]
	if err != nil || want == "" {
		return errors.New("the server has no Windows agent to download")
	}
	dir := filepath.Join(os.Getenv("ProgramFiles"), "Tether")
	exe := filepath.Join(dir, "tether-agent.exe")
	if _, err := os.Stat(exe); err == nil {
		run(exe, "--uninstall") // removes an older service; a failure here shows up as a real error below
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// SYSTEM and Administrators only: the config holds the agent key.
	if out, err := run("icacls", dir, "/inheritance:r", "/grant:r", "*S-1-5-18:(OI)(CI)F", "*S-1-5-32-544:(OI)(CI)F"); err != nil {
		return fmt.Errorf("locking the folder failed: %v %s", err, out)
	}
	resp, err = hc.Get(server + "/dl/tether-agent-windows-amd64.exe")
	if err != nil {
		return fmt.Errorf("download failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("download failed: server said %s", resp.Status)
	}
	part := exe + ".new"
	f, err := os.Create(part)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), resp.Body)
	f.Close()
	if err != nil || !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), want) {
		os.Remove(part)
		return errors.New("download did not match the server's hash; nothing was installed")
	}
	if err := os.Rename(part, exe); err != nil {
		return err
	}
	if out, err := run(exe, "--server", server, "--token", token, "--install"); err != nil {
		if i := strings.LastIndex(out, "\n"); i >= 0 {
			out = out[i+1:]
		}
		return fmt.Errorf("%s (%v)", out, err)
	}
	return nil
}
