package parallel_support

import (
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/onsi/ginkgo/v2/reporters"
	"github.com/onsi/ginkgo/v2/types"
)

type Void struct{}

var voidReceiver *Void = &Void{}
var voidSender Void

// MissingProc describes a parallel process that never reported the end of its suite
type MissingProc struct {
	Proc  int
	Began bool

	// SpecsDone is the number of specs and suite nodes the process had finished
	SpecsDone int
	// Running is what the process was in the middle of, or nil if it was between nodes
	Running *SpecWillRun
}

type procState struct {
	began  bool
	ended  bool
	exited bool

	doneCount int
	inFlight  *SpecWillRun
}

// ServerHandler is an RPC-compatible handler that is shared between the http server and the rpc server.
// It handles all the business logic to avoid duplication between the two servers

type ServerHandler struct {
	lock                   sync.Mutex
	done                   chan any
	outputDestination      io.Writer
	reporter               reporters.Reporter
	beforeSuiteState       BeforeSuiteState
	reportBeforeSuiteState types.SpecState
	shouldAbort            bool
	counter                int

	procs []procState

	finished          bool
	forwardedBegin    bool
	beginReport       types.Report
	aggregatedReport  types.Report
	reportHoldingArea []types.SpecReport
}

func newServerHandler(parallelTotal int, reporter reporters.Reporter) *ServerHandler {
	return &ServerHandler{
		reporter:         reporter,
		procs:            make([]procState, parallelTotal),
		beforeSuiteState: BeforeSuiteState{Data: nil, State: types.SpecStateInvalid},

		outputDestination: os.Stdout,
		done:              make(chan any),
	}
}

func (handler *ServerHandler) count(predicate func(procState) bool) int {
	n := 0
	for _, proc := range handler.procs {
		if predicate(proc) {
			n += 1
		}
	}
	return n
}

func (handler *ServerHandler) numBegan() int {
	return handler.count(func(p procState) bool { return p.began })
}

func (handler *ServerHandler) numEnded() int {
	return handler.count(func(p procState) bool { return p.ended })
}

func (handler *ServerHandler) validProc(proc int) bool {
	return proc >= 1 && proc <= len(handler.procs)
}

// suiteDidBegin reports whether any process has called SpecSuiteWillBegin, i.e. reached RunSpecs and started the suite
func (handler *ServerHandler) suiteDidBegin() bool {
	handler.lock.Lock()
	defer handler.lock.Unlock()
	return handler.numBegan() > 0
}

func (handler *ServerHandler) SpecSuiteWillBegin(report types.Report, _ *Void) error {
	handler.lock.Lock()
	defer handler.lock.Unlock()

	proc := report.SuiteConfig.ParallelProcess
	if !handler.validProc(proc) {
		return fmt.Errorf("received SpecSuiteWillBegin from unknown parallel process %d", proc)
	}
	handler.procs[proc-1].began = true
	handler.beginReport = report

	// all summaries are identical, so it's fine to simply emit the last one of these
	if handler.numBegan() == len(handler.procs) {
		handler.forwardBeginAndHeldReports()
	}

	return nil
}

func (handler *ServerHandler) forwardBeginAndHeldReports() {
	if !handler.forwardedBegin {
		handler.forwardedBegin = true
		handler.reporter.SuiteWillBegin(handler.beginReport)
	}

	for _, summary := range handler.reportHoldingArea {
		handler.reporter.WillRun(summary)
		handler.reporter.DidRun(summary)
	}

	handler.reportHoldingArea = nil
}

func (handler *ServerHandler) SpecWillRun(msg SpecWillRun, _ *Void) error {
	handler.lock.Lock()
	defer handler.lock.Unlock()

	if !handler.validProc(msg.Proc) {
		return fmt.Errorf("received SpecWillRun from unknown parallel process %d", msg.Proc)
	}
	// net/rpc handles every request on its own goroutine, so a SpecWillRun can be handled after the DidRun that finishes it, or after the next one
	proc := &handler.procs[msg.Proc-1]
	if msg.Seq > proc.doneCount && (proc.inFlight == nil || msg.Seq > proc.inFlight.Seq) {
		proc.inFlight = &msg
	}
	return nil
}

func (handler *ServerHandler) DidRun(report types.SpecReport, _ *Void) error {
	handler.lock.Lock()
	defer handler.lock.Unlock()

	if handler.validProc(report.ParallelProcess) {
		proc := &handler.procs[report.ParallelProcess-1]
		proc.doneCount += 1
		if proc.inFlight != nil && proc.inFlight.Seq <= proc.doneCount {
			proc.inFlight = nil
		}
	}

	if handler.forwardedBegin {
		handler.reporter.WillRun(report)
		handler.reporter.DidRun(report)
	} else {
		handler.reportHoldingArea = append(handler.reportHoldingArea, report)
	}

	return nil
}

func (handler *ServerHandler) SpecSuiteDidEnd(report types.Report, _ *Void) error {
	handler.lock.Lock()
	defer handler.lock.Unlock()

	proc := report.SuiteConfig.ParallelProcess
	if !handler.validProc(proc) {
		return fmt.Errorf("received SpecSuiteDidEnd from unknown parallel process %d", proc)
	}
	if handler.procs[proc-1].ended {
		return nil
	}
	handler.procs[proc-1].ended = true
	if handler.numEnded() == 1 {
		handler.aggregatedReport = report
	} else {
		handler.aggregatedReport = handler.aggregatedReport.Add(report)
	}

	if handler.numEnded() == len(handler.procs) && !handler.finished {
		handler.finished = true
		handler.reporter.SuiteDidEnd(handler.aggregatedReport)
		close(handler.done)
	}

	return nil
}

func (handler *ServerHandler) ProcExited(proc int) {
	handler.lock.Lock()
	defer handler.lock.Unlock()
	if handler.validProc(proc) {
		handler.procs[proc-1].exited = true
	}
}

// FinishWithMissingProcs ends a suite in which some processes never reported the end of their suite: it flushes held reports,
// reports the suite as failed with a reason per missing process, and signals done.  It returns those processes, or nil when there is nothing to finish.
func (handler *ServerHandler) FinishWithMissingProcs() []MissingProc {
	handler.lock.Lock()
	defer handler.lock.Unlock()
	if handler.finished {
		return nil
	}

	missing := []MissingProc{}
	for i, proc := range handler.procs {
		if !proc.ended {
			missing = append(missing, MissingProc{Proc: i + 1, Began: proc.began, SpecsDone: proc.doneCount, Running: proc.inFlight})
		}
	}
	if len(missing) == 0 || handler.numBegan() == 0 {
		return nil
	}

	handler.forwardBeginAndHeldReports()

	report := handler.aggregatedReport
	if handler.numEnded() == 0 {
		report = handler.beginReport
		report.EndTime = time.Now()
		report.RunTime = report.EndTime.Sub(report.StartTime)
	}
	report.SuiteSucceeded = false
	for _, m := range missing {
		report.SpecialSuiteFailureReasons = append(report.SpecialSuiteFailureReasons, fmt.Sprintf("Parallel process %d exited before reporting its results", m.Proc))
	}

	handler.finished = true
	handler.reporter.SuiteDidEnd(report)
	close(handler.done)
	return missing
}

func (handler *ServerHandler) EmitOutput(output []byte, n *int) error {
	var err error
	*n, err = handler.outputDestination.Write(output)
	return err
}

func (handler *ServerHandler) EmitProgressReport(report types.ProgressReport, _ *Void) error {
	handler.lock.Lock()
	defer handler.lock.Unlock()
	handler.reporter.EmitProgressReport(report)
	return nil
}

func (handler *ServerHandler) procHasFinished(proc int) bool {
	state := handler.procs[proc-1]
	return state.ended || state.exited
}

func (handler *ServerHandler) haveNonprimaryProcsFinished() bool {
	for proc := 2; proc <= len(handler.procs); proc++ {
		if !handler.procHasFinished(proc) {
			return false
		}
	}
	return true
}

func (handler *ServerHandler) ReportBeforeSuiteCompleted(reportBeforeSuiteState types.SpecState, _ *Void) error {
	handler.lock.Lock()
	defer handler.lock.Unlock()
	handler.reportBeforeSuiteState = reportBeforeSuiteState

	return nil
}

func (handler *ServerHandler) ReportBeforeSuiteState(_ Void, reportBeforeSuiteState *types.SpecState) error {
	handler.lock.Lock()
	defer handler.lock.Unlock()
	if handler.reportBeforeSuiteState == types.SpecStateInvalid {
		if handler.procs[0].exited {
			return ErrorGone
		} else {
			return ErrorEarly
		}
	}
	*reportBeforeSuiteState = handler.reportBeforeSuiteState
	return nil
}

func (handler *ServerHandler) BeforeSuiteCompleted(beforeSuiteState BeforeSuiteState, _ *Void) error {
	handler.lock.Lock()
	defer handler.lock.Unlock()
	handler.beforeSuiteState = beforeSuiteState

	return nil
}

func (handler *ServerHandler) BeforeSuiteState(_ Void, beforeSuiteState *BeforeSuiteState) error {
	handler.lock.Lock()
	defer handler.lock.Unlock()
	if handler.beforeSuiteState.State == types.SpecStateInvalid {
		if handler.procs[0].exited {
			return ErrorGone
		} else {
			return ErrorEarly
		}
	}
	*beforeSuiteState = handler.beforeSuiteState
	return nil
}

func (handler *ServerHandler) HaveNonprimaryProcsFinished(_ Void, _ *Void) error {
	handler.lock.Lock()
	defer handler.lock.Unlock()
	if handler.haveNonprimaryProcsFinished() {
		return nil
	} else {
		return ErrorEarly
	}
}

func (handler *ServerHandler) AggregatedNonprimaryProcsReport(_ Void, report *types.Report) error {
	handler.lock.Lock()
	defer handler.lock.Unlock()
	if !handler.haveNonprimaryProcsFinished() {
		return ErrorEarly
	}
	for proc := 2; proc <= len(handler.procs); proc++ {
		if !handler.procs[proc-1].ended {
			return ErrorGone
		}
	}
	*report = handler.aggregatedReport
	return nil
}

func (handler *ServerHandler) Counter(_ Void, counter *int) error {
	handler.lock.Lock()
	defer handler.lock.Unlock()
	*counter = handler.counter
	handler.counter++
	return nil
}

func (handler *ServerHandler) Abort(_ Void, _ *Void) error {
	handler.lock.Lock()
	defer handler.lock.Unlock()
	handler.shouldAbort = true
	return nil
}

func (handler *ServerHandler) ShouldAbort(_ Void, shouldAbort *bool) error {
	handler.lock.Lock()
	defer handler.lock.Unlock()
	*shouldAbort = handler.shouldAbort
	return nil
}
