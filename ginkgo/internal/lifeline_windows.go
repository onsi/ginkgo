//go:build windows

package internal

import (
	"os/exec"
	"syscall"
)

// There is no lifeline on Windows, where os/exec can't hand a process more than its standard handles, and Ctrl-C already reaches every process on
// the console
func attachLifeline(cmd *exec.Cmd, ch *child) {}

func NoteIgnoredSignals() {}

func endedBySIGINT(err error) bool { return false }

func raiseSignal(sig syscall.Signal) {}
