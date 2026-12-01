//go:build !windows

package gockup

import (
	"os"
	"syscall"
)

const canRestart = true

// execSelf replaces the process with bin, keeping its arguments and open stdio.
func execSelf(bin string, env []string) error {
	return syscall.Exec(bin, os.Args, env)
}
