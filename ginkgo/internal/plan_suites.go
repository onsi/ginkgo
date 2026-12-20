package internal

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/onsi/ginkgo/v2/types"
)

// PlanSelection finds the suites a plan's entries select, so that each package runs once per plan.  A package is identified by its directory.
type PlanSelection struct {
	selectedBy map[string]string
}

func NewPlanSelection() *PlanSelection {
	return &PlanSelection{selectedBy: map[string]string{}}
}

// Select returns the suites that the packages of one entry select, in order.
// A package named outright, or the root of a /... selector, that an earlier selector already selected is an error: it would be a mistake in the plan.
// A package that a /... selector merely reaches is skipped without a word, so that "./alpha" followed by "./..." means alpha, then everything else.
func (p *PlanSelection) Select(entry int, packages []string, cliConfig types.CLIConfig, excluded BuildConstraintFilter) (TestSuites, error) {
	suites := TestSuites{}
	for _, selector := range packages {
		description := fmt.Sprintf("entry %d through %q", entry, selector)
		root, recursive := strings.CutSuffix(selector, "/...")
		if recursive && selector == "/..." {
			root, recursive = selector, false
		}
		rootDir, err := filepath.Abs(root)
		if err != nil {
			return nil, err
		}
		if earlier, taken := p.selectedBy[rootDir]; taken {
			return nil, fmt.Errorf("entry %d selects %q, but %s already selected it: a package runs once per plan", entry, selector, earlier)
		}

		for _, suite := range FindSuites([]string{selector}, cliConfig, excluded, false) {
			dir := suite.AbsPath()
			if _, taken := p.selectedBy[dir]; taken {
				continue
			}
			p.selectedBy[dir] = description
			suites = append(suites, suite)
		}
		if _, taken := p.selectedBy[rootDir]; !taken {
			p.selectedBy[rootDir] = description
		}
	}
	return suites, nil
}
