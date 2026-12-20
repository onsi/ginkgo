package interrupt_handler

import (
	"errors"
	"os"
	"sync"
)

const (
	LIFELINE_FD_ENV = "GINKGO_LIFELINE_FD"
	LIFELINE_ID_ENV = "GINKGO_LIFELINE_ID"
)

// Lifeline is the pipe the Ginkgo CLI announces its interrupts on.  Each byte the CLI writes is the number of interrupts it has seen so far, and the
// end of the pipe, which comes when the CLI dies, counts as one.  Its count never goes down.
type Lifeline struct {
	file    *os.File
	lock    sync.Mutex
	count   int
	changed chan any
}

// claimed is the lifeline the Ginkgo CLI gave this process, claimed as the process starts so that nothing it starts inherits it: its descriptor, or
// -1, and its ID
var claimed = claim()

type lifelineClaim struct {
	sync.Mutex
	fd int
	id string
}

func claim() *lifelineClaim {
	fd, id := claimLifeline()
	return &lifelineClaim{fd: fd, id: id}
}

// TakeLifeline starts reading the lifeline the Ginkgo CLI gave this process.  It returns nil when the CLI gave none, or when it has been taken already.
func TakeLifeline() *Lifeline {
	claimed.Lock()
	fd, id := claimed.fd, claimed.id
	claimed.fd = -1
	claimed.Unlock()
	if fd < 0 {
		return nil
	}
	return followDescriptor(fd, id)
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
			l.raise(int(b))
		}
		if errors.Is(err, os.ErrClosed) {
			return
		}
		if err != nil {
			l.raise(1)
			return
		}
	}
}

// close stops reading the lifeline and closes it.  That is not an interrupt.
func (l *Lifeline) close() {
	l.file.Close()
}

func (l *Lifeline) raise(count int) {
	count = min(count, int(InterruptLevelBailOut))
	l.lock.Lock()
	defer l.lock.Unlock()
	if count > l.count {
		l.count = count
		close(l.changed)
		l.changed = make(chan any)
	}
}

// status is the count so far, and a channel that closes when it next goes up
func (l *Lifeline) status() (int, chan any) {
	l.lock.Lock()
	defer l.lock.Unlock()
	return l.count, l.changed
}
