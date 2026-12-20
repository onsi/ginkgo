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
	"github.com/onsi/ginkgo/v2/internal/interrupt_handler"
	"github.com/onsi/ginkgo/v2/types"
)

var _ = Describe("selectPlan", func() {
	// entriesFor writes a plan file in a module of its own, and returns the entries of its plan "p" as the arguments choose them
	entriesFor := func(plan string, args ...string) []*planEntry {
		GinkgoHelper()
		dir := GinkgoT().TempDir()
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
		selected := selectPlan(flags, rest, &suiteConfig, &reporterConfig, &cliConfig, &goFlagsConfig)
		Expect(selected).NotTo(BeNil())
		return selected.entries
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

	It("gives each entry its procs", func() {
		Expect(procsOf(entriesFor(entries))).To(Equal([]int{3, 2, 1}))
	})

	It("runs every entry in one proc when --dry-run is typed", func() {
		Expect(procsOf(entriesFor(entries, "--dry-run"))).To(Equal([]int{1, 1, 1}))
	})

	It("runs every entry in one proc when the plan's flags set --dry-run", func() {
		plan := `{"plans": {"p": {"max-procs": 4, "flags": "--dry-run", "run": [{"packages": ["./a"], "procs": 3}, {"packages": ["./b"], "procs": 2}]}}}`
		Expect(procsOf(entriesFor(plan))).To(Equal([]int{1, 1}))
	})

	It("runs only the entry whose flags set --dry-run in one proc", func() {
		plan := `{"plans": {"p": {"max-procs": 4, "run": [{"packages": ["./a"], "procs": 3}, {"packages": ["./b"], "procs": 2, "flags": "--dry-run"}]}}}`
		Expect(procsOf(entriesFor(plan))).To(Equal([]int{3, 1}))
	})

	It("lets a typed --dry-run=false keep the procs of a plan that sets --dry-run", func() {
		plan := `{"plans": {"p": {"max-procs": 4, "flags": "--dry-run", "run": [{"packages": ["./a"], "procs": 3}]}}}`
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
