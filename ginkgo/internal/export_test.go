package internal

import "io"

type ParallelProc = parallelProc
type GoTestFramingFilter = goTestFramingFilter

var StartParallelProc = startParallelProc

func (proc *parallelProc) Exited() chan struct{} { return proc.exited }
func (proc *parallelProc) ExitResult() string    { return proc.exitResult }
func (proc *parallelProc) Output() string        { return proc.output.String() }
func (proc *parallelProc) Passed() bool          { return proc.passed }

func NewGoTestFramingFilter(out io.Writer) *goTestFramingFilter {
	return &goTestFramingFilter{out: out}
}
