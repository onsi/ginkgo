package run

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/onsi/ginkgo/v2/formatter"
	"github.com/onsi/ginkgo/v2/ginkgo/command"
	"github.com/onsi/ginkgo/v2/ginkgo/internal"
	"github.com/onsi/ginkgo/v2/internal/interrupt_handler"
	"github.com/onsi/ginkgo/v2/reporters"
	"github.com/onsi/ginkgo/v2/types"
)

// planSuite is one suite in a plan's queue
type planSuite struct {
	suite  internal.TestSuite
	entry  *planEntry
	output *internal.PlanSuiteOutput
	// panel is set in place of output when the plan draws a panel
	panel *panelSuite
	// compiled is how far into the pass over the queue the suite's compile result arrived, and waited is how long it then waited to start
	compiled time.Duration
	waited   time.Duration
	started  time.Time
	duration time.Duration
	// failedSpecs and suiteName are what the suite's JSON report said once the suite failed, and reported is whether the CLI read that report
	failedSpecs []types.SpecReport
	reported    bool
	// failuresReport is where the suite writes its failed specs for the CLI, when the user asked for no JSON report
	failuresReport string
	suiteName      string
	// ended is set once the suite has run, or settled without running, in the current pass over the queue
	ended bool
}

type planRunner struct {
	plan             *selectedPlan
	interruptHandler *interrupt_handler.InterruptHandler
	additionalArgs   []string
	terminal         *internal.PlanOutput
	removeSnapshots  func()
	panelWanted      bool
	// terminalAbandoned is set once the panel has given up on a terminal that stopped reading
	terminalAbandoned bool
}

type planEventKind int

const (
	planEventCompiled planEventKind = iota
	planEventCompilesDone
	planEventFailing
	planEventExited
)

type planEvent struct {
	kind  planEventKind
	idx   int
	suite internal.TestSuite
}

func runPlan(plan *selectedPlan, flags types.GinkgoFlagSet, interruptHandler *interrupt_handler.InterruptHandler, additionalArgs []string) {
	formatter.ApplyNoColor(plan.base.reporterConfig.NoColor)
	r := &planRunner{
		plan:             plan,
		interruptHandler: interruptHandler,
		additionalArgs:   additionalArgs,
		removeSnapshots:  func() {},
	}
	defer func() { r.removeSnapshots() }()
	r.vet()
	r.run()
}

// vet checks and completes the run's configuration and each entry's, naming the entry for a problem only its flags have
func (r *planRunner) vet() {
	var errors []error
	seen := map[string]bool{}
	note := func(prefix string, errs ...error) {
		for _, err := range errs {
			if err != nil && !seen[err.Error()] {
				seen[err.Error()] = true
				errors = append(errors, fmt.Errorf("%s%w", prefix, err))
			}
		}
	}
	vet := func(prefix string, config *planConfig) {
		var errs []error
		config.cliConfig, config.goFlagsConfig, errs = types.VetAndInitializeCLIAndGoConfig(config.cliConfig, config.goFlagsConfig)
		note(prefix, errs...)
		note(prefix, internal.ResolveFocusFailures(&config.suiteConfig))
	}
	vet("", &r.plan.base)
	if interval := r.plan.base.cliConfig.PlanOutputInterval; interval <= 0 {
		note("", fmt.Errorf("--plan-output-interval must be greater than 0, but is %s", interval))
	}
	for _, entry := range r.plan.entries {
		vet(fmt.Sprintf("plan %q run entry %d: ", r.plan.name, entry.number), &entry.planConfig)
	}
	command.AbortIfErrors("Ginkgo detected configuration issues:", errors)

	configs := []*types.SuiteConfig{&r.plan.base.suiteConfig}
	for _, entry := range r.plan.entries {
		configs = append(configs, &entry.suiteConfig)
	}
	var err error
	r.removeSnapshots, err = internal.SnapshotFocusFailures(configs...)
	command.AbortIfError("Could not copy the --focus-failures report:", err)
}

func (r *planRunner) run() {
	defer internal.CleanupReportScratchDir()
	base := &r.plan.base

	queue := []*planSuite{}
	skippedSuites := internal.TestSuites{}
	for _, entry := range r.plan.entries {
		skippedSuites = append(skippedSuites, entry.skipped...)
		for _, suite := range entry.suites {
			suite.SuiteConfig = &entry.suiteConfig
			queue = append(queue, &planSuite{suite: suite, entry: entry})
		}
	}
	suites := planSuites(queue)
	internal.AssignReportPrefixes(suites)
	internal.PrefixCollidingReports(suites, base.cliConfig, base.reporterConfig)
	failuresDir := failuresDirName()
	defer os.RemoveAll(failuresDir)
	for i, ps := range queue {
		ps.failuresReport = ""
		if ps.entry.reporterConfig.JSONReport == "" {
			ps.failuresReport = filepath.Join(failuresDir, strconv.Itoa(i)+".json")
		}
	}
	scheduled := make([]internal.PlanScheduleSuite, len(queue))
	for i := range queue {
		// suites that run side by side must not share a profile's name, and the report prefix differs from the usual name only where names collide
		suites[i].AssetPrefix = suites[i].ReportPrefix
		queue[i].suite = suites[i]
		scheduled[i] = internal.PlanScheduleSuite{Procs: queue[i].entry.procs, Alone: queue[i].entry.alone}
	}
	if internal.PlanSuitesCanOverlap(r.plan.maxProcs, scheduled) {
		r.terminal = internal.NewPlanOutput(formatter.ColorableStdOut, formatter.ColorableStdErr, time.Now)
		_, _, isTerminal := terminalSize(os.Stdout)
		r.panelWanted = planPanelWanted(r.plan, os.LookupEnv, isTerminal)
	} else {
		r.terminal = internal.NewDirectPlanOutput()
	}

	internal.VerifyCLIAndFrameworkVersion(suites)

	if len(skippedSuites) > 0 {
		fmt.Println("Will skip:")
		for _, skippedSuite := range skippedSuites {
			fmt.Println("  " + skippedSuite.Path)
		}
	}

	if len(skippedSuites) > 0 && len(suites) == 0 {
		command.AbortGracefullyWith("All tests skipped! Exiting...")
	}

	if len(suites) == 0 {
		command.AbortWith("Found no test suites")
	}

	for _, entry := range r.plan.entries {
		if len(suites) > 1 && !entry.succinctWasSet && entry.reporterConfig.Verbosity().LT(types.VerbosityLevelVerbose) {
			entry.reporterConfig.Succinct = true
		}
	}

	t := time.Now()
	var endTime time.Time
	if base.suiteConfig.Timeout > 0 {
		endTime = t.Add(base.suiteConfig.Timeout)
	}

	iteration := 0
	for {
		seed := base.suiteConfig.RandomSeed
		if !base.seedWasSet {
			seed = time.Now().Unix()
		}
		for _, entry := range r.plan.entries {
			if !entry.seedWasSet {
				entry.suiteConfig.RandomSeed = seed
			}
		}
		if base.cliConfig.RandomizeSuites {
			queue = shuffledWithinEntries(queue, seed)
		}

		r.runQueue(queue, endTime)

		if r.interruptHandler.Status().Interrupted() {
			break
		}
		if planSuites(queue).CountWithState(internal.TestSuiteStateFailureStates...) > 0 {
			if iteration > 0 {
				fmt.Fprintf(r.terminal.Stdout(), "\nTests failed on attempt #%d\n\n", iteration+1)
			}
			break
		}

		if base.cliConfig.UntilItFails {
			fmt.Fprintf(r.terminal.Stdout(), "\nAll tests passed...\nWill keep running them until they fail.\nThis was attempt #%d\n%s\n", iteration+1, orcMessage(iteration+1))
		} else if base.cliConfig.Repeat > 0 && iteration < base.cliConfig.Repeat {
			fmt.Fprintf(r.terminal.Stdout(), "\nAll tests passed...\nThis was attempt %d of %d.\n", iteration+1, base.cliConfig.Repeat+1)
		} else {
			break
		}
		iteration += 1
	}

	// the suites an interrupt kept from starting are reported as not run; the ones it found running keep the result their processes report
	interrupted := r.interruptHandler.Status().Interrupted()
	for _, ps := range queue {
		if interrupted && !ps.ended {
			internal.MarkUnrunSuiteInterrupted(&ps.suite)
			ps.ended = true
		}
	}
	r.collectFailures(queue)
	suites = planSuites(queue)
	internal.Cleanup(base.goFlagsConfig, suites...)

	ended := internal.TestSuites{}
	for _, ps := range queue {
		if ps.ended {
			ended = append(ended, ps.suite)
		}
	}
	summary := r.terminal.SummaryMarker() + "\n" + planSummary(r.plan, queue, interrupted, endTime, formatter.NewWithNoColorBool(base.reporterConfig.NoColor))
	if interrupted {
		r.endInterrupted(ended, suites, summary, time.Since(t))
	}
	messages, err := internal.FinalizeProfilesAndReportsForSuites(ended, base.cliConfig, base.suiteConfig, base.reporterConfig, base.goFlagsConfig)
	command.AbortIfError("could not finalize profiles:", err)
	for _, message := range messages {
		fmt.Println(message)
	}

	fmt.Fprint(formatter.ColorableStdOut, summary)
	if r.interruptHandler.Status().Interrupted() {
		internal.AbortInterruptedRun(suites, r.interruptHandler, time.Since(t), base.reporterConfig.NoColor, false)
	}

	fmt.Printf("\nGinkgo ran %s in %s\n", planSuiteCount(queue), time.Since(t))

	if ended.CountWithState(internal.TestSuiteStateFailureStates...) == 0 {
		if ended.AnyHaveProgrammaticFocus() && strings.TrimSpace(os.Getenv("GINKGO_EDITOR_INTEGRATION")) == "" {
			fmt.Printf("Test Suite Passed\n")
			fmt.Printf("Detected Programmatic Focus - setting exit status to %d\n", types.GINKGO_FOCUS_EXIT_CODE)
			command.Abort(command.AbortDetails{ExitCode: types.GINKGO_FOCUS_EXIT_CODE})
		} else {
			fmt.Printf("Test Suite Passed\n")
			command.Abort(command.AbortDetails{})
		}
	} else {
		fmt.Printf("Test Suite Failed\n")
		command.Abort(command.AbortDetails{ExitCode: 1})
	}
}

// endInterrupted writes the reports of an interrupted run and ends it by the signal
func (r *planRunner) endInterrupted(ended, suites internal.TestSuites, summary string, elapsed time.Duration) {
	base := &r.plan.base
	if r.terminalAbandoned {
		// the panel gave up on a terminal that stopped reading: one more write to it could keep the CLI from ever ending
		internal.FinalizeProfilesAndReportsForInterruptedSuites(ended, base.cliConfig, base.suiteConfig, base.reporterConfig, base.goFlagsConfig)
		internal.AbortBySignal(r.interruptHandler)
	}
	internal.FinalizeInterruptedRun(ended, base.cliConfig, base.suiteConfig, base.reporterConfig, base.goFlagsConfig)
	fmt.Fprint(formatter.ColorableStdOut, summary)
	internal.AbortInterruptedRun(suites, r.interruptHandler, elapsed, base.reporterConfig.NoColor, false)
}

// runQueue runs every suite in the queue once, as the plan's schedule says
func (r *planRunner) runQueue(queue []*planSuite, endTime time.Time) {
	base := &r.plan.base
	suites := planSuites(queue)
	var panel *planPanel
	cliStdout := r.terminal.Stdout()
	if r.panelWanted {
		panel = newPlanPanel(r.plan.name, r.plan.maxProcs, len(queue), formatter.ColorableStdOut, formatter.ColorableStdErr, terminalPanelSize, time.Now)
		_, _, panel.sharedStderr = terminalSize(os.Stderr)
		panel.abandon = internal.ChildOutputAbandoned()
		cliStdout = panel.cliStdout()
		defer func() {
			panel.close()
			r.terminalAbandoned = r.terminalAbandoned || panel.isAbandoned()
		}()
	}
	interruptOutput := func() {
		if panel != nil {
			panel.interrupt()
		} else {
			r.terminal.Interrupt()
		}
	}
	scheduled := make([]internal.PlanScheduleSuite, len(queue))
	for i, ps := range queue {
		scheduled[i] = internal.PlanScheduleSuite{Procs: ps.entry.procs, Alone: ps.entry.alone}
		if panel != nil {
			ps.output, ps.panel = nil, panel.newSuite(i, ps.suite.Path, ps.entry.procs, ps.entry.env...)
		} else {
			ps.output, ps.panel = r.terminal.NewSuiteOutput(ps.suite.Path), nil
		}
		ps.compiled, ps.waited, ps.duration = 0, 0, 0
		ps.ended = false
	}
	expired := func() bool { return !endTime.IsZero() && time.Until(endTime) <= 0 }
	schedule := internal.NewPlanSchedule(r.plan.maxProcs, base.cliConfig.KeepGoing, expired, scheduled)

	passStarted := time.Now()
	events := make(chan planEvent)
	opc := internal.NewOrderedParallelCompiler(base.cliConfig.ComputedNumCompilers())
	compiling := make(chan struct{})
	var stopRequested atomic.Bool
	stopped := false
	// StartCompiling clears the compiler's stop, so until it returns the compiling goroutine applies a stop requested here
	stopCompiling := func() {
		if stopped {
			return
		}
		stopped = true
		stopRequested.Store(true)
		select {
		case <-compiling:
			opc.Stop()
		default:
		}
	}

	// This goroutine makes every call to StartCompiling and Next.  The two must not run at once, and Next waits for the next suite to compile,
	// which must never keep the loop below from handling a suite that exits.  After a stop it still takes every result, so that the binaries
	// compiled before the stop are recorded and cleaned up.
	opc.StopOnClose(interrupted(r.interruptHandler))
	go func() {
		opc.StartCompiling(suites, base.goFlagsConfig, false, cliStdout)
		close(compiling)
		if stopRequested.Load() {
			opc.Stop()
		}
		for {
			idx, suite := opc.Next()
			if idx >= len(suites) {
				events <- planEvent{kind: planEventCompilesDone}
				return
			}
			events <- planEvent{kind: planEventCompiled, idx: idx, suite: suite}
		}
	}()

	interrupted := r.interruptHandler.Status().Channel
	if r.interruptHandler.Status().Interrupted() {
		schedule.Interrupt()
		interrupted = nil
		interruptOutput()
	}
	if panel != nil {
		panel.start()
	} else {
		stopFlushing := r.flushEvery(base.cliConfig.PlanOutputInterval)
		defer func() {
			stopFlushing()
			r.terminal.Flush()
		}()
	}
	compilesDone := false
	for !compilesDone || schedule.Running() > 0 {
		var actions []internal.PlanAction
		select {
		case event := <-events:
			if r.interruptHandler.Status().Interrupted() {
				schedule.Interrupt()
				interruptOutput()
			}
			switch event.kind {
			case planEventCompilesDone:
				compilesDone = true
			case planEventCompiled:
				queue[event.idx].suite = event.suite
				queue[event.idx].compiled = time.Since(passStarted)
				actions = schedule.Compiled(event.idx, event.suite.State)
			case planEventFailing:
				actions = schedule.Failing(event.idx)
			case planEventExited:
				ps := queue[event.idx]
				ps.suite = event.suite
				ps.duration = time.Since(ps.started)
				ps.ended = true
				if ps.suite.State == internal.TestSuiteStateFailed && !ps.suite.ProfilesDeferred() && !ps.suite.WroteCoverProfile(base.cliConfig, base.goFlagsConfig) {
					ps.suite.ContributesNoProfiles = true
				}
				actions = schedule.Exited(event.idx, event.suite.State.Is(internal.TestSuiteStateFailureStates...))
				ps.printOutput()
			}
		case <-interrupted:
			interrupted = nil
			schedule.Interrupt()
			interruptOutput()
		}

		for _, action := range actions {
			if action.Start {
				ps := queue[action.Suite]
				r.start(action.Suite, ps, endTime, events)
				ps.waited = ps.started.Sub(passStarted) - ps.compiled
			} else {
				r.settle(queue[action.Suite], action.State)
			}
		}
		if schedule.Stopped() {
			stopCompiling()
		}
		if panel == nil {
			r.terminal.Reconcile()
		}
	}
}

func (r *planRunner) flushEvery(interval time.Duration) func() {
	ticker := time.NewTicker(interval)
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-ticker.C:
				r.terminal.Tick()
			case <-stop:
				return
			}
		}
	}()
	return func() {
		ticker.Stop()
		close(stop)
		<-stopped
	}
}

func (r *planRunner) start(idx int, ps *planSuite, endTime time.Time, events chan<- planEvent) {
	entry := ps.entry
	suiteConfig := entry.suiteConfig
	if !endTime.IsZero() {
		suiteConfig.Timeout = max(time.Until(endTime), time.Nanosecond)
	}
	suite, out := ps.suite, ps.suiteOutput()
	reporterConfig := entry.reporterConfig
	var progress reporters.Reporter
	if ps.panel != nil {
		ps.panel.begin()
		progress = ps.panel.reporter()
	} else {
		ps.output.Begin()
	}
	cliConfig, goFlagsConfig := entry.cliConfig, r.plan.base.goFlagsConfig
	ps.started = time.Now()
	go func() {
		failing := func() { events <- planEvent{kind: planEventFailing, idx: idx} }
		suite = internal.RunCompiledSuiteInPlan(suite, suiteConfig, reporterConfig, cliConfig, goFlagsConfig, r.additionalArgs, ps.env(), out, failing, progress)
		events <- planEvent{kind: planEventExited, idx: idx, suite: suite}
	}()
}

// settle ends a suite that will not run, printing what the default run loop prints for it
func (r *planRunner) settle(ps *planSuite, state internal.TestSuiteState) {
	ps.suite.State = state
	ps.ended = true
	out := ps.suiteOutput()
	switch state {
	case internal.TestSuiteStateSkippedDueToEmptyCompilation:
		fmt.Fprintf(out.Stdout, "Skipping %s (no test files)\n", ps.suite.Path)
	case internal.TestSuiteStateFailedToCompile:
		fmt.Fprintln(out.Stdout, ps.suite.CompilationError.Error())
	}
	ps.printOutput()
}

func (ps *planSuite) suiteOutput() internal.SuiteOutput {
	if ps.panel != nil {
		return ps.panel.suiteOutput()
	}
	return ps.output.SuiteOutput()
}

// printOutput prints what an ended suite held
func (ps *planSuite) printOutput() {
	if ps.panel != nil {
		ps.panel.finish(ps.suite.State.Is(internal.TestSuiteStateFailureStates...))
		return
	}
	result, _ := planSuiteResult(ps.suite)
	ps.output.Finish(result)
}

func planSuites(queue []*planSuite) internal.TestSuites {
	suites := make(internal.TestSuites, len(queue))
	for i, ps := range queue {
		suites[i] = ps.suite
	}
	return suites
}

// shuffledWithinEntries shuffles the suites of each entry among themselves.  The entries keep their order.
func shuffledWithinEntries(queue []*planSuite, seed int64) []*planSuite {
	out := make([]*planSuite, 0, len(queue))
	for start := 0; start < len(queue); {
		end := start
		for end < len(queue) && queue[end].entry == queue[start].entry {
			end += 1
		}
		group := queue[start:end]
		for _, i := range rand.New(rand.NewSource(seed)).Perm(len(group)) {
			out = append(out, group[i])
		}
		start = end
	}
	return out
}
