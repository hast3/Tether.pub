package server

import "testing"

func TestMigrateLevel(t *testing.T) {
	t.Setenv("TETHER_MIGRATE_LEVEL", "")
	if migrateLevel("a", "h") != 0 {
		t.Fatal("unset must allow nothing")
	}
	t.Setenv("TETHER_MIGRATE_LEVEL", "2")
	if migrateLevel("a", "h") != 2 {
		t.Fatal("all machines")
	}
	t.Setenv("TETHER_MIGRATE_ONLY", "x, NGINX")
	if migrateLevel("a", "nginx") != 2 || migrateLevel("x", "other") != 2 || migrateLevel("a", "ds") != 0 {
		t.Fatal("only listed machines")
	}
}
