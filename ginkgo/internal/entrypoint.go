package internal

import (
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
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
// tags is the (comma or space separated) list of build tags the suite is compiled with.
func FindGoTestEntrypoint(dir string, tags string) string {
	if strings.Contains(os.Getenv("GOFLAGS"), "tags") {
		return ""
	}

	ctxt := build.Default
	ctxt.BuildTags = append(append([]string{}, ctxt.BuildTags...), strings.FieldsFunc(tags, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })...)

	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}

	fset := token.NewFileSet()
	allTests := []string{}
	testsCallingRunSpecs := []string{}
	hasTestMain := false

	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, "_test.go") {
			continue
		}
		if match, err := ctxt.MatchFile(dir, name); err != nil {
			return ""
		} else if !match {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			return ""
		}
		testingNames, testingIsDotImported := testingImportNames(file)
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || fn.Body == nil {
				continue
			}
			if fn.Name.Name == "TestMain" {
				hasTestMain = true
				continue
			}
			if !isTestFuncName(fn.Name.Name) || !hasTestSignature(fn.Type, testingNames, testingIsDotImported) {
				continue
			}
			allTests = append(allTests, fn.Name.Name)
			if callsRunSpecs(fn.Body) {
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

func testingImportNames(file *ast.File) (names map[string]bool, dotImported bool) {
	names = map[string]bool{}
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil || path != "testing" {
			continue
		}
		switch {
		case spec.Name == nil:
			names["testing"] = true
		case spec.Name.Name == ".":
			dotImported = true
		case spec.Name.Name != "_":
			names[spec.Name.Name] = true
		}
	}
	return names, dotImported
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

func hasTestSignature(fnType *ast.FuncType, testingNames map[string]bool, testingIsDotImported bool) bool {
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
		pkg, ok := x.X.(*ast.Ident)
		return ok && testingNames[pkg.Name] && x.Sel.Name == "T"
	case *ast.Ident:
		return testingIsDotImported && x.Name == "T"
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

// entrypointBuildTags is the list of build tags go will consider satisfied: the user's -tags plus those implied by the sanitizer flags
func entrypointBuildTags(goFlagsConfig types.GoFlagsConfig) string {
	tags := []string{goFlagsConfig.Tags}
	if goFlagsConfig.Race {
		tags = append(tags, "race")
	}
	if goFlagsConfig.MSan {
		tags = append(tags, "msan")
	}
	if goFlagsConfig.ASan {
		tags = append(tags, "asan")
	}
	return strings.Join(tags, ",")
}
