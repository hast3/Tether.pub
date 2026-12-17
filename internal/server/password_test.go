package server

import (
	"path/filepath"
	"testing"
)

func TestResetAdminPassword(t *testing.T) {
	s, err := New(filepath.Join(t.TempDir(), "t.db"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	pw, err := s.ResetAdminPassword()
	if err != nil || len(pw) < minPassword {
		t.Fatalf("reset: %v %q", err, pw)
	}
	var hash string
	s.db.QueryRow(`SELECT pass_hash FROM users WHERE name='admin'`).Scan(&hash)
	if !checkPassword(pw, hash) {
		t.Fatal("new password does not verify")
	}
}
