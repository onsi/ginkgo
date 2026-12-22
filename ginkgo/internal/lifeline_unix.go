//go:build unix

package internal

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/onsi/ginkgo/v2/internal/interrupt_handler"
)

// attachLifeline hands cmd the read end of a fresh pipe, and announces it in cmd's environment
func attachLifeline(cmd *exec.Cmd, ch *child) {
	r, w, err := os.Pipe()
	if err != nil {
		return
	}
	id, err := interrupt_handler.LifelineID(r)
	if err != nil {
		r.Close()
		w.Close()
		return
	}
	fd := 3 + len(cmd.ExtraFiles)
	cmd.ExtraFiles = append(cmd.ExtraFiles, r)
	env := cmd.Env
	if env == nil {
		env = cmd.Environ()
	}
	env = slices.DeleteFunc(slices.Clone(env), isLifelineVar)
	if cliReadsOutput(cmd) {
		id += interrupt_handler.LIFELINE_PIPES
	}
	cmd.Env = append(env, interrupt_handler.LIFELINE_FD_ENV+"="+strconv.Itoa(fd), interrupt_handler.LIFELINE_ID_ENV+"="+id)
	ch.lifeline, ch.lifelineChildEnd = w, r
}

func cliReadsOutput(cmd *exec.Cmd) bool {
	_, stdoutIsFile := cmd.Stdout.(*os.File)
	_, stderrIsFile := cmd.Stderr.(*os.File)
	return cmd.Stdout != nil && cmd.Stderr != nil && !stdoutIsFile && !stderrIsFile
}

func isLifelineVar(kv string) bool {
	name, _, _ := strings.Cut(kv, "=")
	return name == interrupt_handler.LIFELINE_FD_ENV || name == interrupt_handler.LIFELINE_ID_ENV
}

var ignoredAtStart = map[syscall.Signal]bool{}

// NoteIgnoredSignals notes the interrupts the CLI was started with ignored, before it starts handling them: it can't die by one of those
func NoteIgnoredSignals() {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		ignoredAtStart[sig] = signal.Ignored(sig)
	}
}

func endedBySIGINT(err error) bool {
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		return false
	}
	status, ok := exitErr.Sys().(syscall.WaitStatus)
	return ok && status.Signaled() && status.Signal() == syscall.SIGINT
}

func raiseSignal(sig syscall.Signal) {
	if ignoredAtStart[sig] {
		return
	}
	signal.Reset(sig)
	syscall.Kill(os.Getpid(), sig)
	time.Sleep(time.Second)
}
