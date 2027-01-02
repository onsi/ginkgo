package internal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/onsi/ginkgo/v2/types"
)

const noSuchPackage = "ginkgo.invalid/no-such-package"

func maxCommandLine() int {
	if runtime.GOOS == "windows" {
		return 24 * 1024
	}
	return 512 * 1024
}

func findModuleRoot(dir string) (string, bool) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	for d := dir; ; d = filepath.Dir(d) {
		if fi, err := os.Stat(filepath.Join(d, "go.mod")); err == nil && !fi.IsDir() {
			return d, true
		}
		if filepath.Dir(d) == d {
			return "", false
		}
	}
}

func realPath(p string) string {
	abs, _ := filepath.Abs(p)
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		return r
	}
	return abs
}

// testBinaryName is the file name go test -c -o DIR/ gives a package's test binary, without the executable suffix.
func testBinaryName(importPath string) string {
	elem := path.Base(importPath)
	if elem != importPath && isVersionElement(elem) {
		elem = path.Base(path.Dir(importPath))
	}
	return elem + ".test"
}

func isVersionElement(s string) bool {
	if len(s) < 2 || s[0] != 'v' || s[1] == '0' || s[1] == '1' && len(s) == 2 {
		return false
	}
	for i := 1; i < len(s); i++ {
		if s[i] < '0' || '9' < s[i] {
			return false
		}
	}
	return true
}

type batchSuite struct {
	idx        int
	suite      TestSuite
	importPath string
	pkgArg     string
	binName    string
	ldflags    string
}

func (s *batchSuite) ldflagsArg() string {
	if s.ldflags == "" {
		return ""
	}
	return "-ldflags=" + s.importPath + "=" + s.ldflags
}

// collisionFreeBatches places each suite in the first batch that holds no other suite with its test binary's name.
// Test-binary names collide case-insensitively on macOS and Windows.
func collisionFreeBatches(suites []*batchSuite) [][]*batchSuite {
	batches := [][]*batchSuite{}
	names := []map[string]bool{}
	for _, s := range suites {
		name := strings.ToLower(s.binName)
		placed := false
		for i := range batches {
			if !names[i][name] {
				batches[i] = append(batches[i], s)
				names[i][name] = true
				placed = true
				break
			}
		}
		if !placed {
			batches = append(batches, []*batchSuite{s})
			names = append(names, map[string]bool{name: true})
		}
	}
	return batches
}

// splitForCommandLine splits a batch so that no go command line is longer than limit, given the length of the arguments
// every command shares.
func splitForCommandLine(batch []*batchSuite, shared int, limit int) [][]*batchSuite {
	out := [][]*batchSuite{}
	current, length := []*batchSuite{}, shared
	for _, s := range batch {
		cost := len(s.pkgArg) + 1
		if arg := s.ldflagsArg(); arg != "" {
			cost += len(arg) + 1
		}
		if len(current) > 0 && length+cost > limit {
			out = append(out, current)
			current, length = []*batchSuite{}, shared
		}
		current = append(current, s)
		length += cost
	}
	if len(current) > 0 {
		out = append(out, current)
	}
	return out
}

func argsLength(args []string) int {
	n := 0
	for _, arg := range args {
		n += len(arg) + 1
	}
	return n
}

type goListPackage struct {
	ImportPath   string
	Dir          string
	TestGoFiles  []string
	XTestGoFiles []string
	Module       *struct{ Dir string }
	Error        *struct{ Err string }
}

func relPackageArg(root, dir string) (string, bool) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return "./" + filepath.ToSlash(rel), true
}

func usableAsPattern(importPath string) bool {
	return importPath != "" && !strings.ContainsAny(importPath, "= \t\n'\"`") && !strings.Contains(importPath, "...")
}

// describeSuites runs go list over a module's suites to learn each one's import path and entrypoint.  It returns the
// suites it could not describe.
func describeSuites(ctx context.Context, root string, suites []*batchSuite, goFlagsConfig types.GoFlagsConfig, buildEnv BuildEnv, preserveSymbols bool, goFlagsSetLDFlags bool) (described []*batchSuite, undescribed []*batchSuite) {
	selectionFlags, err := fileSelectionFlags(goFlagsConfig)
	if err != nil {
		return nil, suites
	}
	listArgs := append([]string{"list"}, selectionFlags...)
	listArgs = append(listArgs, "-find", "-e", "-json=ImportPath,Dir,TestGoFiles,XTestGoFiles,Module,Error")
	listed := []*batchSuite{}
	for _, s := range suites {
		if arg, ok := relPackageArg(root, s.suite.Path); ok {
			s.pkgArg = arg
			listed = append(listed, s)
		} else {
			undescribed = append(undescribed, s)
		}
	}

	byDir := map[string]goListPackage{}
	for _, chunk := range splitForCommandLine(listed, argsLength(listArgs)+len("go "), maxCommandLine()) {
		args := append([]string{}, listArgs...)
		for _, s := range chunk {
			args = append(args, s.pkgArg)
		}
		output, err := childOutput(buildEnv.command(ctx, root, "go", args...), false)
		if err != nil {
			return nil, suites
		}
		dec := json.NewDecoder(bytes.NewReader(output))
		for {
			var p goListPackage
			if err := dec.Decode(&p); err != nil {
				if !errors.Is(err, io.EOF) {
					return nil, suites
				}
				break
			}
			byDir[realPath(p.Dir)] = p
		}
	}

	realRoot := realPath(root)
	for _, s := range listed {
		p, ok := byDir[realPath(s.suite.Path)]
		if !ok || p.Error != nil || p.Module == nil || realPath(p.Module.Dir) != realRoot || !usableAsPattern(p.ImportPath) {
			undescribed = append(undescribed, s)
			continue
		}
		s.importPath = p.ImportPath
		s.binName = testBinaryName(p.ImportPath)
		if s.suite.IsGinkgo {
			s.suite.GoTestEntrypoint = entrypointFromTestFiles(p.Dir, append(append([]string{}, p.TestGoFiles...), p.XTestGoFiles...))
			if s.suite.GoTestEntrypoint != "" {
				stamp := EntrypointLinkerStamp(s.suite.GoTestEntrypoint)
				if ldflags := LDFlagsWithEntrypointStamp(goFlagsConfig, preserveSymbols, stamp, func() bool { return goFlagsSetLDFlags }); strings.Contains(ldflags, stamp) {
					s.ldflags = ldflags
				}
			}
		}
		described = append(described, s)
	}
	return described, undescribed
}

func batchSharedArgs(goFlagsConfig types.GoFlagsConfig, preserveSymbols bool, pathToInvocationPath string, outDir string) ([]string, string, error) {
	goFlagsConfig.O = outDir + string(filepath.Separator)
	generated, err := types.GenerateGoTestCompileArgs(goFlagsConfig, "./", pathToInvocationPath, preserveSymbols)
	if err != nil {
		return nil, "", err
	}
	// GenerateGoTestCompileArgs returns test -c <package> <flags...>; the batch names its packages after the flags
	shared := append([]string{}, generated[:2]...)
	shared = append(shared, generated[3:]...)
	ldflags := goFlagsConfig.LDFlags
	if ldflags == "" && !goFlagsConfig.NeedsSymbols() && !preserveSymbols {
		ldflags = "-w -s"
	}
	// go records only the last -ldflags in every binary's build info, so one naming a single suite would put that suite's stamp in every binary
	return shared, "-ldflags=" + noSuchPackage + "=" + ldflags, nil
}

func batchCompileArgs(batch []*batchSuite, shared []string, trailingLDFlags string) []string {
	args := append([]string{}, shared...)
	stamped := false
	for _, s := range batch {
		if arg := s.ldflagsArg(); arg != "" {
			args = append(args, arg)
			stamped = true
		}
	}
	if stamped {
		args = append(args, trailingLDFlags)
	}
	for _, s := range batch {
		args = append(args, s.pkgArg)
	}
	return args
}

func noTestFilesPackages(output string) (map[string]bool, string) {
	packages := map[string]bool{}
	rest := []string{}
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(line, "?") && strings.HasSuffix(strings.TrimRight(line, "\r"), "[no test files]") {
			if fields := strings.Fields(line); len(fields) >= 2 {
				packages[fields[1]] = true
				continue
			}
		}
		rest = append(rest, line)
	}
	return packages, strings.Join(rest, "\n")
}

// compileBatch runs one go test -c over the batch.  Suites it neither builds nor finds without test files are returned in
// retry, to be compiled alone: that reproduces the go command's report for them exactly.
func compileBatch(ctx context.Context, root string, batch []*batchSuite, buildEnv BuildEnv, args []string, outDir string, compilerOutput io.Writer) (done []*batchSuite, retry []*batchSuite) {
	output, runErr := childOutput(buildEnv.command(ctx, root, "go", args...), true)
	if ctx.Err() != nil {
		return nil, batch
	}

	noTestFiles, rest := noTestFilesPackages(string(output))
	for _, s := range batch {
		if noTestFiles[s.importPath] {
			s.suite.State = TestSuiteStateSkippedDueToEmptyCompilation
			done = append(done, s)
			continue
		}
		built := filepath.Join(outDir, s.binName)
		if !FileExists(built) {
			built += ".exe"
		}
		target, err := filepath.Abs(filepath.Join(s.suite.Path, s.suite.PackageName+".test"))
		if err != nil || !FileExists(built) || installBinary(built, target) != nil {
			retry = append(retry, s)
			continue
		}
		s.suite.State = TestSuiteStateCompiled
		s.suite.PathToCompiledTest = target
		done = append(done, s)
	}
	if runErr == nil && strings.TrimSpace(rest) != "" {
		fmt.Fprintln(compilerOutput, rest)
	}
	return done, retry
}

var errLeaveToGo = errors.New("the go command decides whether to replace this file")

var objectMagic = [][]byte{
	[]byte("!<arch>\n"), []byte("<bigaf>\n"), []byte("\x7FELF"),
	{0xFE, 0xED, 0xFA, 0xCE}, {0xFE, 0xED, 0xFA, 0xCF}, {0xCE, 0xFA, 0xED, 0xFE}, {0xCF, 0xFA, 0xED, 0xFE},
	{0x4d, 0x5a, 0x90, 0x00, 0x03, 0x00}, {0x4d, 0x5a, 0x78, 0x00, 0x01, 0x00},
	{0x00, 0x00, 0x01, 0xEB}, {0x00, 0x00, 0x8a, 0x97}, {0x00, 0x00, 0x06, 0x47},
	{0x00, 0x61, 0x73, 0x6D}, {0x01, 0xDF}, {0x01, 0xF7},
}

// replaceable reports whether go test -c -o would replace the file at target.  It only replaces a missing or empty file
// or an object file; anything else is left to go, which reports it.
func replaceable(target string) bool {
	fi, err := os.Lstat(target)
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	if fi.Size() == 0 {
		return true
	}
	f, err := os.Open(target)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 64)
	n, _ := io.ReadFull(f, head)
	for _, magic := range objectMagic {
		if bytes.HasPrefix(head[:n], magic) {
			return true
		}
	}
	return false
}

func installBinary(built, target string) error {
	if !replaceable(target) {
		return errLeaveToGo
	}
	return moveBinary(built, target)
}

// moveBinary copies a binary that can't be renamed to target, as when target is on another filesystem
func moveBinary(built, target string) error {
	if err := os.Rename(built, target); err == nil {
		return nil
	}
	fi, err := os.Stat(built)
	if err != nil {
		return err
	}
	in, err := os.Open(built)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.CreateTemp(filepath.Dir(target), "."+filepath.Base(target)+"-*")
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Chmod(out.Name(), fi.Mode().Perm())
	}
	if err == nil {
		err = os.Rename(out.Name(), target)
	}
	if err != nil {
		os.Remove(out.Name())
		return err
	}
	os.Remove(built)
	return nil
}

type goEnv struct {
	GOFLAGS      string
	CGO_CFLAGS   string
	CGO_CPPFLAGS string
	CGO_CXXFLAGS string
	CGO_LDFLAGS  string
}

func readGoEnv(ctx context.Context, buildEnv BuildEnv) (goEnv, bool) {
	env := goEnv{}
	output, err := childOutput(buildEnv.command(ctx, "", "go", "env", "-json", "GOFLAGS", "CGO_CFLAGS", "CGO_CPPFLAGS", "CGO_CXXFLAGS", "CGO_LDFLAGS"), false)
	if err != nil || json.Unmarshal(output, &env) != nil {
		return env, false
	}
	return env, true
}

func (e goEnv) get(name string) string {
	switch name {
	case "GOFLAGS":
		return e.GOFLAGS
	case "CGO_CFLAGS":
		return e.CGO_CFLAGS
	case "CGO_CPPFLAGS":
		return e.CGO_CPPFLAGS
	case "CGO_CXXFLAGS":
		return e.CGO_CXXFLAGS
	case "CGO_LDFLAGS":
		return e.CGO_LDFLAGS
	}
	return ""
}

func (opc *OrderedParallelCompiler) isStopped() bool {
	opc.mutex.Lock()
	defer opc.mutex.Unlock()
	return opc.stopped
}

// mayCompile reports whether a suite may still be compiled alone.  Once a failure stops compilation, the suite the run
// takes next still is, so that its compile error is reported as when each suite compiles alone.
func (opc *OrderedParallelCompiler) mayCompile(s *batchSuite) bool {
	opc.mutex.Lock()
	defer opc.mutex.Unlock()
	return !opc.stopped || !opc.interrupted && s.idx == opc.idx
}

// uncompiled delivers a suite that was not compiled because compilation stopped
func (opc *OrderedParallelCompiler) uncompiled(s *batchSuite) {
	opc.failIfInterrupted(&s.suite)
	opc.completionChannels[s.idx] <- s.suite
}

// failIfInterrupted fails a suite that was not compiled because an interrupt stopped compilation, as the suite fails when the interrupt
// kills its go test -c
func (opc *OrderedParallelCompiler) failIfInterrupted(suite *TestSuite) {
	opc.mutex.Lock()
	interrupted := opc.interrupted
	opc.mutex.Unlock()
	if interrupted {
		suite.State = TestSuiteStateFailedToCompile
		suite.CompilationError = fmt.Errorf("Failed to compile %s\ninterrupted", suite.PackageName)
		suite.CompileInterrupted = true
	}
}

type compileJob struct {
	root   string
	suites []*batchSuite
}

// startBatchCompiling compiles the first suite alone, so the run starts early, and the others in one go test -c per
// collision-free batch of each module, with at most numCompilers go test -c running at once.
func (opc *OrderedParallelCompiler) startBatchCompiling(suites TestSuites, goFlagsConfig types.GoFlagsConfig, buildEnv BuildEnv, preserveSymbols bool, compilerOutput io.Writer) {
	// stopping kills batches; an interrupt also kills the suites compiled alone, which run to the end otherwise, as they do
	// when every suite is compiled alone
	ctx, cancel := context.WithCancel(context.Background())
	batchCtx, cancelBatches := context.WithCancel(ctx)
	opc.mutex.Lock()
	opc.cancel = cancelBatches
	opc.cancelAll = cancel
	opc.mutex.Unlock()
	opc.done = make(chan struct{})
	opc.watchStopOn(opc.done)
	slots := make(chan struct{}, max(opc.numCompilers, 1))
	wg := &sync.WaitGroup{}

	deliver := func(s *batchSuite) { opc.completionChannels[s.idx] <- s.suite }
	// alone must be called holding a slot, which it releases
	alone := func(s *batchSuite, after func()) {
		wg.Go(func() {
			defer func() { <-slots }()
			if after != nil {
				defer after()
			}
			if !opc.mayCompile(s) {
				opc.uncompiled(s)
				return
			}
			compiled := compileSuite(ctx, s.suite, goFlagsConfig, buildEnv, preserveSymbols, compilerOutput)
			if ctx.Err() != nil && !compiled.State.Is(TestSuiteStateCompiled) {
				opc.uncompiled(s)
				return
			}
			s.suite = compiled
			deliver(s)
		})
	}

	firstCompiled := make(chan struct{})
	startedFirst := false
	rest := []*batchSuite{}
	for idx, suite := range suites {
		opc.completionChannels[idx] = make(chan TestSuite, 1)
		s := &batchSuite{idx: idx, suite: suite}
		switch {
		case suite.PathToCompiledTest != "":
			deliver(s)
		case !startedFirst:
			startedFirst = true
			slots <- struct{}{}
			alone(s, func() { close(firstCompiled) })
		default:
			s.suite.CompilationError = nil
			rest = append(rest, s)
		}
	}
	if !startedFirst {
		close(firstCompiled)
	}

	go func() {
		defer func() {
			wg.Wait()
			close(opc.done)
			cancel()
		}()
		if len(rest) == 0 {
			return
		}
		jobs := opc.planJobs(batchCtx, rest, goFlagsConfig, buildEnv, preserveSymbols)

		// the others compile while the first suite runs
		<-firstCompiled
		for _, job := range jobs {
			slots <- struct{}{}
			if len(job.suites) == 1 {
				alone(job.suites[0], nil)
				continue
			}
			wg.Go(func() {
				release := func() { <-slots }
				retry := job.suites
				if !opc.isStopped() {
					var done []*batchSuite
					done, retry = opc.runBatch(batchCtx, job, goFlagsConfig, buildEnv, preserveSymbols, compilerOutput)
					for _, s := range done {
						deliver(s)
					}
				}
				release()
				// once compilation has stopped, alone delivers these uncompiled, but for the suite the run takes next
				for _, s := range retry {
					slots <- struct{}{}
					alone(s, nil)
				}
			})
		}
	}()
}

func (opc *OrderedParallelCompiler) runBatch(ctx context.Context, job compileJob, goFlagsConfig types.GoFlagsConfig, buildEnv BuildEnv, preserveSymbols bool, compilerOutput io.Writer) ([]*batchSuite, []*batchSuite) {
	outDir, err := os.MkdirTemp("", "ginkgo-compile-")
	if err != nil {
		return nil, job.suites
	}
	defer os.RemoveAll(outDir)
	ginkgoInvocationPath, _ := os.Getwd()
	ginkgoInvocationPath, _ = filepath.Abs(ginkgoInvocationPath)
	pathToInvocationPath, err := filepath.Rel(job.root, ginkgoInvocationPath)
	if err != nil {
		return nil, job.suites
	}
	shared, trailing, err := batchSharedArgs(goFlagsConfig, preserveSymbols, pathToInvocationPath, outDir)
	if err != nil {
		return nil, job.suites
	}
	return compileBatch(ctx, job.root, job.suites, buildEnv, batchCompileArgs(job.suites, shared, trailing), outDir, compilerOutput)
}

// planJobs groups the suites into batches, and into suites that must be compiled alone.
func (opc *OrderedParallelCompiler) planJobs(ctx context.Context, rest []*batchSuite, goFlagsConfig types.GoFlagsConfig, buildEnv BuildEnv, preserveSymbols bool) []compileJob {
	jobs := []compileJob{}
	aloneJobs := func(suites ...*batchSuite) {
		for _, s := range suites {
			jobs = append(jobs, compileJob{suites: []*batchSuite{s}})
		}
	}
	env, ok := readGoEnv(ctx, buildEnv)
	if !ok || !batchableGoEnv(goFlagsConfig, env.get) {
		aloneJobs(rest...)
		return jobs
	}
	goFlagsSetLDFlags := strings.Contains(env.GOFLAGS, "ldflags")
	goWork := buildEnv.getenv("GOWORK")
	goWorkFromEnv := goWork != "" && goWork != "auto"

	modules := map[string][]*batchSuite{}
	roots := []string{}
	for _, s := range rest {
		root, found := findModuleRoot(s.suite.Path)
		if !found || !goWorkFromEnv && findGoWork(s.suite.Path) != findGoWork(root) {
			aloneJobs(s)
			continue
		}
		if modules[root] == nil {
			roots = append(roots, root)
		}
		modules[root] = append(modules[root], s)
	}
	for _, root := range roots {
		suites := modules[root]
		if len(suites) == 1 || ctx.Err() != nil {
			aloneJobs(suites...)
			continue
		}
		suites, undescribed := describeSuites(ctx, root, suites, goFlagsConfig, buildEnv, preserveSymbols, goFlagsSetLDFlags)
		aloneJobs(undescribed...)
		shared, trailing, err := batchSharedArgs(goFlagsConfig, preserveSymbols, "", filepath.Join(os.TempDir(), "ginkgo-compile-0000000000"))
		if err != nil {
			aloneJobs(suites...)
			continue
		}
		sharedLength := argsLength(shared) + len(trailing) + 1 + len("go ")
		for _, batch := range collisionFreeBatches(suites) {
			for _, part := range splitForCommandLine(batch, sharedLength, maxCommandLine()) {
				jobs = append(jobs, compileJob{root: root, suites: part})
			}
		}
	}
	return jobs
}
