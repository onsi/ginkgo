package run

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/onsi/ginkgo/v2/formatter"
	"github.com/onsi/ginkgo/v2/ginkgo/command"
	"github.com/onsi/ginkgo/v2/ginkgo/internal"
	"github.com/onsi/ginkgo/v2/ginkgo/internal/planfile"
	"github.com/onsi/ginkgo/v2/internal/interrupt_handler"
	"github.com/onsi/ginkgo/v2/internal/planreport"
	"github.com/onsi/ginkgo/v2/types"
)

var _ = Describe("selectPlan", func() {
	// selectIn writes a plan file in a module of its own, with the packages a, b, c and d, each holding a suite, and the package empty, which holds none, and returns the entries of its plan "p" as the arguments choose them, and what selecting them printed
	selectOutcome := func(plan string, args ...string) (selected *selectedPlan, printed string, aborted error) {
		GinkgoHelper()
		dir := GinkgoT().TempDir()
		for _, pkg := range []string{"a", "b", "c", "d"} {
			Expect(os.MkdirAll(filepath.Join(dir, pkg), 0o755)).To(Succeed())
			Expect(os.WriteFile(filepath.Join(dir, pkg, pkg+"_test.go"), []byte("package "+pkg+"\n\nimport \"github.com/onsi/ginkgo/v2\"\n\nvar _ = ginkgo.Describe\n"), 0o644)).To(Succeed())
		}
		Expect(os.MkdirAll(filepath.Join(dir, "empty"), 0o755)).To(Succeed())
		Expect(os.MkdirAll(filepath.Join(dir, ".ginkgo"), 0o755)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/plans\n\ngo 1.18\n"), 0o644)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(dir, ".ginkgo", "plans.jsonc"), []byte(plan), 0o644)).To(Succeed())
		GinkgoT().Setenv("GOWORK", "off")
		cwd, err := os.Getwd()
		Expect(err).NotTo(HaveOccurred())
		Expect(os.Chdir(dir)).To(Succeed())
		DeferCleanup(os.Chdir, cwd)

		suiteConfig, reporterConfig := types.NewDefaultSuiteConfig(), types.NewDefaultReporterConfig()
		cliConfig, goFlagsConfig := types.NewDefaultCLIConfig(), types.NewDefaultGoFlagsConfig()
		flags, err := types.BuildRunCommandFlagSet(&suiteConfig, &reporterConfig, &cliConfig, &goFlagsConfig)
		Expect(err).NotTo(HaveOccurred())
		rest, err := flags.Parse(append([]string{"-plan=p"}, args...))
		Expect(err).NotTo(HaveOccurred())
		stdout := os.Stdout
		reader, writer, err := os.Pipe()
		Expect(err).NotTo(HaveOccurred())
		os.Stdout = writer
		func() {
			defer func() { os.Stdout = stdout }()
			defer func() {
				if r := recover(); r != nil {
					details, ok := r.(command.AbortDetails)
					if !ok {
						panic(r)
					}
					aborted = details.Error
				}
			}()
			selected = selectPlan(flags, rest, &suiteConfig, &reporterConfig, &cliConfig, &goFlagsConfig)
		}()
		Expect(writer.Close()).To(Succeed())
		out, err := io.ReadAll(reader)
		Expect(err).NotTo(HaveOccurred())
		return selected, string(out), aborted
	}

	selectIn := func(plan string, args ...string) ([]*planEntry, string) {
		GinkgoHelper()
		selected, printed, aborted := selectOutcome(plan, args...)
		Expect(aborted).NotTo(HaveOccurred())
		Expect(selected).NotTo(BeNil())
		return selected.entries, printed
	}

	entriesFor := func(plan string, args ...string) []*planEntry {
		GinkgoHelper()
		entries, _ := selectIn(plan, args...)
		return entries
	}

	procsOf := func(entries []*planEntry) []int {
		procs := []int{}
		for _, e := range entries {
			Expect(e.cliConfig.ComputedProcs()).To(Equal(e.procs), "the suites run with the procs that are scheduled and reported")
			procs = append(procs, e.procs)
		}
		return procs
	}

	const entries = `{"plans": {"p": {"max-procs": 4, "run": [
		{"packages": ["./a"], "procs": 3},
		{"packages": ["./b"], "procs": 2},
		{"packages": ["./c"], "procs": 1}
	]}}}`

	It("warns, after the start line, of an entry that selects nothing new, naming the entry and where its package is written", func() {
		plan := `{"plans": {"p": {"max-procs": 4, "run": [
			{"packages": ["./..."], "procs": 2},
			{"packages": ["./..."], "procs": 1}
		]}}}`
		_, printed := selectIn(plan)
		Expect(printed).To(MatchRegexp(`(?s)^Running plan "p" from [^\n]*: max-procs 4\n  \./\.\.\. 2 · \./\.\.\. 1\n`))
		Expect(printed).To(MatchRegexp(`\n  warning: [^\n]*plans\.jsonc:3:[0-9]+: entry 2 selects nothing new through "\./\.\.\.", as every package it reaches was already selected\n$`))
	})

	It("names where a package that does not exist is written, with the entry that names it, before it prints anything", func() {
		plan := "{\"plans\": {\"p\": {\"max-procs\": 4, \"run\": [\n" +
			"  {\"packages\": [\"./a\"], \"procs\": 1},\n" +
			"  {\"packages\": [\"./b\", \"./nosuch\"], \"procs\": 1}\n" +
			"]}}}"
		selected, printed, aborted := selectOutcome(plan)
		Expect(selected).To(BeNil())
		Expect(printed).To(BeEmpty())
		Expect(aborted).To(MatchError(MatchRegexp(`^-plan=p: [^\n]*plans\.jsonc:3:[0-9]+: entry 2 names "\./nosuch", which doesn't exist$`)))
		_, _, aborted = selectOutcome(strings.Replace(plan, "./nosuch", "./nosuch/...", 1))
		Expect(aborted).To(MatchError(ContainSubstring(`entry 2 names "./nosuch/...", which doesn't exist`)))
	})

	It("describes the plan's flags once each at the value that wins through extends, and quotes values with spaces, in the plan's and the entries' flags", func() {
		plan := `{"plans": {
			"base": {"max-procs": 2, "flags": ["--timeout=8m", "--json-report=a.json", "--label-filter=!a && !b"], "run": [{"packages": ["./a"], "procs": 1, "flags": ["--focus=x y"]}]},
			"p": {"extends": "base", "flags": ["--timeout=15m", "--json-report=b.json"]}
		}}`
		selected, _, aborted := selectOutcome(plan)
		Expect(aborted).NotTo(HaveOccurred())
		Expect(selected.flags).To(Equal(`--label-filter="!a && !b" --timeout=15m --json-report=b.json`))
		Expect(selected.entries[0].flags).To(Equal(`--focus="x y"`))
	})

	It("describes the plan's flags as the file spelled them, in the file's order with the ancestors first, and the typed flags in the order typed", func() {
		plan := `{"plans": {
			"base": {"max-procs": 2, "flags": ["--timeout=90s", "--seed=3", "--grace-period=1m"], "run": [{"packages": ["./a"], "procs": 1}]},
			"p": {"extends": "base", "flags": ["--poll-progress-after=1500ms", "--keep-going"]}
		}}`
		selected, _, aborted := selectOutcome(plan, "--v", "--repeat=1", "--no-color", "--output-dir=out")
		Expect(aborted).NotTo(HaveOccurred())
		Expect(selected.flags).To(Equal(`--timeout=90s --seed=3 --grace-period=1m --poll-progress-after=1500ms --keep-going`))
		Expect(selected.typed).To(Equal([]string{"-v", "--repeat=1", "--no-color", "--output-dir=out"}))
	})

	It("leaves a plan's flag out of the plan's flags when a typed flag replaces it, so only the winning value shows", func() {
		plan := `{"plans": {
			"base": {"max-procs": 2, "flags": ["--output-dir=a", "--timeout=8m", "--focus=x", "--focus=y"], "run": [{"packages": ["./a"], "procs": 1, "flags": ["--label-filter=slow"]}]},
			"p": {"extends": "base", "flags": ["--repeat=2"]}
		}}`
		selected, _, aborted := selectOutcome(plan, "--output-dir=b", "--focus=z", "--label-filter=fast")
		Expect(aborted).NotTo(HaveOccurred())
		Expect(selected.flags).To(Equal("--timeout=8m --repeat=2"))
		Expect(selected.typed).To(Equal([]string{"--output-dir=b", "--focus=z", "--label-filter=fast"}))
		Expect(selected.entries[0].flags).To(BeEmpty())
		Expect(selected.entries[0].suiteConfig.FocusStrings).To(Equal([]string{"z"}))
	})

	It("warns, naming where the entry is written, of an entry whose suites --skip-package skips, typed or in the plan's flags", func() {
		plan := "{\"plans\": {\"p\": {\"max-procs\": 4, \"run\": [\n" +
			"  {\"packages\": [\"./a\"], \"procs\": 1},\n" +
			"  {\"packages\": [\"./b\", \"./c\"], \"procs\": 1}\n" +
			"]}}}"
		_, printed := selectIn(plan, "--skip-package=b,c")
		Expect(printed).To(MatchRegexp(`\n  warning: [^\n]*plans\.jsonc:3:[0-9]+: entry 2 runs nothing, as skip or --skip-package leaves out every package it would run\n$`))
		Expect(strings.Count(printed, "warning")).To(Equal(1))

		_, printed = selectIn(strings.Replace(plan, `"max-procs": 4,`, `"max-procs": 4, "flags": ["--skip-package=b,c"],`, 1))
		Expect(printed).To(MatchRegexp(`plans\.jsonc:3:[0-9]+: entry 2 runs nothing`))

		_, printed = selectIn(plan, "--skip-package=c")
		Expect(printed).NotTo(ContainSubstring("warning"), "./b is left")
	})

	It("warns of an entry that skip, alone or with --skip-package, leaves with nothing to run", func() {
		plan := "{\"plans\": {\"p\": {\"max-procs\": 4, \"run\": [\n" +
			"  {\"packages\": [\"./a\"], \"procs\": 1},\n" +
			"  {\"packages\": [\"./b\", \"./c\"], \"skip\": [\"./b\"], \"procs\": 1}\n" +
			"]}}}"
		const warning = `\n  warning: [^\n]*plans\.jsonc:3:[0-9]+: entry 2 runs nothing, as skip or --skip-package leaves out every package it would run\n$`
		_, printed := selectIn(plan, "--skip-package=c")
		Expect(printed).To(MatchRegexp(warning))
		_, printed = selectIn(strings.Replace(plan, `"skip": ["./b"]`, `"skip": ["./b", "./c"]`, 1))
		Expect(printed).To(MatchRegexp(warning))
		_, printed = selectIn(plan)
		Expect(printed).NotTo(ContainSubstring("warning"), "./c is left")
	})

	It("says nothing of a package named after a /... that reaches it, when the entry skips it", func() {
		_, printed := selectIn(`{"plans": {"p": {"max-procs": 4, "run": [{"packages": ["./...", "./a"], "skip": ["./a"], "procs": 1}]}}}`)
		Expect(printed).NotTo(ContainSubstring("warning"))
	})

	It("names where a skipped package is written when it does not exist or is not reached, before it prints anything", func() {
		plan := "{\"plans\": {\"p\": {\"max-procs\": 4, \"run\": [\n" +
			"  {\"packages\": [\"./a\"], \"procs\": 1},\n" +
			"  {\"packages\": [\"./b\"],\n   \"skip\": [\"./b\", \"./nosuch\"], \"procs\": 1}\n" +
			"]}}}"
		selected, printed, aborted := selectOutcome(plan)
		Expect(selected).To(BeNil())
		Expect(printed).To(BeEmpty())
		Expect(aborted).To(MatchError(MatchRegexp(`^-plan=p: [^\n]*plans\.jsonc:4:20: entry 2 skips "\./nosuch", which doesn't exist$`)))

		_, printed, aborted = selectOutcome(strings.Replace(plan, "./nosuch", "./a", 1))
		Expect(printed).To(BeEmpty())
		Expect(aborted).To(MatchError(MatchRegexp(`^-plan=p: [^\n]*plans\.jsonc:4:20: entry 2 skips "\./a", but its packages reach no tests there$`)))
	})

	Describe("a package that an entry skips", func() {
		suitesOf := func(entries []*planEntry) [][]string {
			out := [][]string{}
			for _, e := range entries {
				paths := []string{}
				for _, suite := range e.suites {
					paths = append(paths, suite.Path)
				}
				out = append(out, paths)
			}
			return out
		}
		skippedBy := func(selected *selectedPlan) []string {
			out := []string{}
			for _, suite := range selected.skipped {
				out = append(out, suite.Path)
			}
			return out
		}

		It("runs in the first later entry that selects it, and is not listed as skipped", func() {
			selected, _, aborted := selectOutcome(`{"plans": {"p": {"max-procs": 4, "run": [
				{"packages": ["./..."], "skip": ["./b"], "flags": ["--skip-package=c"], "procs": 1},
				{"packages": ["./b"], "procs": 1},
				{"packages": ["./..."], "procs": 1}
			]}}}`)
			Expect(aborted).NotTo(HaveOccurred())
			Expect(suitesOf(selected.entries)).To(Equal([][]string{{"./a", "./d"}, {"./b"}, {"./c"}}))
			Expect(skippedBy(selected)).To(BeEmpty())
		})

		It("is listed once when every entry skips it, and each entry that runs nothing is warned of", func() {
			selected, printed, aborted := selectOutcome("{\"plans\": {\"p\": {\"max-procs\": 4, \"run\": [\n"+
				"  {\"packages\": [\"./...\"], \"procs\": 1},\n"+
				"  {\"packages\": [\"./...\"], \"procs\": 1},\n"+
				"  {\"packages\": [\"./b\"], \"procs\": 1}\n"+
				"]}}}", "--skip-package=b")
			Expect(aborted).NotTo(HaveOccurred())
			Expect(skippedBy(selected)).To(Equal([]string{"./b"}))
			Expect(printed).To(MatchRegexp(`plans\.jsonc:3:[0-9]+: entry 2 runs nothing, as skip or --skip-package leaves out every package it would run\n`))
			Expect(printed).To(MatchRegexp(`plans\.jsonc:4:[0-9]+: entry 3 runs nothing, as skip or --skip-package leaves out every package it would run\n`))
		})
	})

	Describe("a --skip-package name that matches no package", func() {
		plan := func(planFlags string, first string, second string) string {
			return `{"plans": {"p": {"max-procs": 4, "flags": [` + planFlags + `], "run": [
				{"packages": ["./a"], "flags": [` + first + `], "procs": 1},
				{"packages": ["./b", "./c"], "flags": [` + second + `], "procs": 1}
			]}}}`
		}
		const warning = `  warning: --skip-package: "%s" matches no package`
		warnings := func(printed string) []string {
			lines := []string{}
			for line := range strings.Lines(printed) {
				if strings.HasPrefix(line, "  warning: ") {
					lines = append(lines, strings.TrimSuffix(line, "\n"))
				}
			}
			return lines
		}

		It("is judged across every entry that carries it, whether typed or in the plan's flags, and warned of once", func() {
			_, printed := selectIn(plan("", "", ""), "--skip-package=c,nosuch,nosuch")
			Expect(warnings(printed)).To(Equal([]string{fmt.Sprintf(warning, "nosuch")}))
			_, printed = selectIn(plan(`"--skip-package=c,x|y"`, "", ""))
			Expect(warnings(printed)).To(Equal([]string{fmt.Sprintf(warning, "x|y") + " (it is matched as plain text, not as a regular expression)"}))
		})

		It("is judged on the entry whose flags hold it", func() {
			_, printed := selectIn(plan("", `"--skip-package=c"`, `"--skip-package=c"`))
			Expect(warnings(printed)).To(BeEmpty(), "both entries carry c, and the second has it")
			_, printed = selectIn(plan("", `"--skip-package=c"`, ""))
			Expect(warnings(printed)).To(Equal([]string{fmt.Sprintf(warning, "c")}))
		})
	})

	It("warns, naming where the package is written, of a package named outright that has no test files", func() {
		plan := "{\"plans\": {\"p\": {\"max-procs\": 4, \"run\": [\n" +
			"  {\"packages\": [\"./a\", \"./empty\", \"./empty/...\"], \"procs\": 1}\n" +
			"]}}}"
		_, printed := selectIn(plan)
		Expect(printed).To(MatchRegexp(`\n  warning: [^\n]*plans\.jsonc:2:[0-9]+: entry 1 names "\./empty", which has no test files\n$`))
		Expect(strings.Count(printed, "warning")).To(Equal(1), "./empty/... reaches no suites, and says nothing")
	})

	Describe("the number of compilers", func() {
		compilersOf := func(plan string, args ...string) (int, string) {
			GinkgoHelper()
			selected, printed, aborted := selectOutcome(plan, args...)
			Expect(aborted).NotTo(HaveOccurred())
			return selected.base.cliConfig.NumCompilers, printed
		}
		const sized = `{"plans": {"p": {"max-procs": 4, "run": [{"packages": ["./a"], "procs": 2}]}}}`

		It("defaults to the plan's scaled max-procs when the plan is scaled down, and says so on the start line", func() {
			compilers, printed := compilersOf(sized, "-plan-proc-scale=0.5")
			Expect(compilers).To(Equal(2))
			Expect(printed).To(HavePrefix("Running plan \"p\" from "))
			Expect(printed).To(MatchRegexp(`^[^\n]*: max-procs 2, scaled by 0.5 · compiling with 2\n`))

			compilers, printed = compilersOf(sized, "-plan-proc-scale=max-procs:3")
			Expect(compilers).To(Equal(3))
			Expect(printed).To(ContainSubstring(" · compiling with 3\n"))
		})

		It("leaves the default alone when the plan is not scaled, or is scaled up", func() {
			for _, args := range [][]string{nil, {"-plan-proc-scale=1"}, {"-plan-proc-scale=2"}, {"-plan-proc-scale=max-procs:8"}} {
				compilers, printed := compilersOf(sized, args...)
				Expect(compilers).To(BeZero(), "%v", args)
				Expect(printed).NotTo(ContainSubstring("compiling with"), "%v", args)
			}
		})

		It("lets --compilers win, typed or in the plan's flags, whatever the scale", func() {
			compilers, printed := compilersOf(sized, "-plan-proc-scale=0.5", "--compilers=7")
			Expect(compilers).To(Equal(7))
			Expect(printed).NotTo(ContainSubstring("compiling with"))

			withFlag := strings.Replace(sized, `"max-procs": 4,`, `"max-procs": 4, "flags": ["--compilers=3"],`, 1)
			compilers, printed = compilersOf(withFlag, "-plan-proc-scale=0.5")
			Expect(compilers).To(Equal(3))
			Expect(printed).NotTo(ContainSubstring("compiling with"))

			compilers, _ = compilersOf(sized, "-plan-proc-scale=0.5", "--compilers=0")
			Expect(compilers).To(BeZero(), "an explicit 0 is the autodetected default")
		})
	})

	It("warns of nothing when each selector adds a package", func() {
		_, printed := selectIn(entries)
		Expect(printed).NotTo(ContainSubstring("warning"))
	})

	It("gives each entry its procs", func() {
		Expect(procsOf(entriesFor(entries))).To(Equal([]int{3, 2, 1}))
	})

	It("runs every entry in one proc when --dry-run is typed", func() {
		Expect(procsOf(entriesFor(entries, "--dry-run"))).To(Equal([]int{1, 1, 1}))
	})

	It("runs every entry in one proc when the plan's flags set --dry-run", func() {
		plan := `{"plans": {"p": {"max-procs": 4, "flags": ["--dry-run"], "run": [{"packages": ["./a"], "procs": 3}, {"packages": ["./b"], "procs": 2}]}}}`
		Expect(procsOf(entriesFor(plan))).To(Equal([]int{1, 1}))
	})

	It("runs only the entry whose flags set --dry-run in one proc", func() {
		plan := `{"plans": {"p": {"max-procs": 4, "run": [{"packages": ["./a"], "procs": 3}, {"packages": ["./b"], "procs": 2, "flags": ["--dry-run"]}]}}}`
		Expect(procsOf(entriesFor(plan))).To(Equal([]int{3, 1}))
	})

	It("lets a typed --dry-run=false keep the procs of a plan that sets --dry-run", func() {
		plan := `{"plans": {"p": {"max-procs": 4, "flags": ["--dry-run"], "run": [{"packages": ["./a"], "procs": 3}]}}}`
		Expect(procsOf(entriesFor(plan, "--dry-run=false"))).To(Equal([]int{3}))
	})
})

var _ = Describe("ending an interrupted plan", func() {
	It("writes the reports, and nothing to the terminal, once the panel has given up on the terminal", func() {
		r, w, err := os.Pipe()
		Expect(err).NotTo(HaveOccurred())
		stdout, colorable := os.Stdout, formatter.ColorableStdOut
		os.Stdout, formatter.ColorableStdOut = w, w
		DeferCleanup(func() { os.Stdout, formatter.ColorableStdOut = stdout, colorable })

		handler := interrupt_handler.NewInterruptHandler(nil)
		DeferCleanup(handler.Stop)
		report := filepath.Join(GinkgoT().TempDir(), "out.json")
		runner := &planRunner{plan: &selectedPlan{name: "p"}, interruptHandler: handler, terminalAbandoned: true}
		runner.plan.base.reporterConfig.JSONReport = report
		suites := internal.TestSuites{{Path: "./a", PackageName: "a", State: internal.TestSuiteStateSkippedDueToInterrupt}}

		Expect(func() { runner.endInterrupted(suites, suites, "summary", time.Second) }).To(PanicWith(BeAssignableToTypeOf(command.AbortDetails{})))
		os.Stdout, formatter.ColorableStdOut = stdout, colorable
		Expect(w.Close()).To(Succeed())
		Expect(io.ReadAll(r)).To(BeEmpty())
		Expect(report).To(BeAnExistingFile())
	})
})

var _ = Describe("the start of a plan's run", func() {
	plan := func(maxProcs int, entries ...planfile.Entry) *planfile.Resolved {
		return &planfile.Resolved{Dir: "/proj", MaxProcs: maxProcs, UnscaledMaxProcs: maxProcs, Entries: entries}
	}
	entries := []planfile.Entry{
		{Packages: []string{"./integration"}, Procs: 3},
		{Packages: []string{"./..."}, Procs: 1},
		{Packages: []string{"./db", "./cache"}, Procs: 1, Alone: true},
	}

	It("lists each entry's packages and procs, naming the alone ones", func() {
		Expect(planBanner("test", plan(4, entries...), planfile.Scale{}, 1, 0)).To(Equal("Running plan \"test\" from /proj: max-procs 4\n  ./integration 3 · ./... 1 · ./db, ./cache 1 (alone)\n"))
	})

	It("separates the packages of an entry with a comma and a space", func() {
		Expect(planPackagesText([]string{"./a", "./b", "./c"})).To(Equal("./a, ./b, ./c"))
	})

	It("shortens a list longer than 60 characters to its first two packages and how many it leaves out", func() {
		long := []string{"./internal/compute", "./internal/harness"}
		for i := 0; i < 14; i++ {
			long = append(long, fmt.Sprintf("./internal/pkg%02d", i))
		}
		Expect(planPackagesText(long)).To(Equal("./internal/compute, ./internal/harness, … (+14)"))
		Expect(planBanner("test", plan(4, planfile.Entry{Packages: long, Procs: 4}, planfile.Entry{Packages: []string{"./..."}, Procs: 1, Alone: true}), planfile.Scale{}, 1, 0)).
			To(HaveSuffix("\n  ./internal/compute, ./internal/harness, … (+14) 4 · ./... 1 (alone)\n"))
	})

	It("keeps a list of 60 characters whole, and a long list of two packages", func() {
		sixty := []string{strings.Repeat("a", 26), strings.Repeat("b", 27), "./c"}
		Expect(strings.Join(sixty, ", ")).To(HaveLen(60))
		Expect(planPackagesText(sixty)).To(Equal(strings.Join(sixty, ", ")))
		Expect(planPackagesText(append(sixty, "./d"))).To(Equal(sixty[0] + ", " + sixty[1] + ", … (+2)"))
		twoLong := []string{strings.Repeat("a", 40), strings.Repeat("b", 40)}
		Expect(planPackagesText(twoLong)).To(Equal(strings.Join(twoLong, ", ")))
	})

	It("says on the first line how many compilers a scaled plan lowered the default to", func() {
		Expect(planBanner("test", plan(6, entries...), planfile.Scale{Given: true, Factor: 0.5}, 0.5, 6)).To(HavePrefix("Running plan \"test\" from /proj: max-procs 6, scaled by 0.5 · compiling with 6\n  ./integration"))
	})

	It("names a scale factor other than 1", func() {
		scale, err := planfile.ParseScale("0.2")
		Expect(err).NotTo(HaveOccurred())
		Expect(planBanner("test", plan(4, entries...), scale, 0.2, 0)).To(HavePrefix("Running plan \"test\" from /proj: max-procs 4, scaled by 0.2\n"))
		Expect(planBanner("test", plan(4, entries...), planfile.Scale{Given: true, Fit: true}, 0.5, 0)).To(HavePrefix("Running plan \"test\" from /proj: max-procs 4, scaled by 0.5 to fit this machine\n"))
	})

	It("reports max-procs:N with the plan's own max-procs and the factor it made", func() {
		scale, err := planfile.ParseScale("max-procs:3")
		Expect(err).NotTo(HaveOccurred())
		scaled := plan(3, entries...)
		scaled.UnscaledMaxProcs = 10
		Expect(planBanner("test", scaled, scale, 0.3, 0)).To(HavePrefix("Running plan \"test\" from /proj: max-procs 3 (max-procs:3 scaled the plan's 10 by 0.3)\n"))
		Expect(planBanner("test", plan(3, entries...), scale, 1, 0)).To(HavePrefix("Running plan \"test\" from /proj: max-procs 3\n"))
	})

	It("says nothing of scaling when the factor is exactly 1", func() {
		for _, scale := range []planfile.Scale{{Given: true, Factor: 1}, {Given: true, Fit: true}} {
			Expect(planBanner("test", plan(4, entries...), scale, 1, 0)).NotTo(ContainSubstring("scaled"))
		}
	})
})

var _ = Describe("a pass over a plan's queue", func() {
	It("records when each compile result arrived and how long the suite then waited, afresh on every pass", func() {
		dir := GinkgoT().TempDir()
		Expect(os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/pass\n\ngo 1.22\n"), 0o666)).To(Succeed())
		paths := []string{}
		for _, name := range []string{"a", "b"} {
			path := filepath.Join(dir, name)
			Expect(os.Mkdir(path, 0o777)).To(Succeed())
			Expect(os.WriteFile(filepath.Join(path, "x_test.go"), []byte("package x\n\nimport (\n\t\"testing\"\n\t\"time\"\n)\n\nfunc TestX(t *testing.T) { time.Sleep(time.Second) }\n"), 0o666)).To(Succeed())
			paths = append(paths, path)
		}
		handler := interrupt_handler.NewInterruptHandler(nil)
		DeferCleanup(handler.Stop)
		config := planConfig{suiteConfig: types.NewDefaultSuiteConfig(), cliConfig: types.NewDefaultCLIConfig(), goFlagsConfig: types.NewDefaultGoFlagsConfig()}
		entry := &planEntry{procs: 1, planConfig: config}
		queue := []*planSuite{}
		for _, suite := range internal.FindSuites(paths, config.cliConfig, nil, false) {
			queue = append(queue, &planSuite{suite: suite, entry: entry})
		}
		Expect(queue).To(HaveLen(2))
		runner := &planRunner{plan: &selectedPlan{maxProcs: 1, base: config}, interruptHandler: handler, terminal: internal.NewPlanOutput(io.Discard, io.Discard, time.Now)}
		a, b := queue[0], queue[1]
		pass := func() time.Duration {
			began := time.Now()
			runner.runQueue(queue, time.Time{})
			return time.Since(began)
		}

		took := pass()
		Expect(a.suite.State).To(Equal(internal.TestSuiteStatePassed))
		Expect(b.suite.State).To(Equal(internal.TestSuiteStatePassed))
		Expect(a.compiled).To(BeNumerically(">", 0))
		Expect(b.compiled).To(BeNumerically(">=", a.compiled))
		Expect(b.compiled+b.waited).To(BeNumerically(">=", a.compiled+a.waited+a.duration), "b starts once a exits")
		Expect(b.compiled + b.waited + b.duration).To(BeNumerically("<=", took))

		firstCompiled := a.compiled
		took = pass()
		Expect(a.compiled).To(BeNumerically("<", firstCompiled), "the second pass compiles nothing, and is timed from its own start")
		Expect(b.compiled + b.waited).To(BeNumerically(">=", a.compiled+a.waited+a.duration))
		Expect(b.compiled + b.waited + b.duration).To(BeNumerically("<=", took))
	})
})

var _ = Describe("the summary that closes a plan's run", func() {
	var plan *selectedPlan
	var queue []*planSuite

	BeforeEach(func() {
		plan = &selectedPlan{name: "ci"}
		entry := &planEntry{procs: 1}
		queue = []*planSuite{
			{suite: internal.TestSuite{Path: "./a", State: internal.TestSuiteStatePassed}, entry: entry, ended: true},
			{suite: internal.TestSuite{Path: "./b", State: internal.TestSuiteStateFailed}, entry: entry, ended: true},
			{suite: internal.TestSuite{Path: "./c", State: internal.TestSuiteStateCompiled}, entry: entry},
		}
	})

	summary := func() string {
		return planSummary(plan, queue, false, time.Time{}, formatter.NewWithNoColorBool(true))
	}

	It("heads the table with the plan's name alone when nothing sets flags", func() {
		Expect(summary()).To(HavePrefix("Plan \"ci\"\n  Suite"))
	})

	It("names the plan's flags and the typed ones, leaving out whichever is empty", func() {
		plan.flags = "--race --trace"
		Expect(summary()).To(HavePrefix("Plan \"ci\" · plan flags: --race --trace\n  Suite"))
		plan.typed = []string{"--focus=billing", "-v"}
		Expect(summary()).To(HavePrefix("Plan \"ci\" · plan flags: --race --trace · typed: --focus=billing -v\n  Suite"))
		plan.flags = ""
		Expect(summary()).To(HavePrefix("Plan \"ci\" · typed: --focus=billing -v\n  Suite"))
	})

	Describe("the report of failed specs that a suite writes for the CLI", func() {
		It("is named in the environment of the suite, after the entry's own, only when the user asked for no JSON report", func() {
			entry := &planEntry{env: []string{"A=1"}}
			Ω((&planSuite{entry: entry}).env()).Should(Equal([]string{"A=1"}))
			ps := &planSuite{entry: entry, failuresReport: "/tmp/x/0.json"}
			Ω(ps.env()).Should(Equal([]string{"A=1", planreport.EnvVar + "=/tmp/x/0.json"}))
			Ω(entry.env).Should(Equal([]string{"A=1"}))
		})

		It("is in a directory that the CLI does not make, named for the CLI's process, that differs from run to run", func() {
			name := failuresDirName()
			Ω(name).Should(HavePrefix(filepath.Join(os.TempDir(), fmt.Sprintf("ginkgo-plan-%d-", os.Getpid()))))
			Ω(name).ShouldNot(BeADirectory())
			time.Sleep(time.Microsecond)
			Ω(failuresDirName()).ShouldNot(Equal(name))
		})
	})

	Describe("the suite to list first", func() {
		const line = "  ./internal/vault waited 84s for its turn: listed first, it could have ended this run about 64s sooner\n"
		var vault *planSuite

		// a suite that ran for duration, having started wait after it compiled
		ranSuite := func(path string, procs int, duration, wait time.Duration) *planSuite {
			return &planSuite{suite: internal.TestSuite{Path: path, State: internal.TestSuiteStatePassed}, entry: &planEntry{procs: procs}, ended: true,
				waited: wait, duration: duration}
		}

		BeforeEach(func() {
			plan.maxProcs = 2
			vault = ranSuite("./internal/vault", 1, 128*time.Second, 83600*time.Millisecond)
			queue = []*planSuite{
				ranSuite("./a", 1, 64*time.Second, 0),
				ranSuite("./b", 1, 64*time.Second, 0),
				vault,
			}
		})

		It("is named under the table, with how long it waited and how much sooner the run could have ended", func() {
			Expect(summary()).To(MatchRegexp(`\n  \./internal/vault .* passed\n` + regexp.QuoteMeta(line) + `$`))
		})

		It("comes before the failed specs, and after a suite that failed but ran", func() {
			queue[0].suite.State = internal.TestSuiteStateFailed
			Expect(summary()).To(ContainSubstring(line + "\nSummarizing 1 Failure in 1 suite:\n"))
		})

		It("is named in a plan like the one that prompted this", func() {
			plan.maxProcs = 24
			queue = []*planSuite{
				ranSuite("./integration", 16, 133*time.Second, 0),
				ranSuite("./a", 4, 74*time.Second, 0),
				ranSuite("./b", 4, 34*time.Second, 0),
				ranSuite("./c", 4, 19*time.Second, 34*time.Second),
				ranSuite("./d", 4, 16*time.Second, 53*time.Second),
				ranSuite("./e", 4, 29*time.Second, 69*time.Second),
				ranSuite("./internal/vault", 4, 176*time.Second, 74*time.Second),
			}
			Expect(summary()).To(HaveSuffix("\n  ./internal/vault waited 74s for its turn: listed first, it could have ended this run about 74s sooner\n"))
		})

		It("is still named when other suites did not compile or had no test files", func() {
			queue = append(queue,
				&planSuite{suite: internal.TestSuite{Path: "./broken", State: internal.TestSuiteStateFailedToCompile}, entry: &planEntry{procs: 1}, ended: true},
				&planSuite{suite: internal.TestSuite{Path: "./empty", State: internal.TestSuiteStateSkippedDueToEmptyCompilation}, entry: &planEntry{procs: 1}, ended: true})
			Expect(summary()).To(ContainSubstring(line))
		})

		It("is left out when the suite hardly waited, as when compiling held up the run", func() {
			vault.waited = time.Second
			Expect(summary()).NotTo(ContainSubstring("for its turn"))
		})

		It("is credited with no more than it waited", func() {
			vault.waited = 20 * time.Second
			Expect(summary()).To(ContainSubstring("waited 20s for its turn: listed first, it could have ended this run about 20s sooner"))
		})

		It("is left out of an interrupted run", func() {
			Expect(planSummary(plan, queue, true, time.Time{}, formatter.NewWithNoColorBool(true))).NotTo(ContainSubstring("for its turn"))
		})

		It("is left out once the plan's deadline has passed, which may have cut a suite short", func() {
			f := formatter.NewWithNoColorBool(true)
			Expect(planSummary(plan, queue, false, time.Now().Add(time.Hour), f)).To(ContainSubstring(line))
			Expect(planSummary(plan, queue, false, time.Now(), f)).NotTo(ContainSubstring("for its turn"))
		})

		It("is left out when a suite compiled so late that it, not the order, decided when the run ended", func() {
			queue = []*planSuite{
				ranSuite("./a", 1, 10*time.Second, 0),
				ranSuite("./b", 1, 10*time.Second, 0),
				ranSuite("./long", 1, 20*time.Second, 10*time.Second),
				ranSuite("./z", 1, time.Second, 0),
			}
			Expect(summary()).To(ContainSubstring("./long waited 10s for its turn"))
			queue[3].compiled = 45 * time.Second
			Expect(summary()).NotTo(ContainSubstring("for its turn"))
		})

		It("is left out with --randomize-suites", func() {
			plan.base.cliConfig.RandomizeSuites = true
			Expect(summary()).NotTo(ContainSubstring("for its turn"))
		})

		It("is left out when any suite was a dry run", func() {
			queue[0].entry.suiteConfig.DryRun = true
			Expect(summary()).NotTo(ContainSubstring("for its turn"))
		})

		DescribeTable("is left out when a suite was not run",
			func(state internal.TestSuiteState, ended bool) {
				queue = append(queue, &planSuite{suite: internal.TestSuite{Path: "./late", State: state}, entry: &planEntry{procs: 1}, ended: ended})
				Expect(summary()).NotTo(ContainSubstring("for its turn"))
			},
			Entry("after a failure", internal.TestSuiteStateSkippedDueToPriorFailures, true),
			Entry("after a timeout", internal.TestSuiteStateFailedDueToTimeout, true),
			Entry("at all", internal.TestSuiteStateCompiled, false),
		)

		It("is left out when no two suites could run at once", func() {
			plan.maxProcs = 1
			Expect(summary()).NotTo(ContainSubstring("for its turn"))
		})
	})

	Describe("the failed specs under the table", func() {
		spec := func(state types.SpecState, text string, line int) types.SpecReport {
			return types.SpecReport{
				ContainerHierarchyTexts: []string{"Billing"},
				LeafNodeType:            types.NodeTypeIt,
				LeafNodeText:            text,
				LeafNodeLocation:        types.CodeLocation{FileName: "/src/b/b_test.go", LineNumber: 10},
				State:                   state,
				Failure:                 types.Failure{Location: types.CodeLocation{FileName: "/src/b/b_test.go", LineNumber: line}, FailureNodeContext: types.FailureNodeIsLeafNode, FailureNodeType: types.NodeTypeIt},
			}
		}

		It("lists nothing when nothing failed", func() {
			queue[1].suite.State = internal.TestSuiteStatePassed
			Expect(summary()).NotTo(ContainSubstring("Summarizing"))
		})

		It("lists each failed spec under its suite, with its state, its full text and where it failed, and lists a suite with no specs by its result", func() {
			queue[1].failedSpecs = []types.SpecReport{spec(types.SpecStateFailed, "pays", 42), spec(types.SpecStatePanicked, "refunds", 57), spec(types.SpecStateTimedout, "voids", 60)}
			queue[1].suiteName = "Billing Suite"
			queue[0].suite.State = internal.TestSuiteStateFailedToCompile
			Expect(summary()).To(ContainSubstring("\nSummarizing 4 Failures in 2 suites:\n" +
				"  ./a · FAILED TO COMPILE\n" +
				"  ./b · Billing Suite\n" +
				"    [FAIL] Billing [It] pays\n" +
				"      /src/b/b_test.go:42\n" +
				"    [PANICKED!] Billing [It] refunds\n" +
				"      /src/b/b_test.go:57\n" +
				"    [TIMEDOUT] Billing [It] voids\n" +
				"      /src/b/b_test.go:60\n"))
			Expect(summary()).NotTo(ContainSubstring("./c ·"), "a suite that was not run is not listed")
		})

		It("lists a go test package that failed, with no specs", func() {
			queue[1].suite.State = internal.TestSuiteStatePassed
			queue[0].suite.State = internal.TestSuiteStateFailed
			Expect(summary()).To(ContainSubstring("\nSummarizing 1 Failure in 1 suite:\n  ./a · FAILED\n"))
		})

		It("stops at 20 specs, and says how many more there are", func() {
			specs := []types.SpecReport{}
			for i := 1; i <= 23; i++ {
				specs = append(specs, spec(types.SpecStateFailed, fmt.Sprintf("spec %d", i), i))
			}
			queue[1].failedSpecs = specs
			out := summary()
			Expect(out).To(ContainSubstring("Summarizing 23 Failures in 1 suite:"))
			Expect(strings.Count(out, "[FAIL]")).To(Equal(20))
			Expect(out).To(ContainSubstring("  … and 3 more\n"))
		})

		Describe("when the run was interrupted", func() {
			interruptSuite := func(ps *planSuite) {
				ps.ended, ps.suite.State, ps.suite.Interrupted = true, internal.TestSuiteStateFailed, true
			}

			It("counts the interrupted specs apart from the failures", func() {
				queue[1].failedSpecs = []types.SpecReport{spec(types.SpecStateFailed, "pays", 42), spec(types.SpecStateInterrupted, "refunds", 57), spec(types.SpecStateInterrupted, "voids", 60)}
				queue[1].suiteName = "Billing Suite"
				interruptSuite(queue[2])
				queue[2].failedSpecs = []types.SpecReport{spec(types.SpecStatePanicked, "ships", 7), spec(types.SpecStateInterrupted, "returns", 9)}
				Expect(summary()).To(ContainSubstring("\nSummarizing 2 Failures and 3 Interrupted Specs in 2 suites:\n" +
					"  ./b · Billing Suite\n" +
					"    [FAIL] Billing [It] pays\n" +
					"      /src/b/b_test.go:42\n" +
					"    [INTERRUPTED] Billing [It] refunds\n" +
					"      /src/b/b_test.go:57\n" +
					"    [INTERRUPTED] Billing [It] voids\n" +
					"      /src/b/b_test.go:60\n" +
					"  ./c\n" +
					"    [PANICKED!] Billing [It] ships\n"))
			})

			It("names only the interrupted specs when nothing else failed", func() {
				queue[1].failedSpecs = []types.SpecReport{spec(types.SpecStateInterrupted, "pays", 42), spec(types.SpecStateInterrupted, "refunds", 57)}
				Expect(summary()).To(ContainSubstring("\nSummarizing 2 Interrupted Specs in 1 suite:\n"))
				queue[1].failedSpecs = queue[1].failedSpecs[:1]
				Expect(summary()).To(ContainSubstring("\nSummarizing 1 Interrupted Spec in 1 suite:\n"))
			})

			It("lists a suite that was interrupted with no specs, outside a spec when its report held none, and counts it as nothing", func() {
				queue[1].suite.State = internal.TestSuiteStatePassed
				interruptSuite(queue[2])
				queue[2].reported, queue[2].suiteName = true, "Cache Suite"
				Expect(summary()).To(ContainSubstring("\nSummarizing 1 Interrupted Suite:\n  ./c · Cache Suite · INTERRUPTED (outside a spec)\n"))

				interruptSuite(queue[1])
				queue[1].reported = true
				Expect(summary()).To(ContainSubstring("\nSummarizing 2 Interrupted Suites:\n  ./b · INTERRUPTED (outside a spec)\n  ./c · Cache Suite · INTERRUPTED (outside a spec)\n"))
			})

			It("does not call a suite outside a spec when it has no report, or did not fail from the interrupt", func() {
				queue[1].suite.State = internal.TestSuiteStatePassed
				interruptSuite(queue[2])
				Expect(summary()).To(ContainSubstring("\nSummarizing 1 Interrupted Suite:\n  ./c · INTERRUPTED\n"))

				queue[2].suite.State, queue[2].suite.Interrupted, queue[2].reported = internal.TestSuiteStateFailed, false, true
				Expect(summary()).To(ContainSubstring("\nSummarizing 1 Failure in 1 suite:\n  ./c · FAILED\n"))
			})

			It("counts a suite with no specs that was not interrupted as a failure, beside one that was", func() {
				queue[0].suite.State = internal.TestSuiteStateFailedToCompile
				queue[1].failedSpecs = []types.SpecReport{spec(types.SpecStateInterrupted, "pays", 42)}
				interruptSuite(queue[2])
				queue[2].reported = true
				Expect(summary()).To(ContainSubstring("\nSummarizing 1 Failure and 1 Interrupted Spec in 3 suites:\n" +
					"  ./a · FAILED TO COMPILE\n" +
					"  ./b\n" +
					"    [INTERRUPTED] Billing [It] pays\n" +
					"      /src/b/b_test.go:42\n" +
					"  ./c · INTERRUPTED (outside a spec)\n"))
			})

			It("counts the specs left unlisted, whatever their state, and none for a suite with no specs", func() {
				specs := []types.SpecReport{}
				for i := 1; i <= 23; i++ {
					state := types.SpecStateFailed
					if i%2 == 0 {
						state = types.SpecStateInterrupted
					}
					specs = append(specs, spec(state, fmt.Sprintf("spec %d", i), i))
				}
				queue[1].failedSpecs = specs
				interruptSuite(queue[2])
				queue[2].reported = true
				out := summary()
				Expect(out).To(ContainSubstring("Summarizing 12 Failures and 11 Interrupted Specs in 2 suites:"))
				Expect(strings.Count(out, "[FAIL]") + strings.Count(out, "[INTERRUPTED]")).To(Equal(20))
				Expect(out).To(ContainSubstring("  … and 3 more\n"))
				Expect(out).To(ContainSubstring("  ./c · INTERRUPTED (outside a spec)\n"))
			})
		})
	})

	It("shows INTERRUPTED for a suite that was running when the run was interrupted, and FAILED for one that failed on its own", func() {
		queue[2].ended, queue[2].suite.State, queue[2].suite.Interrupted = true, internal.TestSuiteStateFailed, true
		Expect(summary()).To(MatchRegexp(`\n  \./b +1 +- +FAILED\n  \./c +1 +- +INTERRUPTED\n`))
		Expect(planSuiteCount(queue)).To(Equal("3 suites"))
	})

	It("notes that a dry run ran each suite in one proc", func() {
		Expect(summary()).NotTo(ContainSubstring("dry run"))
		for _, ps := range queue {
			ps.entry.suiteConfig.DryRun = true
		}
		Expect(summary()).To(ContainSubstring("\n  dry run: each suite ran in 1 proc\n\nSummarizing"))
	})

	It("notes only the suites that dry-ran when others did not", func() {
		queue[1].entry = &planEntry{procs: 2}
		queue[0].entry.suiteConfig.DryRun = true
		Expect(summary()).To(ContainSubstring("\n  dry run: each suite with --dry-run ran in 1 proc\n\nSummarizing"))
	})

	It("counts the suites that ran when some did not", func() {
		Expect(planSuiteCount(queue)).To(Equal("2 of 3 suites"))
		queue[2].ended, queue[2].suite.State = true, internal.TestSuiteStatePassed
		Expect(planSuiteCount(queue)).To(Equal("3 suites"))
		queue[2].suite.State = internal.TestSuiteStateFailedDueToTimeout
		Expect(planSuiteCount(queue)).To(Equal("2 of 3 suites"))
	})
})
