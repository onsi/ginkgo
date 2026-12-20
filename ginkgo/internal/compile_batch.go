package internal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/onsi/ginkgo/v2/types"
)

const compileBatchEnvVar = "GINKGO_COMPILE_BATCH"

const noSuchPackage = "ginkgo.invalid/no-such-package"

func compilesInBatches(goFlagsConfig types.GoFlagsConfig) bool {
	if os.Getenv(compileBatchEnvVar) == "0" || goFlagsConfig.O != "" || os.Getenv("GINKGO_GOBINARY") != "" || os.Getenv("GO111MODULE") == "off" {
		return false
	}
	return batchableGoFlags(goFlagsConfig, os.Getenv("GOFLAGS"))
}

// batchableGoFlags reports whether one go test -c over several packages builds each of them as go test -c builds it alone,
// and prints what it would print.
func batchableGoFlags(goFlagsConfig types.GoFlagsConfig, goFlags string) bool {
	if goFlagsConfig.N || goFlagsConfig.X || goFlagsConfig.Work || goFlagsConfig.ToolExec != "" {
		return false
	}
	if isRelativePath(goFlagsConfig.ModFile) || isRelativePath(goFlagsConfig.PkgDir) {
		return false
	}
	if hasRelativeCoverPkg(goFlagsConfig.CoverPkg) {
		return false
	}
	if appliesToCommandLinePackages(goFlagsConfig.GCFlags) || appliesToCommandLinePackages(goFlagsConfig.ASMFlags) || appliesToCommandLinePackages(goFlagsConfig.GCCGoFlags) {
		return false
	}
	for _, field := range strings.Fields(goFlags) {
		name, value, hasValue := strings.Cut(strings.TrimLeft(field, "-"), "=")
		switch name {
		case "n", "x", "work":
			if !hasValue || value != "false" {
				return false
			}
		case "toolexec", "o":
			return false
		case "modfile", "pkgdir", "overlay":
			if isRelativePath(value) {
				return false
			}
		case "pgo":
			if value != "auto" && value != "off" && isRelativePath(value) {
				return false
			}
		case "gcflags", "asmflags", "gccgoflags":
			if appliesToCommandLinePackages(value) {
				return false
			}
		case "coverpkg":
			if hasRelativeCoverPkg(value) {
				return false
			}
		}
	}
	return true
}

// hasRelativeCoverPkg reports whether -coverpkg names a package relative to the directory go test runs in.  Each test
// binary prints the -coverpkg it was built with, so a relative one has to be built from the suite's own directory.
func hasRelativeCoverPkg(coverPkg string) bool {
	for _, pkg := range strings.Split(coverPkg, ",") {
		if strings.HasPrefix(strings.TrimSpace(pkg), ".") {
			return true
		}
	}
	return false
}

func isRelativePath(p string) bool {
	return p != "" && !filepath.IsAbs(p)
}

// appliesToCommandLinePackages reports whether a per-package flag has no pattern.  Such a flag applies to every package
// named on the command line, so in a batch it would also reach suite packages that other suites' tests import.
func appliesToCommandLinePackages(flag string) bool {
	flag = strings.TrimSpace(flag)
	return flag != "" && flag[0] == '-'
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

// describeSuites runs one go list over a module's suites to learn each one's import path and entrypoint.  It returns the
// suites it could not describe.
func describeSuites(root string, suites []*batchSuite, goFlagsConfig types.GoFlagsConfig, preserveSymbols bool, goFlagsSetLDFlags bool) (described []*batchSuite, undescribed []*batchSuite) {
	selectionFlags, err := fileSelectionFlags(goFlagsConfig)
	if err != nil {
		return nil, suites
	}
	args := append([]string{"list"}, selectionFlags...)
	args = append(args, "-find", "-e", "-json=ImportPath,Dir,TestGoFiles,XTestGoFiles,Module,Error")
	listed := []*batchSuite{}
	for _, s := range suites {
		if arg, ok := relPackageArg(root, s.suite.Path); ok {
			args = append(args, arg)
			listed = append(listed, s)
		} else {
			undescribed = append(undescribed, s)
		}
	}
	if len(listed) == 0 {
		return nil, undescribed
	}
	cmd := exec.Command("go", args...)
	cmd.Dir = root
	output, err := cmd.Output()
	if err != nil {
		return nil, suites
	}
	byDir := map[string]goListPackage{}
	dec := json.NewDecoder(strings.NewReader(string(output)))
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

	realRoot := realPath(root)
	for _, s := range listed {
		p, ok := byDir[realPath(s.suite.Path)]
		if !ok || p.Error != nil || p.Module == nil || realPath(p.Module.Dir) != realRoot || !usableAsPattern(p.ImportPath) {
			undescribed = append(undescribed, s)
			continue
		}
		s.importPath = p.ImportPath
		s.pkgArg, _ = relPackageArg(root, s.suite.Path)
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

func batchCompileArgs(batch []*batchSuite, goFlagsConfig types.GoFlagsConfig, preserveSymbols bool, pathToInvocationPath string, outDir string) ([]string, error) {
	goFlagsConfig.O = outDir + string(filepath.Separator)
	generated, err := types.GenerateGoTestCompileArgs(goFlagsConfig, "./", pathToInvocationPath, preserveSymbols)
	if err != nil {
		return nil, err
	}
	args := append([]string{}, generated[:2]...)
	args = append(args, generated[3:]...)
	stamped := false
	for _, s := range batch {
		if s.ldflags != "" {
			args = append(args, "-ldflags="+s.importPath+"="+s.ldflags)
			stamped = true
		}
	}
	if stamped {
		// go records only the last -ldflags in every binary's build info, so one naming a single suite would put that suite's stamp in every binary
		ldflags := goFlagsConfig.LDFlags
		if ldflags == "" && !goFlagsConfig.NeedsSymbols() && !preserveSymbols {
			ldflags = "-w -s"
		}
		args = append(args, "-ldflags="+noSuchPackage+"="+ldflags)
	}
	for _, s := range batch {
		args = append(args, s.pkgArg)
	}
	return args, nil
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
func compileBatch(ctx context.Context, root string, batch []*batchSuite, goFlagsConfig types.GoFlagsConfig, preserveSymbols bool, compilerOutput io.Writer) (done []*batchSuite, retry []*batchSuite) {
	outDir, err := os.MkdirTemp("", "ginkgo-compile-")
	if err != nil {
		return nil, batch
	}
	defer os.RemoveAll(outDir)

	ginkgoInvocationPath, _ := os.Getwd()
	ginkgoInvocationPath, _ = filepath.Abs(ginkgoInvocationPath)
	pathToInvocationPath, err := filepath.Rel(root, ginkgoInvocationPath)
	if err != nil {
		return nil, batch
	}
	args, err := batchCompileArgs(batch, goFlagsConfig, preserveSymbols, pathToInvocationPath, outDir)
	if err != nil {
		return nil, batch
	}

	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = root
	output, runErr := cmd.CombinedOutput()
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
		if err != nil || !FileExists(built) || moveFile(built, target) != nil {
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

func moveFile(from, to string) error {
	if err := os.Rename(from, to); err == nil {
		return nil
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func goEnvGOFLAGS() (string, bool) {
	output, err := exec.Command("go", "env", "GOFLAGS").Output()
	return strings.TrimSpace(string(output)), err == nil
}

func (opc *OrderedParallelCompiler) isStopped() bool {
	opc.mutex.Lock()
	defer opc.mutex.Unlock()
	return opc.stopped
}

// startBatchCompiling compiles the first suite alone, so the run starts early, and the others in one go test -c per
// collision-free batch of each module, with at most numCompilers go test -c running at once.
func (opc *OrderedParallelCompiler) startBatchCompiling(suites TestSuites, goFlagsConfig types.GoFlagsConfig, preserveSymbols bool, compilerOutput io.Writer) {
	ctx, cancel := context.WithCancel(context.Background())
	opc.mutex.Lock()
	opc.cancel = cancel
	opc.mutex.Unlock()
	opc.done = make(chan struct{})
	slots := make(chan struct{}, max(opc.numCompilers, 1))
	wg := &sync.WaitGroup{}

	deliver := func(s *batchSuite) { opc.completionChannels[s.idx] <- s.suite }
	// alone must be called holding a slot, which it releases
	alone := func(s *batchSuite) {
		wg.Go(func() {
			defer func() { <-slots }()
			if !opc.isStopped() {
				if compiled := compileSuite(ctx, s.suite, goFlagsConfig, preserveSymbols, compilerOutput); ctx.Err() == nil {
					s.suite = compiled
				}
			}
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
			wg.Go(func() {
				defer close(firstCompiled)
				defer func() { <-slots }()
				if compiled := compileSuite(ctx, s.suite, goFlagsConfig, preserveSymbols, compilerOutput); ctx.Err() == nil {
					s.suite = compiled
				}
				deliver(s)
			})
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
		goFlags, ok := goEnvGOFLAGS()
		goFlagsSetLDFlags := !ok || strings.Contains(goFlags, "ldflags")
		batchable := ok && batchableGoFlags(goFlagsConfig, goFlags)

		type job struct {
			root   string
			suites []*batchSuite
		}
		jobs := []job{}
		modules := map[string][]*batchSuite{}
		roots := []string{}
		for _, s := range rest {
			root, found := findModuleRoot(s.suite.Path)
			if !batchable || !found {
				jobs = append(jobs, job{suites: []*batchSuite{s}})
				continue
			}
			if modules[root] == nil {
				roots = append(roots, root)
			}
			modules[root] = append(modules[root], s)
		}
		for _, root := range roots {
			suites := modules[root]
			if len(suites) > 1 {
				var undescribed []*batchSuite
				suites, undescribed = describeSuites(root, suites, goFlagsConfig, preserveSymbols, goFlagsSetLDFlags)
				for _, s := range undescribed {
					jobs = append(jobs, job{suites: []*batchSuite{s}})
				}
			}
			for _, batch := range collisionFreeBatches(suites) {
				jobs = append(jobs, job{root: root, suites: batch})
			}
		}

		// the others compile while the first suite runs
		<-firstCompiled
		for _, j := range jobs {
			slots <- struct{}{}
			if len(j.suites) == 1 {
				alone(j.suites[0])
				continue
			}
			wg.Go(func() {
				if opc.isStopped() {
					<-slots
					for _, s := range j.suites {
						deliver(s)
					}
					return
				}
				done, retry := compileBatch(ctx, j.root, j.suites, goFlagsConfig, preserveSymbols, compilerOutput)
				<-slots
				for _, s := range done {
					deliver(s)
				}
				for _, s := range retry {
					slots <- struct{}{}
					alone(s)
				}
			})
		}
	}()
}
