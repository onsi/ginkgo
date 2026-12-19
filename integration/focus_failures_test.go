package integration_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"

	. "github.com/onsi/ginkgo/v2/internal/test_helpers"
)

var _ = Describe("--focus-failures", func() {
	BeforeEach(func() {
		fm.MountFixture("focus_failures")
	})

	ranSpecs := func(report types.Report) []string {
		texts := []string{}
		for _, specReport := range report.SpecReports {
			if specReport.LeafNodeType.Is(types.NodeTypeIt) && !specReport.State.Is(types.SpecStateSkipped|types.SpecStatePending) {
				texts = append(texts, specReport.FullText())
			}
		}
		return texts
	}

	recordFailures := func(args ...string) {
		session := startGinkgo(fm.PathTo("focus_failures"), append([]string{"--no-color", "--json-report=report.json"}, args...)...)
		Eventually(session).Should(gexec.Exit(1))
	}

	DescribeTable("reruns exactly the specs that failed",
		func(args ...string) {
			recordFailures(append(args, "./first")...)
			first := fm.LoadJSONReports("focus_failures", "report.json")[0]
			Ω(ranSpecs(first)).Should(ConsistOf("First passes", "First fails", "First when nested passes", "First when nested panics", "First passes again"))

			session := startGinkgo(fm.PathTo("focus_failures"), append([]string{"--no-color", "--focus-failures=report.json", "--json-report=rerun.json"}, append(args, "./first")...)...)
			Eventually(session).Should(gexec.Exit(1))
			Ω(session).Should(gbytes.Say("Will run 2 of 7 specs"))

			rerun := fm.LoadJSONReports("focus_failures", "rerun.json")[0]
			Ω(ranSpecs(rerun)).Should(ConsistOf("First fails", "First when nested panics"))
			specs := Reports(rerun.SpecReports)
			Ω(specs.FindByFullText("First fails")).Should(HaveFailed("first failure"))
			Ω(specs.FindByFullText("First when nested panics")).Should(HavePanicked("first panic"))
		},
		Entry("in series"),
		Entry("in parallel", "--procs=2"),
	)

	It("reruns the failures of each suite in a recursive run", func() {
		recordFailures("-r", "--keep-going")

		session := startGinkgo(fm.PathTo("focus_failures"), "--no-color", "-r", "--keep-going", "--focus-failures=report.json", "--json-report=rerun.json")
		Eventually(session).Should(gexec.Exit(1))

		rerun := fm.LoadJSONReports("focus_failures", "rerun.json")
		Ω(rerun).Should(HaveLen(2))
		Ω(rerun[0].SuiteDescription).Should(Equal("First Suite"))
		Ω(ranSpecs(rerun[0])).Should(ConsistOf("First fails", "First when nested panics"))
		Ω(rerun[1].SuiteDescription).Should(Equal("Second Suite"))
		Ω(ranSpecs(rerun[1])).Should(ConsistOf("Second fails"))
	})

	It("composes with the other filters", func() {
		recordFailures("./first")

		session := startGinkgo(fm.PathTo("focus_failures"), "--no-color", "--focus-failures=report.json", "--label-filter=nested", "--json-report=rerun.json", "./first")
		Eventually(session).Should(gexec.Exit(1))

		rerun := fm.LoadJSONReports("focus_failures", "rerun.json")[0]
		Ω(ranSpecs(rerun)).Should(ConsistOf("First when nested panics"))
	})

	It("works when the test binary is run directly", func() {
		recordFailures("./first")
		Eventually(startGinkgo(fm.PathTo("focus_failures", "first"), "build")).Should(gexec.Exit(0))

		cmd := exec.Command("./first.test", "--ginkgo.no-color", "--ginkgo.focus-failures=../report.json", "--ginkgo.json-report=direct.json")
		cmd.Dir = fm.PathTo("focus_failures", "first")
		session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
		Ω(err).ShouldNot(HaveOccurred())
		Eventually(session).Should(gexec.Exit(1))

		direct := fm.LoadJSONReports("focus_failures", "first/direct.json")[0]
		Ω(ranSpecs(direct)).Should(ConsistOf("First fails", "First when nested panics"))
	})

	DescribeTable("warns about a recorded failure that matches no spec",
		func(args ...string) {
			recordFailures("./first")
			fm.WriteFile("focus_failures", "first/first_test.go", strings.Replace(fm.ContentOf("focus_failures", "first/first_test.go"), `It("fails"`, `It("fails differently"`, 1))

			session := startGinkgo(fm.PathTo("focus_failures"), append([]string{"--no-color", "--focus-failures=report.json"}, append(args, "./first")...)...)
			Eventually(session).Should(gexec.Exit(1))
			Ω(session).Should(gbytes.Say(`--focus-failures: no spec in suite "First Suite" matches the recorded failure "First fails" at .*first_test.go:9, so it was not rerun`))
			Ω(session.Out.Contents()).Should(ContainSubstring("Ran 1 of 7 Specs"))
		},
		Entry("in series"),
		Entry("in parallel", "--procs=2"),
	)

	It("runs nothing, and says so, when the report records no failures for the suite", func() {
		session := startGinkgo(fm.PathTo("focus_failures"), "--no-color", "--json-report=report.json", "--focus=passes", "./first")
		Eventually(session).Should(gexec.Exit(0))

		session = startGinkgo(fm.PathTo("focus_failures"), "--no-color", "--focus-failures=report.json", "./first")
		Eventually(session).Should(gexec.Exit(0))
		Ω(session).Should(gbytes.Say(`--focus-failures: no failures recorded for suite "First Suite" in .*report.json`))
		Ω(session.Out.Contents()).Should(ContainSubstring("Ran 0 of 7 Specs"))
	})

	Describe("identifying the suite in a report", func() {
		var suiteReports []types.Report

		writeReport := func(reports ...types.Report) {
			data, err := json.Marshal(reports)
			Ω(err).ShouldNot(HaveOccurred())
			fm.WriteFile("focus_failures", "report.json", string(data))
		}

		// the path a suite would have in another checkout of this module, in a module directory with the given name
		inAnotherCheckout := func(suitePath string, moduleDirName string) string {
			moduleRoot, err := filepath.Abs("..")
			Ω(err).ShouldNot(HaveOccurred())
			relative, err := filepath.Rel(moduleRoot, suitePath)
			Ω(err).ShouldNot(HaveOccurred())
			return filepath.Join(GinkgoT().TempDir(), moduleDirName, relative)
		}

		BeforeEach(func() {
			recordFailures("./first")
			suiteReports = fm.LoadJSONReports("focus_failures", "report.json")
			Ω(suiteReports).Should(HaveLen(1))
		})

		It("reruns the failures a second checkout of the module recorded, even though that checkout still exists and is named differently", func() {
			other := inAnotherCheckout(suiteReports[0].SuitePath, "a-git-worktree")
			Ω(os.MkdirAll(other, 0755)).Should(Succeed())
			fm.WriteFile("focus_failures", "report.json", strings.ReplaceAll(fm.ContentOf("focus_failures", "report.json"), suiteReports[0].SuitePath, other))

			session := startGinkgo(fm.PathTo("focus_failures"), "--no-color", "--focus-failures=report.json", "--json-report=rerun.json", "./first")
			Eventually(session).Should(gexec.Exit(1))
			Ω(ranSpecs(fm.LoadJSONReports("focus_failures", "rerun.json")[0])).Should(ConsistOf("First fails", "First when nested panics"))
		})

		It("reruns the whole suite when another checkout's suite failed to compile", func() {
			writeReport(types.Report{
				SuitePath:                  inAnotherCheckout(suiteReports[0].SuitePath, "ci-checkout"),
				SuiteSucceeded:             false,
				SpecialSuiteFailureReasons: []string{"Failed to compile first:\n\n./first_test.go:9:2: undefined: nope"},
			})

			session := startGinkgo(fm.PathTo("focus_failures"), "--no-color", "--focus-failures=report.json", "--json-report=rerun.json", "./first")
			Eventually(session).Should(gexec.Exit(1))
			Ω(session).Should(gbytes.Say(`--focus-failures: suite "First Suite" did not run in .*report.json \(Failed to compile first\), so every spec in it counts as a failure`))
			Ω(ranSpecs(fm.LoadJSONReports("focus_failures", "rerun.json")[0])).Should(ConsistOf("First passes", "First fails", "First when nested passes", "First when nested panics", "First passes again"))
		})

		It("does not rerun a suite on the strength of a report that only records a different package with the same trailing name", func() {
			fm.MountFixture("focus_failures_same_suite")
			session := startGinkgo(fm.PathTo("focus_failures_same_suite"), "--no-color", "--json-report=report.json", "./dupB/x")
			Eventually(session).Should(gexec.Exit(1))
			fm.RemoveFile("focus_failures_same_suite", "dupB")

			session = startGinkgo(fm.PathTo("focus_failures_same_suite"), "--no-color", "--focus-failures=report.json", "./dupA/x")
			Eventually(session).Should(gexec.Exit(0))
			Ω(session).Should(gbytes.Say(`--focus-failures: no failures recorded for suite "Same Suite" in .*report.json`))
			Ω(session.Out.Contents()).Should(ContainSubstring("Ran 0 of 1 Specs"))
		})

		It("names the suite in each message of a recursive run", func() {
			session := startGinkgo(fm.PathTo("focus_failures"), "--no-color", "-r", "--keep-going", "--json-report=all.json")
			Eventually(session).Should(gexec.Exit(1))

			fm.WriteFile("focus_failures", "first/first_test.go", strings.Replace(fm.ContentOf("focus_failures", "first/first_test.go"), `It("fails"`, `It("fails differently"`, 1))
			session = startGinkgo(fm.PathTo("focus_failures"), "--no-color", "-r", "--keep-going", "--focus-failures=all.json")
			Eventually(session).Should(gexec.Exit(1))
			Ω(session.Out.Contents()).Should(MatchRegexp(`--focus-failures: no spec in suite "First Suite" matches the recorded failure "First fails" at .*first_test.go:9`))
		})
	})

	It("fails clearly when the report is missing", func() {
		session := startGinkgo(fm.PathTo("focus_failures"), "--no-color", "--focus-failures=missing.json", "./first")
		Eventually(session).Should(gexec.Exit(1))
		Ω(session.Err).Should(gbytes.Say("--focus-failures could not read its report"))
		Ω(session.Err).Should(gbytes.Say("missing.json"))
		Ω(session.Out.Contents()).ShouldNot(ContainSubstring("Running Suite"))
	})
})
