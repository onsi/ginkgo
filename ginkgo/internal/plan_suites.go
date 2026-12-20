package internal

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/onsi/ginkgo/v2/types"
)

// PlanSelection finds the suites a plan's entries select, so that each package runs once per plan.  A package is identified by the resolved directory it lives in.
type PlanSelection struct {
	selectedBy map[string]string
}

func NewPlanSelection() *PlanSelection {
	return &PlanSelection{selectedBy: map[string]string{}}
}

// packageIdentity is the directory a path resolves to, so that a symlink to a package is the package
func packageIdentity(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved, nil
	}
	return abs, nil
}

// PlanOverlapError is a package named outright that an earlier selector already selected
type PlanOverlapError struct {
	// Selector is the index, in the entry's packages, of the offending selector
	Selector int
	Message  string
}

func (e *PlanOverlapError) Error() string { return e.Message }

// Select returns the suites that the packages of one entry select, in order.
// A package named outright that an earlier selector already selected is an error: it would be a mistake in the plan.
// A /... selector skips, without a word, every package it reaches that was already selected, its own root included, so that "./alpha" followed by "./..." means alpha, then everything else.
func (p *PlanSelection) Select(entry int, packages []string, cliConfig types.CLIConfig, excluded BuildConstraintFilter) (TestSuites, error) {
	suites := TestSuites{}
	for i, selector := range packages {
		description := fmt.Sprintf("entry %d through %q", entry, selector)
		root, recursive := strings.CutSuffix(selector, "/...")
		if recursive && selector == "/..." {
			root, recursive = selector, false
		}
		rootDir, err := packageIdentity(root)
		if err != nil {
			return nil, err
		}
		if earlier, taken := p.selectedBy[rootDir]; taken && !recursive {
			return nil, &PlanOverlapError{Selector: i, Message: fmt.Sprintf("entry %d selects %q, but %s already selected it: a package runs once per plan", entry, selector, earlier)}
		}

		for _, suite := range FindSuites([]string{selector}, cliConfig, excluded, false) {
			dir, err := packageIdentity(suite.Path)
			if err != nil {
				return nil, err
			}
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
