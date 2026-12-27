package types_test

import (
	"strings"
	"time"

	"github.com/onsi/ginkgo/v2/internal/planlayers"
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
		Ω(unclassified).Should(BeEmpty(), "give each of these flags a planScope where it is declared")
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
		Entry("execution-trace, whose one file every suite would write", "execution-trace", "refused"),
		Entry("the plan flag", "plan", "typed-only"),
		Entry("the plan scale flag", "plan-proc-scale", "typed-only"),
		Entry("the plan output interval", "plan-output-interval", "run"),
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

	applyLayers := func(layers []planlayers.Layer) error {
		return planlayers.Apply(flags, layers)
	}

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
		Ω(applyLayers(nil)).Should(Succeed())
		expected := types.NewDefaultSuiteConfig()
		expected.RandomSeed = suiteConfig.RandomSeed
		Ω(suiteConfig).Should(Equal(expected))
		Ω(cliConfig).Should(Equal(types.NewDefaultCLIConfig()))
	})

	It("lists the typed flags in the order typed, leaving out the ones that choose a plan", func() {
		typing("-plan=ci", "-plan-proc-scale=fit", "--focus=a", "--focus=b b", "-v", "--race=false", "--label-filter=!x && !y", "--repeat=2")
		Ω(planlayers.Typed(flags)).Should(Equal([]string{"--focus=a", `--focus="b b"`, "-v", "--race=false", `--label-filter="!x && !y"`, "--repeat=2"}))
		typing()
		Ω(planlayers.Typed(flags)).Should(BeEmpty())
	})

	It("lists a typed flag as it was typed, and once at its last value unless it is a list", func() {
		typing("--timeout=15m", "--repeat=1", "--output-dir", "out", "--repeat=2", "--skip=a", "--skip=b")
		Ω(planlayers.Typed(flags)).Should(Equal([]string{"--timeout=15m", "--output-dir=out", "--repeat=2", "--skip=a", "--skip=b"}))
	})

	It("describes the flags of layers once each, at the value that wins, with a value that holds a space in quotes", func() {
		layers := []planlayers.Layer{
			{Name: "parent", Args: []string{"--timeout=8m", "--json-report=a.json", "--label-filter", "!a && !b", "--focus=x", "--race"}},
			{Name: "child", Args: []string{"--timeout=15m", "--json-report=b.json", "--focus=y y", "--race=false", "-v"}},
		}
		Ω(planlayers.Describe(flags, layers)).Should(Equal([]string{`--label-filter="!a && !b"`, "--timeout=15m", "--json-report=b.json", `--focus="y y"`, "--race=false", "-v"}))
		Ω(planlayers.Describe(flags, layers[:1])).Should(Equal([]string{"--timeout=8m", "--json-report=a.json", `--label-filter="!a && !b"`, "--focus=x", "--race"}))
		Ω(planlayers.Describe(flags, nil)).Should(BeEmpty())
		Ω(planlayers.Describe(flags, []planlayers.Layer{{Name: "bad", Args: []string{"--nonesuch"}}})).Should(BeNil())
	})

	It("describes the flags of layers as the file spelled them, in the order the layers give them", func() {
		layers := []planlayers.Layer{
			{Name: "parent", Args: []string{"--timeout=90s", "--seed=7", "--grace-period", "1m0s"}},
			{Name: "child", Args: []string{"--slow-spec-threshold=1500ms", "--race", "--focus=a", "--focus=b"}},
		}
		Ω(planlayers.Describe(flags, layers)).Should(Equal([]string{"--timeout=90s", "--seed=7", "--grace-period=1m0s", "--slow-spec-threshold=1500ms", "--race", "--focus=a", "--focus=b"}))
	})

	It("leaves out a flag that was typed, as the typed value replaces it, and keeps a flag that was not", func() {
		typing("--output-dir=b", "--focus=c", "--timeout=10m")
		layers := []planlayers.Layer{
			{Name: "parent", Args: []string{"--output-dir=a", "--focus=x", "--focus=y", "--repeat=2"}},
			{Name: "child", Args: []string{"--timeout=15m", "--label-filter=slow", "--output-dir=a2"}},
		}
		Ω(planlayers.Describe(flags, layers)).Should(Equal([]string{"--repeat=2", "--label-filter=slow"}))
		Ω(planlayers.Typed(flags)).Should(Equal([]string{"--output-dir=b", "--focus=c", "--timeout=10m"}))
		Ω(planlayers.Describe(flags, layers[:1])).Should(Equal([]string{"--repeat=2"}))
	})

	It("takes each element of a layer as one argument, a flag and its value as two", func() {
		Ω(applyLayers([]planlayers.Layer{{Name: "plan", Args: []string{"--randomize-all", "--label-filter", "!slow && !flaky", "--repeat=2", "-v"}}})).Should(Succeed())
		Ω(suiteConfig.RandomizeAllSpecs).Should(BeTrue())
		Ω(suiteConfig.LabelFilter).Should(Equal("!slow && !flaky"))
		Ω(cliConfig.Repeat).Should(Equal(2))
		Ω(reporterConfig.Verbose).Should(BeTrue())
	})

	It("takes an array layer verbatim", func() {
		Ω(applyLayers([]planlayers.Layer{{Name: "plan", Args: []string{"--label-filter", "a b", "--focus=x y"}}})).Should(Succeed())
		Ω(suiteConfig.LabelFilter).Should(Equal("a b"))
		Ω(suiteConfig.FocusStrings).Should(Equal([]string{"x y"}))
	})

	It("lets the last layer that sets a flag win, and replaces a list whole", func() {
		Ω(applyLayers([]planlayers.Layer{
			{Name: "parent", Args: []string{"--focus=a", "--focus=b", "--seed=3", "--timeout=1m"}},
			{Name: "child", Args: []string{"--focus=c"}},
			{Name: "entry", Args: []string{"--seed=5"}, Entry: true},
		})).Should(Succeed())
		Ω(suiteConfig.FocusStrings).Should(Equal([]string{"c"}))
		Ω(suiteConfig.RandomSeed).Should(BeNumerically("==", 5))
		Ω(suiteConfig.Timeout.String()).Should(Equal("1m0s"))
	})

	It("accumulates a repeated list flag within a layer", func() {
		Ω(applyLayers([]planlayers.Layer{{Name: "plan", Args: []string{"--focus=a", "--focus=b"}}})).Should(Succeed())
		Ω(suiteConfig.FocusStrings).Should(Equal([]string{"a", "b"}))
	})

	Describe("--gcflags, a list that an empty value clears", func() {
		layers := []planlayers.Layer{
			{Name: "parent", Args: []string{"--gcflags=x=-N", "--asmflags=all=-S"}},
			{Name: "child", Args: []string{"--gcflags=all=-race=false", "--gcflags=image/...=-N -l"}},
		}

		It("is replaced whole by the last layer that sets it, and shows every value", func() {
			Ω(applyLayers(layers)).Should(Succeed())
			Ω(goFlagsConfig.GCFlags).Should(Equal([]string{"all=-race=false", "image/...=-N -l"}))
			Ω(goFlagsConfig.ASMFlags).Should(Equal([]string{"all=-S"}))
			Ω(planlayers.Describe(flags, layers)).Should(Equal([]string{"--asmflags=all=-S", "--gcflags=all=-race=false", `--gcflags="image/...=-N -l"`}))
		})

		It("is replaced whole when typed, and shows every typed value", func() {
			typing("--gcflags=a=-l", "--gcflags=b=-l")
			Ω(applyLayers(layers)).Should(Succeed())
			Ω(goFlagsConfig.GCFlags).Should(Equal([]string{"a=-l", "b=-l"}))
			Ω(planlayers.Typed(flags)).Should(Equal([]string{"--gcflags=a=-l", "--gcflags=b=-l"}))
			Ω(planlayers.Describe(flags, layers)).Should(Equal([]string{"--asmflags=all=-S"}))
		})

		It("is cleared by an empty value, typed or in a later layer", func() {
			Ω(applyLayers(append(layers, planlayers.Layer{Name: "grandchild", Args: []string{"--gcflags="}}))).Should(Succeed())
			Ω(goFlagsConfig.GCFlags).Should(BeEmpty())
			typing("--gcflags=")
			Ω(applyLayers(layers)).Should(Succeed())
			Ω(goFlagsConfig.GCFlags).Should(BeEmpty())
			Ω(goFlagsConfig.ASMFlags).Should(Equal([]string{"all=-S"}))
		})
	})

	It("counts --flag=false as setting the flag", func() {
		Ω(applyLayers([]planlayers.Layer{
			{Name: "parent", Args: []string{"--race", "--randomize-all"}},
			{Name: "child", Args: []string{"--race=false"}},
		})).Should(Succeed())
		Ω(goFlagsConfig.Race).Should(BeFalse())
		Ω(suiteConfig.RandomizeAllSpecs).Should(BeTrue())
		Ω(flags.WasSet("race")).Should(BeTrue())
	})

	It("lets typed flags win over every layer", func() {
		typing("--focus=typed", "--race=false", "--no-color")
		Ω(applyLayers([]planlayers.Layer{{Name: "plan", Args: []string{"--focus=plan", "--race", "--randomize-all"}}})).Should(Succeed())
		Ω(suiteConfig.FocusStrings).Should(Equal([]string{"typed"}))
		Ω(goFlagsConfig.Race).Should(BeFalse())
		Ω(suiteConfig.RandomizeAllSpecs).Should(BeTrue())
		Ω(reporterConfig.NoColor).Should(BeTrue())
	})

	It("reports the flags a layer set as set, and no others", func() {
		Ω(applyLayers([]planlayers.Layer{{Name: "plan", Args: []string{"--seed=17", "--succinct"}}})).Should(Succeed())
		Ω(flags.WasSet("seed")).Should(BeTrue())
		Ω(flags.WasSet("succinct")).Should(BeTrue())
		Ω(flags.WasSet("focus")).Should(BeFalse())
	})

	It("layers afresh each time, forgetting what earlier layers set", func() {
		typing("--focus=typed")
		Ω(applyLayers([]planlayers.Layer{{Name: "entry 1", Args: []string{"--seed=17"}}})).Should(Succeed())
		Ω(applyLayers([]planlayers.Layer{{Name: "entry 2", Args: []string{"--succinct"}}})).Should(Succeed())
		Ω(flags.WasSet("seed")).Should(BeFalse())
		Ω(flags.WasSet("succinct")).Should(BeTrue())
		Ω(flags.WasSet("focus")).Should(BeTrue())
	})

	DescribeTable("refuses deprecated spellings in a plan, naming the replacement where there is one",
		func(words string, message string) {
			err := applyLayers([]planlayers.Layer{{Name: "plan", Args: strings.Fields(words)}})
			Ω(err).Should(MatchError(ContainSubstring(message)))
		},
		Entry("--keepGoing", "--keepGoing", "--keepGoing is a deprecated spelling; use --keep-going in plans"),
		Entry("--failFast", "--failFast", "--failFast is a deprecated spelling; use --fail-fast in plans"),
		Entry("--randomizeAllSpecs", "--randomizeAllSpecs", "use --randomize-all"),
		Entry("--reportFile", "--reportFile=x.xml", "use --junit-report"),
		Entry("--outputdir", "--outputdir=out", "use --output-dir"),
		Entry("--noColor", "--noColor", "use --no-color"),
		Entry("--skipPackage", "--skipPackage=x", "use --skip-package"),
		Entry("--progress, which was removed", "--progress", "--progress is a deprecated or removed flag"),
		Entry("--stream, which was removed", "--stream", "--stream is a deprecated or removed flag"),
		Entry("--slowSpecThreshold, which was removed", "--slowSpecThreshold=5", "--slowSpecThreshold is a deprecated or removed flag"),
		Entry("--slow-spec-threshold, which was removed", "--slow-spec-threshold=5s", "--slow-spec-threshold is a deprecated or removed flag"),
	)

	It("still accepts a deprecated spelling when typed", func() {
		typing("--failFast", "--keepGoing")
		Ω(applyLayers(nil)).Should(Succeed())
		Ω(suiteConfig.FailFast).Should(BeTrue())
		Ω(cliConfig.KeepGoing).Should(BeTrue())
	})

	It("leaves --exec to split its own value", func() {
		Ω(applyLayers([]planlayers.Layer{{Name: "plan", Args: []string{"--exec", "sudo -E", "--race"}}})).Should(Succeed())
		Ω(cliConfig.Exec).Should(Equal("sudo -E"))
		Ω(applyLayers([]planlayers.Layer{{Name: "plan", Args: []string{"--exec=ssh 'my host'"}}})).Should(Succeed())
		Ω(cliConfig.Exec).Should(Equal("ssh 'my host'"))
	})

	Describe("scopes", func() {
		It("allows run-wide flags at plan level", func() {
			Ω(applyLayers([]planlayers.Layer{{Name: "plan", Args: []string{"--race", "--json-report=r.json", "--keep-going", "--compilers=2", "--tags=x"}}})).Should(Succeed())
			Ω(goFlagsConfig.Race).Should(BeTrue())
			Ω(cliConfig.NumCompilers).Should(Equal(2))
		})

		It("takes --plan-output-interval from a plan's flags, as a list element, and defaults it to 10s", func() {
			Ω(applyLayers(nil)).Should(Succeed())
			Ω(cliConfig.PlanOutputInterval).Should(Equal(10 * time.Second))
			Ω(applyLayers([]planlayers.Layer{{Name: "plan", Args: []string{"--plan-output-interval=200ms"}}})).Should(Succeed())
			Ω(cliConfig.PlanOutputInterval).Should(Equal(200 * time.Millisecond))
		})

		DescribeTable("refuses run-wide flags in an entry's flags, naming the flag",
			func(words string, named string) {
				err := applyLayers([]planlayers.Layer{{Name: "entry 1", Args: strings.Fields(words), Entry: true}})
				Ω(err).Should(MatchError(And(ContainSubstring("entry 1"), ContainSubstring(named), ContainSubstring("whole run"))))
			},
			Entry("race", "--race", "--race"),
			Entry("a report flag", "--json-report=x.json", "--json-report"),
			Entry("timeout", "--timeout=1m", "--timeout"),
			Entry("a go run flag", "--cpuprofile=cpu.out", "--cpuprofile"),
			Entry("compilers", "--compilers=2", "--compilers"),
			Entry("plan-output-interval", "--plan-output-interval=1s", "--plan-output-interval"),
		)

		It("allows entry-scoped flags in an entry's flags", func() {
			Ω(applyLayers([]planlayers.Layer{{Name: "entry 1", Args: []string{"--focus=x", "--exec=sudo", "-v"}, Entry: true}})).Should(Succeed())
		})

		DescribeTable("refuses the flags a plan cannot use, in a layer",
			func(words string, named string) {
				err := applyLayers([]planlayers.Layer{{Name: "plan \"x\"", Args: strings.Fields(words)}})
				Ω(err).Should(MatchError(And(ContainSubstring(`plan "x"`), ContainSubstring(named), ContainSubstring("cannot be used with -plan"))))
			},
			Entry("-r", "-r", "-r"),
			Entry("-p", "-p", "-p"),
			Entry("--procs", "--procs=4", "--procs"),
			Entry("--nodes", "--nodes=4", "--nodes"),
			Entry("--fd", "--fd", "--fd"),
		)

		DescribeTable("points the flags that set procs at -plan-proc-scale, in a layer and when typed",
			func(typed string, named string) {
				hint := named + " cannot be used with -plan; the plan sets each suite's procs: scale them with -plan-proc-scale"
				err := applyLayers([]planlayers.Layer{{Name: "plan \"x\"", Args: []string{typed}}})
				Ω(err).Should(MatchError(ContainSubstring(hint)))
				typing(typed)
				Ω(applyLayers(nil)).Should(MatchError(ContainSubstring(hint)))
			},
			Entry("-p", "-p", "-p"),
			Entry("--procs", "--procs=4", "--procs"),
			Entry("--nodes", "--nodes=4", "--nodes"),
		)

		It("gives no procs hint for the other flags a plan cannot use", func() {
			Ω(applyLayers([]planlayers.Layer{{Name: "plan \"x\"", Args: []string{"-r"}}})).Should(MatchError(Not(ContainSubstring("-plan-proc-scale"))))
		})

		DescribeTable("refuses the flags a plan cannot use, when typed",
			func(typed string, named string) {
				typing(typed)
				Ω(applyLayers(nil)).Should(MatchError(And(ContainSubstring(named), ContainSubstring("cannot be used with -plan"))))
			},
			Entry("-r", "-r", "-r"),
			Entry("-p", "-p", "-p"),
			Entry("--procs", "--procs=4", "--procs"),
			Entry("--nodes", "--nodes=4", "--nodes"),
			Entry("--fd", "--fd", "--fd"),
		)

		It("allows -plan and -plan-proc-scale only when typed", func() {
			typing("-plan=x", "-plan-proc-scale=fit")
			Ω(applyLayers(nil)).Should(Succeed())
			Ω(flags.Lookup("plan").Value.String()).Should(Equal("x"))
			Ω(flags.Lookup("plan-proc-scale").Value.String()).Should(Equal("fit"))

			Ω(applyLayers([]planlayers.Layer{{Name: "plan", Args: []string{"-plan=y"}}})).Should(MatchError(ContainSubstring("can only be typed")))
			Ω(applyLayers([]planlayers.Layer{{Name: "plan", Args: []string{"-plan-proc-scale=2"}}})).Should(MatchError(ContainSubstring("can only be typed")))
		})
	})

	Describe("malformed layers", func() {
		It("rejects a positional word", func() {
			Ω(applyLayers([]planlayers.Layer{{Name: "plan", Args: []string{"--race", "./pkg"}}})).Should(MatchError(ContainSubstring(`only hold flags, but found "./pkg"`)))
			Ω(applyLayers([]planlayers.Layer{{Name: "plan", Args: []string{"./pkg"}}})).Should(MatchError(ContainSubstring("./pkg")))
		})

		It("rejects an unknown flag", func() {
			Ω(applyLayers([]planlayers.Layer{{Name: "plan", Args: []string{"--nonsense"}}})).Should(MatchError(And(ContainSubstring("plan"), ContainSubstring("nonsense"))))
		})

		It("rejects a bad value", func() {
			Ω(applyLayers([]planlayers.Layer{{Name: "plan", Args: []string{"--timeout=soon"}}})).Should(HaveOccurred())
		})
	})
})
