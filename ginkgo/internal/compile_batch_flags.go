package internal

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/onsi/ginkgo/v2/types"
)

const compileBatchEnvVar = "GINKGO_COMPILE_BATCH"

var cgoFlagsVars = []string{"CGO_CFLAGS", "CGO_CPPFLAGS", "CGO_CXXFLAGS", "CGO_LDFLAGS"}

func compilesInBatches(goFlagsConfig types.GoFlagsConfig, buildEnv BuildEnv) bool {
	if os.Getenv(compileBatchEnvVar) == "0" || goFlagsConfig.O != "" || os.Getenv("GINKGO_GOBINARY") != "" || buildEnv.getenv("GO111MODULE") == "off" {
		return false
	}
	return batchableGoEnv(goFlagsConfig, buildEnv.getenv)
}

func batchableGoEnv(goFlagsConfig types.GoFlagsConfig, getenv func(string) string) bool {
	if !batchableGoFlags(goFlagsConfig, getenv("GOFLAGS")) {
		return false
	}
	for _, name := range cgoFlagsVars {
		hasRelativeArg := hasRelativeCFlag
		if name == "CGO_LDFLAGS" {
			hasRelativeArg = hasRelativeLinkerArg
		}
		words, err := splitQuoted(getenv(name))
		if err != nil || hasRelativeArg(words) {
			return false
		}
	}
	return true
}

// batchableGoFlags reports whether one go test -c over several packages, run from the module root, builds each of them
// as go test -c builds it alone in its own directory, and prints what it would print.
func batchableGoFlags(goFlagsConfig types.GoFlagsConfig, goFlags string) bool {
	if goFlagsConfig.N || goFlagsConfig.X || goFlagsConfig.Work || goFlagsConfig.ToolExec != "" {
		return false
	}
	if isRelativePath(goFlagsConfig.ModFile) || isRelativePath(goFlagsConfig.PkgDir) || hasRelativeCoverPkg(goFlagsConfig.CoverPkg) {
		return false
	}
	for _, flag := range slices.Concat(goFlagsConfig.GCFlags, goFlagsConfig.ASMFlags, goFlagsConfig.GCCGoFlags) {
		// an empty value never reaches go
		if flag != "" && !batchablePerPackageFlag(flag, true) {
			return false
		}
	}
	if !batchablePerPackageFlag(goFlagsConfig.LDFlags, false) {
		return false
	}
	fields, err := splitQuoted(goFlags)
	if err != nil {
		return false
	}
	for _, field := range fields {
		name, value, hasValue := strings.Cut(strings.TrimLeft(field, "-"), "=")
		switch name {
		case "n", "x", "work":
			if !hasValue || value != "false" {
				return false
			}
		// go resolves both sides of each overlay replacement against the directory it runs in, even in an absolute -overlay
		case "toolexec", "o", "overlay":
			return false
		case "modfile", "pkgdir":
			if isRelativePath(value) {
				return false
			}
		case "pgo":
			if value != "auto" && value != "off" && isRelativePath(value) {
				return false
			}
		case "gcflags", "asmflags", "gccgoflags":
			if !batchablePerPackageFlag(value, true) {
				return false
			}
		case "ldflags":
			if !batchablePerPackageFlag(value, false) {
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

func isDotRelative(word string) bool {
	for _, prefix := range []string{"./", "../", `.\`, `..\`} {
		if strings.HasPrefix(word, prefix) {
			return true
		}
	}
	return false
}

// batchablePerPackageFlag reports whether a [pattern=]args flag such as -gcflags selects and builds the same packages in a
// batch.  A flag with no pattern applies to every package named on the command line, so in a batch it would also reach
// suite packages that other suites' tests import.  A blank flag has no pattern either: it clears those packages' flags.  A
// relative pattern and relative paths in the args resolve against the module root rather than the suite's directory.
func batchablePerPackageFlag(flag string, needsPattern bool) bool {
	flag = strings.TrimSpace(flag)
	if flag == "" {
		return !needsPattern
	}
	args := flag
	if flag[0] == '-' {
		if needsPattern {
			return false
		}
	} else {
		pattern, rest, found := strings.Cut(flag, "=")
		if !found || strings.HasPrefix(strings.TrimSpace(pattern), ".") {
			return false
		}
		args = rest
	}
	words, err := splitQuoted(args)
	return err == nil && !hasRelativePathArg(words)
}

var pathValuedToolFlags = map[string]bool{
	"o": true, "cpuprofile": true, "memprofile": true, "blockprofile": true, "mutexprofile": true, "trace": true,
	"importcfg": true, "embedcfg": true, "asmhdr": true, "symabis": true, "linkobj": true, "pgoprofile": true,
	"trimpath": true, "D": true, "I": true, "L": true, "extld": true, "extar": true, "tmpdir": true, "bench": true,
}

func hasRelativePathArg(words []string) bool {
	for i, word := range words {
		if isDotRelative(word) {
			return true
		}
		if !strings.HasPrefix(word, "-") {
			continue
		}
		name, value, hasValue := strings.Cut(strings.TrimLeft(word, "-"), "=")
		if !hasValue && i+1 < len(words) {
			value = words[i+1]
		}
		switch {
		case name == "extldflags":
			sub, err := splitQuoted(value)
			if err != nil || hasRelativeLinkerArg(sub) {
				return true
			}
		case pathValuedToolFlags[name] && isRelativePath(value):
			return true
		}
	}
	return false
}

func hasRelativeCFlag(words []string) bool {
	for i, word := range words {
		if isDotRelative(word) {
			return true
		}
		for _, prefix := range []string{"-I", "-L", "-F", "-isystem", "-iquote", "-idirafter"} {
			if !strings.HasPrefix(word, prefix) {
				continue
			}
			value := word[len(prefix):]
			if value == "" && i+1 < len(words) {
				value = words[i+1]
			}
			if isRelativePath(value) {
				return true
			}
		}
	}
	return false
}

// nonPathValueFlags are external linker flags whose next word is not a path.
var nonPathValueFlags = map[string]bool{"-z": true, "-framework": true, "-arch": true}

// hasRelativeLinkerArg reports whether external linker arguments name a directory, archive, object, library or other
// file relative to the directory the link runs in.  -Wl, arguments are split at their commas, as the compiler driver
// splits them.  Any -opt=VALUE whose VALUE may be a relative path counts, the word after -Xlinker included.
func hasRelativeLinkerArg(words []string) bool {
	expanded := []string{}
	for _, word := range words {
		if rest, ok := strings.CutPrefix(word, "-Wl,"); ok {
			expanded = append(expanded, strings.Split(rest, ",")...)
		} else {
			expanded = append(expanded, word)
		}
	}
	if hasRelativeCFlag(expanded) {
		return true
	}
	for i := 0; i < len(expanded); i++ {
		word := expanded[i]
		if nonPathValueFlags[word] {
			i++
			continue
		}
		if !strings.HasPrefix(word, "-") {
			if isRelativePath(word) {
				return true
			}
			continue
		}
		name, value, hasValue := strings.Cut(strings.TrimLeft(word, "-"), "=")
		if !hasValue || !isRelativePath(value) {
			continue
		}
		if name == "rpath" || name == "rpath-link" || strings.ContainsAny(value, `/.\`) {
			return true
		}
	}
	return false
}

// splitQuoted splits s as the go command splits GOFLAGS: at white space, with single or double quotes grouping a word.
func splitQuoted(s string) ([]string, error) {
	words := []string{}
	for len(s) > 0 {
		for len(s) > 0 && isSpaceByte(s[0]) {
			s = s[1:]
		}
		if len(s) == 0 {
			break
		}
		if s[0] == '"' || s[0] == '\'' {
			quote := s[0]
			s = s[1:]
			i := strings.IndexByte(s, quote)
			if i < 0 {
				return nil, fmt.Errorf("unterminated %c string", quote)
			}
			words = append(words, s[:i])
			s = s[i+1:]
			continue
		}
		i := 0
		for i < len(s) && !isSpaceByte(s[i]) {
			i++
		}
		words = append(words, s[:i])
		s = s[i:]
	}
	return words, nil
}

func isSpaceByte(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

// findGoWork returns the go.work the go command uses when it runs in dir with GOWORK unset or auto.
func findGoWork(dir string) string {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	for d := dir; ; d = filepath.Dir(d) {
		if fi, err := os.Stat(filepath.Join(d, "go.work")); err == nil && !fi.IsDir() {
			return filepath.Join(d, "go.work")
		}
		if filepath.Dir(d) == d {
			return ""
		}
	}
}
