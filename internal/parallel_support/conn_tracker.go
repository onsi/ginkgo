package parallel_support

import (
	"net"
	"sync"
	"time"
)

var CONNECTION_DRAIN_TIMEOUT = 2 * time.Second

// connTracker lets a server wait until every client connection has been fully handled.
// A process that dies right after posting a message that it did not wait on (SpecWillRun) leaves that message in the socket; the server only
// has everything the process said once the connection has been read to its end and closed.
type connTracker struct {
	lock    sync.Mutex
	open    int
	waiters []chan struct{}
}

func (t *connTracker) track(listener net.Listener) net.Listener {
	return &trackedListener{Listener: listener, tracker: t}
}

func (t *connTracker) opened() {
	t.lock.Lock()
	defer t.lock.Unlock()
	t.open += 1
}

func (t *connTracker) closed() {
	t.lock.Lock()
	defer t.lock.Unlock()
	t.open -= 1
	if t.open == 0 {
		for _, waiter := range t.waiters {
			close(waiter)
		}
		t.waiters = nil
	}
}

func (t *connTracker) waitUntilIdle() {
	t.lock.Lock()
	if t.open == 0 {
		t.lock.Unlock()
		return
	}
	waiter := make(chan struct{})
	t.waiters = append(t.waiters, waiter)
	t.lock.Unlock()

	select {
	case <-waiter:
	case <-time.After(CONNECTION_DRAIN_TIMEOUT):
	}
}

type trackedListener struct {
	net.Listener
	tracker *connTracker
}

func (l *trackedListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	l.tracker.opened()
	return &trackedConn{Conn: conn, tracker: l.tracker}, nil
}

type trackedConn struct {
	net.Conn
	tracker *connTracker
	once    sync.Once
}

func (c *trackedConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(c.tracker.closed)
	return err
}
