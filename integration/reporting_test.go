package integration_test

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/ginkgo/v2/internal/test_helpers"
	"github.com/onsi/ginkgo/v2/reporters"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"
)

var _ = Describe("Reporting", func() {
	BeforeEach(func() {
		fm.MountFixture("reporting")
	})

	Describe("in-suite reporting with ReportBeforeEach, ReportAfterEach, ReportBeforeSuite and ReportAfterSuite", func() {
		It("preview thes uite via ReportBeforeSuite", func() {
			session := startGinkgo(fm.PathTo("reporting"), "--no-color", "--seed=17", "--procs=2")
			Eventually(session).Should(gexec.Exit(1))

			report, err := os.ReadFile(fm.PathTo("reporting", "report-before-suite-1.out"))
			Ω(err).ShouldNot(HaveOccurred())
			lines := strings.Split(string(report), "\n")
			Ω(lines).Should(ConsistOf(
				"ReportingFixture Suite - 17",
				"7 of 8",
			))
		})

		It("reports on each test via ReportBeforeEach", func() {
			session := startGinkgo(fm.PathTo("reporting"), "--no-color")
			Eventually(session).Should(gexec.Exit(1))

			report, err := os.ReadFile(fm.PathTo("reporting", "report-before-each.out"))
			Ω(err).ShouldNot(HaveOccurred())
			lines := strings.Split(string(report), "\n")
			Ω(lines).Should(ConsistOf(
				"passes - INVALID SPEC STATE",
				"is labelled - INVALID SPEC STATE",
				"fails - INVALID SPEC STATE",
				"panics - INVALID SPEC STATE",
				"has a progress report - INVALID SPEC STATE",
				"is pending - pending",
				"is skipped - INVALID SPEC STATE",
				"times out and fails during cleanup - INVALID SPEC STATE",
				"",
			))
		})

		It("reports on each test via ReportAfterEach", func() {
			session := startGinkgo(fm.PathTo("reporting"), "--no-color")
			Eventually(session).Should(gexec.Exit(1))

			report, err := os.ReadFile(fm.PathTo("reporting", "report-after-each.out"))
			Ω(err).ShouldNot(HaveOccurred())
			lines := strings.Split(string(report), "\n")
			Ω(lines).Should(ConsistOf(
				"passes - passed",
				"is labelled - passed",
				"fails - failed",
				"panics - panicked",
				"has a progress report - passed",
				"is pending - pending",
				"is skipped - skipped",
				"times out and fails during cleanup - timedout",
				"",
			))
		})

		It("reports on all the tests via ReportAfterSuite", func() {
			session := startGinkgo(fm.PathTo("reporting"), "--no-color", "--seed=17")
			Eventually(session).Should(gexec.Exit(1))

			report, err := os.ReadFile(fm.PathTo("reporting", "report-after-suite.out"))
			Ω(err).ShouldNot(HaveOccurred())
			lines := strings.Split(string(report), "\n")
			Ω(lines).Should(ConsistOf(
				"ReportingFixture Suite - 17",
				"1: [ReportBeforeSuite] - passed",
				"1: [BeforeSuite] - passed",
				"passes - passed",
				"is labelled - passed",
				"fails - failed",
				"panics - panicked",
				"has a progress report - passed",
				"is pending - pending",
				"is skipped - skipped",
				"times out and fails during cleanup - timedout",
				"1: [DeferCleanup (Suite)] - passed",
				"1: [DeferCleanup (Suite)] - passed",
				"",
			))
		})

		Context("when running in parallel", func() {
			It("reports only runs ReportBeforeSuite on proc 1 and reports on all the tests via ReportAfterSuite", func() {
				session := startGinkgo(fm.PathTo("reporting"), "--no-color", "--seed=17", "--procs=2")
				Eventually(session).Should(gexec.Exit(1))

				By("validating the ReportBeforeSuite report")
				report, err := os.ReadFile(fm.PathTo("reporting", "report-before-suite-1.out"))
				Ω(err).ShouldNot(HaveOccurred())
				lines := strings.Split(string(report), "\n")
				Ω(lines).Should(ConsistOf(
					"ReportingFixture Suite - 17",
					"7 of 8",
				))

				By("ensuring there is only one ReportBeforeSuite report")
				Ω(fm.PathTo("reporting", "report-before-suite-2.out")).ShouldNot(BeARegularFile())

				By("validating the ReportAfterSuite report")
				report, err = os.ReadFile(fm.PathTo("reporting", "report-after-suite.out"))
				Ω(err).ShouldNot(HaveOccurred())
				lines = strings.Split(string(report), "\n")
				Ω(lines).Should(ConsistOf(
					"ReportingFixture Suite - 17",
					"1: [ReportBeforeSuite] - passed",
					"1: [BeforeSuite] - passed",
					"2: [BeforeSuite] - passed",
					"passes - passed",
					"is labelled - passed",
					"fails - failed",
					"panics - panicked",
					"has a progress report - passed",
					"is pending - pending",
					"is skipped - skipped",
					"times out and fails during cleanup - timedout",
					"1: [DeferCleanup (Suite)] - passed",
					"1: [DeferCleanup (Suite)] - passed",
					"2: [DeferCleanup (Suite)] - passed",
					"2: [DeferCleanup (Suite)] - passed",
					"",
				))
			})
		})

		Context("when a ReportAfterSuite node fails", func() {
			It("reports on it", func() {
				session := startGinkgo(fm.PathTo("reporting"), "--no-color", "--seed=17", "--procs=2")
				Eventually(session).Should(gexec.Exit(1))

				Ω(string(session.Out.Contents())).Should(ContainSubstring("[ReportAfterSuite] my report"))
				Ω(string(session.Out.Contents())).Should(ContainSubstring("fail!\n  In [ReportAfterSuite] at:"))
			})
		})
	})

	Describe("JSON and JUnit reporting", func() {
		checkJSONReport := func(report types.Report) {
			Ω(report.SuitePath).Should(Equal(fm.AbsPathTo("reporting")))
			Ω(report.SuiteDescription).Should(Equal("ReportingFixture Suite"))
			Ω(report.SuiteConfig.ParallelTotal).Should(Equal(2))
			Ω(report.SpecReports).Should(HaveLen(16)) //8 tests + (1 before-suite + 2 defercleanup after-suite)*2(nodes) + 1 report-before-suite + 1 report-after-suite

			specReports := Reports(report.SpecReports)
			Ω(specReports.WithLeafNodeType(types.NodeTypeIt)).Should(HaveLen(8))
			Ω(specReports.Find("passes")).Should(HavePassed())
			Ω(specReports.Find("is labelled")).Should(HavePassed())
			Ω(specReports.Find("is labelled").Labels()).Should(Equal([]string{"dog", "cat"}))
			Ω(specReports.Find("fails")).Should(HaveFailed("fail!", types.FailureNodeIsLeafNode, CapturedGinkgoWriterOutput("some ginkgo-writer output")))
			Ω(specReports.Find("panics")).Should(HavePanicked("boom"))
			Ω(specReports.Find("is pending")).Should(BePending())
			Ω(specReports.Find("is skipped").State).Should(Equal(types.SpecStateSkipped))
			Ω(specReports.Find("times out and fails during cleanup")).Should(HaveTimedOut("A node timeout occurred"))
			Ω(specReports.Find("times out and fails during cleanup").AdditionalFailures[0].Failure.Message).Should(Equal("double-whammy"))
			Ω(specReports.Find("times out and fails during cleanup").AdditionalFailures[0].Failure.FailureNodeType).Should(Equal(types.NodeTypeCleanupAfterEach))
			Ω(specReports.FindByLeafNodeType(types.NodeTypeReportBeforeSuite)).Should(HavePassed())
			Ω(specReports.Find("my report")).Should(HaveFailed("fail!", types.FailureNodeIsLeafNode, types.NodeTypeReportAfterSuite))
			Ω(specReports.FindByLeafNodeType(types.NodeTypeBeforeSuite)).Should(HavePassed())
			Ω(specReports.FindByLeafNodeType(types.NodeTypeCleanupAfterSuite)).Should(HavePassed())

			//check that progress reporst are correctly embedded
			Ω(specReports.Find("passes").ProgressReports).Should(BeEmpty())
			Ω(specReports.Find("has a progress report").ProgressReports).ShouldNot(BeEmpty())
			var highlightedFunction types.FunctionCall
			for _, functionCall := range specReports.Find("has a progress report").ProgressReports[0].SpecGoroutine().Stack {
				if functionCall.Highlight {
					highlightedFunction = functionCall
					break
				}
			}
			Ω(highlightedFunction).ShouldNot(BeZero())
			Ω(highlightedFunction.Source[highlightedFunction.SourceHighlight]).Should(ContainSubstring("time.Sleep("))
		}

		checkJSONSubpackageReport := func(report types.Report) {
			Ω(report.SuitePath).Should(Equal(fm.AbsPathTo("reporting", "reporting_sub_package")))
			Ω(report.SuiteDescription).Should(Equal("Reporting SubPackage Suite"))
			Ω(report.SuiteConfig.ParallelTotal).Should(Equal(2))
			Ω(report.SpecReports).Should(HaveLen(3))

			specReports := Reports(report.SpecReports)
			Ω(specReports.Find("passes here too")).Should(HavePassed())
			Ω(specReports.Find("fails here too")).Should(HaveFailed("fail!", types.FailureNodeIsLeafNode, CapturedStdOutput("some std output")))
			Ω(specReports.Find("panics here too")).Should(HavePanicked("bam!"))
		}

		checkJSONFailedCompilationReport := func(report types.Report) {
			Ω(report.SuitePath).Should(Equal(fm.AbsPathTo("reporting", "malformed_sub_package")))
			Ω(report.SuiteDescription).Should(Equal(""))
			Ω(report.SuiteConfig.RandomSeed).Should(Equal(int64(17)))
			Ω(report.SpecialSuiteFailureReasons).Should(ContainElement(ContainSubstring("Failed to compile malformed_sub_package:")))
			Ω(report.SpecReports).Should(HaveLen(0))
		}

		getTestCase := func(name string, tests []reporters.JUnitTestCase) reporters.JUnitTestCase {
			for _, test := range tests {
				if test.Name == name {
					return test
				}
			}

			return reporters.JUnitTestCase{}
		}

		checkJUnitReport := func(suite reporters.JUnitTestSuite) {
			Ω(suite.Name).Should(Equal("ReportingFixture Suite"))
			Ω(suite.Package).Should(Equal(fm.AbsPathTo("reporting")))
			Ω(suite.Tests).Should(Equal(16))
			Ω(suite.Disabled).Should(Equal(1))
			Ω(suite.Skipped).Should(Equal(1))
			Ω(suite.Errors).Should(Equal(1))
			Ω(suite.Failures).Should(Equal(3))
			Ω(suite.Properties.WithName("SuiteSucceeded")).Should(Equal("false"))
			Ω(suite.Properties.WithName("RandomSeed")).Should(Equal("17"))
			Ω(suite.Properties.WithName("ParallelTotal")).Should(Equal("2"))
			Ω(getTestCase("[ReportBeforeSuite]", suite.TestCases).Status).Should(Equal("passed"))
			Ω(getTestCase("[BeforeSuite]", suite.TestCases).Status).Should(Equal("passed"))
			Ω(getTestCase("[It] reporting test passes", suite.TestCases).Classname).Should(Equal("ReportingFixture Suite"))
			Ω(getTestCase("[It] reporting test passes", suite.TestCases).Status).Should(Equal("passed"))
			Ω(getTestCase("[It] reporting test passes", suite.TestCases).Failure).Should(BeNil())
			Ω(getTestCase("[It] reporting test passes", suite.TestCases).Error).Should(BeNil())
			Ω(getTestCase("[It] reporting test passes", suite.TestCases).Skipped).Should(BeNil())

			Ω(getTestCase("[It] reporting test labelled tests is labelled [dog, cat]", suite.TestCases).Status).Should(Equal("passed"))

			Ω(getTestCase("[It] reporting test panics", suite.TestCases).Status).Should(Equal("panicked"))
			Ω(getTestCase("[It] reporting test panics", suite.TestCases).Error.Message).Should(Equal("boom"))
			Ω(getTestCase("[It] reporting test panics", suite.TestCases).Error.Type).Should(Equal("panicked"))

			Ω(getTestCase("[It] reporting test fails", suite.TestCases).Failure.Message).Should(Equal("fail!"))
			Ω(getTestCase("[It] reporting test fails", suite.TestCases).Status).Should(Equal("failed"))
			Ω(getTestCase("[It] reporting test fails", suite.TestCases).SystemErr).Should(ContainSubstring("some ginkgo-writer output"))

			Ω(getTestCase("[It] reporting test is pending", suite.TestCases).Status).Should(Equal("pending"))
			Ω(getTestCase("[It] reporting test is pending", suite.TestCases).Skipped.Message).Should(Equal("pending"))

			Ω(getTestCase("[DeferCleanup (Suite)]", suite.TestCases).Status).Should(Equal("passed"))
			Ω(getTestCase("[ReportAfterSuite] my report", suite.TestCases).Status).Should(Equal("failed"))

			Ω(getTestCase("[It] reporting test is skipped", suite.TestCases).Status).Should(Equal("skipped"))
			Ω(getTestCase("[It] reporting test is skipped", suite.TestCases).Skipped.Message).Should(Equal("skipped - skip"))

			Ω(getTestCase("[It] reporting test times out and fails during cleanup", suite.TestCases).Status).Should(Equal("timedout"))
			Ω(getTestCase("[It] reporting test times out and fails during cleanup", suite.TestCases).Failure.Message).Should(Equal("A node timeout occurred"))
			Ω(getTestCase("[It] reporting test times out and fails during cleanup", suite.TestCases).Failure.Description).Should(ContainSubstring("<-ctx.Done()"))
			Ω(getTestCase("[It] reporting test times out and fails during cleanup", suite.TestCases).Failure.Description).Should(ContainSubstring("[FAILED] A node timeout occurred and then the following failure was recorded in the timedout node before it exited:\nfailure-after-timeout"))
			Ω(getTestCase("[It] reporting test times out and fails during cleanup", suite.TestCases).SystemErr).Should(ContainSubstring("[FAILED] double-whammy"))

			buf := gbytes.NewBuffer()
			fmt.Fprint(buf, getTestCase("[It] reporting test has a progress report", suite.TestCases).SystemErr)
			Ω(buf).Should(gbytes.Say(`some ginkgo-writer preamble`))
			Ω(buf).Should(gbytes.Say(`reporting test has a progress report \(Spec Runtime:`))
			Ω(buf).Should(gbytes.Say(`goroutine \d+ \[sleep\]`))
			Ω(buf).Should(gbytes.Say(`>\s*time\.Sleep\(`))
			Ω(buf).Should(gbytes.Say(`some ginkgo-writer postamble`))
		}

		checkJUnitSubpackageReport := func(suite reporters.JUnitTestSuite) {
			Ω(suite.Name).Should(Equal("Reporting SubPackage Suite"))
			Ω(suite.Package).Should(Equal(fm.AbsPathTo("reporting", "reporting_sub_package")))
			Ω(suite.Tests).Should(Equal(3))
			Ω(suite.Errors).Should(Equal(1))
			Ω(suite.Failures).Should(Equal(1))
		}

		checkJUnitFailedCompilationReport := func(suite reporters.JUnitTestSuite) {
			Ω(suite.Name).Should(Equal(""))
			Ω(suite.Package).Should(Equal(fm.AbsPathTo("reporting", "malformed_sub_package")))
			Ω(suite.Properties.WithName("SpecialSuiteFailureReason")).Should(ContainSubstring("Failed to compile malformed_sub_package:"))
		}

		checkUnifiedJUnitReport := func(report reporters.JUnitTestSuites) {
			Ω(report.TestSuites).Should(HaveLen(3))
			Ω(report.Tests).Should(Equal(19))
			Ω(report.Disabled).Should(Equal(2))
			Ω(report.Errors).Should(Equal(2))
			Ω(report.Failures).Should(Equal(4))

			checkJUnitReport(report.TestSuites[0])
			checkJUnitFailedCompilationReport(report.TestSuites[1])
			checkJUnitSubpackageReport(report.TestSuites[2])
		}

		checkTeamcityReport := func(data string) {
			lines := strings.Split(data, "\n")
			Ω(lines).Should(ContainElement("##teamcity[testSuiteStarted name='ReportingFixture Suite']"))

			Ω(lines).Should(ContainElement("##teamcity[testStarted name='|[BeforeSuite|]']"))
			Ω(lines).Should(ContainElement(HavePrefix("##teamcity[testFinished name='|[BeforeSuite|]'")))

			Ω(lines).Should(ContainElement("##teamcity[testStarted name='|[It|] reporting test passes']"))
			Ω(lines).Should(ContainElement(HavePrefix("##teamcity[testFinished name='|[It|] reporting test passes'")))

			Ω(lines).Should(ContainElement("##teamcity[testStarted name='|[It|] reporting test panics']"))
			Ω(lines).Should(ContainElement(HavePrefix("##teamcity[testFailed name='|[It|] reporting test panics' message='panicked - boom'")))
			Ω(lines).Should(ContainElement(HavePrefix("##teamcity[testFinished name='|[It|] reporting test panics'")))

			Ω(lines).Should(ContainElement("##teamcity[testStarted name='|[It|] reporting test fails']"))
			Ω(lines).Should(ContainElement(HavePrefix("##teamcity[testFailed name='|[It|] reporting test fails' message='failed - fail!'")))
			Ω(lines).Should(ContainElement(HavePrefix("##teamcity[testStdErr name='|[It|] reporting test fails' out='> Enter")))
			Ω(lines).Should(ContainElement(HavePrefix("##teamcity[testFinished name='|[It|] reporting test fails'")))

			Ω(lines).Should(ContainElement("##teamcity[testStarted name='|[It|] reporting test is pending']"))
			Ω(lines).Should(ContainElement("##teamcity[testIgnored name='|[It|] reporting test is pending' message='pending']"))
			Ω(lines).Should(ContainElement(HavePrefix("##teamcity[testFinished name='|[It|] reporting test is pending'")))

			Ω(lines).Should(ContainElement("##teamcity[testStarted name='|[It|] reporting test is skipped']"))
			Ω(lines).Should(ContainElement("##teamcity[testIgnored name='|[It|] reporting test is skipped' message='skipped - skip']"))
			Ω(lines).Should(ContainElement(HavePrefix("##teamcity[testFailed name='|[It|] reporting test times out and fails during cleanup' message='timedout")))

			Ω(lines).Should(ContainElement(HavePrefix("##teamcity[testFinished name='|[It|] reporting test is skipped'")))

			Ω(lines).Should(ContainElement("##teamcity[testSuiteFinished name='ReportingFixture Suite']"))
		}

		checkTeamcitySubpackageReport := func(data string) {
			lines := strings.Split(data, "\n")
			Ω(lines).Should(ContainElement("##teamcity[testSuiteStarted name='Reporting SubPackage Suite']"))
			Ω(lines).Should(ContainElement("##teamcity[testSuiteFinished name='Reporting SubPackage Suite']"))
		}

		checkTeamcityFailedCompilationReport := func(data string) {
			lines := strings.Split(data, "\n")
			Ω(lines).Should(ContainElement("##teamcity[testSuiteStarted name='']"))
			Ω(lines).Should(ContainElement("##teamcity[testSuiteFinished name='']"))
		}

		checkGoJSONFailedCompilationReport := func(data string) {
			Ω(data).Should(MatchRegexp(`"Action":"fail","Package":"[^"]*/malformed_sub_package"`))
		}

		Context("the default behavior", func() {
			BeforeEach(func() {
				session := startGinkgo(fm.PathTo("reporting"), "--no-color", "-r", "--keep-going", "--procs=2", "--json-report=out.json", "--gojson-report=out.go.json", "--junit-report=out.xml", "--teamcity-report=out.tc", "-seed=17")
				Eventually(session).Should(gexec.Exit(1))
				Ω(session).ShouldNot(gbytes.Say("Could not open"))
			})

			It("generates single unified json and junit reports", func() {
				reports := fm.LoadJSONReports("reporting", "out.json")
				Ω(reports).Should(HaveLen(3))
				checkJSONReport(reports[0])
				checkJSONFailedCompilationReport(reports[1])
				checkJSONSubpackageReport(reports[2])

				junitReport := fm.LoadJUnitReport("reporting", "out.xml")
				checkUnifiedJUnitReport(junitReport)

				checkTeamcityReport(fm.ContentOf("reporting", "out.tc"))
				checkTeamcitySubpackageReport(fm.ContentOf("reporting", "out.tc"))
				checkTeamcityFailedCompilationReport(fm.ContentOf("reporting", "out.tc"))

				checkGoJSONFailedCompilationReport(fm.ContentOf("reporting", "out.go.json"))
			})
		})

		Context("with -output-dir", func() {
			BeforeEach(func() {
				session := startGinkgo(fm.PathTo("reporting"), "--no-color", "-r", "--keep-going", "--procs=2", "--json-report=out.json", "--gojson-report=out.go.json", "--junit-report=out.xml", "--teamcity-report=out.tc", "--output-dir=./reports", "-seed=17")
				Eventually(session).Should(gexec.Exit(1))
				Ω(session).ShouldNot(gbytes.Say("Could not open"))
			})

			It("places the single unified json and junit reports in output-dir", func() {
				reports := fm.LoadJSONReports("reporting", "reports/out.json")
				Ω(reports).Should(HaveLen(3))
				checkJSONReport(reports[0])
				checkJSONFailedCompilationReport(reports[1])
				checkJSONSubpackageReport(reports[2])

				junitReport := fm.LoadJUnitReport("reporting", "reports/out.xml")
				checkUnifiedJUnitReport(junitReport)

				checkTeamcityReport(fm.ContentOf("reporting", "reports/out.tc"))
				checkTeamcitySubpackageReport(fm.ContentOf("reporting", "reports/out.tc"))
				checkTeamcityFailedCompilationReport(fm.ContentOf("reporting", "reports/out.tc"))
			})
		})

		Context("when run from inside the suite's own directory with a relative report path", func() {
			It("keeps the gojson report instead of deleting it", func() {
				session := startGinkgo(fm.PathTo("reporting"), "--no-color", "--gojson-report=g.json", "-seed=17", ".")
				Eventually(session).Should(gexec.Exit(1))
				Ω(session).ShouldNot(gbytes.Say("Could not open"))

				Ω(fm.PathTo("reporting", "g.json")).Should(BeAnExistingFile())
				events := fm.ContentOf("reporting", "g.json")
				Ω(events).Should(MatchRegexp(`"Action":"start","Package":"[^"]*/reporting"`))
				Ω(events).Should(ContainSubstring(`"Action":"fail"`))
			})
		})

		Context("with -keep-separate-reports", func() {
			BeforeEach(func() {
				session := startGinkgo(fm.PathTo("reporting"), "--no-color", "-r", "--keep-going", "--procs=2", "--json-report=out.json", "--gojson-report=out.go.json", "--junit-report=out.xml", "--teamcity-report=out.tc", "--keep-separate-reports", "-seed=17")
				Eventually(session).Should(gexec.Exit(1))
				Ω(session).ShouldNot(gbytes.Say("Could not open"))
			})

			It("keeps the separate reports in their respective packages", func() {
				reports := fm.LoadJSONReports("reporting", "out.json")
				Ω(reports).Should(HaveLen(1))
				checkJSONReport(reports[0])
				checkJUnitReport(fm.LoadJUnitReport("reporting", "out.xml").TestSuites[0])
				checkTeamcityReport(fm.ContentOf("reporting", "out.tc"))

				reports = fm.LoadJSONReports("reporting", "reporting_sub_package/out.json")
				Ω(reports).Should(HaveLen(1))
				checkJSONSubpackageReport(reports[0])
				checkJUnitSubpackageReport(fm.LoadJUnitReport("reporting", "reporting_sub_package/out.xml").TestSuites[0])
				checkTeamcitySubpackageReport(fm.ContentOf("reporting", "reporting_sub_package/out.tc"))

				reports = fm.LoadJSONReports("reporting", "malformed_sub_package/out.json")
				Ω(reports).Should(HaveLen(1))
				checkJSONFailedCompilationReport(reports[0])
				checkJUnitFailedCompilationReport(fm.LoadJUnitReport("reporting", "malformed_sub_package/out.xml").TestSuites[0])
				checkTeamcityFailedCompilationReport(fm.ContentOf("reporting", "malformed_sub_package/out.tc"))

				Ω(fm.PathTo("reporting", "nonginkgo_sub_package/out.json")).ShouldNot(BeAnExistingFile())
				Ω(fm.PathTo("reporting", "nonginkgo_sub_package/out.xml")).ShouldNot(BeAnExistingFile())
				Ω(fm.PathTo("reporting", "nonginkgo_sub_package/out.tc")).ShouldNot(BeAnExistingFile())
			})
		})

		Context("with -keep-separate-reports and -output-dir", func() {
			BeforeEach(func() {
				session := startGinkgo(fm.PathTo("reporting"), "--no-color", "-r", "--keep-going", "--procs=2", "--json-report=out.json", "--gojson-report=out.go.json", "--junit-report=out.xml", "--teamcity-report=out.tc", "--keep-separate-reports", "--output-dir=./reports", "-seed=17")
				Eventually(session).Should(gexec.Exit(1))
				Ω(session).ShouldNot(gbytes.Say("Could not open"))
			})

			It("places the separate reports in the -output-dir", func() {
				reports := fm.LoadJSONReports("reporting", "reports/reporting_out.json")
				Ω(reports).Should(HaveLen(1))
				checkJSONReport(reports[0])
				checkJUnitReport(fm.LoadJUnitReport("reporting", "reports/reporting_out.xml").TestSuites[0])
				checkTeamcityReport(fm.ContentOf("reporting", "reports/reporting_out.tc"))

				reports = fm.LoadJSONReports("reporting", "reports/reporting_sub_package_out.json")
				Ω(reports).Should(HaveLen(1))
				checkJSONSubpackageReport(reports[0])
				checkJUnitSubpackageReport(fm.LoadJUnitReport("reporting", "reports/reporting_sub_package_out.xml").TestSuites[0])
				checkTeamcitySubpackageReport(fm.ContentOf("reporting", "reports/reporting_sub_package_out.tc"))

				reports = fm.LoadJSONReports("reporting", "reports/malformed_sub_package_out.json")
				Ω(reports).Should(HaveLen(1))
				checkJSONFailedCompilationReport(reports[0])
				checkJUnitFailedCompilationReport(fm.LoadJUnitReport("reporting", "reports/malformed_sub_package_out.xml").TestSuites[0])
				checkTeamcityFailedCompilationReport(fm.ContentOf("reporting", "reports/malformed_sub_package_out.tc"))

				Ω(fm.PathTo("reporting", "reports/nonginkgo_sub_package_out.json")).ShouldNot(BeAnExistingFile())
			})
		})

		Context("with absolute report paths", func() {
			var absDir string

			BeforeEach(func() {
				absDir = filepath.Join(GinkgoT().TempDir(), "ci", "artifacts")
			})

			run := func(extraArgs ...string) {
				GinkgoHelper()
				args := []string{"--no-color", "-r", "--keep-going", "--json-report=" + filepath.Join(absDir, "out.json"), "--gojson-report=out.go.json", "--junit-report=" + filepath.Join(absDir, "out.xml"), "--teamcity-report=" + filepath.Join(absDir, "out.tc"), "-seed=17"}
				session := startGinkgo(fm.PathTo("reporting"), append(args, extraArgs...)...)
				Eventually(session).Should(gexec.Exit(1))
				Ω(session).ShouldNot(gbytes.Say("Could not open"))
			}

			loadJSON := func(path string) []types.Report {
				GinkgoHelper()
				data, err := os.ReadFile(path)
				Ω(err).ShouldNot(HaveOccurred())
				reports := []types.Report{}
				Ω(json.Unmarshal(data, &reports)).Should(Succeed())
				return reports
			}

			loadJUnit := func(path string) reporters.JUnitTestSuites {
				GinkgoHelper()
				data, err := os.ReadFile(path)
				Ω(err).ShouldNot(HaveOccurred())
				reports := reporters.JUnitTestSuites{}
				Ω(xml.Unmarshal(data, &reports)).Should(Succeed())
				return reports
			}

			contentOf := func(path string) string {
				GinkgoHelper()
				data, err := os.ReadFile(path)
				Ω(err).ShouldNot(HaveOccurred())
				return string(data)
			}

			namesIn := func(dir string) []string {
				GinkgoHelper()
				entries, err := os.ReadDir(dir)
				Ω(err).ShouldNot(HaveOccurred())
				names := []string{}
				for _, entry := range entries {
					names = append(names, entry.Name())
				}
				return names
			}

			checkUnifiedReportsInAbsDir := func() {
				GinkgoHelper()
				Ω(namesIn(absDir)).Should(ConsistOf("out.json", "out.xml", "out.tc"))

				reports := loadJSON(filepath.Join(absDir, "out.json"))
				Ω(reports).Should(HaveLen(3))
				checkJSONReport(reports[0])
				checkJSONFailedCompilationReport(reports[1])
				checkJSONSubpackageReport(reports[2])
				checkUnifiedJUnitReport(loadJUnit(filepath.Join(absDir, "out.xml")))
				checkTeamcityReport(contentOf(filepath.Join(absDir, "out.tc")))
				checkTeamcitySubpackageReport(contentOf(filepath.Join(absDir, "out.tc")))
				checkTeamcityFailedCompilationReport(contentOf(filepath.Join(absDir, "out.tc")))
			}

			checkSeparateReportsInAbsDir := func() {
				GinkgoHelper()
				Ω(namesIn(absDir)).Should(ConsistOf(
					"reporting_out.json", "reporting_out.xml", "reporting_out.tc",
					"reporting_sub_package_out.json", "reporting_sub_package_out.xml", "reporting_sub_package_out.tc",
					"malformed_sub_package_out.json", "malformed_sub_package_out.xml", "malformed_sub_package_out.tc",
				))

				reports := loadJSON(filepath.Join(absDir, "reporting_out.json"))
				Ω(reports).Should(HaveLen(1))
				checkJSONReport(reports[0])
				checkJUnitReport(loadJUnit(filepath.Join(absDir, "reporting_out.xml")).TestSuites[0])
				checkTeamcityReport(contentOf(filepath.Join(absDir, "reporting_out.tc")))

				reports = loadJSON(filepath.Join(absDir, "reporting_sub_package_out.json"))
				Ω(reports).Should(HaveLen(1))
				checkJSONSubpackageReport(reports[0])
				checkJUnitSubpackageReport(loadJUnit(filepath.Join(absDir, "reporting_sub_package_out.xml")).TestSuites[0])
				checkTeamcitySubpackageReport(contentOf(filepath.Join(absDir, "reporting_sub_package_out.tc")))

				reports = loadJSON(filepath.Join(absDir, "malformed_sub_package_out.json"))
				Ω(reports).Should(HaveLen(1))
				checkJSONFailedCompilationReport(reports[0])
				checkJUnitFailedCompilationReport(loadJUnit(filepath.Join(absDir, "malformed_sub_package_out.xml")).TestSuites[0])
				checkTeamcityFailedCompilationReport(contentOf(filepath.Join(absDir, "malformed_sub_package_out.tc")))
			}

			checkNothingElsewhere := func(outputDir string) {
				GinkgoHelper()
				for _, name := range []string{"out.json", "out.xml", "out.tc", "reporting_out.json", "reporting_out.xml", "reporting_out.tc"} {
					Ω(fm.PathTo("reporting", name)).ShouldNot(BeAnExistingFile())
					Ω(fm.PathTo("reporting", "reporting_sub_package", name)).ShouldNot(BeAnExistingFile())
					Ω(fm.PathTo("reporting", "malformed_sub_package", name)).ShouldNot(BeAnExistingFile())
					if outputDir != "" {
						Ω(fm.PathTo("reporting", outputDir, name)).ShouldNot(BeAnExistingFile())
					}
				}
				Ω(fm.PathTo("reporting", absDir)).ShouldNot(BeADirectory())
				if outputDir != "" {
					Ω(fm.PathTo("reporting", outputDir, absDir)).ShouldNot(BeADirectory())
				}
			}

			Context("on its own", func() {
				It("uses the absolute paths exactly, creating the directory, and leaves the relative report alone", func() {
					run("--procs=2")
					checkUnifiedReportsInAbsDir()
					checkNothingElsewhere("")
					Ω(fm.PathTo("reporting", "out.go.json")).Should(BeAnExistingFile())
				})

				It("does the same for a serial run", func() {
					run("--procs=1")
					Ω(namesIn(absDir)).Should(ConsistOf("out.json", "out.xml", "out.tc"))
					reports := loadJSON(filepath.Join(absDir, "out.json"))
					Ω(reports).Should(HaveLen(3))
					Ω(reports[0].SuiteConfig.ParallelTotal).Should(Equal(1))
					Ω(Reports(reports[0].SpecReports).Find("passes")).Should(HavePassed())
					Ω(loadJUnit(filepath.Join(absDir, "out.xml")).TestSuites).Should(HaveLen(3))
					checkNothingElsewhere("")
				})
			})

			Context("with --output-dir", func() {
				It("uses the absolute paths exactly while --output-dir keeps placing the relative report", func() {
					run("--procs=2", "--output-dir=./reports")
					checkUnifiedReportsInAbsDir()
					checkNothingElsewhere("reports")
					Ω(namesIn(fm.PathTo("reporting", "reports"))).Should(ConsistOf("out.go.json"))
				})
			})

			Context("with --keep-separate-reports", func() {
				It("puts each suite's report beside the absolute path, prefixed with the suite", func() {
					run("--procs=2", "--keep-separate-reports")
					checkSeparateReportsInAbsDir()
					checkNothingElsewhere("")
					Ω(fm.PathTo("reporting", "out.go.json")).Should(BeAnExistingFile())
					Ω(fm.PathTo("reporting", "reporting_sub_package", "out.go.json")).Should(BeAnExistingFile())
				})

				It("does the same for a serial run", func() {
					run("--procs=1", "--keep-separate-reports")
					Ω(namesIn(absDir)).Should(HaveLen(9))
					Ω(loadJSON(filepath.Join(absDir, "reporting_sub_package_out.json"))).Should(HaveLen(1))
					Ω(loadJUnit(filepath.Join(absDir, "malformed_sub_package_out.xml")).TestSuites).Should(HaveLen(1))
					checkNothingElsewhere("")
				})
			})

			Context("with --keep-separate-reports and --output-dir", func() {
				It("puts each suite's report beside the absolute path, and --output-dir keeps the relative ones", func() {
					run("--procs=2", "--keep-separate-reports", "--output-dir=./reports")
					checkSeparateReportsInAbsDir()
					checkNothingElsewhere("reports")
					Ω(namesIn(fm.PathTo("reporting", "reports"))).Should(ConsistOf("reporting_out.go.json", "reporting_sub_package_out.go.json", "malformed_sub_package_out.go.json"))
				})
			})
		})

		Context("when two suites share a name", func() {
			var absDir string

			BeforeEach(func() {
				absDir = filepath.Join(GinkgoT().TempDir(), "ci")
				Ω(os.MkdirAll(absDir, 0777)).Should(Succeed())
				for _, dir := range []string{"foo", "nested/foo"} {
					Ω(os.MkdirAll(fm.PathTo("same_names", dir), 0777)).Should(Succeed())
				}
				suite := func(description string) string {
					return fmt.Sprintf(`package foo_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestFoo(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "%s")
}

var _ = It("passes", func() {})
`, description)
				}
				fm.WriteFile("same_names", "foo/foo_suite_test.go", suite("Outer Foo Suite"))
				fm.WriteFile("same_names", "nested/foo/foo_suite_test.go", suite("Nested Foo Suite"))
			})

			run := func(extraArgs ...string) {
				GinkgoHelper()
				args := append([]string{"--no-color", "-r", "-seed=17"}, extraArgs...)
				session := startGinkgo(fm.PathTo("same_names", "nested"), append(args, "..")...)
				Eventually(session).Should(gexec.Exit(0))
				Ω(session).ShouldNot(gbytes.Say("Could not open"))
			}

			descriptions := func(path string) []string {
				GinkgoHelper()
				data, err := os.ReadFile(path)
				Ω(err).ShouldNot(HaveOccurred())
				reports := []types.Report{}
				Ω(json.Unmarshal(data, &reports)).Should(Succeed())
				out := []string{}
				for _, report := range reports {
					out = append(out, report.SuiteDescription)
				}
				return out
			}

			It("merges both suites into an absolute report path and leaves the user's directory with only the merged report", func() {
				decoy := filepath.Join(absDir, "foo_out.json")
				Ω(os.WriteFile(decoy, []byte("mine"), 0666)).Should(Succeed())
				run("--json-report=" + filepath.Join(absDir, "out.json"))

				Ω(descriptions(filepath.Join(absDir, "out.json"))).Should(ConsistOf("Outer Foo Suite", "Nested Foo Suite"))
				Ω(os.ReadFile(decoy)).Should(Equal([]byte("mine")))
			})

			It("merges both suites into a report in --output-dir", func() {
				run("--json-report=out.json", "--output-dir="+filepath.Join(absDir, "reports"))
				Ω(descriptions(filepath.Join(absDir, "reports", "out.json"))).Should(ConsistOf("Outer Foo Suite", "Nested Foo Suite"))
			})

			It("keeps both suites' reports beside an absolute path, numbering the second", func() {
				run("--json-report="+filepath.Join(absDir, "out.json"), "--keep-separate-reports")

				Ω(descriptions(filepath.Join(absDir, "foo_out.json"))).Should(Equal([]string{"Outer Foo Suite"}))
				Ω(descriptions(filepath.Join(absDir, "foo_2_out.json"))).Should(Equal([]string{"Nested Foo Suite"}))
			})

			It("keeps both suites' reports in --output-dir, numbering the second", func() {
				run("--json-report=out.json", "--keep-separate-reports", "--output-dir="+filepath.Join(absDir, "reports"))

				Ω(descriptions(filepath.Join(absDir, "reports", "foo_out.json"))).Should(Equal([]string{"Outer Foo Suite"}))
				Ω(descriptions(filepath.Join(absDir, "reports", "foo_2_out.json"))).Should(Equal([]string{"Nested Foo Suite"}))
			})
		})

		Context("with a relative report path that includes a directory", func() {
			It("merges the reports at that path relative to where ginkgo ran", func() {
				session := startGinkgo(fm.PathTo("reporting"), "--no-color", "-r", "--keep-going", "--procs=2", "--junit-report=ci/out.xml", "-seed=17")
				Eventually(session).Should(gexec.Exit(1))
				Ω(session).ShouldNot(gbytes.Say("Could not open"))

				checkUnifiedJUnitReport(fm.LoadJUnitReport("reporting", "ci/out.xml"))
				Ω(fm.PathTo("reporting", "reporting_sub_package", "ci", "out.xml")).ShouldNot(BeAnExistingFile())
			})
		})

		Context("with a report path in a directory that doesn't exist and has no suite above it", func() {
			DescribeTable("creates the directory",
				func(flag string) {
					fm.MountFixture("passing_ginkgo_tests")
					session := startGinkgo(fm.TmpDir, "--no-color", flag+"=ci/out", "passing_ginkgo_tests")
					Eventually(session).Should(gexec.Exit(0))
					Ω(session.Err.Contents()).Should(BeEmpty())
					Ω(filepath.Join(fm.TmpDir, "ci", "out")).Should(BeAnExistingFile())
				},
				Entry("for JSON", "--json-report"),
				Entry("for Go JSON", "--gojson-report"),
				Entry("for JUnit", "--junit-report"),
				Entry("for TeamCity", "--teamcity-report"),
			)
		})

		Context("when keep-going is not set and a suite fails", func() {
			BeforeEach(func() {
				session := startGinkgo(fm.PathTo("reporting"), "--no-color", "-r", "--procs=2", "--json-report=out.json", "--gojson-report=out.go.json", "--junit-report=out.xml", "--teamcity-report=out.tc", "-coverprofile=cover.out", "-cpuprofile=cpu.out", "-seed=17", "--output-dir=./reports")
				Eventually(session).Should(gexec.Exit(1))
				Ω(session).ShouldNot(gbytes.Say("Could not open"))
			})

			It("reports about the suites that did not run", func() {
				reports := fm.LoadJSONReports("reporting", "reports/out.json")
				Ω(reports).Should(HaveLen(3))
				checkJSONReport(reports[0])
				Ω(reports[1].SpecialSuiteFailureReasons).Should(ContainElement(ContainSubstring("Failed to compile malformed_sub_package")))
				Ω(reports[2].SpecialSuiteFailureReasons).Should(ContainElement("Suite did not run because prior suites failed and --keep-going is not set"))
			})
		})
	})
})
