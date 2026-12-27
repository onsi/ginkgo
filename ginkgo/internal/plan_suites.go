package internal

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/onsi/ginkgo/v2/types"
)

// PlanSelection finds the suites a plan's entries select, so that each package runs once per plan: in the first entry that selects it and doesn't skip it.  A package is identified by the resolved directory it lives in.
type PlanSelection struct {
	// selectedBy says which selector claimed a package, and holds none that an entry only skipped
	selectedBy map[string]string
	// runs holds the packages that an entry runs
	runs map[string]bool
	// skipped holds each suite that an entry skipped, once, whether or not a later entry runs it
	skipped []skippedSuite
}

type skippedSuite struct {
	dir   string
	suite TestSuite
}

func NewPlanSelection() *PlanSelection {
	return &PlanSelection{selectedBy: map[string]string{}, runs: map[string]bool{}}
}

// Skipped returns the suites that an entry skipped and no entry runs, each once, in the order they were first skipped
func (p *PlanSelection) Skipped() TestSuites {
	out := TestSuites{}
	for _, s := range p.skipped {
		if !p.runs[s.dir] {
			out = append(out, s.suite)
		}
	}
	return out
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

// PlanUnreachedSkipError is a package an entry skips that its packages never reach
type PlanUnreachedSkipError struct {
	// Skip is the index, in the entry's skip, of the package
	Skip    int
	Message string
}

func (e *PlanUnreachedSkipError) Error() string { return e.Message }

// planSkip is one package of an entry's skip
type planSkip struct {
	dir       string
	recursive bool
	reached   bool
}

func (skip planSkip) covers(dir string) bool {
	under := strings.TrimSuffix(skip.dir, string(filepath.Separator)) + string(filepath.Separator)
	return dir == skip.dir || (skip.recursive && strings.HasPrefix(dir, under))
}

type planSkips []planSkip

// reach reports whether the skips cover the package in dir, and marks each one that does as reached
func (skips planSkips) reach(dir string) bool {
	covered := false
	for i := range skips {
		if skips[i].covers(dir) {
			skips[i].reached = true
			covered = true
		}
	}
	return covered
}

// selectorRoot is the directory a package path names, and whether it covers the directories under it too
func selectorRoot(selector string) (string, bool, error) {
	root, recursive := strings.CutSuffix(selector, "/...")
	if recursive && selector == "/..." {
		root, recursive = selector, false
	}
	dir, err := packageIdentity(root)
	return dir, recursive, err
}

// PlanSelectionNotes are what there is to say about one entry's selection
type PlanSelectionNotes struct {
	// NothingNew are the selectors that found suites already selected, and nothing to add, as indexes into the entry's packages
	NothingNew []int
	// NoTestFiles are the packages named outright, without /..., that hold no test files, as indexes into the entry's packages
	NoTestFiles []int
	// Found holds every suite the selectors found, whether or not the entry gets it
	Found TestSuites
}

// Select returns the suites that the packages of one entry select, in order.
// A package named outright that an earlier selector already selected is an error: it would be a mistake in the plan.
// A skipped suite is returned, and is not claimed, so that a later entry can run it.
// A /... selector skips every package it reaches that was already selected, its own root included, so that "./alpha" followed by "./..." means alpha, then everything else.
// It also notes the selectors that selected nothing to run.
// The suites of the packages in skip are returned as skipped by filter.  A package in skip that the entry's packages never reach is an error.
func (p *PlanSelection) Select(entry int, packages []string, skip []string, cliConfig types.CLIConfig, excluded BuildConstraintFilter) (TestSuites, PlanSelectionNotes, error) {
	suites := TestSuites{}
	notes := PlanSelectionNotes{}
	skips := planSkips{}
	for _, name := range skip {
		dir, recursive, err := selectorRoot(name)
		if err != nil {
			return nil, PlanSelectionNotes{}, err
		}
		skips = append(skips, planSkip{dir: dir, recursive: recursive})
	}
	// the packages this entry has skipped, which a later selector of the entry must not add again
	entrySkipped := map[string]bool{}
	for i, selector := range packages {
		description := fmt.Sprintf("entry %d through %q", entry, selector)
		rootDir, recursive, err := selectorRoot(selector)
		if err != nil {
			return nil, PlanSelectionNotes{}, err
		}
		if earlier, taken := p.selectedBy[rootDir]; taken && !recursive {
			return nil, PlanSelectionNotes{}, &PlanOverlapError{Selector: i, Message: fmt.Sprintf("entry %d selects %q, but %s already selected it: a package runs once per plan", entry, selector, earlier)}
		}

		found, added := 0, 0
		claimed, dropped := false, false
		for _, suite := range FindSuites([]string{selector}, cliConfig, excluded, false) {
			found += 1
			dir, err := packageIdentity(suite.Path)
			if err != nil {
				return nil, PlanSelectionNotes{}, err
			}
			notes.Found = append(notes.Found, suite)
			skipped := skips.reach(dir)
			if _, taken := p.selectedBy[dir]; taken {
				claimed = true
				continue
			}
			if entrySkipped[dir] {
				dropped = true
				continue
			}
			if skipped {
				suite.State = TestSuiteStateSkippedByFilter
			}
			if suite.State.Is(TestSuiteStateSkippedByFilter) {
				entrySkipped[dir] = true
				if !slices.ContainsFunc(p.skipped, func(s skippedSuite) bool { return s.dir == dir }) {
					p.skipped = append(p.skipped, skippedSuite{dir: dir, suite: suite})
				}
			} else {
				p.selectedBy[dir] = description
				p.runs[dir] = true
			}
			suites = append(suites, suite)
			added += 1
		}
		if added == 0 && claimed && !dropped {
			notes.NothingNew = append(notes.NothingNew, i)
		}
		if found == 0 && !recursive {
			notes.NoTestFiles = append(notes.NoTestFiles, i)
		}
		// A root the entry skips is not claimed even with no suite found there, so that build constraints don't change what a later entry may name
		skippedRoot := entrySkipped[rootDir] ||
			slices.ContainsFunc(skips, func(s planSkip) bool { return s.covers(rootDir) }) ||
			matchesSkipPackage(relPath(strings.TrimSuffix(selector, "/...")), SplitSkipPackage(cliConfig.SkipPackage))
		if _, taken := p.selectedBy[rootDir]; !taken && !skippedRoot {
			p.selectedBy[rootDir] = description
		}
	}
	if slices.ContainsFunc(skips, func(s planSkip) bool { return !s.reached }) {
		// Looked up again with no build-constraint filter: skipping a package for another platform or set of tags is not a mistake
		for _, suite := range FindSuites(packages, cliConfig, nil, false) {
			dir, err := packageIdentity(suite.Path)
			if err != nil {
				return nil, PlanSelectionNotes{}, err
			}
			skips.reach(dir)
		}
		for i, s := range skips {
			if !s.reached {
				return nil, PlanSelectionNotes{}, &PlanUnreachedSkipError{Skip: i, Message: fmt.Sprintf("entry %d skips %q, but its packages reach no tests there", entry, skip[i])}
			}
		}
	}
	return suites, notes, nil
}
