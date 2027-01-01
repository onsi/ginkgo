package watch

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/onsi/ginkgo/v2/ginkgo/internal"
)

// importDirs maps import paths to directories, to tell where a missing package would appear.  It holds the modules where a package can appear, which
// are the main modules and those replaced by a directory, and every package outside GOROOT that has resolved.
type importDirs map[string]string

// findLocalModules is called once, as watch starts: the go command can't answer later if, say, a module that go.work lists goes away.
func findLocalModules() importDirs {
	cmd := exec.Command("go", "list", "-mod=readonly", "-m", "-e", "-f", `{{if or .Main (and .Replace (not .Replace.Version))}}{{.Path}}{{"\t"}}{{.Dir}}{{end}}`, "all")
	// a module that isn't in the module cache isn't a local one, so it isn't worth downloading.  GOPROXY=off alone would still fetch private modules directly.
	cmd.Env = append(os.Environ(), "GOPROXY=off", "GONOPROXY=none")
	output, _ := internal.ChildOutput(cmd)

	dirs := importDirs{}
	for line := range strings.Lines(string(output)) {
		if module, dir, ok := strings.Cut(strings.TrimRight(line, "\r\n"), "\t"); ok {
			dirs[module] = dir
		}
	}
	return dirs
}

// dirFor returns the directory of a package, whether or not it exists, or "" when no entry is the package or a parent of it
func (m importDirs) dirFor(importPath string) string {
	prefix := ""
	for candidate := range m {
		if len(candidate) > len(prefix) && (importPath == candidate || strings.HasPrefix(importPath, candidate+"/")) {
			prefix = candidate
		}
	}
	if prefix == "" {
		return ""
	}
	return filepath.Join(m[prefix], filepath.FromSlash(strings.TrimPrefix(importPath, prefix)))
}
