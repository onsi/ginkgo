package internal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/onsi/ginkgo/v2/types"
)

func CompileSuite(suite TestSuite, goFlagsConfig types.GoFlagsConfig, preserveSymbols bool, compilerOutput io.Writer) TestSuite {
	return compileSuite(context.Background(), suite, goFlagsConfig, nil, preserveSymbols, compilerOutput)
}

func compileSuite(ctx context.Context, suite TestSuite, goFlagsConfig types.GoFlagsConfig, buildEnv BuildEnv, preserveSymbols bool, compilerOutput io.Writer) TestSuite {
	if suite.PathToCompiledTest != "" {
		return suite
	}

	suite.CompilationError = nil
	suite.CompileInterrupted = false

	path, err := filepath.Abs(filepath.Join(suite.Path, suite.PackageName+".test"))
	if err != nil {
		suite.State = TestSuiteStateFailedToCompile
		suite.CompilationError = fmt.Errorf("Failed to compute compilation target path:\n%s", err.Error())
		return suite
	}

	if len(goFlagsConfig.O) > 0 {
		userDefinedPath, err := filepath.Abs(goFlagsConfig.O)
		if err != nil {
			suite.State = TestSuiteStateFailedToCompile
			suite.CompilationError = fmt.Errorf("Failed to compute compilation target path %s:\n%s", goFlagsConfig.O, err.Error())
			return suite
		}
		path = userDefinedPath
	}

	goFlagsConfig.O = path

	ginkgoInvocationPath, _ := os.Getwd()
	ginkgoInvocationPath, _ = filepath.Abs(ginkgoInvocationPath)
	packagePath := suite.AbsPath()
	pathToInvocationPath, err := filepath.Rel(packagePath, ginkgoInvocationPath)
	if err != nil {
		suite.State = TestSuiteStateFailedToCompile
		suite.CompilationError = fmt.Errorf("Failed to get relative path from package to the current working directory:\n%s", err.Error())
		return suite
	}
	if suite.IsGinkgo {
		suite.GoTestEntrypoint = findGoTestEntrypoint(ctx, suite.Path, goFlagsConfig, buildEnv)
		if suite.GoTestEntrypoint != "" {
			goFlagsConfig.LDFlags = LDFlagsWithEntrypointStamp(goFlagsConfig, preserveSymbols, EntrypointLinkerStamp(suite.GoTestEntrypoint), func() bool { return goFlagsSetLDFlags(ctx, suite.Path, buildEnv) })
		}
	}
	args, err := types.GenerateGoTestCompileArgs(goFlagsConfig, "./", pathToInvocationPath, preserveSymbols)
	if err != nil {
		suite.State = TestSuiteStateFailedToCompile
		suite.CompilationError = fmt.Errorf("Failed to generate go test compile flags:\n%s", err.Error())
		return suite
	}

	goBinary := os.Getenv("GINKGO_GOBINARY")
	if goBinary == "" {
		goBinary = "go"
	}
	output, err := childOutput(buildEnv.command(ctx, suite.Path, goBinary, args...), true)
	if err != nil {
		var exitErr *exec.ExitError
		suite.CompileInterrupted = ctx.Err() != nil || errors.As(err, &exitErr) && !exitErr.Exited()
		if len(output) > 0 {
			suite.State = TestSuiteStateFailedToCompile
			suite.CompilationError = fmt.Errorf("Failed to compile %s:\n\n%s", suite.PackageName, output)
		} else {
			suite.State = TestSuiteStateFailedToCompile
			suite.CompilationError = fmt.Errorf("Failed to compile %s\n%s", suite.PackageName, err.Error())
		}
		return suite
	}

	if strings.Contains(string(output), "[no test files]") {
		suite.State = TestSuiteStateSkippedDueToEmptyCompilation
		return suite
	}

	if len(output) > 0 {
		fmt.Fprintln(compilerOutput, string(output))
	}

	if !FileExists(path) {
		suite.State = TestSuiteStateFailedToCompile
		suite.CompilationError = fmt.Errorf("Failed to compile %s:\nOutput file %s could not be found", suite.PackageName, path)
		return suite
	}

	suite.State = TestSuiteStateCompiled
	suite.PathToCompiledTest = path
	return suite
}

func Cleanup(goFlagsConfig types.GoFlagsConfig, suites ...TestSuite) {
	if goFlagsConfig.BinaryMustBePreserved() {
		return
	}
	for _, suite := range suites {
		if !suite.Precompiled {
			os.Remove(suite.PathToCompiledTest)
		}
	}
}

type parallelSuiteBundle struct {
	suite    TestSuite
	compiled chan TestSuite
}

type OrderedParallelCompiler struct {
	mutex        *sync.Mutex
	stopped      bool
	numCompilers int

	idx                int
	numSuites          int
	completionChannels []chan TestSuite

	cancel       context.CancelFunc
	cancelAll    context.CancelFunc
	done         chan struct{}
	interrupted  bool
	stopOn       <-chan any
	keepBinaries bool
}

func NewOrderedParallelCompiler(numCompilers int) *OrderedParallelCompiler {
	return &OrderedParallelCompiler{
		mutex:        &sync.Mutex{},
		numCompilers: numCompilers,
	}
}

func (opc *OrderedParallelCompiler) StartCompiling(suites TestSuites, goFlagsConfig types.GoFlagsConfig, buildEnv BuildEnv, preserveSymbols bool, compilerOutput io.Writer) {
	opc.stopped = false
	opc.idx = 0
	opc.numSuites = len(suites)
	opc.completionChannels = make([]chan TestSuite, opc.numSuites)
	opc.keepBinaries = goFlagsConfig.BinaryMustBePreserved()

	if compilesInBatches(goFlagsConfig, buildEnv) {
		opc.startBatchCompiling(suites, goFlagsConfig, buildEnv, preserveSymbols, compilerOutput)
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	opc.mutex.Lock()
	opc.cancelAll = cancel
	opc.mutex.Unlock()
	finished := make(chan struct{})
	opc.watchStopOn(finished)
	toCompile := make(chan parallelSuiteBundle, opc.numCompilers)
	wg := &sync.WaitGroup{}
	for compiler := 0; compiler < opc.numCompilers; compiler++ {
		wg.Go(func() {
			for bundle := range toCompile {
				c, suite := bundle.compiled, bundle.suite
				if !opc.isStopped() {
					suite = compileSuite(ctx, suite, goFlagsConfig, buildEnv, preserveSymbols, compilerOutput)
				} else if suite.PathToCompiledTest == "" {
					opc.failIfInterrupted(&suite)
				}
				c <- suite
			}
		})
	}
	go func() {
		wg.Wait()
		close(finished)
		cancel()
	}()

	for idx, suite := range suites {
		opc.completionChannels[idx] = make(chan TestSuite, 1)
		toCompile <- parallelSuiteBundle{suite, opc.completionChannels[idx]}
		if idx == 0 { //compile first suite serially
			suite = <-opc.completionChannels[0]
			opc.completionChannels[0] <- suite
		}
	}

	close(toCompile)
}

func (opc *OrderedParallelCompiler) Next() (int, TestSuite) {
	if opc.idx >= opc.numSuites {
		return opc.numSuites, TestSuite{}
	}

	idx := opc.idx
	suite := <-opc.completionChannels[idx]
	opc.mutex.Lock()
	opc.idx = opc.idx + 1
	opc.mutex.Unlock()

	return idx, suite
}

// StopAndDrain stops compilation, waits for it to end and removes the binaries the run did not take.  It returns, by
// index, the suites the run did not take that failed to compile, such as those an interrupt kept from compiling.
func (opc *OrderedParallelCompiler) StopAndDrain() map[int]TestSuite {
	opc.stop()
	if opc.done == nil {
		return nil
	}
	<-opc.done
	failed := map[int]TestSuite{}
	for idx := opc.idx; idx < opc.numSuites; idx++ {
		suite := <-opc.completionChannels[idx]
		// a profiling run keeps every binary it compiled, those it did not run included, as Cleanup does: they are what its profiles are read with
		if suite.State.Is(TestSuiteStateCompiled) && !suite.Precompiled && !opc.keepBinaries {
			os.Remove(suite.PathToCompiledTest)
		}
		if suite.State.Is(TestSuiteStateFailedToCompile) {
			failed[idx] = suite
		}
		opc.completionChannels[idx] <- suite
	}
	return failed
}

// Stop stops compilation without waiting for it.  Next still delivers every suite, compiled or not, so it may be called
// while Next waits.
func (opc *OrderedParallelCompiler) Stop() {
	opc.stop()
}

func (opc *OrderedParallelCompiler) stop() {
	opc.mutex.Lock()
	opc.stopped = true
	cancel := opc.cancel
	opc.mutex.Unlock()
	if cancel != nil {
		cancel()
	}
}

// StopOnClose has the next StartCompiling stop compilation, killing the compiles it finds running, when c closes before compilation is
// over.  A c that is closed already stops it as it starts.  Batched compilation fails the suites it did not compile.
func (opc *OrderedParallelCompiler) StopOnClose(c <-chan any) {
	opc.stopOn = c
}

func (opc *OrderedParallelCompiler) watchStopOn(finished <-chan struct{}) {
	c := opc.stopOn
	if c == nil {
		return
	}
	select {
	case <-c:
		opc.interrupt()
		return
	default:
	}
	go func() {
		select {
		case <-c:
			opc.interrupt()
		case <-finished:
		}
	}()
}

func (opc *OrderedParallelCompiler) interrupt() {
	opc.mutex.Lock()
	opc.interrupted = true
	cancelAll := opc.cancelAll
	opc.mutex.Unlock()
	opc.stop()
	cancelAll()
}
