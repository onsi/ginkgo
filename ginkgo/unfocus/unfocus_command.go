package unfocus

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/onsi/ginkgo/v2/ginkgo/command"
)

func BuildUnfocusCommand() command.Command {
	return command.Command{
		Name:     "unfocus",
		Usage:    "ginkgo unfocus",
		ShortDoc: "Recursively unfocus any focused tests under the current directory",
		DocLink:  "filtering-specs",
		Command: func(_ []string, _ []string) {
			unfocusSpecs()
		},
	}
}

func unfocusSpecs() {
	fmt.Println("Scanning for focus...")

	goFiles := make(chan string)
	go func() {
		unfocusDir(goFiles, ".")
		close(goFiles)
	}()

	const workers = 10
	wg := sync.WaitGroup{}
	wg.Add(workers)

	for i := 0; i < workers; i++ {
		go func() {
			for path := range goFiles {
				unfocusFile(path)
			}
			wg.Done()
		}()
	}

	wg.Wait()
}

func unfocusDir(goFiles chan string, path string) {
	files, err := os.ReadDir(path)
	if err != nil {
		fmt.Println(err.Error())
		return
	}

	for _, f := range files {
		switch {
		case f.IsDir() && shouldProcessDir(f.Name()):
			unfocusDir(goFiles, filepath.Join(path, f.Name()))
		case !f.IsDir() && shouldProcessFile(f.Name()):
			goFiles <- filepath.Join(path, f.Name())
		}
	}
}

func shouldProcessDir(basename string) bool {
	return basename != "vendor" && !strings.HasPrefix(basename, ".")
}

func shouldProcessFile(basename string) bool {
	return strings.HasSuffix(basename, ".go")
}

func unfocusFile(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Printf("error reading file '%s': %s\n", path, err.Error())
		return
	}

	ast, err := parser.ParseFile(token.NewFileSet(), path, bytes.NewReader(data), parser.ParseComments)
	if err != nil {
		fmt.Printf("error parsing file '%s': %s\n", path, err.Error())
		return
	}

	eliminations := scanForFocus(ast, data)
	if len(eliminations) == 0 {
		return
	}

	fmt.Printf("...updating %s\n", path)
	backup, err := writeBackup(path, data)
	if err != nil {
		fmt.Printf("error creating backup file: %s\n", err.Error())
		return
	}

	if err := updateFile(path, data, eliminations); err != nil {
		fmt.Printf("error writing file '%s': %s\n", path, err.Error())
		return
	}

	os.Remove(backup)
}

func writeBackup(path string, data []byte) (string, error) {
	t, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path))

	if err != nil {
		return "", fmt.Errorf("error creating temporary file: %w", err)
	}
	defer t.Close()

	if _, err := io.Copy(t, bytes.NewReader(data)); err != nil {
		return "", fmt.Errorf("error writing to temporary file: %w", err)
	}

	return t.Name(), nil
}

func updateFile(path string, data []byte, eliminations [][]int64) error {
	to, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("error opening file for writing '%s': %w\n", path, err)
	}
	defer to.Close()

	from := bytes.NewReader(data)
	var cursor int64
	for _, eliminationRange := range eliminations {
		positionToEliminate, lengthToEliminate := eliminationRange[0]-1, eliminationRange[1]
		if _, err := io.CopyN(to, from, positionToEliminate-cursor); err != nil {
			return fmt.Errorf("error copying data: %w", err)
		}

		cursor = positionToEliminate + lengthToEliminate

		if _, err := from.Seek(lengthToEliminate, io.SeekCurrent); err != nil {
			return fmt.Errorf("error seeking to position in buffer: %w", err)
		}
	}

	if _, err := io.Copy(to, from); err != nil {
		return fmt.Errorf("error copying end data: %w", err)
	}

	return nil
}

func scanForFocus(file *ast.File, data []byte) (eliminations [][]int64) {
	packages := ginkgoPackageNames(file)

	ast.Inspect(file, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}

		if i := ginkgoIdent(c.Fun, packages); i != nil && isFocus(i.Name) {
			eliminations = append(eliminations, []int64{int64(i.Pos()), 1})
		}

		for idx, arg := range c.Args {
			if i := ginkgoIdent(arg, packages); i != nil && i.Name == "Focus" {
				eliminations = append(eliminations, focusDecoratorElimination(c, idx, data))
			}
		}

		return true
	})

	// a decorator can come after a container body that has eliminations of its own
	sort.Slice(eliminations, func(i, j int) bool {
		return eliminations[i][0] < eliminations[j][0]
	})

	return eliminations
}

// ginkgoPackageNames returns the names the file uses for the Ginkgo packages it imports by name.
func ginkgoPackageNames(file *ast.File) map[string]bool {
	names := map[string]bool{}
	for _, spec := range file.Imports {
		path := strings.Trim(spec.Path.Value, "\"`")
		name := ""
		switch {
		case path == "github.com/onsi/ginkgo/v2" || path == "github.com/onsi/ginkgo":
			name = "ginkgo"
		case strings.HasPrefix(path, "github.com/onsi/ginkgo/v2/dsl/"):
			name = filepath.Base(path)
		default:
			continue
		}
		if spec.Name != nil {
			name = spec.Name.Name
		}
		names[name] = true
	}
	return names
}

// ginkgoIdent returns the identifier in `Name` or `pkg.Name`, where pkg is one of the Ginkgo packages.
func ginkgoIdent(expr ast.Expr, packages map[string]bool) *ast.Ident {
	switch e := expr.(type) {
	case *ast.Ident:
		return e
	case *ast.SelectorExpr:
		if x, ok := e.X.(*ast.Ident); ok && packages[x.Name] {
			return e.Sel
		}
	}
	return nil
}

// focusDecoratorElimination removes the Focus argument at idx, along with the comma that goes with it.
func focusDecoratorElimination(c *ast.CallExpr, idx int, data []byte) []int64 {
	start, end := int64(c.Args[idx].Pos()), int64(c.Args[idx].End())

	if idx == len(c.Args)-1 && idx > 0 {
		// the last argument: remove the comma before it
		start = int64(c.Args[idx-1].End())
		return []int64{start, end - start}
	}

	// remove the comma after it, if it has one, and the spaces up to the next argument
	offset := end - 1
	for offset < int64(len(data)) && isSpace(data[offset], true) {
		offset++
	}
	if offset < int64(len(data)) && data[offset] == ',' {
		offset++
		for offset < int64(len(data)) && isSpace(data[offset], false) {
			offset++
		}
		end = offset + 1
	}

	return []int64{start, end - start}
}

func isSpace(b byte, orNewline bool) bool {
	return b == ' ' || b == '\t' || (orNewline && (b == '\r' || b == '\n'))
}

func isFocus(name string) bool {
	switch name {
	case "FDescribe", "FContext", "FIt", "FDescribeTable", "FDescribeTableSubtree", "FEntry", "FSpecify", "FWhen":
		return true
	default:
		return false
	}
}
