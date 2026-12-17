package main

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/hast3/tether/internal/proto"
)

func TestMigrationsRunOnceAndRetryOnError(t *testing.T) {
	exePath = filepath.Join(t.TempDir(), "agent")
	old := migrations
	defer func() { migrations = old }()
	calls, fail := 0, true
	migrations = []func() (string, bool, error){func() (string, bool, error) {
		calls++
		if fail {
			return "", false, errors.New("boom")
		}
		return "fine", false, nil
	}}
	var notes []string
	send := func(m proto.Msg) error { notes = append(notes, m.Note); return nil }
	runMigrations(send, 0) // not allowed: nothing runs
	runMigrations(send, 1) // fails: level not saved
	if migratedLevel() != 0 || calls != 1 {
		t.Fatal("failed step must not be saved")
	}
	fail = false
	runMigrations(send, 1)
	runMigrations(send, 1) // already done: not run again
	if calls != 2 || migratedLevel() != 1 || len(notes) != 2 {
		t.Fatalf("calls=%d level=%d notes=%v", calls, migratedLevel(), notes)
	}
}
