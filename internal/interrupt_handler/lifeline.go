package interrupt_handler

import (
	"io"
	"sync"
)

const (
	LIFELINE_FD_ENV = "GINKGO_LIFELINE_FD"
	LIFELINE_ID_ENV = "GINKGO_LIFELINE_ID"
)

// Lifeline is the pipe the Ginkgo CLI announces its interrupts on.  Each byte the CLI writes is the number of interrupts it has seen so far, and the
// end of the pipe, which comes when the CLI dies, counts as one.  Its count never goes down.
type Lifeline struct {
	lock    sync.Mutex
	count   int
	changed chan any
}

func newLifeline() *Lifeline {
	return &Lifeline{changed: make(chan any)}
}

var processLifeline = sync.OnceValue(openLifeline)

// ProcessLifeline is the lifeline the Ginkgo CLI gave this process, or nil when it gave none.  It is opened once, on first use, and read for the life
// of the process.
func ProcessLifeline() *Lifeline {
	return processLifeline()
}

func (l *Lifeline) follow(r io.Reader) {
	buf := make([]byte, 16)
	for {
		n, err := r.Read(buf)
		for _, b := range buf[:n] {
			l.raise(int(b))
		}
		if err != nil {
			l.raise(1)
			return
		}
	}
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
