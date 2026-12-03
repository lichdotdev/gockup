//go:build !windows

package gockup

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

const canRestart = true

// execSelf replaces the process with bin, keeping its arguments and open stdio.
func execSelf(bin string, env []string) error {
	return syscall.Exec(bin, os.Args, env)
}

// restartInto replaces the process with the gockup an update put at bin.
func restartInto(bin string, env []string) error { return execSelf(bin, env) }

// handOver replaces the process with bin, run with the same arguments.
func handOver(bin string) error { return execSelf(bin, os.Environ()) }

// shellPath is the PATH the user's shell sets up, "" when it does not tell.
func shellPath() string {
	shell := os.Getenv("SHELL")
	if shell == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-ilc", `printf '\n%s\n' "$PATH"`)
	// an interactive shell would take the terminal gockup was started from
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.WaitDelay = time.Second
	out, _ := cmd.Output()
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	return lines[len(lines)-1]
}

func quiet(*exec.Cmd) {}

func leaveConsole() {}
