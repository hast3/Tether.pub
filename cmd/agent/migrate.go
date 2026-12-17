package main

import (
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/hast3/tether/internal/proto"
)

// One-time migrations ride inside the agent binary, so the normal self-update delivers them: ship a new agent
// whose migrations list has one more step and every agent runs it once, after its first good check-in on the
// new version. A step must be safe to repeat. It returns a note (done: the level is saved) or an error
// (not saved: it is tried again the next time the agent starts). restart=true ends the process so the
// service manager starts it again (e.g. under a new account). The enrolment (tether-agent.json) is never touched.
var migrations = []func() (note string, restart bool, err error){
	migrateAccount, // 1: run as the dedicated tether account, process-creation auditing on
}

const migrateGrace = 5 * time.Minute

func migratedLevel() int {
	b, _ := os.ReadFile(exePath + ".migrated")
	n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return n
}

// migrateAllowed is the step level the server permits (its "migrate" message, sent after every hello). Nothing runs until it says so.
var migrateAllowed atomic.Int32

// runMigrations runs the steps above the saved level, up to the allowed level. Called from the stats loop after
// updateCommit, so a pending self-update is confirmed first.
func runMigrations(send func(proto.Msg) error, allowed int) {
	for i := migratedLevel(); i < min(len(migrations), allowed); i++ {
		note, restart, err := migrations[i]()
		if err != nil {
			note = fmt.Sprintf("%d failed (will retry at next start): %v", i+1, err)
			log.Print("migration ", note)
			send(proto.Msg{Type: "migrated", Note: note})
			return
		}
		note = fmt.Sprintf("%d ok: %s", i+1, note)
		log.Print("migration ", note)
		os.WriteFile(exePath+".migrated", []byte(strconv.Itoa(i+1)), 0o600)
		send(proto.Msg{Type: "migrated", Note: note})
		if restart {
			time.Sleep(time.Second) // let the note go out
			os.Exit(1)
		}
	}
}

func writeMigrating() { os.WriteFile(exePath+".migrating", []byte(strconv.FormatInt(time.Now().Unix(), 10)), 0o600) }

// migrateStartup: if a migration that switches account started less than migrateGrace ago and the new process
// has not checked in, undo it. A crash loop gets undone at the first start after the grace time.
func migrateStartup() {
	b, err := os.ReadFile(exePath + ".migrating")
	if err != nil {
		return
	}
	t, _ := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	left := migrateGrace - time.Since(time.Unix(t, 0))
	if left <= 0 {
		log.Print("migration did not check in: reverting")
		revertAccount()
		return
	}
	go func() {
		time.Sleep(left)
		if _, err := os.Stat(exePath + ".migrating"); err == nil {
			log.Print("migration did not check in: reverting")
			revertAccount()
		}
	}()
}

// migrateCommit: the first check-in after a migration worked.
func migrateCommit() { os.Remove(exePath + ".migrating") }
