package internal

import (
	"fmt"
	"os"
	"sync"
	"syscall"
	"time"

	"github.com/onsi/ginkgo/v2/formatter"
	"github.com/onsi/ginkgo/v2/ginkgo/command"
	"github.com/onsi/ginkgo/v2/internal/interrupt_handler"
	"github.com/onsi/ginkgo/v2/types"
)

var exitSignal struct {
	sync.Mutex
	signal syscall.Signal
	// handler, once set, has the CLI end by the first signal it received, however the run ends
	handler *interrupt_handler.InterruptHandler
}

// EndBySignalOnceInterrupted has the CLI end by the first signal handler receives, even when the signal arrives as the run is ending
func EndBySignalOnceInterrupted(handler *interrupt_handler.InterruptHandler) {
	exitSignal.Lock()
	exitSignal.handler = handler
	exitSignal.Unlock()
}

// MarkUnrunSuitesInterrupted marks suites, which an interrupt kept from running, as skipped for it.  A suite whose compile failed of itself, or that
// had no test files, keeps that state.
func MarkUnrunSuitesInterrupted(suites TestSuites) {
	for idx := range suites {
		MarkUnrunSuiteInterrupted(&suites[idx])
	}
}

func MarkUnrunSuiteInterrupted(suite *TestSuite) {
	switch {
	case suite.State.Is(TestSuiteStateSkippedDueToEmptyCompilation, TestSuiteStateSkippedByFilter):
	case suite.State.Is(TestSuiteStateFailedToCompile) && !suite.CompileInterrupted:
	default:
		suite.State = TestSuiteStateSkippedDueToInterrupt
	}
}

// FinalizeInterruptedRun writes an interrupted run's reports, then its profiles, and prints what that has to say
func FinalizeInterruptedRun(suites TestSuites, cliConfig types.CLIConfig, suiteConfig types.SuiteConfig, reporterConfig types.ReporterConfig, goFlagsConfig types.GoFlagsConfig) {
	messages := FinalizeProfilesAndReportsForInterruptedSuites(suites, cliConfig, suiteConfig, reporterConfig, goFlagsConfig)
	if len(messages) > 0 {
		// a process the CLI killed may have left its last line unfinished
		fmt.Println()
	}
	for _, message := range messages {
		fmt.Println(message)
	}
}

// AbortInterruptedRun prints the end of an interrupted run, whose reports have been written, and ends it by the first signal the CLI received.
// listFailedSuites adds the list of the suites that failed or did not run.
func AbortInterruptedRun(suites TestSuites, handler *interrupt_handler.InterruptHandler, elapsed time.Duration, noColor bool, listFailedSuites bool) {
	ran := suites.CountWithState(TestSuiteStatePassed, TestSuiteStateFailed)
	fmt.Printf("\nGinkgo ran %d of %d %s in %s (interrupted by %s)\n", ran, len(suites), PluralizedWord("suite", "suites", len(suites)), elapsed, signalName(handler.FirstSignal()))
	if listFailedSuites {
		fmt.Fprintln(formatter.ColorableStdOut, "")
		if len(suites) > 1 && suites.CountWithState(TestSuiteStateFailureStates...) > 0 {
			fmt.Fprintln(formatter.ColorableStdOut, FailedSuitesReport(suites, formatter.NewWithNoColorBool(noColor)))
		}
	}
	fmt.Printf("Test Suite Failed\n")
	AbortBySignal(handler)
}

// AbortBySignal ends the CLI by the first signal handler received
func AbortBySignal(handler *interrupt_handler.InterruptHandler) {
	sig, ok := handler.FirstSignal().(syscall.Signal)
	if !ok {
		command.Abort(command.AbortDetails{ExitCode: 1})
	}
	exitSignal.Lock()
	exitSignal.signal = sig
	exitSignal.Unlock()
	command.Abort(command.AbortDetails{ExitCode: 128 + int(sig)})
}

// Exit ends the CLI with code.  A run that was interrupted dies by its signal, as a shell stops a calling script only when the child dies by the
// signal; the exit code is the fallback for a process that can't, such as PID 1 in a container.
func Exit(code int) {
	sig, code := exitSignalFor(code)
	if sig != 0 {
		raiseSignal(sig)
	}
	os.Exit(code)
}

// exitSignalFor is the signal the CLI ends by, if any, and its exit code
func exitSignalFor(code int) (syscall.Signal, int) {
	exitSignal.Lock()
	sig, handler := exitSignal.signal, exitSignal.handler
	exitSignal.Unlock()
	if sig == 0 && handler != nil {
		sig, _ = handler.FirstSignal().(syscall.Signal)
	}
	if sig == 0 {
		return 0, code
	}
	return sig, 128 + int(sig)
}

func signalName(sig os.Signal) string {
	switch sig {
	case syscall.SIGINT:
		return "SIGINT"
	case syscall.SIGTERM:
		return "SIGTERM"
	case nil:
		return "an interrupt"
	}
	return sig.String()
}
