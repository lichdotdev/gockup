package gockup

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"unsafe"
)

// Windows has no exec that keeps the process and its stdio, so gockup only warns.
const canRestart = false

func execSelf(string, []string) error { return errors.ErrUnsupported }

// restartInto opens the gockup an update put at bin, and ends this one.
func restartInto(bin string, env []string) error {
	cmd := exec.Command(bin, os.Args[1:]...)
	cmd.Env = env
	if err := cmd.Start(); err != nil {
		return err
	}
	os.Exit(0)
	return nil
}

// handOver runs bin with the same arguments and stdio and exits with it.
func handOver(bin string) error {
	cmd := exec.Command(bin, os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	quiet(cmd)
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

// shellPath is "": a program gets the user's PATH on Windows however it starts.
func shellPath() string { return "" }

var (
	kernel32              = syscall.NewLazyDLL("kernel32.dll")
	getConsoleProcessList = kernel32.NewProc("GetConsoleProcessList")
	freeConsole           = kernel32.NewProc("FreeConsole")
)

// consoleProcesses counts the processes on this one's console, 0 without one.
func consoleProcesses() int {
	var pids [2]uint32
	n, _, _ := getConsoleProcessList.Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	return int(n)
}

// leaveConsole closes the console Windows opened just for this process, when
// the window is started from its shortcut and not from a terminal.
func leaveConsole() {
	if consoleProcesses() == 1 {
		freeConsole.Call()
	}
}

// quiet keeps Windows from opening a console for cmd when this process has none.
func quiet(cmd *exec.Cmd) {
	const createNoWindow = 0x08000000
	if consoleProcesses() == 0 {
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
	}
}
