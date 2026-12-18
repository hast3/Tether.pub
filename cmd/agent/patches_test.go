package main

import "testing"

func TestParseApt(t *testing.T) {
	out := "Reading package lists...\nInst libssl3 [3.0.1] (3.0.2 Ubuntu:22.04/jammy-security [amd64])\nInst vim [2:8.1] (2:8.2 Debian:stable [all]) []\nInst newpkg (1.0 Debian:stable [amd64])\nConf vim (x)\n"
	us := parseApt(out)
	if len(us) != 3 || !us[0].Security || us[1].Security || us[0].Name != "libssl3" || us[2].Name != "newpkg" || us[1].Version != "2:8.2" {
		t.Fatalf("%+v", us)
	}
}

func TestParseWindows(t *testing.T) {
	out := "5034441\t2024-01 Cumulative Update\tSecurity Updates,Windows 11\r\n\tDefender definitions\tDefinition Updates\r\nREBOOT=1\r\n"
	us, reboot := parseWindows(out)
	if len(us) != 2 || !us[0].Security || us[1].Security || !reboot || us[0].Name != "KB5034441 2024-01 Cumulative Update" || us[1].Name != "Defender definitions" {
		t.Fatalf("%+v %v", us, reboot)
	}
}

func TestParseDnf(t *testing.T) {
	out := "\nkernel.x86_64   5.14.0-2   baseos\nopenssl-libs.x86_64   3.0.7-1   baseos\nMetadata expire message\n\nObsoleting Packages\nold.x86_64  1.0  repo\n"
	us := parseDnf(out)
	if len(us) != 2 || us[0].Name != "kernel" || us[1].Name != "openssl-libs" || us[1].Version != "3.0.7-1" {
		t.Fatalf("%+v", us)
	}
}

func TestParseZypper(t *testing.T) {
	out := "Repository | Name | Category | Severity | Interactive | Status | Summary\n--+--+--\nUpdate | openSUSE-2024-1 | security | important | --- | needed | openssl\nUpdate | openSUSE-2024-2 | recommended | low | --- | needed | tzdata\nUpdate | openSUSE-2024-3 | security | low | --- | applied | old\n"
	us := parseZypper(out)
	if len(us) != 2 || !us[0].Security || us[1].Security || us[0].Name != "openSUSE-2024-1" {
		t.Fatalf("%+v", us)
	}
}

func TestParsePacman(t *testing.T) {
	us := parsePacman("linux 6.1.1-1 -> 6.1.2-1\nglibc 2.38-1 -> 2.39-1\nwarning: junk\n")
	if len(us) != 2 || us[0].Name != "linux" || us[1].Version != "2.39-1" || us[0].Security {
		t.Fatalf("%+v", us)
	}
}

func TestCountUsers(t *testing.T) {
	if n := countUsers(" USERNAME SESSIONNAME ID\n>alice console 1\n bob rdp-tcp#1 2\n", true); n != 2 {
		t.Fatalf("quser: %d", n)
	}
	if n := countUsers("", true); n != 0 {
		t.Fatalf("empty quser: %d", n)
	}
	if n := countUsers("alice pts/0 2026-12-17\n\n", false); n != 1 {
		t.Fatalf("who: %d", n)
	}
}
