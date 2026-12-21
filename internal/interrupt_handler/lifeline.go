package interrupt_handler

import (
	"errors"
	"os"
	"os/signal"
	"sync"
	"syscall"
)

const (
	LIFELINE_FD_ENV = "GINKGO_LIFELINE_FD"
	LIFELINE_ID_ENV = "GINKGO_LIFELINE_ID"
	LIFELINE_PIPES  = "/pipes"
)

// Lifeline is the pipe the Ginkgo CLI announces its interrupts on.  Each byte the CLI writes is the number of interrupts it has seen so far, with
// the high bit set when the first was a SIGTERM, and the end of the pipe, which comes when the CLI dies, counts as one.  Its count never goes down.
type Lifeline struct {
	file    *os.File
	lock    sync.Mutex
	count   int
	sigterm bool
	changed chan any
	ended   bool
}

const lifelineSIGTERM = 0x80

func LifelineAnnouncement(level InterruptLevel, first os.Signal) byte {
	announcement := byte(level)
	if first == syscall.SIGTERM {
		announcement |= lifelineSIGTERM
	}
	return announcement
}

// claimed is the lifeline the Ginkgo CLI gave this process, claimed as the process starts so that nothing it starts inherits it: its descriptor, or
// -1, and its ID
var claimed = claim()

type lifelineClaim struct {
	sync.Mutex
	fd    int
	id    string
	pipes bool
}

func claim() *lifelineClaim {
	fd, id, pipes := claimLifeline()
	return &lifelineClaim{fd: fd, id: id, pipes: pipes}
}

// TakeLifeline starts reading the lifeline the Ginkgo CLI gave this process.  It returns nil when the CLI gave none, or when it has been taken already.
func TakeLifeline() *Lifeline {
	lifeline := takeLifeline()
	if lifeline != nil {
		taken.Lock()
		taken.lifeline = lifeline
		taken.Unlock()
	}
	return lifeline
}

var taken struct {
	sync.Mutex
	lifeline *Lifeline
}

// CLIHasExited is true once the lifeline this process took has ended because the Ginkgo CLI on its other end is gone.  It is false when the CLI gave none.
func CLIHasExited() bool {
	taken.Lock()
	lifeline := taken.lifeline
	taken.Unlock()
	return lifeline != nil && lifeline.cliHasExited()
}

func (l *Lifeline) cliHasExited() bool {
	l.lock.Lock()
	defer l.lock.Unlock()
	return l.ended
}

func takeLifeline() *Lifeline {
	claimed.Lock()
	fd, id, pipes := claimed.fd, claimed.id, claimed.pipes
	claimed.fd = -1
	claimed.Unlock()
	if fd < 0 {
		return nil
	}
	lifeline := followDescriptor(fd, id)
	if lifeline != nil && pipes {
		// stdout and stderr are pipes only the CLI reads, so they break only when it dies: a write then fails rather than kill the process before its cleanup
		signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	}
	return lifeline
}

func follow(file *os.File) *Lifeline {
	lifeline := &Lifeline{file: file, changed: make(chan any)}
	go lifeline.follow()
	return lifeline
}

func (l *Lifeline) follow() {
	buf := make([]byte, 16)
	for {
		n, err := l.file.Read(buf)
		for _, b := range buf[:n] {
			l.raise(int(b&^lifelineSIGTERM), b&lifelineSIGTERM != 0)
		}
		if errors.Is(err, os.ErrClosed) {
			return
		}
		if err != nil {
			l.lock.Lock()
			l.ended = true
			l.lock.Unlock()
			l.raise(1, false)
			return
		}
	}
}

// close stops reading the lifeline and closes it.  That is not an interrupt.
func (l *Lifeline) close() {
	l.file.Close()
}

func (l *Lifeline) raise(count int, sigterm bool) {
	count = min(count, int(InterruptLevelBailOut))
	l.lock.Lock()
	defer l.lock.Unlock()
	if count > l.count {
		if l.count == 0 {
			l.sigterm = sigterm
		}
		l.count = count
		close(l.changed)
		l.changed = make(chan any)
	}
}

// status is the count so far, whether the CLI's first interrupt was a SIGTERM, and a channel that closes when the count next goes up
func (l *Lifeline) status() (int, bool, chan any) {
	l.lock.Lock()
	defer l.lock.Unlock()
	return l.count, l.sigterm, l.changed
}
