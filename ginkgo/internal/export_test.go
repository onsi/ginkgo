package internal

import (
	"github.com/onsi/ginkgo/v2/internal/parallel_support"
	"github.com/onsi/ginkgo/v2/types"
)

type ParallelProc = parallelProc

func StartParallelProc(suite TestSuite, execPrefix []string, number int, args []string, server parallel_support.Server, outputCaptureLimit int) *ParallelProc {
	return startParallelProc(suite, execPrefix, suiteRun{out: StandardSuiteOutput()}, number, args, server, outputCaptureLimit)
}

func (proc *parallelProc) Exited() chan struct{} { return proc.exited }
func (proc *parallelProc) ExitResult() string    { return proc.exitResult }
func (proc *parallelProc) Output() string        { return proc.output.String() }
func (proc *parallelProc) Passed() bool          { return proc.passed }

var TestBinaryName = testBinaryName
var BatchableGoFlags = batchableGoFlags
var NoTestFilesPackages = noTestFilesPackages

type BatchedPackage struct {
	ImportPath string
	PkgArg     string
	LDFlags    string
}

func CollisionFreeBatches(importPaths ...string) [][]string {
	suites := []*batchSuite{}
	for _, importPath := range importPaths {
		suites = append(suites, &batchSuite{importPath: importPath, binName: testBinaryName(importPath)})
	}
	out := [][]string{}
	for _, batch := range collisionFreeBatches(suites) {
		paths := []string{}
		for _, s := range batch {
			paths = append(paths, s.importPath)
		}
		out = append(out, paths)
	}
	return out
}

func BatchCompileArgs(packages []BatchedPackage, goFlagsConfig types.GoFlagsConfig, preserveSymbols bool, pathToInvocationPath string, outDir string) ([]string, error) {
	suites := []*batchSuite{}
	for _, p := range packages {
		suites = append(suites, &batchSuite{importPath: p.ImportPath, pkgArg: p.PkgArg, ldflags: p.LDFlags})
	}
	return batchCompileArgs(suites, goFlagsConfig, preserveSymbols, pathToInvocationPath, outDir)
}

type DescribedSuite struct {
	ImportPath string
	PkgArg     string
	BinName    string
	LDFlags    string
	Entrypoint string
}

func DescribeSuites(root string, dirs []string, goFlagsConfig types.GoFlagsConfig, preserveSymbols bool, goFlagsSetLDFlags bool) ([]DescribedSuite, []string) {
	suites := []*batchSuite{}
	for _, dir := range dirs {
		suites = append(suites, &batchSuite{suite: TestSuite{Path: dir, IsGinkgo: true}})
	}
	described, undescribed := describeSuites(root, suites, goFlagsConfig, preserveSymbols, goFlagsSetLDFlags)
	out := []DescribedSuite{}
	for _, s := range described {
		out = append(out, DescribedSuite{s.importPath, s.pkgArg, s.binName, s.ldflags, s.suite.GoTestEntrypoint})
	}
	missing := []string{}
	for _, s := range undescribed {
		missing = append(missing, s.suite.Path)
	}
	return out, missing
}
