package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"os/user"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/hast3/tether/internal/proto"
)

const maxOut = 20000 // bytes kept per stream; the server stores and shows only this much

// capBuf keeps the first maxOut bytes and drops the rest, so a noisy command cannot fill memory.
type capBuf struct{ b bytes.Buffer }

func (c *capBuf) Write(p []byte) (int, error) {
	if room := maxOut - c.b.Len(); room > 0 {
		c.b.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

// useSudo is set in the Linux unit when the agent runs as the dedicated tether account: root-level
// work then goes through "sudo -n", so the system log records the account name for every command.
var useSudo = os.Getenv("TETHER_SUDO") == "1"

func command(ctx context.Context, name string, args ...string) *exec.Cmd {
	if useSudo {
		return exec.CommandContext(ctx, "sudo", append([]string{"-n", name}, args...)...)
	}
	return exec.CommandContext(ctx, name, args...)
}

// runAsName is the account the agent runs as (reported to the server for its audit trail).
func runAsName() string {
	u, err := user.Current()
	if err != nil {
		return ""
	}
	return u.Username
}

var running atomic.Int32 // commands in flight

// runCommand runs the shell command with a timeout (default 60 s, at most 10 min).
func runCommand(t proto.Task) *proto.TaskResult {
	running.Add(1) // a self-update waits for this: restarting the agent kills the command's whole process group, e.g. a half-done apt upgrade
	defer running.Add(-1)
	secs := min(max(t.Timeout, 1), 600)
	if t.Timeout == 0 {
		secs = 60
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(secs)*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	switch {
	case runtime.GOOS == "windows" && t.Shell == "cmd":
		cmd = exec.CommandContext(ctx, "cmd", "/d", "/c", t.Cmd)
	case runtime.GOOS == "windows":
		cmd = exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", t.Cmd)
	case t.Shell == "bash":
		cmd = command(ctx, "bash", "-c", t.Cmd)
	default:
		cmd = command(ctx, "sh", "-c", t.Cmd)
	}
	var so, se capBuf
	cmd.Stdout, cmd.Stderr = &so, &se
	cmd.WaitDelay = 2 * time.Second // do not hang on grandchildren holding the pipes
	err := cmd.Run()
	r := &proto.TaskResult{ID: t.ID, State: "done", Stdout: so.b.String(), Stderr: se.b.String()}
	var ee *exec.ExitError
	switch {
	case ctx.Err() != nil:
		r.State, r.Exit, r.Detail = "failed", -1, "timed out after "+time.Duration(secs*int(time.Second)).String()
	case errors.As(err, &ee):
		r.Exit = ee.ExitCode()
	case err != nil:
		r.State, r.Exit, r.Detail = "failed", -1, err.Error()
	}
	return r
}
