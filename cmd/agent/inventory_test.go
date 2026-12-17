package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNewestFile(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "a.bak"), []byte("x"), 0o600)
	if r := newestFile(d); r.Files != 1 || r.Newest == 0 || r.Err != "" {
		t.Fatalf("got %+v", r)
	}
	if r := newestFile(filepath.Join(d, "nope")); r.Err == "" {
		t.Fatal("missing folder must report an error")
	}
}
