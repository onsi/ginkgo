package types_test

import (
	"github.com/onsi/ginkgo/v2/internal/planname"
	"github.com/onsi/ginkgo/v2/types"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Plan flag scopes", func() {
	It("classifies every flag in the run command's flag set", func() {
		unclassified := []string{}
		for name, scope := range types.RunCommandFlagScopes() {
			if scope == "unclassified" {
				unclassified = append(unclassified, name)
			}
		}
		Ω(unclassified).Should(BeEmpty(), "give each of these flags a configScope where it is declared")
	})

	DescribeTable("places flags",
		func(name string, scope string) {
			Ω(types.RunCommandFlagScopes()).Should(HaveKeyWithValue(name, scope))
		},
		Entry("filters", "focus", "entry"),
		Entry("output", "v", "entry"),
		Entry("exec", "exec", "entry"),
		Entry("a deprecated spelling shares its flag's scope", "failFast", "entry"),
		Entry("the report flags", "json-report", "run"),
		Entry("a deprecated report spelling", "reportFile", "run"),
		Entry("output-dir", "output-dir", "run"),
		Entry("timeout", "timeout", "run"),
		Entry("keep-going", "keep-going", "run"),
		Entry("a deprecated keep-going spelling", "keepGoing", "run"),
		Entry("compilers", "compilers", "run"),
		Entry("go build flags", "race", "run"),
		Entry("go run flags", "cpuprofile", "run"),
		Entry("recurse", "r", "refused"),
		Entry("p", "p", "refused"),
		Entry("procs", "procs", "refused"),
		Entry("nodes", "nodes", "refused"),
		Entry("fd", "fd", "refused"),
		Entry("the plan flag", planname.Noun, "typed-only"),
		Entry("the plan scale flag", planname.ScaleFlag[1:], "typed-only"),
	)
})

var _ = Describe("ApplyPlanLayers", func() {
	var (
		suiteConfig    types.SuiteConfig
		reporterConfig types.ReporterConfig
		cliConfig      types.CLIConfig
		goFlagsConfig  types.GoFlagsConfig
		flags          types.GinkgoFlagSet
	)

	// typing parses the typed flags, as the run command does before it applies layers
	typing := func(args ...string) {
		GinkgoHelper()
		var err error
		flags, err = types.BuildRunCommandFlagSet(&suiteConfig, &reporterConfig, &cliConfig, &goFlagsConfig)
		Ω(err).ShouldNot(HaveOccurred())
		_, err = flags.Parse(args)
		Ω(err).ShouldNot(HaveOccurred())
	}

	BeforeEach(func() {
		suiteConfig, reporterConfig, cliConfig, goFlagsConfig = types.NewDefaultSuiteConfig(), types.NewDefaultReporterConfig(), types.NewDefaultCLIConfig(), types.NewDefaultGoFlagsConfig()
		typing()
	})

	It("leaves everything alone when there are no layers", func() {
		Ω(flags.ApplyPlanLayers(nil)).Should(Succeed())
		Ω(suiteConfig).Should(Equal(types.NewDefaultSuiteConfig()))
		Ω(cliConfig).Should(Equal(types.NewDefaultCLIConfig()))
	})

	It("splits a string layer with the --exec rules, keeping a quoted word whole", func() {
		Ω(flags.ApplyPlanLayers([]types.PlanFlagLayer{{Name: "plan", Flags: "--randomize-all --label-filter '!slow && !flaky' -v"}})).Should(Succeed())
		Ω(suiteConfig.RandomizeAllSpecs).Should(BeTrue())
		Ω(suiteConfig.LabelFilter).Should(Equal("!slow && !flaky"))
		Ω(reporterConfig.Verbose).Should(BeTrue())
	})

	It("takes an array layer verbatim", func() {
		Ω(flags.ApplyPlanLayers([]types.PlanFlagLayer{{Name: "plan", Args: []string{"--label-filter", "a b", "--focus=x y"}}})).Should(Succeed())
		Ω(suiteConfig.LabelFilter).Should(Equal("a b"))
		Ω(suiteConfig.FocusStrings).Should(Equal([]string{"x y"}))
	})

	It("lets the last layer that sets a flag win, and replaces a list whole", func() {
		Ω(flags.ApplyPlanLayers([]types.PlanFlagLayer{
			{Name: "parent", Flags: "--focus=a --focus=b --seed=3 --timeout=1m"},
			{Name: "child", Flags: "--focus=c"},
			{Name: "entry", Flags: "--seed=5", Entry: true},
		})).Should(Succeed())
		Ω(suiteConfig.FocusStrings).Should(Equal([]string{"c"}))
		Ω(suiteConfig.RandomSeed).Should(BeNumerically("==", 5))
		Ω(suiteConfig.Timeout.String()).Should(Equal("1m0s"))
	})

	It("accumulates a repeated list flag within a layer", func() {
		Ω(flags.ApplyPlanLayers([]types.PlanFlagLayer{{Name: "plan", Flags: "--focus=a --focus=b"}})).Should(Succeed())
		Ω(suiteConfig.FocusStrings).Should(Equal([]string{"a", "b"}))
	})

	It("counts --flag=false as setting the flag", func() {
		Ω(flags.ApplyPlanLayers([]types.PlanFlagLayer{
			{Name: "parent", Flags: "--race --randomize-all"},
			{Name: "child", Flags: "--race=false"},
		})).Should(Succeed())
		Ω(goFlagsConfig.Race).Should(BeFalse())
		Ω(suiteConfig.RandomizeAllSpecs).Should(BeTrue())
		Ω(flags.WasSet("race")).Should(BeTrue())
	})

	It("lets typed flags win over every layer", func() {
		typing("--focus=typed", "--race=false", "--no-color")
		Ω(flags.ApplyPlanLayers([]types.PlanFlagLayer{{Name: "plan", Flags: "--focus=plan --race --randomize-all"}})).Should(Succeed())
		Ω(suiteConfig.FocusStrings).Should(Equal([]string{"typed"}))
		Ω(goFlagsConfig.Race).Should(BeFalse())
		Ω(suiteConfig.RandomizeAllSpecs).Should(BeTrue())
		Ω(reporterConfig.NoColor).Should(BeTrue())
	})

	It("reports the flags a layer set as set, and no others", func() {
		Ω(flags.ApplyPlanLayers([]types.PlanFlagLayer{{Name: "plan", Flags: "--seed=17 --succinct"}})).Should(Succeed())
		Ω(flags.WasSet("seed")).Should(BeTrue())
		Ω(flags.WasSet("succinct")).Should(BeTrue())
		Ω(flags.WasSet("focus")).Should(BeFalse())
	})

	It("accepts a deprecated spelling, which sets the same flag", func() {
		Ω(flags.ApplyPlanLayers([]types.PlanFlagLayer{{Name: "plan", Flags: "--keepGoing --failFast"}})).Should(Succeed())
		Ω(cliConfig.KeepGoing).Should(BeTrue())
		Ω(suiteConfig.FailFast).Should(BeTrue())
	})

	Describe("scopes", func() {
		It("allows run-wide flags at plan level", func() {
			Ω(flags.ApplyPlanLayers([]types.PlanFlagLayer{{Name: "plan", Flags: "--race --json-report=r.json --keep-going --compilers=2 --tags=x"}})).Should(Succeed())
			Ω(goFlagsConfig.Race).Should(BeTrue())
			Ω(cliConfig.NumCompilers).Should(Equal(2))
		})

		DescribeTable("refuses run-wide flags in an entry's flags, naming the flag",
			func(words string, named string) {
				err := flags.ApplyPlanLayers([]types.PlanFlagLayer{{Name: "entry 1", Flags: words, Entry: true}})
				Ω(err).Should(MatchError(And(ContainSubstring("entry 1"), ContainSubstring(named), ContainSubstring("whole run"))))
			},
			Entry("race", "--race", "--race"),
			Entry("a report flag", "--json-report=x.json", "--json-report"),
			Entry("a deprecated spelling", "--keepGoing", "--keepGoing"),
			Entry("a deprecated report spelling", "--reportFile=x.xml", "--reportFile"),
			Entry("timeout", "--timeout=1m", "--timeout"),
			Entry("a go run flag", "--cpuprofile=cpu.out", "--cpuprofile"),
			Entry("compilers", "--compilers=2", "--compilers"),
		)

		It("allows entry-scoped flags in an entry's flags", func() {
			Ω(flags.ApplyPlanLayers([]types.PlanFlagLayer{{Name: "entry 1", Flags: "--focus=x --exec=sudo -v", Entry: true}})).Should(Succeed())
		})

		DescribeTable("refuses the flags a plan cannot use, in a layer",
			func(words string, named string) {
				err := flags.ApplyPlanLayers([]types.PlanFlagLayer{{Name: "plan \"x\"", Flags: words}})
				Ω(err).Should(MatchError(And(ContainSubstring(`plan "x"`), ContainSubstring(named), ContainSubstring("cannot be used with -plan"))))
			},
			Entry("-r", "-r", "-r"),
			Entry("-p", "-p", "-p"),
			Entry("--procs", "--procs=4", "--procs"),
			Entry("--nodes", "--nodes=4", "--nodes"),
			Entry("--fd", "--fd", "--fd"),
		)

		DescribeTable("refuses the flags a plan cannot use, when typed",
			func(typed string, named string) {
				typing(typed)
				Ω(flags.ApplyPlanLayers(nil)).Should(MatchError(And(ContainSubstring(named), ContainSubstring("cannot be used with -plan"))))
			},
			Entry("-r", "-r", "-r"),
			Entry("-p", "-p", "-p"),
			Entry("--procs", "--procs=4", "--procs"),
			Entry("--nodes", "--nodes=4", "--nodes"),
			Entry("--fd", "--fd", "--fd"),
		)

		It("allows -plan and -plan-proc-scale only when typed", func() {
			typing("-plan=x", "-plan-proc-scale=fit")
			Ω(flags.ApplyPlanLayers(nil)).Should(Succeed())
			Ω(flags.Lookup(planname.Noun).Value.String()).Should(Equal("x"))
			Ω(flags.Lookup(planname.ScaleFlag[1:]).Value.String()).Should(Equal("fit"))

			Ω(flags.ApplyPlanLayers([]types.PlanFlagLayer{{Name: "plan", Flags: "-plan=y"}})).Should(MatchError(ContainSubstring("can only be typed")))
			Ω(flags.ApplyPlanLayers([]types.PlanFlagLayer{{Name: "plan", Flags: "-plan-proc-scale=2"}})).Should(MatchError(ContainSubstring("can only be typed")))
		})
	})

	Describe("malformed layers", func() {
		It("rejects a positional word", func() {
			Ω(flags.ApplyPlanLayers([]types.PlanFlagLayer{{Name: "plan", Flags: "--race ./pkg"}})).Should(MatchError(ContainSubstring(`only hold flags, but found "./pkg"`)))
			Ω(flags.ApplyPlanLayers([]types.PlanFlagLayer{{Name: "plan", Args: []string{"./pkg"}}})).Should(MatchError(ContainSubstring("./pkg")))
		})

		It("rejects an unknown flag", func() {
			Ω(flags.ApplyPlanLayers([]types.PlanFlagLayer{{Name: "plan", Flags: "--nonsense"}})).Should(MatchError(And(ContainSubstring("plan"), ContainSubstring("nonsense"))))
		})

		It("rejects an unterminated quote", func() {
			Ω(flags.ApplyPlanLayers([]types.PlanFlagLayer{{Name: "plan", Flags: "--focus 'a"}})).Should(MatchError(ContainSubstring("unterminated")))
		})

		It("rejects a bad value", func() {
			Ω(flags.ApplyPlanLayers([]types.PlanFlagLayer{{Name: "plan", Flags: "--timeout=soon"}})).Should(HaveOccurred())
		})
	})
})
