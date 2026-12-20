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
}

// MarkUnrunSuitesInterrupted marks suites, which an interrupt kept from running, as skipped for it.  A suite that failed to compile, the interrupt
// having killed its compile or not, keeps its compile failure.
func MarkUnrunSuitesInterrupted(suites TestSuites) {
	for idx := range suites {
		if !suites[idx].State.Is(TestSuiteStateFailedToCompile, TestSuiteStateSkippedDueToEmptyCompilation, TestSuiteStateSkippedByFilter) {
			suites[idx].State = TestSuiteStateSkippedDueToInterrupt
		}
	}
}

// FinalizeInterruptedRun writes an interrupted run's reports, then its profiles, and prints what that has to say
func FinalizeInterruptedRun(suites TestSuites, cliConfig types.CLIConfig, suiteConfig types.SuiteConfig, reporterConfig types.ReporterConfig, goFlagsConfig types.GoFlagsConfig) {
	for _, message := range FinalizeProfilesAndReportsForInterruptedSuites(suites, cliConfig, suiteConfig, reporterConfig, goFlagsConfig) {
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

// Exit ends the CLI with code.  A run that AbortBySignal ended dies by its signal, as a shell stops a calling script only when the child dies by the
// signal; the exit code is the fallback for a process that can't, such as PID 1 in a container.
func Exit(code int) {
	exitSignal.Lock()
	sig := exitSignal.signal
	exitSignal.Unlock()
	if sig != 0 && code == 128+int(sig) {
		raiseSignal(sig)
	}
	os.Exit(code)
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
