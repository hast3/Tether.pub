package main

import (
	"context"
	"runtime"
	"strings"
	"testing"

	"github.com/hast3/tether/internal/proto"
)

func TestRunCommand(t *testing.T) {
	cmd, slow := "echo hi; echo err 1>&2; exit 3", "sleep 5"
	if runtime.GOOS == "windows" {
		cmd, slow = "echo hi; [Console]::Error.WriteLine('err'); exit 3", "Start-Sleep 5"
	}
	r := runCommand(proto.Task{ID: "x", Cmd: cmd, Timeout: 5})
	if r.State != "done" || r.Exit != 3 || !strings.Contains(r.Stdout, "hi") || !strings.Contains(r.Stderr, "err") {
		t.Fatalf("bad result: %+v", r)
	}
	r = runCommand(proto.Task{ID: "y", Cmd: slow, Timeout: 1})
	if r.State != "failed" || !strings.Contains(r.Detail, "timed out") {
		t.Fatalf("timeout not reported: %+v", r)
	}
}

func TestCommandUsesSudoForTetherAccount(t *testing.T) {
	useSudo = true
	defer func() { useSudo = false }()
	got := strings.Join(command(context.Background(), "sh", "-c", "id").Args, " ")
	if got != "sudo -n sh -c id" {
		t.Fatalf("got %q", got)
	}
}
