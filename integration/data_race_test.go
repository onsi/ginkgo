package integration_test

import (
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/ginkgo/v2/internal/test_helpers"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

var _ = Describe("Data races", MarkSlow, func() {
	const message = "Data race detected.  See the race detector's report for the goroutines involved."

	BeforeEach(func() {
		if !raceDetectorSupported() {
			Skip("race detection is not supported")
		}
		GinkgoT().Setenv("GORACE", "atexit_sleep_ms=0")
		fm.MountFixture("data_race")
	})

	run := func(args ...string) (string, string) {
		GinkgoHelper()
		args = append([]string{"--no-color", "--race", "--json-report=out.json", "--junit-report=out.xml"}, args...)
		session := startGinkgo(fm.PathTo("data_race"), args...)
		Eventually(session).WithTimeout(2 * time.Minute).Should(gexec.Exit(1))
		return string(session.Out.Contents()), string(session.Err.Contents())
	}

	DescribeTable("fails the spec that raced, and only that spec, in the console and the reports", func(args ...string) {
		stdout, stderr := run(args...)
		Ω(stdout).Should(ContainSubstring("[FAIL] data races [It] races"))
		Ω(stdout).Should(ContainSubstring("FAIL! -- 1 Passed | 1 Failed"))
		Ω(stdout).Should(ContainSubstring("WARNING: DATA RACE"))
		Ω(stderr).ShouldNot(ContainSubstring("after Ginkgo reported a successful suite"))

		reports := fm.LoadJSONReports("data_race", "out.json")
		Ω(reports).Should(HaveLen(1))
		Ω(reports[0].SuiteSucceeded).Should(BeFalse())
		Ω(reports[0].SpecialSuiteFailureReasons).Should(BeEmpty())
		specs := Reports(reports[0].SpecReports)
		Ω(specs.Find("races")).Should(HaveFailed(Equal(message)))
		Ω(specs.Find("does not race")).Should(HavePassed())

		junit := fm.LoadJUnitReport("data_race", "out.xml")
		Ω(junit.TestSuites).Should(HaveLen(1))
		Ω(junit.TestSuites[0].Failures).Should(Equal(1))
		for _, testCase := range junit.TestSuites[0].TestCases {
			if testCase.Name == "[It] data races races" {
				Ω(testCase.Status).Should(Equal("failed"))
				Ω(testCase.Failure.Message).Should(Equal(message))
			} else {
				Ω(testCase.Failure).Should(BeNil())
			}
		}
	},
		Entry("in series"),
		Entry("in series, with --keep-separate-reports", "--keep-separate-reports"),
		Entry("in parallel", "--procs=2"),
		Entry("in parallel, with --keep-separate-reports", "--procs=2", "--keep-separate-reports"),
	)

	It("says nothing of a data race when a passing parallel run prints the race detector's warning", func() {
		GinkgoT().Setenv("PRINT_WARNING", "1")
		session := startGinkgo(fm.PathTo("data_race"), "--no-color", "--procs=2", "--output-interceptor-mode=none")
		Eventually(session).Should(gexec.Exit(0))
		Ω(string(session.Out.Contents())).Should(ContainSubstring("SUCCESS! -- 1 Passed"))
		Ω(string(session.Err.Contents())).Should(BeEmpty())
	})

	It("says only that a parallel process printed the warning when a spec prints it and fails for another reason", func() {
		GinkgoT().Setenv("PRINT_WARNING", "and fail")
		session := startGinkgo(fm.PathTo("data_race"), "--no-color", "--procs=2", "--output-interceptor-mode=none")
		Eventually(session).Should(gexec.Exit(1))
		Ω(string(session.Out.Contents())).Should(ContainSubstring("FAIL! -- 0 Passed | 1 Failed"))
		Ω(string(session.Err.Contents())).Should(MatchRegexp(`Parallel process \d printed a data race warning\.\n(.*\n)*WARNING: DATA RACE`))
		Ω(string(session.Err.Contents())).ShouldNot(ContainSubstring("detected"))
	})

	It("fails the suite, and shows the race detector's report, when a parallel process races outside of a spec", func() {
		GinkgoT().Setenv("RACE_IN_TREE", "1")
		stdout, stderr := run("--procs=2")
		Ω(stdout).Should(ContainSubstring("FAIL! - Data race detected -- 1 Passed | 0 Failed"))
		Ω(stderr).Should(ContainSubstring("Parallel process 1 printed a data race warning."))
		Ω(stderr).Should(ContainSubstring("Parallel process 2 printed a data race warning."))
		Ω(stderr).Should(ContainSubstring("WARNING: DATA RACE"))
		Ω(stderr).ShouldNot(ContainSubstring("after Ginkgo reported a successful suite"))

		report := fm.LoadJSONReports("data_race", "out.json")[0]
		Ω(report.SuiteSucceeded).Should(BeFalse())
		Ω(report.SpecialSuiteFailureReasons).Should(Equal([]string{"Data race detected"}))
		Ω(report.SpecReports.CountWithState(types.SpecStateFailureStates)).Should(Equal(0))
	})
})
