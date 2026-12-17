package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Self-update: when the server's version is newer, download its binary, check the hash, swap files and exit
// (the service manager or systemd restarts us). The old binary stays as <exe>.old and a marker <exe>.update
// records the swap; the first good check-in deletes both. If the new agent has not checked in within
// updateGrace, or has restarted 3 times without checking in, the old binary is put back and the version
// is skipped for an hour.

const updateGrace = 5 * time.Minute

type updateMarker struct {
	To      string `json:"to"`
	Started int64  `json:"started"`
	Tries   int    `json:"tries"`
}

var (
	updMu   sync.Mutex
	lastChk time.Time
	exePath string
)

// newer reports whether version a is newer than b (dotted numbers).
func newer(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 3; i++ {
		var p, q int
		if i < len(x) {
			p, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			q, _ = strconv.Atoi(y[i])
		}
		if p != q {
			return p > q
		}
	}
	return false
}

func assetName() string {
	n := "tether-agent-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		n += ".exe"
	}
	return n
}

func writeMarker(m updateMarker) { b, _ := json.Marshal(m); os.WriteFile(exePath+".update", b, 0o600) }

// updateStartup runs first. It finishes or rolls back an update that a previous process started.
func updateStartup() {
	exePath, _ = os.Executable()
	os.Remove(exePath + ".failed")
	b, err := os.ReadFile(exePath + ".update")
	if err != nil {
		return
	}
	var m updateMarker
	if json.Unmarshal(b, &m) != nil || m.To != version { // stale marker from some other run
		os.Remove(exePath + ".update")
		return
	}
	m.Tries++
	writeMarker(m)
	left := updateGrace - time.Since(time.Unix(m.Started, 0))
	if m.Tries > 3 || left <= 0 {
		rollback(m)
	}
	go func() { time.Sleep(left); rollback(m) }() // no-op once the check-in has removed the marker
}

// updateCommit is called after the first successful stats frame: the new binary works.
func updateCommit() {
	if _, err := os.Stat(exePath + ".update"); err == nil {
		os.Remove(exePath + ".update")
		os.Remove(exePath + ".old")
		log.Print("update to ", version, " confirmed")
	}
}

func rollback(m updateMarker) {
	if _, err := os.Stat(exePath + ".update"); err != nil {
		return
	}
	log.Print("update to ", m.To, " did not check in: rolling back")
	os.Rename(exePath, exePath+".failed")
	if err := os.Rename(exePath+".old", exePath); err != nil {
		os.Rename(exePath+".failed", exePath) // nothing to roll back to: stay as we are
		return
	}
	os.WriteFile(exePath+".bad", []byte(fmt.Sprintf("%s %d", m.To, time.Now().Unix())), 0o600)
	os.Remove(exePath + ".update")
	os.Exit(1)
}

// rolledBackFrom is the version a failed update came from, for one day after the rollback; the server alerts on it.
func rolledBackFrom() string {
	b, _ := os.ReadFile(exePath + ".bad")
	f := strings.Fields(string(b))
	if len(f) != 2 {
		return ""
	}
	if t, _ := strconv.ParseInt(f[1], 10, 64); time.Since(time.Unix(t, 0)) < 24*time.Hour {
		return f[0]
	}
	return ""
}

func skipBad(v string) bool {
	b, err := os.ReadFile(exePath + ".bad")
	f := strings.Fields(string(b))
	if err != nil || len(f) != 2 || f[0] != v {
		return false
	}
	t, _ := strconv.ParseInt(f[1], 10, 64)
	return time.Since(time.Unix(t, 0)) < time.Hour
}

// selfUpdate checks the server (at most once a minute) and updates when it has a newer agent.
func selfUpdate(server string) {
	updMu.Lock()
	defer updMu.Unlock()
	if time.Since(lastChk) < time.Minute { // an arch the server has no file for (assetName) just never updates
		return
	}
	lastChk = time.Now()
	if err := doUpdate(server); err != nil {
		log.Print("update check: ", err)
	}
}

func doUpdate(server string) error {
	c := &http.Client{Timeout: 5 * time.Minute}
	r, err := c.Get(server + "/dl/manifest.json")
	if err != nil {
		return err
	}
	defer r.Body.Close()
	var mf struct {
		Version string            `json:"version"`
		Files   map[string]string `json:"files"`
	}
	if r.StatusCode != 200 || json.NewDecoder(r.Body).Decode(&mf) != nil {
		return fmt.Errorf("no manifest (%s)", r.Status)
	}
	want := mf.Files[assetName()]
	if !newer(mf.Version, version) || want == "" || skipBad(mf.Version) {
		return nil
	}
	if running.Load() > 0 { // never restart under a running command (a killed apt upgrade leaves the machine half patched); next check retries
		return nil
	}
	log.Print("server has ", mf.Version, ", this is ", version, ": updating")
	dl, err := c.Get(server + "/dl/" + assetName())
	if err != nil {
		return err
	}
	defer dl.Body.Close()
	if dl.StatusCode != 200 {
		return fmt.Errorf("download: %s", dl.Status)
	}
	tmp := exePath + ".new"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), dl.Body)
	f.Close()
	if err != nil || hex.EncodeToString(h.Sum(nil)) != want {
		os.Remove(tmp)
		return fmt.Errorf("download failed the hash check; not updating (%v)", err)
	}
	os.Remove(exePath + ".old")
	if err := os.Rename(exePath, exePath+".old"); err != nil {
		return err
	}
	if err := os.Rename(tmp, exePath); err != nil {
		os.Rename(exePath+".old", exePath)
		return err
	}
	writeMarker(updateMarker{To: mf.Version, Started: time.Now().Unix()})
	log.Print("updated to ", mf.Version, "; restarting")
	os.Exit(1) // non-zero so systemd and the Windows recovery actions restart us
	return nil
}
