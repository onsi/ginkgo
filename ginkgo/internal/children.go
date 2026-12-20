package internal

import (
	"io"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/onsi/ginkgo/v2/internal/interrupt_handler"
)

// After its third interrupt the CLI waits this long for the processes running suites to exit, then kills them
const bailOutKillDelay = 5 * time.Second

// children are the processes the CLI starts to run suites.  The CLI announces each interrupt it receives to them, rather than forwarding the
// signal: at a terminal ^C already reaches every process in the group, and a second, forwarded, interrupt would skip their cleanup.
var children = &childProcesses{
	live:    map[*exec.Cmd]*child{},
	abandon: make(chan struct{}),
}

type childProcesses struct {
	lock    sync.Mutex
	handler *interrupt_handler.InterruptHandler
	level   interrupt_handler.InterruptLevel
	live    map[*exec.Cmd]*child
	// abandon closes once the CLI has killed its children and given up waiting for their output
	abandon     chan struct{}
	abandonOnce sync.Once
}

type child struct {
	// lifeline is the CLI's end of the pipe a Ginkgo process reads the CLI's interrupts on; lifelineChildEnd is the other
	lifeline, lifelineChildEnd *os.File
	// a process's stderr that is not a file is copied here rather than by exec, so that the CLI can stop waiting for it
	stderr, stderrChildEnd *os.File
	stderrDst              io.Writer
	stderrCopied           chan struct{}
}

// AnnounceInterrupts tells the processes the CLI runs suites in about each interrupt handler receives.  A process that starts after an interrupt
// hears of it at once.  If any are still running a while after the third, the CLI kills them.
func AnnounceInterrupts(handler *interrupt_handler.InterruptHandler) {
	children.lock.Lock()
	children.handler = handler
	children.lock.Unlock()
	go func() {
		for {
			status := handler.Status()
			children.announce(status.Level)
			if status.Level == interrupt_handler.InterruptLevelBailOut {
				time.AfterFunc(bailOutKillDelay, children.killAll)
				return
			}
			<-status.Channel
		}
	}()
}

// ForgetInheritedLifeline keeps a lifeline the CLI itself was handed from reaching the processes it starts
func ForgetInheritedLifeline() {
	os.Unsetenv(interrupt_handler.LIFELINE_FD_ENV)
	os.Unsetenv(interrupt_handler.LIFELINE_ID_ENV)
}

// cliInterruptLevel is how many times the CLI has been interrupted, up to three
func cliInterruptLevel() interrupt_handler.InterruptLevel {
	children.lock.Lock()
	handler := children.handler
	children.lock.Unlock()
	if handler == nil {
		return interrupt_handler.InterruptLevelUninterrupted
	}
	return handler.Status().Level
}

func (c *childProcesses) announce(level interrupt_handler.InterruptLevel) {
	c.lock.Lock()
	defer c.lock.Unlock()
	if level <= c.level {
		return
	}
	c.level = level
	for _, ch := range c.live {
		ch.announce(level)
	}
}

func (ch *child) announce(level interrupt_handler.InterruptLevel) {
	if ch.lifeline != nil && level > interrupt_handler.InterruptLevelUninterrupted {
		ch.lifeline.Write([]byte{byte(level)})
	}
}

func (c *childProcesses) killAll() {
	c.lock.Lock()
	killed := false
	for cmd := range c.live {
		if cmd.Process != nil && cmd.Process.Kill() == nil {
			killed = true
		}
	}
	c.lock.Unlock()
	if !killed {
		return
	}
	time.AfterFunc(parallelProcWaitDelay, func() {
		c.abandonOnce.Do(func() { close(c.abandon) })
	})
}

// startChild starts cmd, which runs a suite.  A Ginkgo suite's process gets a lifeline.
func startChild(cmd *exec.Cmd, withLifeline bool) error {
	ch := &child{}
	if withLifeline {
		attachLifeline(cmd, ch)
	}
	if _, isFile := cmd.Stderr.(*os.File); cmd.Stderr != nil && !isFile && cmd.Stderr != cmd.Stdout && cmd.WaitDelay == 0 {
		if r, w, err := os.Pipe(); err == nil {
			ch.stderr, ch.stderrChildEnd, ch.stderrDst = r, w, cmd.Stderr
			cmd.Stderr = w
		}
	}

	err := cmd.Start()
	closeIfOpen(ch.lifelineChildEnd)
	closeIfOpen(ch.stderrChildEnd)
	if err != nil {
		closeIfOpen(ch.lifeline)
		closeIfOpen(ch.stderr)
		return err
	}
	if ch.stderr != nil {
		ch.stderrCopied = make(chan struct{})
		go func() {
			io.Copy(ch.stderrDst, ch.stderr)
			close(ch.stderrCopied)
		}()
	}

	children.lock.Lock()
	children.live[cmd] = ch
	ch.announce(children.level)
	children.lock.Unlock()
	return nil
}

// waitForChild waits for a process startChild started, and for the output it writes.  Once the CLI has killed its children it waits for their
// output only a little while.
func waitForChild(cmd *exec.Cmd) error {
	err := cmd.Wait()
	children.lock.Lock()
	ch := children.live[cmd]
	delete(children.live, cmd)
	children.lock.Unlock()
	if ch == nil {
		return err
	}
	closeIfOpen(ch.lifeline)
	if ch.stderrCopied != nil {
		select {
		case <-ch.stderrCopied:
		case <-children.abandon:
		}
		ch.stderr.Close()
		<-ch.stderrCopied
	}
	return err
}

func closeIfOpen(f *os.File) {
	if f != nil {
		f.Close()
	}
}
