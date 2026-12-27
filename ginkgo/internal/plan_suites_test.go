package internal_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/ginkgo/v2/ginkgo/internal"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
)

var _ = Describe("PlanSelection", func() {
	var origWd string
	var cliConf types.CLIConfig

	paths := func(suites TestSuites) []string {
		out := []string{}
		for _, suite := range suites {
			out = append(out, suite.Path)
		}
		return out
	}

	BeforeEach(func() {
		cliConf = types.CLIConfig{}
		tmpDir := GinkgoT().TempDir()
		var err error
		origWd, err = os.Getwd()
		Ω(err).ShouldNot(HaveOccurred())
		Ω(os.Chdir(tmpDir)).Should(Succeed())
		DeferCleanup(os.Chdir, origWd)

		for _, dir := range []string{"alpha", "beta", "alpha/nested", "empty"} {
			Ω(os.MkdirAll(dir, 0o700)).Should(Succeed())
		}
		for _, dir := range []string{"alpha", "beta", "alpha/nested"} {
			Ω(os.WriteFile(filepath.Join(dir, "x_test.go"), []byte(`import "github.com/onsi/ginkgo/v2"`), 0o600)).Should(Succeed())
		}
	})

	It("selects the suites of each package, in order", func() {
		suites, _, err := NewPlanSelection().Select(1, []string{"./beta", "./alpha"}, nil, cliConf, nil)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(paths(suites)).Should(Equal([]string{"./beta", "./alpha"}))
	})

	It("skips, without a word, the packages that a /... selector reaches that were already selected", func() {
		suites, _, err := NewPlanSelection().Select(1, []string{"./alpha", "./..."}, nil, cliConf, nil)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(paths(suites)).Should(Equal([]string{"./alpha", "./alpha/nested", "./beta"}))
	})

	It("skips, without a word, what a later /... selector reaches that an earlier one reached", func() {
		suites, _, err := NewPlanSelection().Select(1, []string{"./alpha/...", "./..."}, nil, cliConf, nil)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(paths(suites)).Should(Equal([]string{"./alpha", "./alpha/nested", "./beta"}))
	})

	It("refuses a package named outright that an earlier /... selector reached, naming both", func() {
		_, _, err := NewPlanSelection().Select(1, []string{"./...", "./alpha"}, nil, cliConf, nil)
		Ω(err).Should(MatchError(`entry 1 selects "./alpha", but entry 1 through "./..." already selected it: a package runs once per plan`))
	})

	It("refuses a package named twice", func() {
		_, _, err := NewPlanSelection().Select(1, []string{"./alpha", "./beta", "./alpha"}, nil, cliConf, nil)
		Ω(err).Should(MatchError(ContainSubstring(`entry 1 selects "./alpha", but entry 1 through "./alpha" already selected it`)))
	})

	It("skips, without a word, the root of a /... selector that was already selected", func() {
		suites, _, err := NewPlanSelection().Select(1, []string{"./alpha", "./alpha/..."}, nil, cliConf, nil)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(paths(suites)).Should(Equal([]string{"./alpha", "./alpha/nested"}))

		suites, _, err = NewPlanSelection().Select(1, []string{"./...", "./alpha/..."}, nil, cliConf, nil)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(paths(suites)).Should(Equal([]string{"./alpha", "./alpha/nested", "./beta"}))
	})

	It("skips the root of a /... selector that an earlier entry selected, and runs what only it reaches", func() {
		selection := NewPlanSelection()
		_, _, err := selection.Select(1, []string{"."}, nil, cliConf, nil)
		Ω(err).ShouldNot(HaveOccurred())
		suites, _, err := selection.Select(2, []string{"./..."}, nil, cliConf, nil)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(paths(suites)).Should(Equal([]string{"./alpha", "./alpha/nested", "./beta"}))
	})

	It("names the selector that is at fault by its index in the entry", func() {
		_, _, err := NewPlanSelection().Select(1, []string{"./beta", "./alpha", "./alpha"}, nil, cliConf, nil)
		var overlap *PlanOverlapError
		Ω(errors.As(err, &overlap)).Should(BeTrue())
		Ω(overlap.Selector).Should(Equal(2))
	})

	It("still refuses a package named outright after its /... root", func() {
		_, _, err := NewPlanSelection().Select(1, []string{"./alpha/...", "./alpha"}, nil, cliConf, nil)
		Ω(err).Should(MatchError(`entry 1 selects "./alpha", but entry 1 through "./alpha/..." already selected it: a package runs once per plan`))
	})

	It("tracks packages across entries, naming each entry", func() {
		selection := NewPlanSelection()
		_, _, err := selection.Select(1, []string{"./..."}, nil, cliConf, nil)
		Ω(err).ShouldNot(HaveOccurred())
		_, _, err = selection.Select(2, []string{"./beta"}, nil, cliConf, nil)
		Ω(err).Should(MatchError(`entry 2 selects "./beta", but entry 1 through "./..." already selected it: a package runs once per plan`))
	})

	It("identifies a package by its cleaned directory", func() {
		_, _, err := NewPlanSelection().Select(1, []string{"./alpha", "alpha/../alpha/"}, nil, cliConf, nil)
		Ω(err).Should(HaveOccurred())
	})

	It("identifies a package by the directory a symlink resolves to", func() {
		if runtime.GOOS == "windows" {
			Skip("symlinks need privileges on Windows")
		}
		Ω(os.Symlink("alpha", "alias")).Should(Succeed())
		_, _, err := NewPlanSelection().Select(1, []string{"./alpha", "./alias"}, nil, cliConf, nil)
		Ω(err).Should(MatchError(`entry 1 selects "./alias", but entry 1 through "./alpha" already selected it: a package runs once per plan`))

		suites, _, err := NewPlanSelection().Select(1, []string{"./alpha", "./..."}, nil, cliConf, nil)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(paths(suites)).Should(HaveLen(3), "alias is alpha, which ./... skips silently")
	})

	It("reports the selectors that found suites and selected none that were new", func() {
		selection := NewPlanSelection()
		_, notes, err := selection.Select(1, []string{"./..."}, nil, cliConf, nil)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(notes.NothingNew).Should(BeEmpty())
		suites, notes, err := selection.Select(2, []string{"./...", "./empty/..."}, nil, cliConf, nil)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(suites).Should(BeEmpty())
		Ω(notes.NothingNew).Should(Equal([]int{0}), "./empty/... found no suites, which is not the same thing")
	})

	It("reports a /... that finds nothing but what an earlier selector in its entry selected", func() {
		_, notes, err := NewPlanSelection().Select(1, []string{"./...", "./alpha/..."}, nil, cliConf, nil)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(notes.NothingNew).Should(Equal([]int{1}))
	})

	It("gives every suite its selectors found, those already selected included", func() {
		selection := NewPlanSelection()
		_, _, err := selection.Select(1, []string{"./alpha"}, nil, cliConf, nil)
		Ω(err).ShouldNot(HaveOccurred())
		_, notes, err := selection.Select(2, []string{"./..."}, []string{"./beta"}, cliConf, nil)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(paths(notes.Found)).Should(Equal([]string{"./alpha", "./alpha/nested", "./beta"}))
	})

	It("reports a package named outright that holds no test files, and none that a /... reaches or that has them", func() {
		suites, notes, err := NewPlanSelection().Select(1, []string{"./alpha", "./empty", "./empty/...", "./beta"}, nil, cliConf, nil)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(paths(suites)).Should(Equal([]string{"./alpha", "./beta"}))
		Ω(notes.NoTestFiles).Should(Equal([]int{1}))
		Ω(notes.NothingNew).Should(BeEmpty())
	})

	It("lets a /... selector over a directory with no suites select nothing", func() {
		suites, _, err := NewPlanSelection().Select(1, []string{"./empty/..."}, nil, cliConf, nil)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(suites).Should(BeEmpty())
	})

	Describe("skip", func() {
		stateOf := func(suites TestSuites) map[string]TestSuiteState {
			states := map[string]TestSuiteState{}
			for _, suite := range suites {
				states[suite.Path] = suite.State
			}
			return states
		}
		const runs, skipped = TestSuiteStateUncompiled, TestSuiteStateSkippedByFilter

		writeSuite := func(dir string, constraint string) {
			GinkgoHelper()
			Ω(os.MkdirAll(dir, 0o700)).Should(Succeed())
			Ω(os.WriteFile(filepath.Join(dir, "x_test.go"), []byte(constraint+"package x\n\nimport \"github.com/onsi/ginkgo/v2\"\n"), 0o600)).Should(Succeed())
		}

		selecting := func(packages []string, skip ...string) (TestSuites, PlanSelectionNotes, error) {
			return NewPlanSelection().Select(1, packages, skip, cliConf, NewBuildConstraintFilter(""))
		}

		It("skips the package named, and not those under it", func() {
			suites, _, err := selecting([]string{"./..."}, "./alpha")
			Ω(err).ShouldNot(HaveOccurred())
			Ω(stateOf(suites)).Should(Equal(map[string]TestSuiteState{"./alpha": skipped, "./alpha/nested": runs, "./beta": runs}))
		})

		It("skips a package and everything under it when the name ends in /...", func() {
			suites, _, err := selecting([]string{"./..."}, "./alpha/...")
			Ω(err).ShouldNot(HaveOccurred())
			Ω(stateOf(suites)).Should(Equal(map[string]TestSuiteState{"./alpha": skipped, "./alpha/nested": skipped, "./beta": runs}))
		})

		It("stops at path boundaries", func() {
			writeSuite("alphabet", "")
			suites, _, err := selecting([]string{"./..."}, "./alpha/...")
			Ω(err).ShouldNot(HaveOccurred())
			Ω(stateOf(suites)).Should(HaveKeyWithValue("./alphabet", runs))
		})

		It("identifies a package by the directory a symlink resolves to", func() {
			if runtime.GOOS == "windows" {
				Skip("symlinks need privileges on Windows")
			}
			Ω(os.Symlink("alpha", "alias")).Should(Succeed())
			suites, _, err := selecting([]string{"./alpha", "./beta"}, "./alias")
			Ω(err).ShouldNot(HaveOccurred())
			Ω(stateOf(suites)).Should(Equal(map[string]TestSuiteState{"./alpha": skipped, "./beta": runs}))

			suites, _, err = selecting([]string{"./alias", "./beta"}, "./alpha")
			Ω(err).ShouldNot(HaveOccurred())
			Ω(stateOf(suites)).Should(Equal(map[string]TestSuiteState{"./alias": skipped, "./beta": runs}))
		})

		DescribeTable("refuses a package that the entry's packages never reach, naming it by its index",
			func(packages []string, name string) {
				_, _, err := selecting(packages, "./beta/...", name)
				var unreached *PlanUnreachedSkipError
				Ω(errors.As(err, &unreached)).Should(BeTrue())
				Ω(unreached.Skip).Should(Equal(1))
				Ω(err).Should(MatchError(fmt.Sprintf("entry 1 skips %q, but its packages reach no tests there", name)))
			},
			Entry("one outside them", []string{"./beta"}, "./alpha"),
			Entry("one under a package named outright", []string{"./beta", "./alpha"}, "./alpha/nested"),
			Entry("one with no tests", []string{"./..."}, "./empty"),
			Entry("a /... with no tests", []string{"./..."}, "./empty/..."),
			Entry("the root of a /... with no tests", []string{"./beta", "./empty/..."}, "./empty"),
		)

		It("accepts a package whose tests the build constraints leave out, which a /... does not select", func() {
			writeSuite("elsewhere", "//go:build nosuchtag\n\n")
			for _, name := range []string{"./elsewhere", "./elsewhere/..."} {
				suites, _, err := selecting([]string{"./..."}, name)
				Ω(err).ShouldNot(HaveOccurred())
				Ω(suites).Should(HaveLen(3))
			}
		})

		DescribeTable("leaves a root it skips unclaimed when the build constraints leave its tests out, so that a later entry can name it",
			func(skip []string, skipPackage string) {
				writeSuite("elsewhere", "//go:build nosuchtag\n\n")
				selection, filter := NewPlanSelection(), NewBuildConstraintFilter("")
				cliConf.SkipPackage = skipPackage
				_, _, err := selection.Select(1, []string{"./elsewhere/..."}, skip, cliConf, filter)
				Ω(err).ShouldNot(HaveOccurred())

				cliConf.SkipPackage = ""
				suites, _, err := selection.Select(2, []string{"./elsewhere"}, nil, cliConf, filter)
				Ω(err).ShouldNot(HaveOccurred())
				Ω(paths(suites)).Should(Equal([]string{"./elsewhere"}))
			},
			Entry("through skip", []string{"./elsewhere"}, ""),
			Entry("through a skip that ends in /...", []string{"./elsewhere/..."}, ""),
			Entry("through --skip-package", nil, "elsewhere"),
		)

		It("counts a package that an earlier entry selected as reached", func() {
			selection := NewPlanSelection()
			_, _, err := selection.Select(1, []string{"./alpha"}, nil, cliConf, nil)
			Ω(err).ShouldNot(HaveOccurred())
			suites, _, err := selection.Select(2, []string{"./..."}, []string{"./alpha"}, cliConf, nil)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(stateOf(suites)).Should(Equal(map[string]TestSuiteState{"./alpha/nested": runs, "./beta": runs}))
		})

		It("counts a package that --skip-package also skips as reached, and skips what either one names", func() {
			cliConf.SkipPackage = "alpha"
			suites, _, err := selecting([]string{"./..."}, "./alpha", "./beta")
			Ω(err).ShouldNot(HaveOccurred())
			Ω(stateOf(suites)).Should(Equal(map[string]TestSuiteState{"./alpha": skipped, "./alpha/nested": skipped, "./beta": skipped}))
		})
	})

	Describe("a package an entry skips", func() {
		var selection *PlanSelection
		BeforeEach(func() {
			selection = NewPlanSelection()
		})

		running := func(entry int, packages []string, skip ...string) []string {
			GinkgoHelper()
			suites, _, err := selection.Select(entry, packages, skip, cliConf, nil)
			Ω(err).ShouldNot(HaveOccurred())
			return paths(suites.WithoutState(TestSuiteStateSkippedByFilter))
		}

		refusal := func(entry int, packages ...string) error {
			_, _, err := selection.Select(entry, packages, nil, cliConf, nil)
			return err
		}

		It("runs in a later entry that names it outright", func() {
			Ω(running(1, []string{"./..."}, "./alpha")).Should(Equal([]string{"./alpha/nested", "./beta"}))
			Ω(running(2, []string{"./alpha"})).Should(Equal([]string{"./alpha"}))
			Ω(selection.Skipped()).Should(BeEmpty())
		})

		It("runs in a later entry that reaches it through /...", func() {
			Ω(running(1, []string{"./..."}, "./alpha")).Should(Equal([]string{"./alpha/nested", "./beta"}))
			Ω(running(2, []string{"./..."})).Should(Equal([]string{"./alpha"}))
			Ω(selection.Skipped()).Should(BeEmpty())
		})

		It("runs in a later entry when --skip-package skipped it in an earlier one", func() {
			cliConf.SkipPackage = "beta"
			Ω(running(1, []string{"./..."})).Should(Equal([]string{"./alpha", "./alpha/nested"}))
			cliConf.SkipPackage = ""
			Ω(running(2, []string{"./..."})).Should(Equal([]string{"./beta"}))
			Ω(selection.Skipped()).Should(BeEmpty())
		})

		It("is not claimed as the root of a /... selector", func() {
			Ω(running(1, []string{"./alpha/..."}, "./alpha")).Should(Equal([]string{"./alpha/nested"}))
			Ω(running(2, []string{"./alpha"})).Should(Equal([]string{"./alpha"}))
		})

		It("is not claimed as a package named outright", func() {
			Ω(running(1, []string{"./alpha", "./beta"}, "./alpha")).Should(Equal([]string{"./beta"}))
			Ω(running(2, []string{"./alpha"})).Should(Equal([]string{"./alpha"}))
		})

		It("is listed as skipped once when no entry runs it, however many entries and selectors reach it", func() {
			cliConf.SkipPackage = "alpha"
			Ω(running(1, []string{"./alpha", "./..."})).Should(Equal([]string{"./beta"}))
			Ω(running(2, []string{"./..."})).Should(BeEmpty())
			Ω(running(3, []string{"./alpha"})).Should(BeEmpty())
			Ω(paths(selection.Skipped())).Should(Equal([]string{"./alpha", "./alpha/nested"}))
		})

		It("comes once in the entry that skips it, which says nothing of a selector that reaches it again", func() {
			suites, notes, err := selection.Select(1, []string{"./alpha/...", "./alpha"}, []string{"./alpha"}, cliConf, nil)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(paths(suites)).Should(Equal([]string{"./alpha", "./alpha/nested"}))
			Ω(notes.NothingNew).Should(BeEmpty())
		})

		It("is not called already selected by a /... that also reaches packages that are", func() {
			Ω(running(1, []string{"./..."}, "./alpha")).Should(HaveLen(2))
			_, notes, err := selection.Select(2, []string{"./alpha", "./..."}, []string{"./alpha"}, cliConf, nil)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(notes.NothingNew).Should(BeEmpty())
		})

		It("is listed as skipped when a later /... leaves its tests out by build constraint", func() {
			Ω(os.MkdirAll("elsewhere", 0o700)).Should(Succeed())
			Ω(os.WriteFile(filepath.Join("elsewhere", "x_test.go"), []byte("//go:build nosuchtag\n\npackage x\n"), 0o600)).Should(Succeed())
			Ω(running(1, []string{"./elsewhere"}, "./elsewhere")).Should(BeEmpty())
			suites, _, err := selection.Select(2, []string{"./elsewhere/..."}, nil, cliConf, NewBuildConstraintFilter(""))
			Ω(err).ShouldNot(HaveOccurred())
			Ω(suites).Should(BeEmpty())
			Ω(paths(selection.Skipped())).Should(Equal([]string{"./elsewhere"}))
		})

		It("is still refused by name after an entry that will run it", func() {
			Ω(running(1, []string{"./..."}, "./alpha")).Should(HaveLen(2))
			Ω(refusal(2, "./beta")).Should(MatchError(`entry 2 selects "./beta", but entry 1 through "./..." already selected it: a package runs once per plan`))
			Ω(running(2, []string{"./..."})).Should(Equal([]string{"./alpha"}))
			Ω(refusal(3, "./alpha")).Should(MatchError(`entry 3 selects "./alpha", but entry 2 through "./..." already selected it: a package runs once per plan`))
		})
	})
})
