package gockup

import (
	"errors"
	"os"
	"os/exec"
)

// Windows has no exec that keeps the process and its stdio, so gockup only warns.
const canRestart = false

func execSelf(string, []string) error { return errors.ErrUnsupported }

// handOver runs bin with the same arguments and stdio and exits with it.
func handOver(bin string) error {
	cmd := exec.Command(bin, os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := cmd.Run()
	if exit, ok := err.(*exec.ExitError); ok {
		os.Exit(exit.ExitCode())
	}
	if err != nil {
		return err
	}
	os.Exit(0)
	return nil
}
