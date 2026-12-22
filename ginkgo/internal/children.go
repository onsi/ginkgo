package internal

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/onsi/ginkgo/v2/internal/interrupt_handler"
)

// After its third interrupt the CLI waits this long for the processes running suites to exit, then kills them
const bailOutKillDelay = 5 * time.Second

// children are the processes the CLI starts to run suites, and the hooks and go commands the kill deadline after a third interrupt ends too.  The
// CLI announces each interrupt it receives to them, rather than forwarding the signal: at a terminal ^C already reaches every process in the
// group, and a second, forwarded, interrupt would skip their cleanup.
var children = &childProcesses{
	live:    map[*exec.Cmd]*child{},
	abandon: make(chan struct{}),
}

type childProcesses struct {
	lock    sync.Mutex
	handler *interrupt_handler.InterruptHandler
	level   interrupt_handler.InterruptLevel
	first   os.Signal
	live    map[*exec.Cmd]*child
	// killing is set once the kill deadline after a third interrupt has passed: every child is killed then, and any that starts later at once
	killing bool
	killed  bool
	// abandon closes a little after the kill deadline, when the CLI stops waiting for its children's output
	abandon chan struct{}
}

type child struct {
	// lifeline is the CLI's end of the pipe a Ginkgo process reads the CLI's interrupts on; lifelineChildEnd is the other
	lifeline, lifelineChildEnd *os.File
	// output the CLI copies itself, rather than leave to exec, so that it can stop waiting for it
	copies []*outputCopy
}

type outputCopy struct {
	r, w   *os.File
	dst    io.Writer
	copied chan struct{}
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
			children.announce(status.Level, handler.FirstSignal())
			if status.Level == interrupt_handler.InterruptLevelBailOut {
				time.AfterFunc(bailOutKillDelay, children.killAll)
				return
			}
			<-status.Channel
		}
	}()
}

// ChildOutputAbandoned closes when the CLI stops waiting for its children's output after a third interrupt
func ChildOutputAbandoned() <-chan struct{} {
	return children.abandon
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

func reportInterrupt() {
	children.lock.Lock()
	handler := children.handler
	children.lock.Unlock()
	if handler != nil {
		handler.ReportInterrupt()
	}
}

func (c *childProcesses) announce(level interrupt_handler.InterruptLevel, first os.Signal) {
	c.lock.Lock()
	defer c.lock.Unlock()
	if level <= c.level {
		return
	}
	c.level, c.first = level, first
	for _, ch := range c.live {
		ch.announce(level, first)
	}
}

func (ch *child) announce(level interrupt_handler.InterruptLevel, first os.Signal) {
	if ch.lifeline != nil && level > interrupt_handler.InterruptLevelUninterrupted {
		ch.lifeline.Write([]byte{interrupt_handler.LifelineAnnouncement(level, first)})
	}
}

func (c *childProcesses) killAll() {
	c.lock.Lock()
	c.killing = true
	for cmd := range c.live {
		c.kill(cmd)
	}
	c.lock.Unlock()
	time.AfterFunc(parallelProcWaitDelay, func() { close(c.abandon) })
}

func (c *childProcesses) kill(cmd *exec.Cmd) {
	if cmd.Process.Kill() == nil {
		c.killed = true
	}
}

// cliKilledChildren reports whether the CLI has killed any of its children after a third interrupt
func cliKilledChildren() bool {
	children.lock.Lock()
	defer children.lock.Unlock()
	return children.killed
}

// startChild starts cmd, which runs a suite, an after-run hook or a go command.  A Ginkgo suite's process gets a lifeline.
func startChild(cmd *exec.Cmd, withLifeline bool) error {
	ch := &child{}
	if withLifeline {
		attachLifeline(cmd, ch)
	}
	if cmd.WaitDelay == 0 {
		ch.copyOutput(cmd)
	}

	err := cmd.Start()
	closeIfOpen(ch.lifelineChildEnd)
	for _, oc := range ch.copies {
		oc.w.Close()
	}
	if err != nil {
		closeIfOpen(ch.lifeline)
		for _, oc := range ch.copies {
			oc.r.Close()
		}
		return err
	}
	for _, oc := range ch.copies {
		go func() {
			io.Copy(oc.dst, oc.r)
			oc.r.Close()
			close(oc.copied)
		}()
	}

	children.lock.Lock()
	children.live[cmd] = ch
	ch.announce(children.level, children.first)
	if children.killing {
		children.kill(cmd)
	}
	children.lock.Unlock()
	return nil
}

// childOutput runs cmd, as Output does, or as CombinedOutput does when combined, as one of the CLI's children, so that the kill deadline after a
// third interrupt ends it
func childOutput(cmd *exec.Cmd, combined bool) ([]byte, error) {
	output := &bytes.Buffer{}
	cmd.Stdout = output
	if combined {
		cmd.Stderr = output
	}
	if err := startChild(cmd, false); err != nil {
		return nil, err
	}
	err := waitForChild(cmd)
	// a go command that a SIGINT ended counts as the same ^C the CLI receives, whichever arrives first.  A SIGTERM doesn't count, as one may be
	// sent to the go command alone.
	if endedBySIGINT(err) {
		reportInterrupt()
	}
	return output.Bytes(), err
}

// ChildOutput runs cmd as Output does, as one of the CLI's children
func ChildOutput(cmd *exec.Cmd) ([]byte, error) {
	return childOutput(cmd, false)
}

// copyOutput has the CLI copy what cmd writes to a writer that is not a file, as exec would
func (ch *child) copyOutput(cmd *exec.Cmd) {
	_, stdoutIsFile := cmd.Stdout.(*os.File)
	_, stderrIsFile := cmd.Stderr.(*os.File)
	redirect := func(dst io.Writer) *os.File {
		r, w, err := os.Pipe()
		if err != nil {
			return nil
		}
		ch.copies = append(ch.copies, &outputCopy{r: r, w: w, dst: dst, copied: make(chan struct{})})
		return w
	}
	shared := cmd.Stdout != nil && cmd.Stdout == cmd.Stderr
	if cmd.Stdout != nil && !stdoutIsFile {
		if w := redirect(cmd.Stdout); w != nil {
			cmd.Stdout = w
			if shared {
				cmd.Stderr = w
			}
		}
	}
	if cmd.Stderr != nil && !stderrIsFile && !shared {
		if w := redirect(cmd.Stderr); w != nil {
			cmd.Stderr = w
		}
	}
}

// waitForChild waits for a process startChild started, and for the output it writes.  After the kill deadline the CLI waits for that output only a
// little while.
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
	for _, oc := range ch.copies {
		select {
		case <-oc.copied:
		case <-children.abandon:
			oc.r.Close()
			<-oc.copied
		}
	}
	return err
}

func closeIfOpen(f *os.File) {
	if f != nil {
		f.Close()
	}
}
