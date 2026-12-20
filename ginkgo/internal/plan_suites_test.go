package internal_test

import (
	"errors"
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
		suites, err := NewPlanSelection().Select(1, []string{"./beta", "./alpha"}, cliConf, nil)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(paths(suites)).Should(Equal([]string{"./beta", "./alpha"}))
	})

	It("skips, without a word, the packages that a /... selector reaches that were already selected", func() {
		suites, err := NewPlanSelection().Select(1, []string{"./alpha", "./..."}, cliConf, nil)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(paths(suites)).Should(Equal([]string{"./alpha", "./alpha/nested", "./beta"}))
	})

	It("skips, without a word, what a later /... selector reaches that an earlier one reached", func() {
		suites, err := NewPlanSelection().Select(1, []string{"./alpha/...", "./..."}, cliConf, nil)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(paths(suites)).Should(Equal([]string{"./alpha", "./alpha/nested", "./beta"}))
	})

	It("refuses a package named outright that an earlier /... selector reached, naming both", func() {
		_, err := NewPlanSelection().Select(1, []string{"./...", "./alpha"}, cliConf, nil)
		Ω(err).Should(MatchError(`entry 1 selects "./alpha", but entry 1 through "./..." already selected it: a package runs once per plan`))
	})

	It("refuses a package named twice", func() {
		_, err := NewPlanSelection().Select(1, []string{"./alpha", "./beta", "./alpha"}, cliConf, nil)
		Ω(err).Should(MatchError(ContainSubstring(`entry 1 selects "./alpha", but entry 1 through "./alpha" already selected it`)))
	})

	It("skips, without a word, the root of a /... selector that was already selected", func() {
		suites, err := NewPlanSelection().Select(1, []string{"./alpha", "./alpha/..."}, cliConf, nil)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(paths(suites)).Should(Equal([]string{"./alpha", "./alpha/nested"}))

		suites, err = NewPlanSelection().Select(1, []string{"./...", "./alpha/..."}, cliConf, nil)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(paths(suites)).Should(Equal([]string{"./alpha", "./alpha/nested", "./beta"}))
	})

	It("skips the root of a /... selector that an earlier entry selected, and runs what only it reaches", func() {
		selection := NewPlanSelection()
		_, err := selection.Select(1, []string{"."}, cliConf, nil)
		Ω(err).ShouldNot(HaveOccurred())
		suites, err := selection.Select(2, []string{"./..."}, cliConf, nil)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(paths(suites)).Should(Equal([]string{"./alpha", "./alpha/nested", "./beta"}))
	})

	It("names the selector that is at fault by its index in the entry", func() {
		_, err := NewPlanSelection().Select(1, []string{"./beta", "./alpha", "./alpha"}, cliConf, nil)
		var overlap *PlanOverlapError
		Ω(errors.As(err, &overlap)).Should(BeTrue())
		Ω(overlap.Selector).Should(Equal(2))
	})

	It("still refuses a package named outright after its /... root", func() {
		_, err := NewPlanSelection().Select(1, []string{"./alpha/...", "./alpha"}, cliConf, nil)
		Ω(err).Should(MatchError(`entry 1 selects "./alpha", but entry 1 through "./alpha/..." already selected it: a package runs once per plan`))
	})

	It("tracks packages across entries, naming each entry", func() {
		selection := NewPlanSelection()
		_, err := selection.Select(1, []string{"./..."}, cliConf, nil)
		Ω(err).ShouldNot(HaveOccurred())
		_, err = selection.Select(2, []string{"./beta"}, cliConf, nil)
		Ω(err).Should(MatchError(`entry 2 selects "./beta", but entry 1 through "./..." already selected it: a package runs once per plan`))
	})

	It("identifies a package by its cleaned directory", func() {
		_, err := NewPlanSelection().Select(1, []string{"./alpha", "alpha/../alpha/"}, cliConf, nil)
		Ω(err).Should(HaveOccurred())
	})

	It("identifies a package by the directory a symlink resolves to", func() {
		if runtime.GOOS == "windows" {
			Skip("symlinks need privileges on Windows")
		}
		Ω(os.Symlink("alpha", "alias")).Should(Succeed())
		_, err := NewPlanSelection().Select(1, []string{"./alpha", "./alias"}, cliConf, nil)
		Ω(err).Should(MatchError(`entry 1 selects "./alias", but entry 1 through "./alpha" already selected it: a package runs once per plan`))

		suites, err := NewPlanSelection().Select(1, []string{"./alpha", "./..."}, cliConf, nil)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(paths(suites)).Should(HaveLen(3), "alias is alpha, which ./... skips silently")
	})

	It("lets a /... selector over a directory with no suites select nothing", func() {
		suites, err := NewPlanSelection().Select(1, []string{"./empty/..."}, cliConf, nil)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(suites).Should(BeEmpty())
	})
})
