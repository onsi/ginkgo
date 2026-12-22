package interrupt_handler

import (
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/onsi/ginkgo/v2/internal/parallel_support"
)

var ABORT_POLLING_INTERVAL = 500 * time.Millisecond

type InterruptCause uint

const (
	InterruptCauseInvalid InterruptCause = iota
	InterruptCauseSignal
	InterruptCauseAbortByOtherProcess
)

type InterruptLevel uint

const (
	InterruptLevelUninterrupted InterruptLevel = iota
	InterruptLevelCleanupAndReport
	InterruptLevelReportOnly
	InterruptLevelBailOut
)

func (ic InterruptCause) String() string {
	switch ic {
	case InterruptCauseSignal:
		return "Interrupted by User"
	case InterruptCauseAbortByOtherProcess:
		return "Interrupted by Other Ginkgo Process"
	}
	return "INVALID_INTERRUPT_CAUSE"
}

type InterruptStatus struct {
	Channel chan any
	Level   InterruptLevel
	Cause   InterruptCause
	sigterm bool
}

func (s InterruptStatus) Interrupted() bool {
	return s.Level != InterruptLevelUninterrupted
}

func (s InterruptStatus) Message() string {
	if s.Cause == InterruptCauseSignal && s.sigterm {
		return "Interrupted by SIGTERM"
	}
	return s.Cause.String()
}

func (s InterruptStatus) ShouldIncludeProgressReport() bool {
	return s.Cause != InterruptCauseAbortByOtherProcess
}

type InterruptHandlerInterface interface {
	Status() InterruptStatus
}

type InterruptHandler struct {
	c                 chan any
	lock              *sync.Mutex
	level             InterruptLevel
	cause             InterruptCause
	client            parallel_support.Client
	stop              chan any
	signals           []os.Signal
	requestAbortCheck chan any
	reports           chan chan any
	stopOnce          sync.Once
	lifeline          *Lifeline
	firstSignal       os.Signal
	sigterm           bool
}

func NewInterruptHandler(client parallel_support.Client, signals ...os.Signal) *InterruptHandler {
	return NewInterruptHandlerWithLifeline(client, nil, signals...)
}

// NewInterruptHandlerWithLifeline also follows the CLI's interrupts on lifeline, which may be nil, and closes it once stopped.  Its level is the
// largest of the number of signals it received, the CLI's count, one for another process's abort and one for ReportInterrupt, so a signal that
// reaches both this process and the CLI counts once.
func NewInterruptHandlerWithLifeline(client parallel_support.Client, lifeline *Lifeline, signals ...os.Signal) *InterruptHandler {
	if len(signals) == 0 {
		signals = []os.Signal{os.Interrupt, syscall.SIGTERM}
	}
	handler := &InterruptHandler{
		c:                 make(chan any),
		lock:              &sync.Mutex{},
		stop:              make(chan any),
		requestAbortCheck: make(chan any),
		reports:           make(chan chan any),
		client:            client,
		signals:           signals,
		lifeline:          lifeline,
	}
	handler.registerForInterrupts()
	return handler
}

// Stop stops the handler, and closes its lifeline
func (handler *InterruptHandler) Stop() {
	handler.stopOnce.Do(func() {
		close(handler.stop)
		if handler.lifeline != nil {
			handler.lifeline.close()
		}
	})
}

// ReportInterrupt tells the handler of a SIGINT that ended another process.  It returns once the handler is interrupted, or at once if it has been
// stopped.  The handler's own copy of that signal, before or after, is the same interrupt.
func (handler *InterruptHandler) ReportInterrupt() {
	counted := make(chan any)
	select {
	case handler.reports <- counted:
		<-counted
	case <-handler.stop:
	}
}

func (handler *InterruptHandler) registerForInterrupts() {
	// os signal handling
	signalChannel := make(chan os.Signal, 1)
	signal.Notify(signalChannel, handler.signals...)

	// cross-process abort handling
	var abortChannel chan any
	if handler.client != nil {
		abortChannel = make(chan any)
		go func() {
			pollTicker := time.NewTicker(ABORT_POLLING_INTERVAL)
			for {
				select {
				case <-pollTicker.C:
					if handler.client.ShouldAbort() {
						close(abortChannel)
						pollTicker.Stop()
						return
					}
				case <-handler.requestAbortCheck:
					if handler.client.ShouldAbort() {
						close(abortChannel)
						pollTicker.Stop()
						return
					}
				case <-handler.stop:
					pollTicker.Stop()
					return
				}
			}
		}()
	}

	signals, aborted, lifelineCount, reported := 0, 0, 0, 0
	signalNamed, sigterm := false, false
	var lifelineChanged chan any
	listenForAbort := abortChannel
	if handler.lifeline != nil {
		lifelineCount, sigterm, lifelineChanged = handler.lifeline.status()
		if lifelineCount > 0 {
			handler.level, handler.cause, handler.sigterm = InterruptLevel(lifelineCount), InterruptCauseSignal, sigterm
			signalNamed = true
			listenForAbort = nil
		}
	}

	go func(abortChannel chan any) {
		for {
			var interruptCause InterruptCause
			var counted chan any
			select {
			case sig := <-signalChannel:
				interruptCause = InterruptCauseSignal
				signals += 1
				handler.lock.Lock()
				if handler.firstSignal == nil {
					handler.firstSignal = sig
				}
				handler.lock.Unlock()
				if !signalNamed {
					signalNamed, sigterm = true, sig == syscall.SIGTERM
				}
			case <-abortChannel:
				interruptCause = InterruptCauseAbortByOtherProcess
				aborted = 1
			case <-lifelineChanged:
				var lifelineSIGTERM bool
				lifelineCount, lifelineSIGTERM, lifelineChanged = handler.lifeline.status()
				if !signalNamed {
					signalNamed, sigterm = true, lifelineSIGTERM
				}
			case counted = <-handler.reports:
				reported = 1
				handler.lock.Lock()
				if handler.firstSignal == nil {
					handler.firstSignal = os.Interrupt
				}
				handler.lock.Unlock()
				signalNamed = true
			case <-handler.stop:
				signal.Stop(signalChannel)
				return
			}

			handler.lock.Lock()
			oldLevel := handler.level
			// an abort counts as one interrupt from another source, not as one more: under --fail-fast the spec a ^C interrupts aborts the other
			// processes, which may see that abort before the same ^C reaches them
			handler.level = InterruptLevel(min(max(signals, lifelineCount, aborted, reported), int(InterruptLevelBailOut)))
			handler.sigterm = sigterm
			if interruptCause != InterruptCauseInvalid {
				handler.cause = interruptCause
			} else if handler.level != oldLevel {
				handler.cause = InterruptCauseSignal
			}
			if interruptCause != InterruptCauseInvalid || handler.level != oldLevel {
				abortChannel = nil
			}
			if handler.level != oldLevel {
				close(handler.c)
				handler.c = make(chan any)
			}
			handler.lock.Unlock()
			if counted != nil {
				close(counted)
			}
		}
	}(listenForAbort)
}

// FirstSignal is the first signal the handler received or was told of, or nil
func (handler *InterruptHandler) FirstSignal() os.Signal {
	handler.lock.Lock()
	defer handler.lock.Unlock()
	return handler.firstSignal
}

func (handler *InterruptHandler) Status() InterruptStatus {
	handler.lock.Lock()
	status := InterruptStatus{
		Level:   handler.level,
		Channel: handler.c,
		Cause:   handler.cause,
		sigterm: handler.sigterm,
	}
	handler.lock.Unlock()

	if handler.client != nil && handler.client.ShouldAbort() && !status.Interrupted() {
		close(handler.requestAbortCheck)
		<-status.Channel
		return handler.Status()
	}

	return status
}
