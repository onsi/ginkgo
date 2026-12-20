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

// PlanSelectionNotes are the selectors of one entry that selected nothing to run, as indexes into the entry's packages
type PlanSelectionNotes struct {
	// NothingNew are the selectors that found suites, all of which were already selected
	NothingNew []int
	// NoTestFiles are the packages named outright, without /..., that hold no test files
	NoTestFiles []int
}

// Select returns the suites that the packages of one entry select, in order.
// A package named outright that an earlier selector already selected is an error: it would be a mistake in the plan.
// A /... selector skips every package it reaches that was already selected, its own root included, so that "./alpha" followed by "./..." means alpha, then everything else.
// It also notes the selectors that selected nothing to run.
func (p *PlanSelection) Select(entry int, packages []string, cliConfig types.CLIConfig, excluded BuildConstraintFilter) (TestSuites, PlanSelectionNotes, error) {
	suites := TestSuites{}
	notes := PlanSelectionNotes{}
	for i, selector := range packages {
		description := fmt.Sprintf("entry %d through %q", entry, selector)
		root, recursive := strings.CutSuffix(selector, "/...")
		if recursive && selector == "/..." {
			root, recursive = selector, false
		}
		rootDir, err := packageIdentity(root)
		if err != nil {
			return nil, PlanSelectionNotes{}, err
		}
		if earlier, taken := p.selectedBy[rootDir]; taken && !recursive {
			return nil, PlanSelectionNotes{}, &PlanOverlapError{Selector: i, Message: fmt.Sprintf("entry %d selects %q, but %s already selected it: a package runs once per plan", entry, selector, earlier)}
		}

		found, added := 0, 0
		for _, suite := range FindSuites([]string{selector}, cliConfig, excluded, false) {
			found += 1
			dir, err := packageIdentity(suite.Path)
			if err != nil {
				return nil, PlanSelectionNotes{}, err
			}
			if _, taken := p.selectedBy[dir]; taken {
				continue
			}
			p.selectedBy[dir] = description
			suites = append(suites, suite)
			added += 1
		}
		if found > 0 && added == 0 {
			notes.NothingNew = append(notes.NothingNew, i)
		}
		if found == 0 && !recursive {
			notes.NoTestFiles = append(notes.NoTestFiles, i)
		}
		if _, taken := p.selectedBy[rootDir]; !taken {
			p.selectedBy[rootDir] = description
		}
	}
	return suites, notes, nil
}
