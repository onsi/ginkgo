package internal

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/onsi/ginkgo/v2/types"
)

const entrypointMarkerPrefix = "ginkgo-suite-entrypoint["
const entrypointLinkerVariable = "github.com/onsi/ginkgo/v2/internal.SuiteEntrypoint"

// GoTestEntrypointEscapeHatchEnvVar disables the filtering of plain Go tests on parallel processes 2..N when set to any non-empty value.
const GoTestEntrypointEscapeHatchEnvVar = "GINKGO_RUN_GO_TESTS_ON_ALL_PROCS"

var entrypointMarkerRegexp = regexp.MustCompile(regexp.QuoteMeta(entrypointMarkerPrefix) + `([^\[\]\x00-\x20\x7f]{1,256})\]`)

// EntrypointLinkerStamp returns the -X definition that embeds the entrypoint's name in a compiled test binary.
func EntrypointLinkerStamp(entrypoint string) string {
	return entrypointLinkerVariable + "=" + entrypointMarkerPrefix + entrypoint + "]"
}

// FindGoTestEntrypoint returns the name of the one Test function in the _test.go files of dir that go test would run and that
// is responsible for calling RunSpecs.  It returns "" whenever that cannot be determined with confidence.
//
// The files come from `go list` rather than go/build: go/build cannot see the go env file, cgo being disabled automatically, or the
// toolchain's release tags, and an entrypoint chosen from the wrong files makes processes 2..N run nothing.
func FindGoTestEntrypoint(dir string, goFlagsConfig types.GoFlagsConfig) string {
	return findGoTestEntrypoint(context.Background(), dir, goFlagsConfig, nil)
}

func findGoTestEntrypoint(ctx context.Context, dir string, goFlagsConfig types.GoFlagsConfig, buildEnv BuildEnv) string {
	files, ok := goTestFiles(ctx, dir, goFlagsConfig, buildEnv)
	if !ok {
		return ""
	}
	return entrypointFromTestFiles(dir, files)
}

func entrypointFromTestFiles(dir string, files []string) string {
	fset := token.NewFileSet()
	allTests := []string{}
	testsCallingRunSpecs := []string{}
	hasTestMain := false

	for _, name := range files {
		file, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			return ""
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil {
				continue
			}
			if fn.Name.Name == "TestMain" {
				hasTestMain = true
				continue
			}
			if !isTestFuncName(fn.Name.Name) || !hasTestSignature(fn.Type) {
				continue
			}
			allTests = append(allTests, fn.Name.Name)
			if fn.Body != nil && callsRunSpecs(fn.Body) {
				testsCallingRunSpecs = append(testsCallingRunSpecs, fn.Name.Name)
			}
		}
	}

	if len(testsCallingRunSpecs) == 1 {
		return testsCallingRunSpecs[0]
	}
	if len(testsCallingRunSpecs) == 0 && len(allTests) == 1 && !hasTestMain {
		return allTests[0]
	}
	return ""
}

// goTestFiles asks the go command which _test.go files of the package in dir it compiles into the test binary,
// given the build flags that decide which files are selected.
func goTestFiles(ctx context.Context, dir string, goFlagsConfig types.GoFlagsConfig, buildEnv BuildEnv) ([]string, bool) {
	buildFlags, err := fileSelectionFlags(goFlagsConfig)
	if err != nil {
		return nil, false
	}
	args := append([]string{"list"}, buildFlags...)
	args = append(args, "-find", "-f", "{{range .TestGoFiles}}{{println .}}{{end}}{{range .XTestGoFiles}}{{println .}}{{end}}", "./")
	output, err := childOutput(buildEnv.command(ctx, dir, "go", args...), false)
	if err != nil {
		return nil, false
	}
	return strings.Fields(string(output)), true
}

func fileSelectionFlags(goFlagsConfig types.GoFlagsConfig) ([]string, error) {
	selection := types.GoFlagsConfig{
		Tags: goFlagsConfig.Tags, Race: goFlagsConfig.Race, MSan: goFlagsConfig.MSan, ASan: goFlagsConfig.ASan,
		Mod: goFlagsConfig.Mod, ModFile: goFlagsConfig.ModFile, Compiler: goFlagsConfig.Compiler,
	}
	return types.GenerateFlagArgs(types.GoBuildFlags, map[string]any{"Go": &selection})
}

func isTestFuncName(name string) bool {
	if !strings.HasPrefix(name, "Test") {
		return false
	}
	rest := name[len("Test"):]
	if rest == "" {
		return true
	}
	r, _ := utf8.DecodeRuneInString(rest)
	return !unicode.IsLower(r)
}

// hasTestSignature mirrors cmd/go's isTestFunc: one parameter of type *T or *pkg.T, no results, no type parameters.
// The parameter's package is not checked because the go command does not check it either.
func hasTestSignature(fnType *ast.FuncType) bool {
	if fnType.TypeParams != nil && len(fnType.TypeParams.List) > 0 {
		return false
	}
	if fnType.Results != nil && len(fnType.Results.List) > 0 {
		return false
	}
	if fnType.Params == nil || len(fnType.Params.List) != 1 || len(fnType.Params.List[0].Names) > 1 {
		return false
	}
	star, ok := fnType.Params.List[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	switch x := star.X.(type) {
	case *ast.SelectorExpr:
		return x.Sel.Name == "T"
	case *ast.Ident:
		return x.Name == "T"
	}
	return false
}

func callsRunSpecs(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return !found
		}
		switch fun := call.Fun.(type) {
		case *ast.Ident:
			found = found || fun.Name == "RunSpecs"
		case *ast.SelectorExpr:
			found = found || fun.Sel.Name == "RunSpecs"
		}
		return !found
	})
	return found
}

// LDFlagsWithEntrypointStamp returns the -ldflags to compile with once the entrypoint stamp is added.
// goFlagsSetLDFlags is only consulted when the stamp would otherwise be the only linker flag.
func LDFlagsWithEntrypointStamp(goFlagsConfig types.GoFlagsConfig, preserveSymbols bool, stamp string, goFlagsSetLDFlags func() bool) string {
	ldflags := goFlagsConfig.LDFlags
	if ldflags == "" && !goFlagsConfig.NeedsSymbols() && !preserveSymbols {
		ldflags = "-w -s"
	}
	switch {
	case ldflags == "":
		// a -ldflags on the command line replaces the one in GOFLAGS rather than adding to it
		if goFlagsSetLDFlags() {
			return ""
		}
		return "-X " + stamp
	case strings.HasPrefix(ldflags, "-"):
		return ldflags + " -X " + stamp
	}
	// the pattern=args form could place the flag where it does not apply to the test binary
	return ldflags
}

// goFlagsSetLDFlags reports whether the GOFLAGS the go command will use in dir, which include those set with go env -w, contain -ldflags.
// It reports true when that cannot be determined.
func goFlagsSetLDFlags(ctx context.Context, dir string, buildEnv BuildEnv) bool {
	output, err := childOutput(buildEnv.command(ctx, dir, "go", "env", "GOFLAGS"), false)
	return err != nil || strings.Contains(string(output), "ldflags")
}

// FindGoTestEntrypointInBinary looks for the entrypoint stamp the CLI embeds at compile time.  It only reads the file; the binary is never executed.
// It returns "" unless exactly one distinct, well-formed stamp is present.
func FindGoTestEntrypointInBinary(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return entrypointFromBytes(data)
}

func entrypointFromBytes(data []byte) string {
	found := ""
	for _, match := range entrypointMarkerRegexp.FindAllSubmatch(data, -1) {
		name := string(match[1])
		if !token.IsIdentifier(name) || name == "TestMain" || !isTestFuncName(name) {
			return ""
		}
		if found != "" && found != name {
			return ""
		}
		found = name
	}
	return found
}

// GoTestFilterArgs returns the arguments that restrict a parallel process (other than the first) to the suite's entrypoint,
// or nil when the filter must not be applied.
func GoTestFilterArgs(entrypoint string, additionalArgs []string) []string {
	if entrypoint == "" || os.Getenv(GoTestEntrypointEscapeHatchEnvVar) != "" {
		return nil
	}
	for _, arg := range additionalArgs {
		if !strings.HasPrefix(arg, "-") {
			continue
		}
		name, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-"), "=")
		switch name {
		case "test.run", "test.skip", "test.bench", "test.fuzz":
			return nil
		}
	}
	return []string{"--test.run=^" + entrypoint + "$"}
}
