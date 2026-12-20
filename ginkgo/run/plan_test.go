package run

import (
	"io"
	"os"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/onsi/ginkgo/v2/formatter"
	"github.com/onsi/ginkgo/v2/ginkgo/command"
	"github.com/onsi/ginkgo/v2/ginkgo/internal"
	"github.com/onsi/ginkgo/v2/ginkgo/internal/planfile"
	"github.com/onsi/ginkgo/v2/internal/interrupt_handler"
	"github.com/onsi/ginkgo/v2/types"
)

var _ = Describe("selectPlan", func() {
	// selectIn writes a plan file in a module of its own, with the packages a, b, c and d, each holding a suite, and returns the entries of its plan "p" as the arguments choose them, and what selecting them printed
	selectIn := func(plan string, args ...string) ([]*planEntry, string) {
		GinkgoHelper()
		dir := GinkgoT().TempDir()
		for _, pkg := range []string{"a", "b", "c", "d"} {
			Expect(os.MkdirAll(filepath.Join(dir, pkg), 0o755)).To(Succeed())
			Expect(os.WriteFile(filepath.Join(dir, pkg, pkg+"_test.go"), []byte("package "+pkg+"\n\nimport \"github.com/onsi/ginkgo/v2\"\n\nvar _ = ginkgo.Describe\n"), 0o644)).To(Succeed())
		}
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
		selected := func() *selectedPlan {
			defer func() { os.Stdout = stdout }()
			return selectPlan(flags, rest, &suiteConfig, &reporterConfig, &cliConfig, &goFlagsConfig)
		}()
		Expect(writer.Close()).To(Succeed())
		printed, err := io.ReadAll(reader)
		Expect(err).NotTo(HaveOccurred())
		Expect(selected).NotTo(BeNil())
		return selected.entries, string(printed)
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
		Expect(planBanner("test", plan(4, entries...), planfile.Scale{}, 1)).To(Equal("Running plan \"test\" from /proj: max-procs 4\n  ./integration 3 · ./... 1 · ./db,./cache 1 (alone)\n"))
	})

	It("names a scale factor other than 1", func() {
		scale, err := planfile.ParseScale("0.2")
		Expect(err).NotTo(HaveOccurred())
		Expect(planBanner("test", plan(4, entries...), scale, 0.2)).To(HavePrefix("Running plan \"test\" from /proj: max-procs 4, scaled by 0.2\n"))
		Expect(planBanner("test", plan(4, entries...), planfile.Scale{Given: true, Fit: true}, 0.5)).To(HavePrefix("Running plan \"test\" from /proj: max-procs 4, scaled by 0.5 to fit this machine\n"))
	})

	It("reports max-procs:N with the plan's own max-procs and the factor it made", func() {
		scale, err := planfile.ParseScale("max-procs:3")
		Expect(err).NotTo(HaveOccurred())
		scaled := plan(3, entries...)
		scaled.UnscaledMaxProcs = 10
		Expect(planBanner("test", scaled, scale, 0.3)).To(HavePrefix("Running plan \"test\" from /proj: max-procs 3 (max-procs:3 scaled the plan's 10 by 0.3)\n"))
		Expect(planBanner("test", plan(3, entries...), scale, 1)).To(HavePrefix("Running plan \"test\" from /proj: max-procs 3\n"))
	})

	It("says nothing of scaling when the factor is exactly 1", func() {
		for _, scale := range []planfile.Scale{{Given: true, Factor: 1}, {Given: true, Fit: true}} {
			Expect(planBanner("test", plan(4, entries...), scale, 1)).NotTo(ContainSubstring("scaled"))
		}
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
		return planSummary(plan, queue, formatter.NewWithNoColorBool(true))
	}

	It("heads the table with the plan's name alone when nothing sets flags", func() {
		Expect(summary()).To(HavePrefix("Plan \"ci\":\n  Suite"))
	})

	It("names the plan's flags and the typed ones, leaving out whichever is empty", func() {
		plan.flags = "--race --trace"
		Expect(summary()).To(HavePrefix("Plan \"ci\" · plan flags: --race --trace\n  Suite"))
		plan.typed = []string{"--focus=billing", "-v"}
		Expect(summary()).To(HavePrefix("Plan \"ci\" · plan flags: --race --trace · typed: --focus=billing -v\n  Suite"))
		plan.flags = ""
		Expect(summary()).To(HavePrefix("Plan \"ci\" · typed: --focus=billing -v\n  Suite"))
	})

	It("notes that a dry run ran each suite in one proc", func() {
		Expect(summary()).NotTo(ContainSubstring("dry run"))
		for _, ps := range queue {
			ps.entry.suiteConfig.DryRun = true
		}
		Expect(summary()).To(HaveSuffix("\n  dry run: each suite ran in 1 proc\n"))
	})

	It("notes only the suites that dry-ran when others did not", func() {
		queue[1].entry = &planEntry{procs: 2}
		queue[0].entry.suiteConfig.DryRun = true
		Expect(summary()).To(HaveSuffix("\n  dry run: each suite with --dry-run ran in 1 proc\n"))
	})

	It("counts the suites that ran when some did not", func() {
		Expect(planSuiteCount(queue)).To(Equal("2 of 3 suites"))
		queue[2].ended, queue[2].suite.State = true, internal.TestSuiteStatePassed
		Expect(planSuiteCount(queue)).To(Equal("3 suites"))
		queue[2].suite.State = internal.TestSuiteStateFailedDueToTimeout
		Expect(planSuiteCount(queue)).To(Equal("2 of 3 suites"))
	})
})
