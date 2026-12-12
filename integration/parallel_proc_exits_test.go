package integration_test

import (
	"encoding/json"
	"encoding/xml"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/reporters"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

var _ = Describe("When a parallel process exits without reporting back", func() {
	Context("when a process exits in the middle of a spec", func() {
		It("names the process and its exit, prints only its output, and still prints the summary", func() {
			fm.MountFixture("parallel_proc_dies")
			session := startGinkgo(fm.PathTo("parallel_proc_dies"), "--no-color", "--procs=2")
			Eventually(session).Should(gexec.Exit(1))
			out, errOut := string(session.Out.Contents()), string(session.Err.Contents())
			output := out + errOut

			Ω(output).ShouldNot(ContainSubstring("timed out"))
			Ω(errOut).Should(MatchRegexp(`Ginkgo parallel process \d exited before reporting its results\.\n  Exit: exit status 3\n  Running: \[It\] The Ginkgo specs when a library calls os.Exit creates a cluster  .*parallel_proc_dies_suite_test.go:\d+\n`))
			Ω(out).Should(ContainSubstring("Ran "))
			Ω(out).Should(ContainSubstring("FAIL!"))
			Ω(out).Should(ContainSubstring("exited before reporting its results"))

			dead := regexp.MustCompile(`Ginkgo parallel process (\d) exited`).FindStringSubmatch(errOut)[1]
			Ω(errOut).Should(ContainSubstring("boot-of-proc-" + dead))
			Ω(regexp.MustCompile(`boot-of-proc-`).FindAllString(output, -1)).Should(HaveLen(1))
		})
	})

	Context("when a process exits in BeforeSuite", func() {
		It("fails the suite even though the process exited cleanly", func() {
			fm.MountFixture("parallel_proc_exits")
			session := startGinkgo(fm.PathTo("parallel_proc_exits"), "--no-color", "--procs=2")
			Eventually(session).Should(gexec.Exit(1))
			errOut := string(session.Err.Contents())
			Ω(errOut).Should(ContainSubstring("Ginkgo parallel process 2 exited before reporting its results.\n  Exit: exit status 0\n  Running: [BeforeSuite]  "))
			Ω(string(session.Out.Contents()) + errOut).ShouldNot(ContainSubstring("timed out"))
		})
	})

	Context("when a process exits before reaching RunSpecs", func() {
		It("still prints the reports of the other processes and fails the run", func() {
			fm.MountFixture("proc_exits_before_run_specs")
			session := startGinkgo(fm.PathTo("proc_exits_before_run_specs"), "--no-color", "--procs=3", "-v")
			Eventually(session).Should(gexec.Exit(1))
			out, errOut := string(session.Out.Contents()), string(session.Err.Contents())

			Ω(regexp.MustCompile(`The Ginkgo specs passes`).FindAllString(out, -1)).Should(HaveLen(4))
			Ω(out).Should(ContainSubstring("Parallel process 2 exited before it began the suite (exit status 4)"))
			Ω(errOut).Should(ContainSubstring("Ginkgo parallel process 2 exited before reporting its results.\n  Exit: exit status 4\n  Running: (it had not started the suite)\n"))
			Ω(errOut).ShouldNot(ContainSubstring("Ginkgo parallel process 1"))
			Ω(errOut).ShouldNot(ContainSubstring("Ginkgo parallel process 3"))
		})
	})
})

var _ = Describe("When parallel processes build different spec trees", func() {
	var recordDir string

	BeforeEach(func() {
		fm.MountFixture("parallel_tree_mismatch")
		recordDir = fm.AbsPathTo("parallel_tree_mismatch", "records")
		Ω(os.MkdirAll(recordDir, 0777)).Should(Succeed())
		GinkgoT().Setenv("TREE_MISMATCH_RECORD_DIR", recordDir)
	})

	ranSpecs := func() int {
		entries, err := os.ReadDir(recordDir)
		Ω(err).ShouldNot(HaveOccurred())
		return len(entries)
	}

	It("runs every spec once when every process builds the same tree", func() {
		session := startGinkgo(fm.PathTo("parallel_tree_mismatch"), "--no-color", "--procs=3")
		Eventually(session).Should(gexec.Exit(0))
		Ω(ranSpecs()).Should(Equal(6))
	})

	It("fails the run without running any spec, and explains once", func() {
		GinkgoT().Setenv("TREE_MISMATCH_DIFFER", "1")
		session := startGinkgo(fm.PathTo("parallel_tree_mismatch"), "--no-color", "--procs=3")
		Eventually(session).Should(gexec.Exit(1))
		out, errOut := string(session.Out.Contents()), string(session.Err.Contents())

		Ω(ranSpecs()).Should(BeZero())
		Ω(out).Should(ContainSubstring("FAIL! - Parallel processes built different spec trees"))
		Ω(errOut).Should(ContainSubstring("Ginkgo's parallel processes built different spec trees, so specs cannot be shared between them."))
		Ω(strings.Count(out+errOut, "built different spec trees, so specs")).Should(Equal(1))
		Ω(errOut).Should(ContainSubstring("The first difference, comparing specs sorted by text and location, is at spec 6 of 6:"))
		Ω(errOut).Should(MatchRegexp(`proc 1:  The Ginkgo specs passes on proc 1  \(.*parallel_tree_mismatch_suite_test.go:\d+\)`))
		Ω(errOut).Should(MatchRegexp(`proc 2:  The Ginkgo specs passes on proc 2  \(.*parallel_tree_mismatch_suite_test.go:\d+\)`))
		Ω(errOut).Should(ContainSubstring("GinkgoParallelProcess()"))
	})
})

var _ = Describe("When parallel processes build their specs from a map", func() {
	var recordDir string

	BeforeEach(func() {
		fm.MountFixture("parallel_ordered_map")
		recordDir = fm.AbsPathTo("parallel_ordered_map", "records")
		GinkgoT().Setenv("ORDERED_MAP_RECORD_DIR", recordDir)
	})

	DescribeTable("runs every spec exactly once, including those in an Ordered container",
		func(args ...string) {
			Ω(os.MkdirAll(recordDir, 0777)).Should(Succeed())
			session := startGinkgo(fm.PathTo("parallel_ordered_map"), append([]string{"--no-color", "--procs=2"}, args...)...)
			Eventually(session).Should(gexec.Exit(0))
			Ω(string(session.Out.Contents())).Should(ContainSubstring("Ran 16 of 16 Specs"))
			entries, err := os.ReadDir(recordDir)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(entries).Should(HaveLen(16))
		},
		Entry("in order"),
		Entry("with seed 1", "--seed=1"),
		Entry("with seed 2", "--seed=2"),
		Entry("with seed 3", "--seed=3"),
		Entry("with --randomize-all and seed 1", "--randomize-all", "--seed=1"),
		Entry("with --randomize-all and seed 2", "--randomize-all", "--seed=2"),
		Entry("with --randomize-all and seed 3", "--randomize-all", "--seed=3"),
	)
})

var _ = Describe("When a parallel process vanishes while reports are being written", func() {
	var recordDir, outputDir string

	BeforeEach(func() {
		fm.MountFixture("parallel_proc_vanishes")
		recordDir, outputDir = GinkgoT().TempDir(), GinkgoT().TempDir()
		GinkgoT().Setenv("PROC_VANISHES_RECORD_DIR", recordDir)
	})

	runAndLoadReports := func(vanishingProc string) (string, types.Report, reporters.JUnitTestSuites) {
		GinkgoHelper()
		GinkgoT().Setenv("PROC_VANISHES_PROC", vanishingProc)
		session := startGinkgo(fm.PathTo("parallel_proc_vanishes"), "--no-color", "--procs=2", "--json-report=report.json", "--junit-report=report.xml", "--output-dir="+outputDir)
		Eventually(session).Should(gexec.Exit(1))
		output := string(session.Out.Contents()) + string(session.Err.Contents())
		Ω(output).ShouldNot(ContainSubstring("Could not open"))

		var jsonReports []types.Report
		contents, err := os.ReadFile(filepath.Join(outputDir, "report.json"))
		Ω(err).ShouldNot(HaveOccurred())
		Ω(json.Unmarshal(contents, &jsonReports)).Should(Succeed())
		Ω(jsonReports).Should(HaveLen(1))

		var junitReports reporters.JUnitTestSuites
		contents, err = os.ReadFile(filepath.Join(outputDir, "report.xml"))
		Ω(err).ShouldNot(HaveOccurred())
		Ω(xml.Unmarshal(contents, &junitReports)).Should(Succeed())
		return output, jsonReports[0], junitReports
	}

	specWithText := func(report types.Report, text string) types.SpecReport {
		GinkgoHelper()
		for _, spec := range report.SpecReports {
			if spec.LeafNodeType == types.NodeTypeIt && spec.LeafNodeText == text {
				return spec
			}
		}
		Fail("no spec named " + text)
		return types.SpecReport{}
	}

	Context("when process 1 vanishes in the middle of a spec", func() {
		It("still writes the reports, with the reason, the specs both processes finished, and a failed spec holding the process's output", func() {
			_, report, junit := runAndLoadReports("1")

			Ω(report.SuiteSucceeded).Should(BeFalse())
			Ω(report.SpecialSuiteFailureReasons).Should(ConsistOf(MatchRegexp(`^Parallel process 1 exited before reporting its results \(exit status 2\), while running \[It\] Clusters vanishes on the chosen process \(\d\) \(.*parallel_proc_vanishes_suite_test.go:\d+\)$`)))

			for _, text := range []string{"meets another process (1)", "meets another process (2)", "passes at the end (1)", "passes at the end (2)"} {
				Ω(specWithText(report, text).State).Should(Equal(types.SpecStatePassed), text)
			}
			meetings := []types.SpecReport{specWithText(report, "meets another process (1)"), specWithText(report, "meets another process (2)")}
			Ω([]int{meetings[0].ParallelProcess, meetings[1].ParallelProcess}).Should(ConsistOf(1, 2))

			failed := types.SpecReports(report.SpecReports).WithState(types.SpecStateFailed)
			Ω(failed).Should(HaveLen(1))
			Ω(failed[0].LeafNodeText).Should(MatchRegexp(`^vanishes on the chosen process \(\d\)$`))
			Ω(failed[0].ContainerHierarchyTexts).Should(Equal([]string{"Clusters"}))
			Ω(failed[0].ParallelProcess).Should(Equal(1))
			Ω(failed[0].Failure.Message).Should(Equal("Parallel process 1 exited before this spec finished (exit status 2)"))
			Ω(failed[0].CapturedStdOutErr).Should(ContainSubstring("boom-from-proc-1"))

			Ω(junit.Failures).Should(BeNumerically(">=", 1))
			Ω(junit.TestSuites).Should(HaveLen(1))
			var failures []string
			for _, testCase := range junit.TestSuites[0].TestCases {
				if testCase.Failure != nil {
					failures = append(failures, testCase.Failure.Message)
				}
			}
			Ω(failures).Should(ConsistOf(ContainSubstring("Parallel process 1 exited before this spec finished")))
			Ω(junit.Tests).Should(BeNumerically(">=", 6))
		})
	})

	Context("when the process that vanishes had already failed a spec", func() {
		It("keeps that spec's failure message in the JSON and JUnit reports", func() {
			GinkgoT().Setenv("PROC_VANISHES_FAIL_FIRST", "1")
			_, report, junit := runAndLoadReports("2")

			failed := types.SpecReports(report.SpecReports).WithState(types.SpecStateFailed)
			Ω(failed).Should(HaveLen(2))
			earlier := specWithText(report, "fails before the process vanishes (1)")
			if earlier.State != types.SpecStateFailed {
				earlier = specWithText(report, "fails before the process vanishes (2)")
			}
			Ω(earlier.State).Should(Equal(types.SpecStateFailed))
			Ω(earlier.ParallelProcess).Should(Equal(2))
			Ω(earlier.Failure.Message).Should(Equal("failed before the process vanished\nExpected\n    <int>: 2\nto equal\n    <int>: 0"))
			Ω(earlier.Failure.Location.FileName).Should(HaveSuffix("parallel_proc_vanishes_suite_test.go"))
			Ω(earlier.CapturedStdOutErr).Should(BeEmpty())

			var failures []string
			for _, testCase := range junit.TestSuites[0].TestCases {
				if testCase.Failure != nil {
					failures = append(failures, testCase.Failure.Message)
				}
			}
			Ω(failures).Should(ConsistOf(
				ContainSubstring("failed before the process vanished"),
				ContainSubstring("Parallel process 2 exited before this spec finished"),
			))
		})
	})

	Context("when a non-primary process vanishes in the middle of a spec", func() {
		It("runs the user's ReportAfterSuite with a partial report, and writes the reports", func() {
			_, report, junit := runAndLoadReports("2")

			var received struct {
				SuiteSucceeded             bool
				SpecialSuiteFailureReasons []string
				NumSpecReports             int
			}
			contents, err := os.ReadFile(filepath.Join(recordDir, "report-after-suite.json"))
			Ω(err).ShouldNot(HaveOccurred())
			Ω(json.Unmarshal(contents, &received)).Should(Succeed())
			Ω(received.SuiteSucceeded).Should(BeFalse())
			Ω(received.SpecialSuiteFailureReasons).Should(ConsistOf(MatchRegexp(`^Parallel process 2 exited before reporting its results \(exit status 2\), while running \[It\] Clusters vanishes on the chosen process`)))
			Ω(received.NumSpecReports).Should(BeNumerically(">=", 6))

			Ω(report.SuiteSucceeded).Should(BeFalse())
			Ω(report.SpecialSuiteFailureReasons).Should(Equal(received.SpecialSuiteFailureReasons))
			failed := types.SpecReports(report.SpecReports).WithState(types.SpecStateFailed)
			Ω(failed).Should(HaveLen(1))
			Ω(failed[0].ParallelProcess).Should(Equal(2))
			Ω(failed[0].CapturedStdOutErr).Should(ContainSubstring("boom-from-proc-2"))
			Ω(junit.Failures).Should(BeNumerically(">=", 1))
		})
	})
})
