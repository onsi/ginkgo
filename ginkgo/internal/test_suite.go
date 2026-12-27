package internal

import (
	"errors"
	"fmt"
	"go/build"
	"io"
	"math/rand"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/onsi/ginkgo/v2/ginkgo/command"
	"github.com/onsi/ginkgo/v2/types"
)

const TIMEOUT_ELAPSED_FAILURE_REASON = "Suite did not run because the timeout elapsed"
const PRIOR_FAILURES_FAILURE_REASON = "Suite did not run because prior suites failed and --keep-going is not set"
const EMPTY_SKIP_FAILURE_REASON = "Suite did not run go test reported that no test files were found"
const INTERRUPTED_FAILURE_REASON = "Suite did not run because the run was interrupted"

type TestSuiteState uint

const (
	TestSuiteStateInvalid TestSuiteState = iota

	TestSuiteStateUncompiled
	TestSuiteStateCompiled

	TestSuiteStatePassed

	TestSuiteStateSkippedDueToEmptyCompilation
	TestSuiteStateSkippedByFilter
	TestSuiteStateSkippedDueToPriorFailures

	TestSuiteStateFailed
	TestSuiteStateFailedDueToTimeout
	TestSuiteStateFailedToCompile

	TestSuiteStateSkippedDueToInterrupt
)

var TestSuiteStateFailureStates = []TestSuiteState{TestSuiteStateFailed, TestSuiteStateFailedDueToTimeout, TestSuiteStateFailedToCompile, TestSuiteStateSkippedDueToInterrupt}

func (state TestSuiteState) Is(states ...TestSuiteState) bool {
	return slices.Contains(states, state)
}

type TestSuite struct {
	Path        string
	PackageName string
	IsGinkgo    bool

	Precompiled        bool
	PathToCompiledTest string
	CompilationError   error
	// CompileInterrupted marks a compile that did not finish: an interrupt kept it from starting, or a signal ended it
	CompileInterrupted bool

	// GoTestEntrypoint is the name of the Test function that calls RunSpecs, when the CLI could determine it at compile time
	GoTestEntrypoint string

	HasProgrammaticFocus bool
	State                TestSuiteState
	// Interrupted marks a suite that was running when the CLI was interrupted
	Interrupted bool

	// ReportPrefix names this suite's reports among the suites of a run; NamespacedName when empty
	ReportPrefix string

	// ReportOfVanishedPrimaryProc is the report of a parallel run in which process 1 exited without reporting the end of its suite, and so wrote no report
	ReportOfVanishedPrimaryProc *types.Report

	// RunError is why a plan's suite could not run to the end.  Such a suite has failed, and contributes no profiles.
	RunError error

	// ContributesNoProfiles marks a plan's failed suite that left no profiles to merge
	ContributesNoProfiles bool

	// AssetPrefix names a plan's suite's profiles and binary in --output-dir; NamespacedName when empty
	AssetPrefix string

	// SuiteConfig is a plan's suite's own configuration, which the reports the CLI writes for it carry; the run's when nil
	SuiteConfig *types.SuiteConfig

	// deferredProfiles merges the profiles of a suite that ran when the CLI was interrupted
	deferredProfiles *deferredProfiles
	collidingReports *collidingReports

	started time.Time
	inPlan  bool
}

// deferredProfiles is held by pointer, so that a TestSuite stays comparable
type deferredProfiles struct {
	merge func(suite *TestSuite, out io.Writer)
}

func (ts TestSuite) ProfilesDeferred() bool {
	return ts.deferredProfiles != nil
}

func (ts TestSuite) AbsPath() string {
	path, _ := filepath.Abs(ts.Path)
	return path
}

func (ts TestSuite) NamespacedName() string {
	name := relPath(ts.Path)
	name = strings.TrimLeft(name, "."+string(filepath.Separator))
	name = strings.ReplaceAll(name, string(filepath.Separator), "_")
	name = strings.ReplaceAll(name, " ", "_")
	if name == "" {
		return ts.PackageName
	}
	return name
}

func (ts TestSuite) suiteConfigOr(runConfig types.SuiteConfig) types.SuiteConfig {
	if ts.SuiteConfig != nil {
		return *ts.SuiteConfig
	}
	return runConfig
}

func (ts TestSuite) assetPrefix() string {
	if ts.AssetPrefix != "" {
		return ts.AssetPrefix
	}
	return ts.NamespacedName()
}

func (ts TestSuite) reportPrefix() string {
	if ts.ReportPrefix != "" {
		return ts.ReportPrefix
	}
	return ts.NamespacedName()
}

// AssignReportPrefixes gives suites that share a NamespacedName distinct report prefixes: _2, _3 ... in suite order
func AssignReportPrefixes(suites TestSuites) {
	taken := map[string]bool{}
	for idx := range suites {
		if suites[idx].State.Is(TestSuiteStateSkippedByFilter) {
			continue
		}
		name := suites[idx].NamespacedName()
		for n := 2; taken[name]; n++ {
			name = fmt.Sprintf("%s_%d", suites[idx].NamespacedName(), n)
		}
		taken[name] = true
		suites[idx].ReportPrefix = name
	}
}

type TestSuites []TestSuite

func (ts TestSuites) AnyHaveProgrammaticFocus() bool {
	for _, suite := range ts {
		if suite.HasProgrammaticFocus {
			return true
		}
	}

	return false
}

func (ts TestSuites) ThatAreGinkgoSuites() TestSuites {
	out := TestSuites{}
	for _, suite := range ts {
		if suite.IsGinkgo {
			out = append(out, suite)
		}
	}
	return out
}

func (ts TestSuites) CountWithState(states ...TestSuiteState) int {
	n := 0
	for _, suite := range ts {
		if suite.State.Is(states...) {
			n += 1
		}
	}

	return n
}

func (ts TestSuites) WithState(states ...TestSuiteState) TestSuites {
	out := TestSuites{}
	for _, suite := range ts {
		if suite.State.Is(states...) {
			out = append(out, suite)
		}
	}

	return out
}

func (ts TestSuites) WithoutState(states ...TestSuiteState) TestSuites {
	out := TestSuites{}
	for _, suite := range ts {
		if !suite.State.Is(states...) {
			out = append(out, suite)
		}
	}

	return out
}

func (ts TestSuites) withProfiles() TestSuites {
	out := TestSuites{}
	for _, suite := range ts {
		if suite.RunError == nil && !suite.ContributesNoProfiles {
			out = append(out, suite)
		}
	}
	return out
}

func (ts TestSuites) ShuffledCopy(seed int64) TestSuites {
	out := make(TestSuites, len(ts))
	permutation := rand.New(rand.NewSource(seed)).Perm(len(ts))
	for i, j := range permutation {
		out[i] = ts[j]
	}
	return out
}

// FindSuites locates the suites in args.  A recursive walk drops the directories that excluded reports true for; nil keeps them all.
func FindSuites(args []string, cliConfig types.CLIConfig, excluded BuildConstraintFilter, allowPrecompiled bool) TestSuites {
	suites := TestSuites{}

	if len(args) > 0 {
		for _, arg := range args {
			if allowPrecompiled {
				suite, err := precompiledTestSuite(arg)
				if err == nil {
					suites = append(suites, suite)
					continue
				}
			}
			recurseForSuite := cliConfig.Recurse
			if strings.HasSuffix(arg, "/...") && arg != "/..." {
				arg = arg[:len(arg)-4]
				recurseForSuite = true
			}
			suites = append(suites, suitesInDir(arg, recurseForSuite, excluded)...)
		}
	} else {
		suites = suitesInDir(".", cliConfig.Recurse, excluded)
	}

	if skipFilters := SplitSkipPackage(cliConfig.SkipPackage); len(skipFilters) > 0 {
		for idx := range suites {
			if matchesSkipPackage(suites[idx].Path, skipFilters) {
				suites[idx].State = TestSuiteStateSkippedByFilter
			}
		}
	}

	return suites
}

// matchesSkipPackage reports whether the --skip-package names skip the package at path
func matchesSkipPackage(path string, names []string) bool {
	return slices.ContainsFunc(names, func(name string) bool { return strings.Contains(path, name) })
}

// VerifyPackagePathsExist aborts when a package argument does not exist; FindSuites would skip it without a word.
// It is not part of FindSuites because watch calls that every second, and a package may come and go while it watches.
func VerifyPackagePathsExist(args []string) {
	for _, arg := range args {
		if _, err := os.Stat(strings.TrimSuffix(arg, "/...")); err != nil {
			// -p takes no value, so `-p 2` leaves 2 as a package argument
			if bareNumber.MatchString(arg) {
				command.AbortWith("Could not find package %q: %s\n-p takes no value; to set the number of parallel processes use --procs=%s", arg, err, arg)
			}
			command.AbortWith("Could not find package %q: %s", arg, err)
		}
	}
}

var bareNumber = regexp.MustCompile(`^[0-9]+$`)

// SplitSkipPackage splits a --skip-package value on commas, trimming each entry and dropping empty ones:
// an empty filter would match every package.
func SplitSkipPackage(value string) []string {
	var filters []string
	for entry := range strings.SplitSeq(value, ",") {
		if entry = strings.TrimSpace(entry); entry != "" {
			filters = append(filters, entry)
		}
	}
	return filters
}

// UnmatchedSkipPackages returns, each once, the --skip-package names that are in the path of no suite in found.
// Only when there are such names does it call lookAgain, and it leaves out those in the path of a suite found then.
func UnmatchedSkipPackages(names []string, found TestSuites, lookAgain func() TestSuites) []string {
	matches := func(suites TestSuites, name string) bool {
		return slices.ContainsFunc(suites, func(suite TestSuite) bool { return strings.Contains(suite.Path, name) })
	}
	unmatched := []string{}
	for _, name := range names {
		if !slices.Contains(unmatched, name) && !matches(found, name) {
			unmatched = append(unmatched, name)
		}
	}
	if len(unmatched) == 0 {
		return unmatched
	}
	again := lookAgain()
	return slices.DeleteFunc(unmatched, func(name string) bool { return matches(again, name) })
}

// SkipPackageWarning says that name, from --skip-package, matches no package
func SkipPackageWarning(name string) string {
	warning := fmt.Sprintf(`--skip-package: "%s" matches no package`, name)
	if strings.ContainsAny(name, `()|[]^$*+?\`) {
		warning += " (it is matched as plain text, not as a regular expression)"
	}
	return warning
}

// WarnOfUnmatchedSkipPackages prints a warning for each --skip-package name that matches no package in args, of which found are the suites already found
func WarnOfUnmatchedSkipPackages(args []string, found TestSuites, cliConfig types.CLIConfig, allowPrecompiled bool) {
	// No build-constraint filter in this second look: a name for a package of another platform or set of tags is not a mistake
	lookAgain := func() TestSuites { return FindSuites(args, cliConfig, nil, allowPrecompiled) }
	for _, name := range UnmatchedSkipPackages(SplitSkipPackage(cliConfig.SkipPackage), found, lookAgain) {
		fmt.Println(SkipPackageWarning(name))
	}
}

func precompiledTestSuite(path string) (TestSuite, error) {
	info, err := os.Stat(path)
	if err != nil {
		return TestSuite{}, err
	}

	if info.IsDir() {
		return TestSuite{}, errors.New("this is a directory, not a file")
	}

	if filepath.Ext(path) != ".test" && filepath.Ext(path) != ".exe" {
		return TestSuite{}, errors.New("this is not a .test binary")
	}

	if filepath.Ext(path) == ".test" && runtime.GOOS != "windows" && info.Mode()&0111 == 0 {
		return TestSuite{}, errors.New("this is not executable")
	}

	dir := relPath(filepath.Dir(path))
	packageName := strings.TrimSuffix(filepath.Base(path), ".exe")
	packageName = strings.TrimSuffix(packageName, ".test")

	path, err = filepath.Abs(path)
	if err != nil {
		return TestSuite{}, err
	}

	return TestSuite{
		Path:               dir,
		PackageName:        packageName,
		IsGinkgo:           true,
		Precompiled:        true,
		PathToCompiledTest: path,
		State:              TestSuiteStateCompiled,
	}, nil
}

// BuildConstraintFilter reports whether build constraints exclude every Go file in a directory.
type BuildConstraintFilter func(dir string) bool

// NewBuildConstraintFilter returns a filter for the CLI's --tags, which override any tags in GOFLAGS.
// It resolves the build context on first use, once: that can cost a `go env`.
func NewBuildConstraintFilter(tags string) BuildConstraintFilter {
	var buildContext *build.Context
	return func(dir string) bool {
		if buildContext == nil {
			ctx := BuildContextForTags(tags)
			buildContext = &ctx
		}
		return excludesPackage(*buildContext, dir)
	}
}

// NewPlanBuildConstraintFilter returns a filter for a plan's go flags and build-env.
func NewPlanBuildConstraintFilter(goFlagsConfig types.GoFlagsConfig, buildEnv BuildEnv) BuildConstraintFilter {
	if len(buildEnv) == 0 {
		return NewBuildConstraintFilter(goFlagsConfig.Tags)
	}
	var buildContext *build.Context
	return func(dir string) bool {
		if buildContext == nil {
			ctx, ok := buildContextForBuildEnv(dir, goFlagsConfig, buildEnv)
			if !ok {
				// compiling the package reports why go refuses
				return false
			}
			buildContext = &ctx
		}
		return excludesPackage(*buildContext, dir)
	}
}

func excludesPackage(buildContext build.Context, dir string) bool {
	pkg, err := buildContext.ImportDir(dir, 0)
	var noGoError *build.NoGoError
	return errors.As(err, &noGoError) && len(pkg.IgnoredGoFiles) > 0
}

func suitesInDir(dir string, recurse bool, excluded BuildConstraintFilter) TestSuites {
	suites := TestSuites{}

	if path.Base(dir) == "vendor" {
		return suites
	}

	files, _ := os.ReadDir(dir)
	re := regexp.MustCompile(`^[^._].*_test\.go$`)
	for _, file := range files {
		if !file.IsDir() && re.MatchString(file.Name()) {
			// Only recursive discovery drops tag-excluded packages, matching `go test ./...`; a named package still fails to compile.
			if recurse && excluded != nil && excluded(dir) {
				break
			}
			suite := TestSuite{
				Path:        relPath(dir),
				PackageName: packageNameForSuite(dir),
				IsGinkgo:    filesHaveGinkgoSuite(dir, files),
				State:       TestSuiteStateUncompiled,
			}
			suites = append(suites, suite)
			break
		}
	}

	if recurse {
		re = regexp.MustCompile(`^[._]`)
		for _, file := range files {
			if file.IsDir() && !re.MatchString(file.Name()) {
				suites = append(suites, suitesInDir(dir+"/"+file.Name(), recurse, excluded)...)
			}
		}
	}

	return suites
}

func relPath(dir string) string {
	dir, _ = filepath.Abs(dir)
	cwd, _ := os.Getwd()
	dir, _ = filepath.Rel(cwd, filepath.Clean(dir))

	if string(dir[0]) != "." {
		dir = "." + string(filepath.Separator) + dir
	}

	return dir
}

func packageNameForSuite(dir string) string {
	path, _ := filepath.Abs(dir)
	return filepath.Base(path)
}

func filesHaveGinkgoSuite(dir string, files []os.DirEntry) bool {
	reTestFile := regexp.MustCompile(`_test\.go$`)
	reGinkgo := regexp.MustCompile(`package ginkgo|\/ginkgo"|\/ginkgo\/v2"|\/ginkgo\/v2/dsl/`)

	for _, file := range files {
		if !file.IsDir() && reTestFile.MatchString(file.Name()) {
			contents, _ := os.ReadFile(dir + "/" + file.Name())
			if reGinkgo.Match(contents) {
				return true
			}
		}
	}

	return false
}
