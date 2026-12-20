//go:build windows

package internal

import (
	"os/exec"
	"syscall"
)

// Windows has no lifeline: a process can't inherit a descriptor beyond its standard ones, and Ctrl-C already reaches every process on the console
func attachLifeline(cmd *exec.Cmd, ch *child) {}

func raiseSignal(sig syscall.Signal) {}
