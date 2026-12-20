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
	env = slices.DeleteFunc(slices.Clone(env), func(kv string) bool { return strings.HasPrefix(kv, "GINKGO_LIFELINE_") })
	cmd.Env = append(env, interrupt_handler.LIFELINE_FD_ENV+"="+strconv.Itoa(fd), interrupt_handler.LIFELINE_ID_ENV+"="+id)
	ch.lifeline, ch.lifelineChildEnd = w, r
}

func raiseSignal(sig syscall.Signal) {
	signal.Reset(sig)
	syscall.Kill(os.Getpid(), sig)
	time.Sleep(time.Second)
}
