//go:build unix

package internal

import (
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
	env = slices.DeleteFunc(slices.Clone(env), func(kv string) bool { return strings.HasPrefix(kv, LIFELINE_ENV_PREFIX) })
	cmd.Env = append(env, interrupt_handler.LIFELINE_FD_ENV+"="+strconv.Itoa(fd), interrupt_handler.LIFELINE_ID_ENV+"="+id)
	ch.lifeline, ch.lifelineChildEnd = w, r
}

var ignoredAtStart = map[syscall.Signal]bool{}

// NoteIgnoredSignals notes the interrupts the CLI was started with ignored, before it starts handling them: it can't die by one of those
func NoteIgnoredSignals() {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		ignoredAtStart[sig] = signal.Ignored(sig)
	}
}

func raiseSignal(sig syscall.Signal) {
	if ignoredAtStart[sig] {
		return
	}
	signal.Reset(sig)
	syscall.Kill(os.Getpid(), sig)
	time.Sleep(time.Second)
}
