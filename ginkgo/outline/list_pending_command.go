package outline

import (
	"errors"
	"fmt"
	"go/build"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/onsi/ginkgo/v2/ginkgo/command"
	"github.com/onsi/ginkgo/v2/ginkgo/internal"
	"github.com/onsi/ginkgo/v2/types"
)

func BuildListPendingCommand() command.Command {
	config := types.NewDefaultCLIConfig()
	suiteFlags := append(types.GinkgoFlags{
		{Name: "r", KeyPath: "C.Recurse", Usage: "Scan subdirectories for pending specs."},
	}, types.GinkgoCLISharedFlags.SubsetWithNames("skip-package")...)
	flags, err := types.NewGinkgoFlagSet(
		suiteFlags,
		map[string]any{"C": &config},
		types.GinkgoFlagSections{},
	)
	if err != nil {
		panic(err)
	}

	return command.Command{
		Name:          "list-pending",
		Usage:         "ginkgo list-pending <FLAGS> <PACKAGES>",
		ShortDoc:      "List statically declared pending specs in the given packages.",
		Documentation: "This command scans test files without building or running a suite. It can miss dynamically generated specs.",
		DocLink:       "listing-pending-specs",
		Flags:         flags,
		Command: func(args []string, _ []string) {
			suites := internal.FindSuites(args, config, false).WithoutState(internal.TestSuiteStateSkippedByFilter)
			if len(suites) == 0 {
				command.AbortWith("Found no test suites")
			}
			seen := map[string]struct{}{}
			for _, suite := range suites {
				if _, alreadyListed := seen[suite.Path]; !suite.IsGinkgo || alreadyListed {
					continue
				}
				command.AbortIfError("Failed to list pending specs", listPendingInPackage(os.Stdout, suite.Path))
				seen[suite.Path] = struct{}{}
			}
		},
	}
}

func listPendingInPackage(out io.Writer, dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		matches, err := build.Default.MatchFile(dir, entry.Name())
		if err != nil {
			return err
		}
		if !matches {
			continue
		}
		filename := filepath.Join(dir, entry.Name())
		fset := token.NewFileSet()
		source, err := parser.ParseFile(fset, filename, nil, 0)
		if err != nil {
			return err
		}
		outline, err := FromASTFile(fset, source)
		if errors.Is(err, errMissingGinkgoImport) {
			continue
		}
		if err != nil {
			return err
		}
		if err := writePendingSpecs(out, fset.File(source.Pos()), outline.Nodes, nil, false); err != nil {
			return err
		}
	}
	return nil
}

func writePendingSpecs(out io.Writer, file *token.File, nodes []*ginkgoNode, hierarchy []string, entriesAreContainers bool) error {
	for _, node := range nodes {
		names := hierarchy
		if node.Text != "" {
			names = append(names, node.Text)
		}
		if !node.Spec || entriesAreContainers {
			if err := writePendingSpecs(out, file, node.Nodes, names, node.isTableSubtree()); err != nil {
				return err
			}
		} else if node.Pending {
			position := file.PositionFor(file.Pos(node.Start), false)
			if _, err := fmt.Fprintf(out, "%s:%d: %s\n", position.Filename, position.Line,
				strings.Join(names, " ")); err != nil {
				return err
			}
		}
	}
	return nil
}
