package internal

import "github.com/onsi/ginkgo/v2/internal/parallel_support"

type ParallelProc = parallelProc

func StartParallelProc(suite TestSuite, execPrefix []string, number int, args []string, server parallel_support.Server, outputCaptureLimit int) *ParallelProc {
	return startParallelProc(suite, execPrefix, suiteRun{out: StandardSuiteOutput()}, number, args, server, outputCaptureLimit)
}

func (proc *parallelProc) Exited() chan struct{} { return proc.exited }
func (proc *parallelProc) ExitResult() string    { return proc.exitResult }
func (proc *parallelProc) Output() string        { return proc.output.String() }
func (proc *parallelProc) Passed() bool          { return proc.passed }
