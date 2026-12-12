package internal_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/onsi/ginkgo/v2/ginkgo/internal"
	"github.com/onsi/ginkgo/v2/types"
)

var _ = Describe("Reporting a suite in which parallel process 1 vanished", func() {
	var suite internal.TestSuite
	var cliConfig types.CLIConfig
	var reporterConfig types.ReporterConfig
	var vanishedReport types.Report
	var started time.Time

	BeforeEach(func() {
		started = time.Now().Add(-time.Minute)
		cliConfig = types.CLIConfig{OutputDir: GinkgoT().TempDir()}
		reporterConfig = types.ReporterConfig{JSONReport: "report.json", JUnitReport: "report.xml"}
		vanishedReport = types.Report{
			SuiteDescription: "from the server", StartTime: started, EndTime: time.Now(),
			SpecialSuiteFailureReasons: []string{"Parallel process 1 exited before reporting its results (exit status 2)"},
			SpecReports:                types.SpecReports{{LeafNodeType: types.NodeTypeIt, LeafNodeText: "was running", State: types.SpecStateFailed, Failure: types.Failure{Message: "it vanished"}}},
		}
		suite = internal.TestSuite{Path: GinkgoT().TempDir(), PackageName: "vanishing", IsGinkgo: true, State: internal.TestSuiteStateFailed, ReportOfVanishedPrimaryProc: &vanishedReport}
	})

	finalize := func() []types.Report {
		GinkgoHelper()
		_, err := internal.FinalizeProfilesAndReportsForSuites(internal.TestSuites{suite}, cliConfig, types.SuiteConfig{}, reporterConfig, types.GoFlagsConfig{})
		Ω(err).ShouldNot(HaveOccurred())
		var reports []types.Report
		contents, err := os.ReadFile(filepath.Join(cliConfig.OutputDir, "report.json"))
		Ω(err).ShouldNot(HaveOccurred())
		Ω(json.Unmarshal(contents, &reports)).Should(Succeed())
		return reports
	}

	It("writes the report process 1 would have written, in every format", func() {
		reports := finalize()
		Ω(reports).Should(HaveLen(1))
		Ω(reports[0].SuiteDescription).Should(Equal("from the server"))
		Ω(reports[0].SpecialSuiteFailureReasons).Should(Equal(vanishedReport.SpecialSuiteFailureReasons))
		Ω(reports[0].SpecReports).Should(HaveLen(1))
		Ω(filepath.Join(cliConfig.OutputDir, "report.xml")).Should(BeARegularFile())
	})

	It("replaces whatever report is already there, as process 1 may have been cut off while writing it", func() {
		path := internal.AbsPathForGeneratedAsset("report.json", suite, cliConfig, 0)
		Ω(os.WriteFile(path, []byte(`[{"SuiteDescription": "trunc`), 0666)).Should(Succeed())

		reports := finalize()
		Ω(reports).Should(HaveLen(1))
		Ω(reports[0].SuiteDescription).Should(Equal("from the server"))
	})

	It("writes nothing for a suite in which process 1 lived, since it wrote the report itself", func() {
		suite.ReportOfVanishedPrimaryProc = nil
		messages, err := internal.FinalizeProfilesAndReportsForSuites(internal.TestSuites{suite}, cliConfig, types.SuiteConfig{}, reporterConfig, types.GoFlagsConfig{})
		Ω(err).ShouldNot(HaveOccurred())
		Ω(messages).Should(ContainElement(ContainSubstring("Could not open")))
		Ω(internal.AbsPathForGeneratedAsset("report.json", suite, cliConfig, 0)).ShouldNot(BeAnExistingFile())
	})
})
