package integration_test

import (
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/ginkgo/v2/internal/test_helpers"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"
)

var _ = Describe("Limiting captured output", func() {
	// each spec writes about 2MB, of which a 64KB limit keeps the first and last 32KB
	const keptBytes = 64 * 1024
	const stdoutMarker = "\n…[2031651 bytes truncated, see --output-capture-limit]…\n"
	const ginkgoWriterMarker = "\n…[2031663 bytes truncated, see --output-capture-limit]…\n"

	BeforeEach(func() {
		fm.MountFixture("output_capture_limit")
	})

	It("keeps the start and end of each spec's output in parallel runs, and says how much it dropped", func() {
		session := startGinkgo(fm.PathTo("output_capture_limit"), "--no-color", "--procs=2", "-v", "--output-capture-limit=64KB", "--json-report=report.json")
		Eventually(session).Should(gexec.Exit(0))
		Ω(len(session.Out.Contents())).Should(BeNumerically("<", 1024*1024))

		output := string(session.Out.Contents())
		Ω(output).Should(ContainSubstring("FIRST STDOUT LINE"))
		Ω(output).Should(ContainSubstring(strings.TrimSpace(stdoutMarker)))
		Ω(output).Should(ContainSubstring("LAST STDOUT LINE"))

		gwOutput := gbytes.BufferWithBytes(session.Out.Contents())
		Ω(gwOutput).Should(gbytes.Say(`FIRST GINKGOWRITER LINE`))
		Ω(gwOutput).Should(gbytes.Say(`STEP: in the middle`))
		Ω(gwOutput).Should(gbytes.Say(`…\[2031663 bytes truncated, see --output-capture-limit\]…`))
		Ω(gwOutput).Should(gbytes.Say(`LAST GINKGOWRITER LINE`))

		specs := Reports(fm.LoadJSONReports("output_capture_limit", "report.json")[0].SpecReports)

		stdout := specs.Find("prints 2MB to stdout").CapturedStdOutErr
		Ω(stdout).Should(HavePrefix("FIRST STDOUT LINE\n"))
		Ω(stdout).Should(HaveSuffix("LAST STDOUT LINE\n"))
		Ω(stdout).Should(ContainSubstring(stdoutMarker))
		Ω(stdout).Should(HaveLen(keptBytes + len(stdoutMarker)))

		gwReport := specs.Find("prints 2MB to GinkgoWriter")
		gw := gwReport.CapturedGinkgoWriterOutput
		Ω(gw).Should(HavePrefix("FIRST GINKGOWRITER LINE\n"))
		Ω(gw).Should(HaveSuffix("LAST GINKGOWRITER LINE\n"))
		Ω(gw).Should(HaveLen(keptBytes + len(ginkgoWriterMarker)))
		byStep := gwReport.SpecEvents.WithType(types.SpecEventByStart)[0]
		Ω(gw[byStep.TimelineLocation.Offset:]).Should(HavePrefix(ginkgoWriterMarker))
		for _, event := range gwReport.SpecEvents {
			Ω(event.TimelineLocation.Offset).Should(BeNumerically("<=", len(gw)))
		}
	})
})
