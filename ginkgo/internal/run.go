package internal

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/onsi/ginkgo/v2/formatter"
	"github.com/onsi/ginkgo/v2/ginkgo/command"
	"github.com/onsi/ginkgo/v2/internal"
	"github.com/onsi/ginkgo/v2/internal/interrupt_handler"
	"github.com/onsi/ginkgo/v2/internal/parallel_support"
	"github.com/onsi/ginkgo/v2/reporters"
	"github.com/onsi/ginkgo/v2/types"
)

var goTestTimingRegexp = regexp.MustCompile(`\(\d+(\.\d+)?s\)`)

func RunCompiledSuite(suite TestSuite, ginkgoConfig types.SuiteConfig, reporterConfig types.ReporterConfig, cliConfig types.CLIConfig, goFlagsConfig types.GoFlagsConfig, additionalArgs []string) TestSuite {
	return runCompiledSuite(suite, ginkgoConfig, reporterConfig, cliConfig, goFlagsConfig, additionalArgs, suiteRun{out: StandardSuiteOutput()})
}

// RunCompiledSuiteInPlan runs one suite of a plan, beside the plan's other suites.  env is added to the environment of its processes, and out is where it prints.
// An error that would abort a run without a plan fails just this suite, with the error as its RunError.
// launchFailed, which may be nil, is called as soon as a parallel suite fails to start all of its processes, before the ones it started have exited.
// progress, which may be nil, hears of a parallel suite's start and of each of its specs, before the suite's reporter prints them.
func RunCompiledSuiteInPlan(suite TestSuite, ginkgoConfig types.SuiteConfig, reporterConfig types.ReporterConfig, cliConfig types.CLIConfig, goFlagsConfig types.GoFlagsConfig, additionalArgs []string, env []string, out SuiteOutput, launchFailed func(), progress reporters.Reporter) (result TestSuite) {
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		details, ok := r.(command.AbortDetails)
		if !ok || details.Error == nil {
			panic(r)
		}
		result = suite
		result.State = TestSuiteStateFailed
		result.HasProgrammaticFocus = false
		result.ReportOfVanishedPrimaryProc = nil
		result.RunError = details.Error
		fmt.Fprintln(out.ColorStderr, formatter.F("{{red}}{{bold}}Ginkgo could not run %s:{{/}}", suite.Path))
		fmt.Fprintln(out.ColorStderr, formatter.Fi(1, "%s", details.Error.Error()))
	}()
	return runCompiledSuite(suite, ginkgoConfig, reporterConfig, cliConfig, goFlagsConfig, additionalArgs, suiteRun{env: env, out: out, inPlan: true, launchFailed: launchFailed, progress: progress})
}

// SuiteOutput is where running a suite prints
type SuiteOutput struct {
	Stdout, Stderr io.Writer
	// ColorStdout and ColorStderr are for output that may hold color escapes
	ColorStdout, ColorStderr io.Writer
}

// StandardSuiteOutput is the CLI's own stdout and stderr
func StandardSuiteOutput() SuiteOutput {
	return SuiteOutput{Stdout: os.Stdout, Stderr: os.Stderr, ColorStdout: formatter.ColorableStdOut, ColorStderr: formatter.ColorableStdErr}
}

// suiteRun is how one suite runs
type suiteRun struct {
	// env is added to the environment of the suite's processes, and only theirs.  Compilation runs elsewhere, so it never sees it.
	env []string
	out SuiteOutput
	// inPlan marks a suite that runs beside the other suites of a plan
	inPlan       bool
	launchFailed func()
	progress     reporters.Reporter
}

func runCompiledSuite(suite TestSuite, ginkgoConfig types.SuiteConfig, reporterConfig types.ReporterConfig, cliConfig types.CLIConfig, goFlagsConfig types.GoFlagsConfig, additionalArgs []string, run suiteRun) TestSuite {
	suite.State = TestSuiteStateFailed
	suite.HasProgrammaticFocus = false
	suite.ReportOfVanishedPrimaryProc = nil

	if suite.PathToCompiledTest == "" {
		return suite
	}

	execPrefix := cliConfig.ExecPrefix()
	suite.started = time.Now()
	suite.inPlan = run.inPlan

	if suite.IsGinkgo && cliConfig.ComputedProcs() > 1 {
		suite = runParallel(suite, execPrefix, run, ginkgoConfig, reporterConfig, cliConfig, goFlagsConfig, additionalArgs)
	} else if suite.IsGinkgo {
		suite = runSerial(suite, execPrefix, run, ginkgoConfig, reporterConfig, cliConfig, goFlagsConfig, additionalArgs)
	} else {
		suite = runGoTest(suite, execPrefix, run, ginkgoConfig, cliConfig, goFlagsConfig)
	}
	level := cliInterruptLevel()
	suite.Interrupted = level > interrupt_handler.InterruptLevelUninterrupted && suite.State.Is(TestSuiteStateFailed)
	if level < interrupt_handler.InterruptLevelBailOut {
		runAfterRunHook(cliConfig.AfterRunHook, reporterConfig.NoColor, suite, run.out.ColorStdout)
	}
	return suite
}

func buildAndStartCommand(suite TestSuite, execPrefix []string, run suiteRun, args []string, pipeToStdout bool, outputCaptureLimit int) (*exec.Cmd, *internal.BoundedBuffer) {
	cmd, buf := buildCommand(suite, execPrefix, run, args, pipeToStdout, outputCaptureLimit)
	startCommand(cmd, execPrefix, suite.IsGinkgo)

	return cmd, buf
}

func startCommand(cmd *exec.Cmd, execPrefix []string, withLifeline bool) {
	preamble := "Failed to start test suite"
	if len(execPrefix) > 0 {
		preamble += fmt.Sprintf(" through --exec program %q", execPrefix[0])
	}
	command.AbortIfError(preamble, startChild(cmd, withLifeline))
}

func buildCommand(suite TestSuite, execPrefix []string, run suiteRun, args []string, pipeToStdout bool, outputCaptureLimit int) (*exec.Cmd, *internal.BoundedBuffer) {
	buf := internal.NewBoundedBuffer(outputCaptureLimit)
	name := suite.PathToCompiledTest
	if len(execPrefix) > 0 {
		name = execPrefix[0]
		args = append(append(append([]string{}, execPrefix[1:]...), suite.PathToCompiledTest), args...)
	}
	cmd := exec.Command(name, args...)
	cmd.Dir = suite.Path
	if len(run.env) > 0 {
		// cmd.Environ keeps PWD in step with cmd.Dir
		cmd.Env = append(cmd.Environ(), run.env...)
	}
	if pipeToStdout {
		cmd.Stderr = io.MultiWriter(run.out.Stdout, buf)
		cmd.Stdout = run.out.Stdout
		if _, isFile := run.out.Stdout.(*os.File); run.inPlan && !isFile {
			// a pipe that a process the suite leaves behind could hold open
			cmd.WaitDelay = parallelProcWaitDelay
		}
	} else {
		cmd.Stderr = buf
		cmd.Stdout = buf
	}

	return cmd, buf
}

// the CLI keeps as much of a process's own output as the process keeps of a spec's
func cliOutputCaptureLimit(ginkgoConfig types.SuiteConfig) int {
	limit, err := types.ParseOutputCaptureLimit(ginkgoConfig.OutputCaptureLimit)
	command.AbortIfError("Invalid --output-capture-limit", err)
	return limit
}

func checkForNoTestsWarning(buf *internal.BoundedBuffer, stderr io.Writer) bool {
	if strings.Contains(buf.String(), "warning: no tests to run") {
		fmt.Fprintf(stderr, `Found no test suites, did you forget to run "ginkgo bootstrap"?`)
		return true
	}
	return false
}

func runGoTest(suite TestSuite, execPrefix []string, run suiteRun, ginkgoConfig types.SuiteConfig, cliConfig types.CLIConfig, goFlagsConfig types.GoFlagsConfig) TestSuite {
	// As we run the go test from the suite directory, make sure the cover profile is absolute
	// and placed into the expected output directory when one is configured.
	if goFlagsConfig.Cover && !filepath.IsAbs(goFlagsConfig.CoverProfile) {
		goFlagsConfig.CoverProfile = AbsPathForGeneratedAsset(goFlagsConfig.CoverProfile, suite, cliConfig, 0)
	}

	sharedGoCoverDir := goFlagsConfig.GoCoverDir
	goFlagsConfig.GoCoverDir = newPrivateGoCoverDir(sharedGoCoverDir)

	args, err := types.GenerateGoTestRunArgs(goFlagsConfig)
	command.AbortIfError("Failed to generate test run arguments", err)
	if run.inPlan && ginkgoConfig.Timeout > 0 {
		args = append(args, "--test.timeout="+ginkgoConfig.Timeout.String())
	}
	dryRun := ginkgoConfig.DryRun
	if dryRun {
		args = append(args, "-test.run=^$")
	}
	cmd, buf := buildAndStartCommand(suite, execPrefix, run, args, true, cliOutputCaptureLimit(ginkgoConfig))

	waitForChild(cmd)
	profileError(&suite, run.out.Stdout, "Failed to collect Go coverage data", collectGoCoverData(sharedGoCoverDir, goFlagsConfig.GoCoverDir))

	exitStatus := cmd.ProcessState.Sys().(syscall.WaitStatus).ExitStatus()
	passed := (exitStatus == 0) || (exitStatus == types.GINKGO_FOCUS_EXIT_CODE)
	if !dryRun {
		passed = !(checkForNoTestsWarning(buf, run.out.Stderr) && cliConfig.RequireSuite) && passed
	}
	if passed {
		suite.State = TestSuiteStatePassed
	} else {
		suite.State = TestSuiteStateFailed
	}

	return suite
}

func runSerial(suite TestSuite, execPrefix []string, run suiteRun, ginkgoConfig types.SuiteConfig, reporterConfig types.ReporterConfig, cliConfig types.CLIConfig, goFlagsConfig types.GoFlagsConfig, additionalArgs []string) TestSuite {
	if goFlagsConfig.Cover {
		goFlagsConfig.CoverProfile = AbsPathForGeneratedAsset(goFlagsConfig.CoverProfile, suite, cliConfig, 0)
	}
	if goFlagsConfig.BlockProfile != "" {
		goFlagsConfig.BlockProfile = AbsPathForGeneratedAsset(goFlagsConfig.BlockProfile, suite, cliConfig, 0)
	}
	if goFlagsConfig.CPUProfile != "" {
		goFlagsConfig.CPUProfile = AbsPathForGeneratedAsset(goFlagsConfig.CPUProfile, suite, cliConfig, 0)
	}
	if goFlagsConfig.MemProfile != "" {
		goFlagsConfig.MemProfile = AbsPathForGeneratedAsset(goFlagsConfig.MemProfile, suite, cliConfig, 0)
	}
	if goFlagsConfig.MutexProfile != "" {
		goFlagsConfig.MutexProfile = AbsPathForGeneratedAsset(goFlagsConfig.MutexProfile, suite, cliConfig, 0)
	}
	if reporterConfig.JSONReport != "" {
		reporterConfig.JSONReport = AbsPathForGeneratedReport(reporterConfig.JSONReport, suite, cliConfig)
	}
	if reporterConfig.GoJSONReport != "" {
		reporterConfig.GoJSONReport = AbsPathForGeneratedReport(reporterConfig.GoJSONReport, suite, cliConfig)
	}
	if reporterConfig.JUnitReport != "" {
		reporterConfig.JUnitReport = AbsPathForGeneratedReport(reporterConfig.JUnitReport, suite, cliConfig)
	}
	if reporterConfig.TeamcityReport != "" {
		reporterConfig.TeamcityReport = AbsPathForGeneratedReport(reporterConfig.TeamcityReport, suite, cliConfig)
	}

	sharedGoCoverDir := goFlagsConfig.GoCoverDir
	goFlagsConfig.GoCoverDir = newPrivateGoCoverDir(sharedGoCoverDir)

	args, err := types.GenerateGinkgoTestRunArgs(ginkgoConfig, reporterConfig, goFlagsConfig)
	command.AbortIfError("Failed to generate test run arguments", err)
	args = append([]string{"--test.timeout=0"}, args...)
	args = append(args, additionalArgs...)

	cmd, buf := buildAndStartCommand(suite, execPrefix, run, args, true, cliOutputCaptureLimit(ginkgoConfig))

	waitForChild(cmd)
	profileError(&suite, run.out.Stdout, "Failed to collect Go coverage data", collectGoCoverData(sharedGoCoverDir, goFlagsConfig.GoCoverDir))

	exitStatus := cmd.ProcessState.Sys().(syscall.WaitStatus).ExitStatus()
	suite.HasProgrammaticFocus = (exitStatus == types.GINKGO_FOCUS_EXIT_CODE)
	passed := (exitStatus == 0) || (exitStatus == types.GINKGO_FOCUS_EXIT_CODE)
	passed = !(checkForNoTestsWarning(buf, run.out.Stderr) && cliConfig.RequireSuite) && passed
	if passed {
		suite.State = TestSuiteStatePassed
	} else {
		suite.State = TestSuiteStateFailed
	}

	if suite.HasProgrammaticFocus {
		if goFlagsConfig.Cover {
			fmt.Fprintln(run.out.Stdout, "coverage: no coverfile was generated because specs are programmatically focused")
		}
		if goFlagsConfig.BlockProfile != "" {
			fmt.Fprintln(run.out.Stdout, "no block profile was generated because specs are programmatically focused")
		}
		if goFlagsConfig.CPUProfile != "" {
			fmt.Fprintln(run.out.Stdout, "no cpu profile was generated because specs are programmatically focused")
		}
		if goFlagsConfig.MemProfile != "" {
			fmt.Fprintln(run.out.Stdout, "no mem profile was generated because specs are programmatically focused")
		}
		if goFlagsConfig.MutexProfile != "" {
			fmt.Fprintln(run.out.Stdout, "no mutex profile was generated because specs are programmatically focused")
		}
	}

	return suite
}

type parallelSuiteReporter struct {
	reporters.Reporter
	suiteSucceeded bool
	finalReport    types.Report
	progress       reporters.Reporter
}

func (reporter *parallelSuiteReporter) SuiteWillBegin(report types.Report) {
	if reporter.progress != nil {
		reporter.progress.SuiteWillBegin(report)
	}
	reporter.Reporter.SuiteWillBegin(report)
}

func (reporter *parallelSuiteReporter) DidRun(report types.SpecReport) {
	if reporter.progress != nil {
		reporter.progress.DidRun(report)
	}
	reporter.Reporter.DidRun(report)
}

func (reporter *parallelSuiteReporter) SuiteDidEnd(report types.Report) {
	reporter.suiteSucceeded = report.SuiteSucceeded
	reporter.finalReport = report
	reporter.Reporter.SuiteDidEnd(report)
}

func runParallel(suite TestSuite, execPrefix []string, run suiteRun, ginkgoConfig types.SuiteConfig, reporterConfig types.ReporterConfig, cliConfig types.CLIConfig, goFlagsConfig types.GoFlagsConfig, additionalArgs []string) TestSuite {
	numProcs := cliConfig.ComputedProcs()
	procs := make([]*parallelProc, numProcs)
	privateGoCoverDirs := make([]string, numProcs)
	coverProfiles := []string{}

	blockProfiles := []string{}
	cpuProfiles := []string{}
	memProfiles := []string{}
	mutexProfiles := []string{}

	entrypoint := suite.GoTestEntrypoint
	if suite.Precompiled {
		entrypoint = FindGoTestEntrypointInBinary(suite.PathToCompiledTest)
	}
	goTestFilterArgs := GoTestFilterArgs(entrypoint, additionalArgs)

	reporter := &parallelSuiteReporter{Reporter: reporters.NewDefaultReporter(reporterConfig, run.out.ColorStdout), progress: run.progress}
	server, err := parallel_support.NewServer(numProcs, reporter)
	command.AbortIfError("Failed to start parallel spec server", err)
	server.SetOutputDestination(run.out.Stdout)
	server.Start()
	defer server.Close()

	started := 0
	launchFiles := []string{}
	defer func() {
		// A plan's suite that fails to start all its processes fails alone.  The processes it did start are told the others will never come, and are
		// waited for: until they exit they still use the suite's procs.
		// Returning before recover() is called leaves any other panic, and every panic without a plan, to unwind as if this func were not here.
		if !run.inPlan || started == numProcs {
			return
		}
		r := recover()
		if r == nil {
			return
		}
		if run.launchFailed != nil {
			run.launchFailed()
		}
		for proc := started + 1; proc <= numProcs; proc++ {
			server.ProcExited(proc, "never started", nil)
		}
		for _, proc := range procs[:started] {
			<-proc.exited
		}
		for _, dir := range privateGoCoverDirs {
			if dir != "" {
				os.RemoveAll(dir)
			}
		}
		for _, file := range launchFiles {
			os.Remove(file)
		}
		panic(r)
	}()

	if reporterConfig.JSONReport != "" {
		reporterConfig.JSONReport = AbsPathForGeneratedReport(reporterConfig.JSONReport, suite, cliConfig)
	}
	if reporterConfig.GoJSONReport != "" {
		reporterConfig.GoJSONReport = AbsPathForGeneratedReport(reporterConfig.GoJSONReport, suite, cliConfig)
	}
	if reporterConfig.JUnitReport != "" {
		reporterConfig.JUnitReport = AbsPathForGeneratedReport(reporterConfig.JUnitReport, suite, cliConfig)
	}
	if reporterConfig.TeamcityReport != "" {
		reporterConfig.TeamcityReport = AbsPathForGeneratedReport(reporterConfig.TeamcityReport, suite, cliConfig)
	}

	outputCaptureLimit := cliOutputCaptureLimit(ginkgoConfig)
	for proc := 1; proc <= numProcs; proc++ {
		procGinkgoConfig := ginkgoConfig
		procGinkgoConfig.ParallelProcess, procGinkgoConfig.ParallelTotal, procGinkgoConfig.ParallelHost = proc, numProcs, server.Address()

		procGoFlagsConfig := goFlagsConfig
		procGoFlagsConfig.GoCoverDir = newPrivateGoCoverDir(goFlagsConfig.GoCoverDir)
		privateGoCoverDirs[proc-1] = procGoFlagsConfig.GoCoverDir
		if goFlagsConfig.Cover {
			procGoFlagsConfig.CoverProfile = AbsPathForGeneratedAsset(goFlagsConfig.CoverProfile, suite, cliConfig, proc)
			coverProfiles = append(coverProfiles, procGoFlagsConfig.CoverProfile)
		}
		if goFlagsConfig.BlockProfile != "" {
			procGoFlagsConfig.BlockProfile = AbsPathForGeneratedAsset(goFlagsConfig.BlockProfile, suite, cliConfig, proc)
			blockProfiles = append(blockProfiles, procGoFlagsConfig.BlockProfile)
		}
		if goFlagsConfig.CPUProfile != "" {
			procGoFlagsConfig.CPUProfile = AbsPathForGeneratedAsset(goFlagsConfig.CPUProfile, suite, cliConfig, proc)
			cpuProfiles = append(cpuProfiles, procGoFlagsConfig.CPUProfile)
		}
		if goFlagsConfig.MemProfile != "" {
			procGoFlagsConfig.MemProfile = AbsPathForGeneratedAsset(goFlagsConfig.MemProfile, suite, cliConfig, proc)
			memProfiles = append(memProfiles, procGoFlagsConfig.MemProfile)
		}
		if goFlagsConfig.MutexProfile != "" {
			procGoFlagsConfig.MutexProfile = AbsPathForGeneratedAsset(goFlagsConfig.MutexProfile, suite, cliConfig, proc)
			mutexProfiles = append(mutexProfiles, procGoFlagsConfig.MutexProfile)
		}

		if run.inPlan {
			launchFiles = append(launchFiles, absentProfiles(procGoFlagsConfig)...)
		}

		args, err := types.GenerateGinkgoTestRunArgs(procGinkgoConfig, reporterConfig, procGoFlagsConfig)
		command.AbortIfError("Failed to generate test run arguments", err)
		args = append([]string{"--test.timeout=0"}, args...)
		if proc > 1 {
			args = append(args, goTestFilterArgs...)
		}
		args = append(args, additionalArgs...)

		procs[proc-1] = startParallelProc(suite, execPrefix, run, proc, args, server, outputCaptureLimit)
		started = proc
	}

	passed := true
	for _, proc := range procs {
		<-proc.exited
		passed = passed && proc.passed
		suite.HasProgrammaticFocus = suite.HasProgrammaticFocus || proc.hasProgrammaticFocus
	}
	var goCoverDataErr error
	for _, privateGoCoverDir := range privateGoCoverDirs {
		if err := collectGoCoverData(goFlagsConfig.GoCoverDir, privateGoCoverDir); err != nil && goCoverDataErr == nil {
			goCoverDataErr = err
		}
	}
	if passed {
		suite.State = TestSuiteStatePassed
	} else {
		suite.State = TestSuiteStateFailed
	}

	reportProcessFailures, reportUncapturedRaces := false, false
	procNeverReachedRunSpecs := false
	select {
	case <-server.GetSuiteDone():
		// SuiteDidEnd records the result before the server closes this channel.
		reportProcessFailures = reporter.suiteSucceeded && !passed
		reportUncapturedRaces = !reportProcessFailures
		fmt.Fprintln(run.out.Stdout, "")
	default:
		// every process has exited, so any process that was going to report back already has
		if missing := server.FinishWithMissingProcs(); missing != nil {
			suite.State = TestSuiteStateFailed
			for _, m := range missing {
				if m.Proc == 1 {
					suite.ReportOfVanishedPrimaryProc = &reporter.finalReport
				}
				procNeverReachedRunSpecs = procNeverReachedRunSpecs || (m.Proc > 1 && !m.Began)
			}
			reportMissingProcs(run.out.ColorStderr, formatter.NewWithNoColorBool(reporterConfig.NoColor), procs, missing)
		} else {
			// a suite may legitimately skip (e.g. t.Skip) before calling RunSpecs, in which case no process ever reaches the server
			reportProcOutput(run.out.Stderr, procs)
		}
	}

	if diagnostic := server.TreeMismatch(); diagnostic != "" {
		reportTreeMismatch(run.out.ColorStderr, formatter.NewWithNoColorBool(reporterConfig.NoColor), diagnostic)
	}

	// a parallel run does not show what its processes print, so surface the --focus-failures messages process 1 printed, as a serial run would
	for line := range strings.SplitSeq(procs[0].output.String(), "\n") {
		if strings.HasPrefix(line, "--focus-failures:") {
			fmt.Fprintln(run.out.Stdout, line)
		}
	}

	filterRanNothing := false
	failureCounts := map[string]int{}
	collapsedProcs := 0
	for proc := 1; proc <= cliConfig.ComputedProcs(); proc++ {
		output := procs[proc-1].output.String()
		if proc > 1 && strings.Contains(output, "testing: warning: no tests to run") {
			filterRanNothing = true
		}
		if proc == 1 && checkForNoTestsWarning(procs[0].output, run.out.Stderr) && cliConfig.RequireSuite {
			suite.State = TestSuiteStateFailed
		}
		if reportProcessFailures && !procs[proc-1].passed {
			// go test timings differ between otherwise-identical failures
			key := goTestTimingRegexp.ReplaceAllString(output, "(0.00s)")
			failureCounts[key] += 1
			if failureCounts[key] > 1 {
				collapsedProcs += 1
				continue
			}
			fmt.Fprintf(run.out.Stderr, "Parallel process %d returned %s after Ginkgo reported a successful suite.\n%s", proc, procs[proc-1].exitResult, output)
			continue
		}
		if reportUncapturedRaces && !procs[proc-1].passed && strings.Contains(output, "WARNING: DATA RACE") {
			// a process's output reaches the user only here when the warning was printed outside of a spec, or with output interception off
			fmt.Fprintf(run.out.Stderr, "Parallel process %d printed a data race warning.\n%s", proc, output)
			continue
		}
		if strings.Contains(output, "deprecated Ginkgo functionality") {
			fmt.Fprintln(run.out.Stderr, output)
		}
	}
	if collapsedProcs == 1 {
		fmt.Fprintln(run.out.Stderr, "1 other parallel process exited unsuccessfully with the same output as a process shown above.")
	} else if collapsedProcs > 1 {
		fmt.Fprintf(run.out.Stderr, "%d other parallel processes exited unsuccessfully with the same output as a process shown above.\n", collapsedProcs)
	}
	if collapsedProcs > 0 && !cliKilledChildren() {
		fmt.Fprintln(run.out.Stderr, "Plain Go tests, examples, and benchmarks run outside of Ginkgo, on every parallel process.  Run with --procs=1 to see their output once.")
	}

	if len(goTestFilterArgs) > 0 && (procNeverReachedRunSpecs || filterRanNothing) {
		suite.State = TestSuiteStateFailed
		fmt.Fprint(run.out.ColorStderr, formatter.F("\n{{bold}}{{red}}Ginkgo told parallel processes 2..N to run only %s, and the suite did not complete.{{/}}\n", entrypoint))
		fmt.Fprint(run.out.ColorStderr, formatter.Fiw(0, formatter.COLS, "The CLI passed {{light-gray}}--test.run=^%s${{/}} to those processes because it believes %s is the Test function that calls RunSpecs.  If it is not, processes 2..N ran no specs.  Set {{light-gray}}%s=1{{/}} to run without this filtering.\n\n", entrypoint, entrypoint, GoTestEntrypointEscapeHatchEnvVar))
	}

	// after an interrupt the profiles are merged once the reports are written, which then come first
	mergeProfiles := func(suite *TestSuite, out io.Writer) {
		profileError(suite, out, "Failed to collect Go coverage data", goCoverDataErr)

		dropStale := func(procProfiles []string) {
			if suite.inPlan || cliInterruptLevel() > interrupt_handler.InterruptLevelUninterrupted {
				for _, procProfile := range procProfiles {
					suite.removeIfStale(procProfile)
				}
			}
		}
		if len(coverProfiles) > 0 {
			if suite.HasProgrammaticFocus {
				fmt.Fprintln(out, "coverage: no coverfile was generated because specs are programmatically focused")
			} else {
				dropStale(coverProfiles)
				coverProfile := AbsPathForGeneratedAsset(goFlagsConfig.CoverProfile, *suite, cliConfig, 0)
				if err := MergeAndCleanupCoverProfiles(coverProfiles, coverProfile); !profileError(suite, out, "Failed to combine cover profiles", err) {
					if coverage, err := GetCoverageFromCoverProfile(coverProfile); !profileError(suite, out, "Failed to compute coverage", err) {
						if coverage == 0 {
							fmt.Fprintln(out, "coverage: [no statements]")
						} else {
							fmt.Fprintf(out, "coverage: %.1f%% of statements\n", coverage)
						}
					}
				}
			}
		}
		if len(blockProfiles) > 0 {
			if suite.HasProgrammaticFocus {
				fmt.Fprintln(out, "no block profile was generated because specs are programmatically focused")
			} else {
				dropStale(blockProfiles)
				blockProfile := AbsPathForGeneratedAsset(goFlagsConfig.BlockProfile, *suite, cliConfig, 0)
				profileError(suite, out, "Failed to combine blockprofiles", MergeProfiles(blockProfiles, blockProfile))
			}
		}
		if len(cpuProfiles) > 0 {
			if suite.HasProgrammaticFocus {
				fmt.Fprintln(out, "no cpu profile was generated because specs are programmatically focused")
			} else {
				dropStale(cpuProfiles)
				cpuProfile := AbsPathForGeneratedAsset(goFlagsConfig.CPUProfile, *suite, cliConfig, 0)
				profileError(suite, out, "Failed to combine cpuprofiles", MergeProfiles(cpuProfiles, cpuProfile))
			}
		}
		if len(memProfiles) > 0 {
			if suite.HasProgrammaticFocus {
				fmt.Fprintln(out, "no mem profile was generated because specs are programmatically focused")
			} else {
				dropStale(memProfiles)
				memProfile := AbsPathForGeneratedAsset(goFlagsConfig.MemProfile, *suite, cliConfig, 0)
				profileError(suite, out, "Failed to combine memprofiles", MergeProfiles(memProfiles, memProfile))
			}
		}
		if len(mutexProfiles) > 0 {
			if suite.HasProgrammaticFocus {
				fmt.Fprintln(out, "no mutex profile was generated because specs are programmatically focused")
			} else {
				dropStale(mutexProfiles)
				mutexProfile := AbsPathForGeneratedAsset(goFlagsConfig.MutexProfile, *suite, cliConfig, 0)
				profileError(suite, out, "Failed to combine mutexprofiles", MergeProfiles(mutexProfiles, mutexProfile))
			}
		}
	}
	if cliInterruptLevel() > interrupt_handler.InterruptLevelUninterrupted {
		suite.deferredProfiles = &deferredProfiles{merge: mergeProfiles}
	} else {
		mergeProfiles(&suite, run.out.Stdout)
	}

	return suite
}

// profileError aborts the run on err, as any profile error does, until the CLI is interrupted.  After an interrupt a profile that a process left
// missing or unmergeable is a warning, and the suite contributes no profiles.  It reports whether there was an error.
func profileError(suite *TestSuite, out io.Writer, preamble string, err error) bool {
	if err == nil {
		return false
	}
	if cliInterruptLevel() == interrupt_handler.InterruptLevelUninterrupted {
		command.AbortIfError(preamble, err)
	}
	fmt.Fprintf(out, "\n%s after the interrupt, so %s contributes no profiles:\n%s\n", preamble, suite.Path, err.Error())
	suite.ContributesNoProfiles = true
	return true
}

// absentProfiles are the profiles a process is told to write that do not exist yet
func absentProfiles(goFlagsConfig types.GoFlagsConfig) []string {
	paths := []string{goFlagsConfig.BlockProfile, goFlagsConfig.CPUProfile, goFlagsConfig.MemProfile, goFlagsConfig.MutexProfile}
	if goFlagsConfig.Cover {
		paths = append(paths, goFlagsConfig.CoverProfile)
	}
	absent := []string{}
	for _, path := range paths {
		if _, err := os.Lstat(path); path != "" && errors.Is(err, fs.ErrNotExist) {
			absent = append(absent, path)
		}
	}
	return absent
}

// Each process writes its Go binary coverage data to a directory of its own inside sharedDir: the Go runtime's
// covmeta temp-file name can collide across processes, and a process builds its coverprofile from every pod in
// its directory.
func newPrivateGoCoverDir(sharedDir string) string {
	if sharedDir == "" {
		return ""
	}
	privateDir, err := os.MkdirTemp(sharedDir, ".ginkgo-")
	command.AbortIfError("Failed to create a Go coverage data directory", err)
	return privateDir
}

// collectGoCoverData moves everything a process wrote into its private directory up into sharedDir, and removes
// the private directory only once every file has moved.  covmeta files are named for their content and counters
// files are unique per process, so the moves never replace different data.
func collectGoCoverData(sharedDir string, privateDir string) error {
	if privateDir == "" {
		return nil
	}
	entries, err := os.ReadDir(privateDir)
	if err != nil {
		return err
	}
	var firstErr error
	for _, entry := range entries {
		if err := os.Rename(filepath.Join(privateDir, entry.Name()), filepath.Join(sharedDir, entry.Name())); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if firstErr == nil {
		os.RemoveAll(privateDir)
	}
	return firstErr
}

func runAfterRunHook(command string, noColor bool, suite TestSuite, out io.Writer) {
	if command == "" {
		return
	}
	f := formatter.NewWithNoColorBool(noColor)

	// Allow for string replacement to pass input to the command
	passed := "[FAIL]"
	if suite.State.Is(TestSuiteStatePassed) {
		passed = "[PASS]"
	}
	command = strings.ReplaceAll(command, "(ginkgo-suite-passed)", passed)
	command = strings.ReplaceAll(command, "(ginkgo-suite-name)", suite.PackageName)

	// Must break command into parts
	splitArgs := regexp.MustCompile(`'.+'|".+"|\S+`)
	parts := splitArgs.FindAllString(command, -1)

	cmd := exec.Command(parts[0], parts[1:]...)
	output := &bytes.Buffer{}
	cmd.Stdout, cmd.Stderr = output, output
	err := startChild(cmd, false)
	if err == nil {
		err = waitForChild(cmd)
	}
	if err != nil {
		fmt.Fprintln(out, f.Fi(0, "{{red}}{{bold}}After-run-hook failed:{{/}}"))
		fmt.Fprintln(out, f.Fi(1, "{{red}}%s{{/}}", output))
	} else {
		fmt.Fprintln(out, f.Fi(0, "{{green}}{{bold}}After-run-hook succeeded:{{/}}"))
		fmt.Fprintln(out, f.Fi(1, "{{green}}%s{{/}}", output))
	}
}
