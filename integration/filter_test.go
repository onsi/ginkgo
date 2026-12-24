package integration_test

import (
	"os/exec"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"

	. "github.com/onsi/ginkgo/v2/internal/test_helpers"
	"github.com/onsi/ginkgo/v2/types"
)

var _ = Describe("Filter", func() {
	BeforeEach(func() {
		fm.MountFixture("filter")
	})

	overrideTextFilters := func(config string) {
		fm.WriteFile("filter", "filter_suite_test.go", strings.Replace(
			fm.ContentOf("filter", "filter_suite_test.go"),
			`RunSpecs(t, "FilterFixture Suite", Label("TopLevelLabel"))`,
			`suiteConfig, _ := GinkgoConfiguration()
`+config+`
RunSpecs(t, "FilterFixture Suite", Label("TopLevelLabel"), suiteConfig)`, 1,
		))
	}

	It("honors the focus, skip, focus-file and skip-file flags", func() {
		session := startGinkgo(fm.PathTo("filter"),
			"--focus=dog", "--focus=fish",
			"--skip=cat",
			"--focus-file=sprocket", "--focus-file=widget:1-24", "--focus-file=_b:24-42",
			"--skip-file=_c",
			"--json-report=report.json",
			"--label-filter=TopLevelLabel && !SLOW && !(Feature: containsAny Alpha)",
		)
		Eventually(session).Should(gexec.Exit(0))
		specs := Reports(fm.LoadJSONReports("filter", "report.json")[0].SpecReports)

		passedSpecs := []string{
			"SprocketA dog fish",
			"SprocketB dog", "SprocketB dog fish",
			"WidgetA dog", "WidgetA dog fish",
			"WidgetB dog fish",
			// lines in _b > 24 are in --focus-file
			"More WidgetB dog", "More WidgetB dog fish",
		}

		skippedSpecs := []string{
			// nugget files are not in focus-file
			"NuggetA cat", "NuggetA dog", "NuggetA cat fish", "NuggetA dog fish",
			"NuggetB cat", "NuggetB dog", "NuggetB cat fish", "NuggetB dog fish",
			// cat is not in -focus
			"SprocketA cat", "SprocketB cat", "WidgetA cat", "WidgetB cat", "More WidgetB cat",
			// fish is in -focus but cat is in -skip
			"SprocketA cat fish", "SprocketB cat fish", "WidgetA cat fish", "WidgetB cat fish", "More WidgetB cat fish",
			// Tests with Feature:Alpha
			"WidgetB fish",
			// Tests labelled 'slow'
			"WidgetB dog",
			"SprocketB fish",
			// _c is in -skip-file
			"SprocketC cat", "SprocketC dog", "SprocketC cat fish", "SprocketC dog fish",
			// lines in widget > 24 are not in --focus-file
			"More WidgetA cat", "More WidgetA dog", "More WidgetA cat fish", "More WidgetA dog fish",
		}
		pendingSpecs := []string{
			"SprocketA pending dog",
		}

		Ω(specs).Should(HaveLen(len(passedSpecs) + len(skippedSpecs) + len(pendingSpecs)))

		for _, text := range passedSpecs {
			Ω(specs.FindByFullText(text)).Should(HavePassed(), text)
		}
		for _, text := range skippedSpecs {
			Ω(specs.FindByFullText(text)).Should(HaveBeenSkipped(), text)
		}
		for _, text := range pendingSpecs {
			Ω(specs.FindByFullText(text)).Should(BePending(), text)
		}
	})

	It("selects the spec whose body contains the line given to --focus-file", func() {
		// widget_a_test.go:21 is inside the body of It("dog fish"), below its declaration at line 20
		session := startGinkgo(fm.PathTo("filter"), "--focus-file=widget_a_test.go:21", "--json-report=report.json")
		Eventually(session).Should(gexec.Exit(0))
		specs := Reports(fm.LoadJSONReports("filter", "report.json")[0].SpecReports)
		Ω(specs.WithState(types.SpecStatePassed)).Should(HaveLen(1))
		Ω(specs.FindByFullText("WidgetA dog fish")).Should(HavePassed())
	})

	It("ignores empty filter flags", func() {
		session := startGinkgo(fm.PathTo("filter"),
			"--focus=", "--skip=",
			"--json-report=report.json",
		)
		Eventually(session).Should(gexec.Exit(0))
		specs := Reports(fm.LoadJSONReports("filter", "report.json")[0].SpecReports)
		for _, spec := range specs {
			Ω(spec).Should(SatisfyAny(HavePassed(), BePending()))
		}
	})

	DescribeTable("should reject invalid text filters before running the suite", func(args []string, config string, heading string, flags ...string) {
		if config != "" {
			overrideTextFilters(config)
		}
		fm.AppendToFile("filter", "filter_suite_test.go", `
var _ = BeforeSuite(func() { println("FILTER_SUITE_BODY_RAN") })
`)
		session := startGinkgo(fm.PathTo("filter"), append(args, "--no-color")...)
		Eventually(session).Should(gexec.Exit(1))
		output := string(session.Out.Contents()) + string(session.Err.Contents())
		Ω(output).ShouldNot(ContainSubstring("panic:"))
		Ω(output).Should(ContainSubstring("Ginkgo detected configuration issues:"))
		Ω(output).Should(ContainSubstring("RE2"))
		Ω(output).ShouldNot(ContainSubstring("FILTER_SUITE_BODY_RAN"))
		Ω(strings.Count(output, heading)).Should(Equal(len(flags)))
		for _, flag := range flags {
			Ω(output).Should(ContainSubstring("The regular expression provided to " + flag + " is invalid."))
		}
	},
		Entry("with an invalid focus regexp", []string{"--focus=["}, "", "Invalid Focus/Skip Regular Expression", "--focus"),
		Entry("with a Perl lookahead focus regexp", []string{"--focus=(?=foo)"}, "", "Invalid Focus/Skip Regular Expression", "--focus"),
		Entry("with an invalid skip regexp", []string{"--skip=(a"}, "", "Invalid Focus/Skip Regular Expression", "--skip"),
		Entry("with invalid focus and skip regexps", []string{"--focus=[", "--skip=["}, "", "Invalid Focus/Skip Regular Expression", "--focus", "--skip"),
		Entry("with an invalid programmatic focus regexp", []string{}, `suiteConfig.FocusStrings = []string{"["}`, "Invalid Focus/Skip Regular Expression", "--focus"),
		Entry("with an invalid programmatic skip regexp", []string{}, `suiteConfig.SkipStrings = []string{"["}`, "Invalid Focus/Skip Regular Expression", "--skip"),
	)

	It("should reject an invalid regexp passed to go test -ginkgo.skip", func() {
		cmd := exec.Command("go", "test", "-ginkgo.skip=(a", "-ginkgo.no-color")
		cmd.Dir = fm.PathTo("filter")
		session := startFixture(cmd)
		Eventually(session).Should(gexec.Exit(1))
		output := string(session.Out.Contents()) + string(session.Err.Contents())
		Ω(output).ShouldNot(ContainSubstring("panic:"))
		Ω(output).Should(ContainSubstring("Invalid Focus/Skip Regular Expression"))
		Ω(output).Should(ContainSubstring("The regular expression provided to --skip is invalid."))
		Ω(output).Should(ContainSubstring("RE2"))
	})

	DescribeTable("should reject invalid file filter regexps", func(flag string) {
		session := startGinkgo(fm.PathTo("filter"), flag+"=[", "--no-color")
		Eventually(session).Should(gexec.Exit(1))
		output := string(session.Out.Contents()) + string(session.Err.Contents())
		Ω(output).ShouldNot(ContainSubstring("panic:"))
		Ω(output).Should(MatchRegexp(`(?m)^Invalid File Filter Regular Expression$`))
		Ω(output).Should(ContainSubstring(`The provided file filter: "[" included an invalid regular expression.`))
		Ω(output).Should(ContainSubstring("RE2"))
		Ω(output).Should(ContainSubstring("#location-based-filtering"))
		Ω(output).ShouldNot(MatchRegexp(`(?m)^error parsing regexp`))
	},
		Entry("--focus-file", "--focus-file"),
		Entry("--skip-file", "--skip-file"),
	)

	It("should preserve regexp semantics across repeated text filters", func() {
		session := startGinkgo(fm.PathTo("filter"),
			"--focus=(dog", "--focus=fish)",
			"--skip=(cat", "--skip=fish)",
			"--json-report=report.json",
		)
		Eventually(session).Should(gexec.Exit(0))
		specs := Reports(fm.LoadJSONReports("filter", "report.json")[0].SpecReports)
		for _, spec := range specs {
			if spec.LeafNodeText == "dog" {
				Ω(spec).Should(HavePassed())
			} else {
				Ω(spec).Should(SatisfyAny(HaveBeenSkipped(), BePending()))
			}
		}
	})

	It("should allow suites to override invalid text filters", func() {
		overrideTextFilters(`suiteConfig.FocusStrings = []string{"dog"}
suiteConfig.SkipStrings = []string{"cat"}`)
		session := startGinkgo(fm.PathTo("filter"),
			"--focus=[", "--skip=[",
			"--json-report=report.json",
		)
		Eventually(session).Should(gexec.Exit(0))
		specs := Reports(fm.LoadJSONReports("filter", "report.json")[0].SpecReports)
		for _, spec := range specs {
			if strings.Contains(spec.LeafNodeText, "dog") && spec.LeafNodeText != "pending dog" {
				Ω(spec).Should(HavePassed())
			} else {
				Ω(spec).Should(SatisfyAny(HaveBeenSkipped(), BePending()))
			}
		}
	})

	It("errors if the file-filter format is wrong", func() {
		session := startGinkgo(fm.PathTo("filter"), "--focus-file=foo:bar", "--skip-file=")
		Eventually(session).Should(gexec.Exit(1))
		Ω(session).Should(gbytes.Say("Invalid File Filter"))
		Ω(session).Should(gbytes.Say("Invalid File Filter"))
	})

	Describe("Listing labels", func() {
		BeforeEach(func() {
			fm.MountFixture("labels")
		})

		It("can list labels", func() {
			session := startGinkgo(fm.TmpDir, "labels", "-r")
			Eventually(session).Should(gexec.Exit(0))
			Ω(session).Should(gbytes.Say(`filter: \["Feature:Alpha", "Feature:Beta", "TopLevelLabel", "slow"\]`))
			Ω(session).Should(gbytes.Say(`labels: \["beluga", "bird", "cat", "chicken", "cow", "dog", "giraffe", "koala", "monkey", "otter", "owl", "panda"\]`))
			Ω(session).Should(gbytes.Say(`mixedpkg: \["external", "internal"\]`))
			Ω(session).Should(gbytes.Say(`nolabels: No labels found`))
			Ω(session).Should(gbytes.Say(`onepkg: \["beluga", "bird", "cat", "chicken", "cow", "dog", "giraffe", "koala", "monkey", "otter", "owl", "panda"\]`))
		})
	})

	Describe("Semantic Version Filtering", func() {
		BeforeEach(func() {
			fm.MountFixture("semver")
		})

		It("filters specs based on semantic version constraints", func() {
			session := startGinkgo(filepath.Join(fm.TmpDir, "semver"),
				"--sem-ver-filter=2.2.0, ComponentA=2.5.0",
				"--json-report=report.json",
			)
			Eventually(session).Should(gexec.Exit(0))
			specs := Reports(fm.LoadJSONReports("semver", "report.json")[0].SpecReports)
			passedSpecs := []string{
				"should run without constraints",
				"should run with version in range [2.0.0, ~)",
				"should run with version in range [2.0.0, 3.0.0)",
				"should run with version in range [2.0.0, 4.0.0)",
				"should run with version in range [2.0.0, 5.0.0)",
				"should run with ComponentA in range [2.0.0, ~)",
				"should run with ComponentA in range [2.0.0, 3.0.0)",
				"should run with ComponentA in range [2.0.0, 4.0.0)",
				"should run with ComponentA in range [2.0.0, 5.0.0)",
				"should run with a mixed of component-specific and non-component constraints",
				"should inherit container constraint",
				"should narrow down the constraint",
				"shouldn't expand the constraint",
				"should inherit container component-specific constraint",
				"should narrow down the component-specific constraint",
				"shouldn't expand the component-specific constraint",
				"should inherit container constraints and a new component-specific constraint",
				"should run without constraints by table driven",
				"should run with version in range [2.0.0, ~) by table driven",
				"should run with ComponentA in range [2.0.0, ~) by table driven",
				"should run with mixed constraints by table driven",
			}
			skippedSpecs := []string{
				"shouldn't run with version in a conflict range",
				"shouldn't run with ComponentA in a conflict range",
				"shouldn't run with a mixed of component-specific and non-component conflict constraints",
				"shouldn't combine with a conflict constraint",
				"shouldn't combine with a component-specific conflict constraint",
				"shouldn't run with version in a conflict range by table driven",
				"shouldn't run with ComponentA in a conflict range by table driven",
			}
			Ω(specs).Should(HaveLen(len(passedSpecs) + len(skippedSpecs)))
			for _, passed := range passedSpecs {
				Ω(specs.Find(passed)).Should(HavePassed(), passed)
			}
			for _, skipped := range skippedSpecs {
				Ω(specs.Find(skipped)).Should(HaveBeenSkipped(), skipped)
			}
		})

		It("filters specs with hierarchy based on semantic version constraints", func() {
			session := startGinkgo(filepath.Join(fm.TmpDir, "semver", "spechierarchy"),
				"--sem-ver-filter=2.2.0, compA=12.0.0",
				"--json-report=report.json",
			)
			Eventually(session).Should(gexec.Exit(0))
			specs := Reports(fm.LoadJSONReports(filepath.Join("semver", "spechierarchy"), "report.json")[0].SpecReports)
			passedSpecs := []string{
				"should inherit spec constraint",
				"should integrate with component constraint",
			}
			skippedSpecs := []string{
				"should narrow down spec constraint",
			}
			Ω(specs).Should(HaveLen(len(passedSpecs) + len(skippedSpecs)))
			for _, passed := range passedSpecs {
				Ω(specs.Find(passed)).Should(HavePassed())
			}
			for _, skipped := range skippedSpecs {
				Ω(specs.Find(skipped)).Should(HaveBeenSkipped())
			}
		})
	})
})
