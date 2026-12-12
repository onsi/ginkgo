package parallel_support

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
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

	specIdentities []string

	// just enough of each finished spec to count it in the summary should this process vanish; dropped once the process reports its end
	finishedSpecs []finishedSpec
}

// finishedSpec holds what the summary reads to count a spec: its state, node type and attempts.
// A failed spec also keeps what the summary reads to describe it: its names, labels and locations, and where it failed.
type finishedSpec struct {
	state                 types.SpecState
	leafNodeType          types.NodeType
	numAttempts           int
	maxFlakeAttempts      int
	maxMustPassRepeatedly int
	failed                *types.SpecReport
}

func summarizeFinishedSpec(report types.SpecReport) finishedSpec {
	summary := finishedSpec{
		state:                 report.State,
		leafNodeType:          report.LeafNodeType,
		numAttempts:           report.NumAttempts,
		maxFlakeAttempts:      report.MaxFlakeAttempts,
		maxMustPassRepeatedly: report.MaxMustPassRepeatedly,
	}
	if report.Failed() {
		summary.failed = &types.SpecReport{
			ContainerHierarchyTexts:                      report.ContainerHierarchyTexts,
			ContainerHierarchyLocations:                  report.ContainerHierarchyLocations,
			ContainerHierarchyLabels:                     report.ContainerHierarchyLabels,
			ContainerHierarchySemVerConstraints:          report.ContainerHierarchySemVerConstraints,
			ContainerHierarchyComponentSemVerConstraints: report.ContainerHierarchyComponentSemVerConstraints,
			LeafNodeType:                                 report.LeafNodeType,
			LeafNodeText:                                 report.LeafNodeText,
			LeafNodeLocation:                             report.LeafNodeLocation,
			LeafNodeLabels:                               report.LeafNodeLabels,
			LeafNodeSemVerConstraints:                    report.LeafNodeSemVerConstraints,
			LeafNodeComponentSemVerConstraints:           report.LeafNodeComponentSemVerConstraints,
			State:                                        report.State,
			NumAttempts:                                  report.NumAttempts,
			MaxFlakeAttempts:                             report.MaxFlakeAttempts,
			MaxMustPassRepeatedly:                        report.MaxMustPassRepeatedly,
			Failure: types.Failure{
				FailureNodeContext:        report.Failure.FailureNodeContext,
				FailureNodeType:           report.Failure.FailureNodeType,
				FailureNodeLocation:       report.Failure.FailureNodeLocation,
				FailureNodeContainerIndex: report.Failure.FailureNodeContainerIndex,
				Location:                  report.Failure.Location,
			},
		}
	}
	return summary
}

func (spec finishedSpec) specReport() types.SpecReport {
	if spec.failed != nil {
		return *spec.failed
	}
	return types.SpecReport{
		State:                 spec.state,
		LeafNodeType:          spec.leafNodeType,
		NumAttempts:           spec.numAttempts,
		MaxFlakeAttempts:      spec.maxFlakeAttempts,
		MaxMustPassRepeatedly: spec.maxMustPassRepeatedly,
	}
}

// ServerHandler is an RPC-compatible handler that is shared between the http server and the rpc server.
// It handles all the business logic to avoid duplication between the two servers

type ServerHandler struct {
	lock                   sync.Mutex
	cond                   *sync.Cond
	done                   chan any
	outputDestination      io.Writer
	reporter               reporters.Reporter
	beforeSuiteState       BeforeSuiteState
	reportBeforeSuiteState types.SpecState
	shouldAbort            bool
	counter                atomic.Int64

	procs []procState

	treeChecked       atomic.Bool
	treeDiagnostic    string
	finished          bool
	forwardedBegin    bool
	beginReport       types.Report
	aggregatedReport  types.Report
	reportHoldingArea []types.SpecReport
}

func newServerHandler(parallelTotal int, reporter reporters.Reporter) *ServerHandler {
	handler := &ServerHandler{
		reporter:         reporter,
		procs:            make([]procState, parallelTotal),
		beforeSuiteState: BeforeSuiteState{Data: nil, State: types.SpecStateInvalid},

		outputDestination: os.Stdout,
		done:              make(chan any),
	}
	handler.cond = sync.NewCond(&handler.lock)
	return handler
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

func (handler *ServerHandler) SpecSuiteWillBegin(msg SuiteWillBeginMessage, _ *Void) error {
	handler.lock.Lock()
	defer handler.lock.Unlock()

	report := msg.Report
	proc := report.SuiteConfig.ParallelProcess
	if !handler.validProc(proc) {
		return fmt.Errorf("received SpecSuiteWillBegin from unknown parallel process %d", proc)
	}
	handler.procs[proc-1].began = true
	handler.procs[proc-1].specIdentities = msg.SpecIdentities
	handler.beginReport = report
	handler.cond.Broadcast()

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
		proc.finishedSpecs = append(proc.finishedSpecs, summarizeFinishedSpec(report))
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
	handler.procs[proc-1].finishedSpecs = nil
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
		handler.cond.Broadcast()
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
		for _, spec := range handler.procs[m.Proc-1].finishedSpecs {
			report.SpecReports = append(report.SpecReports, spec.specReport())
		}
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
	// once the tree check has run the counter no longer needs the shared lock, which is held while the reporter renders
	if !handler.treeChecked.Load() {
		handler.checkSpecTrees()
	}
	if handler.treeDiagnostic != "" {
		return ErrorTreeMismatch
	}

	*counter = int(handler.counter.Add(1) - 1)
	return nil
}

// checkSpecTrees waits until all procs have shown their tree, so a tree that differs between procs is caught before any spec runs, then compares them once
func (handler *ServerHandler) checkSpecTrees() {
	handler.lock.Lock()
	defer handler.lock.Unlock()

	for !handler.everyProcBeganOrExited() {
		handler.cond.Wait()
	}
	if !handler.treeChecked.Load() {
		handler.treeDiagnostic = handler.compareSpecTrees()
		handler.treeChecked.Store(true)
	}
}

func (handler *ServerHandler) everyProcBeganOrExited() bool {
	for _, proc := range handler.procs {
		if !proc.began && !proc.exited {
			return false
		}
	}
	return true
}

// compareSpecTrees compares every process's spec identities with those of the lowest-numbered process that began, and describes the first difference
func (handler *ServerHandler) compareSpecTrees() string {
	reference := -1
	diagnostic := ""
	for i := range handler.procs {
		if !handler.procs[i].began {
			continue
		}
		if reference == -1 {
			reference = i
			continue
		}
		if diagnostic == "" {
			diagnostic = describeTreeDifference(reference+1, handler.procs[reference].specIdentities, i+1, handler.procs[i].specIdentities)
		}
	}
	for i := range handler.procs {
		handler.procs[i].specIdentities = nil
	}
	return diagnostic
}

func describeTreeDifference(procA int, treeA []string, procB int, treeB []string) string {
	n := min(len(treeA), len(treeB))
	index := n
	for i := 0; i < n; i++ {
		if treeA[i] != treeB[i] {
			index = i
			break
		}
	}
	if index == len(treeA) && index == len(treeB) {
		return ""
	}
	specAt := func(tree []string) string {
		if index < len(tree) {
			return tree[index]
		}
		return "(no spec: this process's tree ends after " + fmt.Sprintf("%d", len(tree)) + " specs)"
	}

	out := &strings.Builder{}
	fmt.Fprintf(out, "Ginkgo's parallel processes built different spec trees, so specs cannot be shared between them.\n\n")
	fmt.Fprintf(out, "  The first difference, comparing specs sorted by text and location, is at spec %d of %d:\n", index+1, max(len(treeA), len(treeB)))
	fmt.Fprintf(out, "    proc %d:  %s\n", procA, specAt(treeA))
	fmt.Fprintf(out, "    proc %d:  %s\n\n", procB, specAt(treeB))
	fmt.Fprintf(out, "Every parallel process must construct an identical tree: the same specs, with the same text, in the same places.\n")
	fmt.Fprintf(out, "Common causes:\n")
	fmt.Fprintf(out, "  - random values, timestamps or environment in spec or container text\n")
	fmt.Fprintf(out, "  - specs generated from data that differs between processes, such as a map with random keys\n")
	fmt.Fprintf(out, "  - a tree whose shape depends on GinkgoParallelProcess()\n")
	fmt.Fprintf(out, "To attach per-process data to a spec, use AddReportEntry or a Label instead of the spec's text.\n")
	fmt.Fprintf(out, "If your tree is deterministic and you still see this, please open an issue.\n")
	return out.String()
}

func (handler *ServerHandler) treeMismatch() string {
	handler.lock.Lock()
	defer handler.lock.Unlock()
	return handler.treeDiagnostic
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
