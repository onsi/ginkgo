package focusfailures_test

import (
	"encoding/json"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/onsi/ginkgo/v2/internal/focusfailures"
	"github.com/onsi/ginkgo/v2/types"
)

var _ = Describe("focusfailures", func() {
	var root string

	BeforeEach(func() {
		root = GinkgoT().TempDir()
	})

	// a directory holding a go.mod, as a checkout of a module does; the module directory is named "proj"
	checkout := func(name string) string {
		GinkgoHelper()
		dir := filepath.Join(root, name, "proj")
		Ω(os.MkdirAll(dir, 0755)).Should(Succeed())
		Ω(os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/proj\n"), 0644)).Should(Succeed())
		return dir
	}

	suiteDir := func(moduleDir string, relative string) string {
		GinkgoHelper()
		dir := filepath.Join(moduleDir, relative)
		Ω(os.MkdirAll(dir, 0755)).Should(Succeed())
		return dir
	}

	failed := func(leafText string) types.SpecReport {
		return types.SpecReport{LeafNodeType: types.NodeTypeIt, LeafNodeText: leafText, State: types.SpecStateFailed}
	}

	recorded := func(suitePath string, description string, leafTexts ...string) types.Report {
		report := types.Report{SuitePath: suitePath, SuiteDescription: description}
		for _, leafText := range leafTexts {
			report.SpecReports = append(report.SpecReports, failed(leafText))
		}
		return report
	}

	leafTexts := func(suite focusfailures.Suite) []string {
		texts := []string{}
		for _, failure := range suite.Failures {
			texts = append(texts, failure.SpecReport.LeafNodeText)
		}
		return texts
	}

	Describe("ForSuite", func() {
		var reportPath string

		BeforeEach(func() {
			reportPath = filepath.Join(root, "report.json")
		})

		forSuite := func(suitePath string, reports ...types.Report) focusfailures.Suite {
			return focusfailures.ForSuite(reports, reportPath, suitePath, "Same Suite")
		}

		It("takes the failed specs of a report that was recorded at the suite's own path", func() {
			suitePath := suiteDir(checkout("one"), "dupA/x")
			suite := forSuite(suitePath, recorded(suitePath, "Same Suite", "a"), recorded(filepath.Join(root, "elsewhere"), "Same Suite", "b"))
			Ω(leafTexts(suite)).Should(ConsistOf("a"))
			Ω(suite.WholeSuite).Should(BeEmpty())
		})

		It("recognizes the suite's path through a symlink", func() {
			suitePath := suiteDir(checkout("one"), "dupA/x")
			link := filepath.Join(root, "link")
			Ω(os.Symlink(suitePath, link)).Should(Succeed())
			Ω(leafTexts(forSuite(suitePath, recorded(link, "Same Suite", "a")))).Should(ConsistOf("a"))
		})

		It("resolves a relative recorded path against the report's directory", func() {
			suitePath := suiteDir(checkout("one"), "dupA/x")
			relative, err := filepath.Rel(root, suitePath)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(leafTexts(forSuite(suitePath, recorded(relative, "Same Suite", "a")))).Should(ConsistOf("a"))
		})

		It("names the suite by its description, or by its path when it has none", func() {
			suitePath := suiteDir(checkout("one"), "x")
			Ω(focusfailures.ForSuite(nil, reportPath, suitePath, "Same Suite").SuiteName).Should(Equal("Same Suite"))
			Ω(focusfailures.ForSuite(nil, reportPath, suitePath, "").SuiteName).Should(Equal(suitePath))
		})

		Describe("a report recorded at some other path", func() {
			It("does not take the failures of a different package that happens to share the suite's trailing path components", func() {
				module := checkout("one")
				suiteDir(module, "dupB/x")
				suitePath := suiteDir(module, "dupA/x")
				Ω(forSuite(suitePath, recorded(filepath.Join(module, "dupB/x"), "Same Suite", "a")).Failures).Should(BeEmpty())
			})

			It("does not take the failures of a package of another checkout that shares only the trailing path components", func() {
				suitePath := suiteDir(checkout("one"), "dupA/x")
				Ω(forSuite(suitePath, recorded(filepath.Join(root, "ci", "proj", "dupB", "x"), "Same Suite", "a")).Failures).Should(BeEmpty())
			})

			It("takes the failures recorded in a second checkout of the module, even though that checkout still exists", func() {
				suitePath := suiteDir(checkout("one"), "dupA/x")
				other := suiteDir(checkout("two"), "dupA/x")
				Ω(leafTexts(forSuite(suitePath, recorded(other, "Same Suite", "a")))).Should(ConsistOf("a"))
			})

			It("takes the failures recorded on another machine", func() {
				suitePath := suiteDir(checkout("one"), "dupA/x")
				Ω(leafTexts(forSuite(suitePath, recorded("/home/runner/work/proj/dupA/x", "Same Suite", "a"), recorded("/home/runner/work/proj/dupB/x", "Same Suite", "b")))).Should(ConsistOf("a"))
			})

			It("takes the failures recorded in a checkout whose module directory is named differently, as a git worktree's is", func() {
				suitePath := suiteDir(checkout("one"), "dupA/x")
				Ω(leafTexts(forSuite(suitePath, recorded("/home/me/worktrees/feature/dupA/x", "Same Suite", "a")))).Should(ConsistOf("a"))
			})

			It("does not take the failures of a differently named module directory's package that has another description", func() {
				suitePath := suiteDir(checkout("one"), "x")
				Ω(focusfailures.ForSuite([]types.Report{recorded("/ci/proj/dupB/x", "Other Suite", "a")}, reportPath, suitePath, "X Suite").Failures).Should(BeEmpty())
			})

			It("takes the failures of a differently named module directory's package that has the same description", func() {
				suitePath := suiteDir(checkout("one"), "x")
				Ω(leafTexts(focusfailures.ForSuite([]types.Report{recorded("/ci/proj/dupB/x", "X Suite", "a")}, reportPath, suitePath, "X Suite"))).Should(ConsistOf("a"))
			})

			It("does not check the description when the module directory has the same name", func() {
				suitePath := suiteDir(checkout("one"), "x")
				Ω(leafTexts(focusfailures.ForSuite([]types.Report{recorded("/ci/proj/x", "Renamed Suite", "a")}, reportPath, suitePath, "X Suite"))).Should(ConsistOf("a"))
			})

			It("takes every entry from module directories that share one name, even a different one", func() {
				suitePath := suiteDir(checkout("one"), "dupA/x")
				Ω(leafTexts(forSuite(suitePath, recorded("/ci/feature/dupA/x", "Same Suite", "a"), recorded("/ci/feature/dupA/x", "Same Suite", "b")))).Should(ConsistOf("a", "b"))
			})

			It("keeps only the module named like the suite's when modules with different names share the suite's relative path", func() {
				suitePath := suiteDir(checkout("one"), "dupA/x")
				Ω(leafTexts(forSuite(suitePath, recorded("/ci/proj/dupA/x", "Same Suite", "a"), recorded("/ci/other/dupA/x", "Same Suite", "b")))).Should(ConsistOf("a"))
			})

			It("takes no failures when modules with different names share the suite's relative path and none is named like the suite's", func() {
				suitePath := suiteDir(checkout("one"), "dupA/x")
				Ω(forSuite(suitePath, recorded("/ci/first/dupA/x", "Same Suite", "a"), recorded("/ci/second/dupA/x", "Same Suite", "b")).Failures).Should(BeEmpty())
			})

			It("does not match a root package by anything but the module directory's name", func() {
				module := checkout("one")
				Ω(forSuite(module, recorded("/home/me/worktrees/feature", "Same Suite", "a")).Failures).Should(BeEmpty())
			})

			It("compares whole path components, not the ends of names", func() {
				suitePath := suiteDir(checkout("one"), "dupA/x")
				Ω(forSuite(suitePath, recorded("/home/runner/work/proj/dupA/xx", "Same Suite", "a"), recorded("/home/runner/work/proj/bigdupA/x", "Same Suite", "b")).Failures).Should(BeEmpty())
			})

			It("takes the failures of every matching entry", func() {
				suitePath := suiteDir(checkout("one"), "dupA/x")
				other := suiteDir(checkout("two"), "dupA/x")
				suite := forSuite(suitePath, recorded(other, "Same Suite", "a"), recorded("/home/runner/work/proj/dupA/x", "Same Suite", "b"), recorded("/home/runner/work/proj/dupB/x", "Same Suite", "c"))
				Ω(leafTexts(suite)).Should(ConsistOf("a", "b"))
			})

			It("prefers the entries recorded at the suite's own path to all others", func() {
				suitePath := suiteDir(checkout("one"), "dupA/x")
				other := suiteDir(checkout("two"), "dupA/x")
				Ω(leafTexts(forSuite(suitePath, recorded(other, "Same Suite", "other"), recorded(suitePath, "Same Suite", "here")))).Should(ConsistOf("here"))
			})

			It("matches by the module directory's name for a suite in the module's root package", func() {
				module := checkout("one")
				suite := forSuite(module,
					recorded(suiteDir(checkout("two"), "."), "Same Suite", "a"),
					recorded("/home/runner/work/proj", "Same Suite", "b"),
					recorded("/home/runner/work/proj/sub", "Same Suite", "c"),
					recorded("/home/runner/work/other", "Same Suite", "d"),
				)
				Ω(leafTexts(suite)).Should(ConsistOf("a", "b"))
			})

			It("does not match when no go.mod sits above the suite", func() {
				suitePath := suiteDir(root, "bare/dupA/x")
				Ω(forSuite(suitePath, recorded("/home/runner/work/bare/dupA/x", "Same Suite", "a")).Failures).Should(BeEmpty())
			})

			It("uses the nearest go.mod", func() {
				outer := checkout("one")
				inner := suiteDir(outer, "nested")
				Ω(os.WriteFile(filepath.Join(inner, "go.mod"), []byte("module example.com/nested\n"), 0644)).Should(Succeed())
				suitePath := suiteDir(inner, "x")
				suite := forSuite(suitePath, recorded("/home/runner/work/nested/x", "Same Suite", "a"), recorded("/home/runner/work/proj/x", "Same Suite", "b"))
				Ω(leafTexts(suite)).Should(ConsistOf("a"))
			})
		})

		Describe("when the suite never ran", func() {
			var didNotRun types.Report

			BeforeEach(func() {
				didNotRun = types.Report{SuiteSucceeded: false, SpecialSuiteFailureReasons: []string{"Failed to compile x:\n\n./x_test.go:9:2: undefined: nope"}}
			})

			It("counts every spec as a failure when the report was recorded at the suite's own path", func() {
				suitePath := suiteDir(checkout("one"), "dupA/x")
				didNotRun.SuitePath = suitePath
				suite := forSuite(suitePath, didNotRun)
				Ω(suite.WholeSuite).Should(Equal(`--focus-failures: suite "Same Suite" did not run in ` + reportPath + ` (Failed to compile x), so every spec in it counts as a failure`))
			})

			It("counts every spec as a failure when the report was recorded in another checkout, though the entry has no suite description", func() {
				suitePath := suiteDir(checkout("one"), "dupA/x")
				didNotRun.SuitePath = "/home/runner/work/proj/dupA/x"
				Ω(forSuite(suitePath, didNotRun).WholeSuite).Should(ContainSubstring(`suite "Same Suite" did not run in`))
			})

			It("does not count every spec as a failure when the entry is for a different package", func() {
				suitePath := suiteDir(checkout("one"), "dupA/x")
				didNotRun.SuitePath = "/home/runner/work/proj/dupB/x"
				Ω(forSuite(suitePath, didNotRun).WholeSuite).Should(BeEmpty())
			})

			It("summarizes each reason by its first line, without a trailing colon", func() {
				suitePath := suiteDir(checkout("one"), "x")
				didNotRun.SuitePath = suitePath
				didNotRun.SpecialSuiteFailureReasons = []string{"Suite did not run because the timeout elapsed", "Failed to compile x:\noutput"}
				Ω(forSuite(suitePath, didNotRun).WholeSuite).Should(ContainSubstring(" (Suite did not run because the timeout elapsed, Failed to compile x), "))
			})

			It("leaves out the parentheses when the report gives no reason", func() {
				suitePath := suiteDir(checkout("one"), "x")
				didNotRun.SuitePath = suitePath
				didNotRun.SpecialSuiteFailureReasons = nil
				Ω(forSuite(suitePath, didNotRun).WholeSuite).Should(HaveSuffix(reportPath + ", so every spec in it counts as a failure"))
			})
		})
	})

	Describe("Load", func() {
		var dir string

		BeforeEach(func() {
			dir = GinkgoT().TempDir()
		})

		It("returns nothing when --focus-failures is not set", func() {
			Ω(focusfailures.Load("", dir, "Suite")).Should(BeNil())
		})

		It("loads the failures a JSON report recorded for the suite", func() {
			reportPath := filepath.Join(dir, "report.json")
			reports := []types.Report{{
				SuitePath:        dir,
				SuiteDescription: "Suite",
				SpecReports: types.SpecReports{
					{ContainerHierarchyTexts: []string{"Books"}, LeafNodeType: types.NodeTypeIt, LeafNodeText: "are long", State: types.SpecStatePanicked},
					{ContainerHierarchyTexts: []string{"Books"}, LeafNodeType: types.NodeTypeIt, LeafNodeText: "are short", State: types.SpecStatePassed},
				},
			}}
			data, err := json.Marshal(reports)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(os.WriteFile(reportPath, data, 0644)).Should(Succeed())

			suite, err := focusfailures.Load(reportPath, dir, "Suite")
			Ω(err).ShouldNot(HaveOccurred())
			Ω(suite.Failures).Should(HaveLen(1))
			Ω(suite.Failures[0].SpecReport.LeafNodeText).Should(Equal("are long"))
			Ω(suite.Failures[0].SpecReport.State).Should(Equal(types.SpecStatePanicked))
		})

		It("errors when the report does not exist", func() {
			_, err := focusfailures.Load(filepath.Join(dir, "missing.json"), dir, "Suite")
			Ω(err).Should(MatchError(ContainSubstring("--focus-failures could not read its report")))
			Ω(err).Should(MatchError(ContainSubstring("missing.json")))
		})

		It("errors when the report is not a JSON report", func() {
			reportPath := filepath.Join(dir, "report.json")
			Ω(os.WriteFile(reportPath, []byte("<xml/>"), 0644)).Should(Succeed())
			_, err := focusfailures.Load(reportPath, dir, "Suite")
			Ω(err).Should(MatchError(ContainSubstring("--focus-failures could not parse its report")))
		})
	})
})
