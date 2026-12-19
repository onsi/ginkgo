package internal_integration_test

import (
	"strings"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/internal"
	"github.com/onsi/ginkgo/v2/reporters"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
)

var _ = Describe("Limiting the output captured for a spec", func() {
	// with a 40 byte limit a spec keeps the first 20 and the last 20 bytes of its GinkgoWriter output, and of its stdout/stderr output
	const keptHead = "before-each\nmmmmmmmm"
	const keptTail = "nd of it\nafter-each\n"
	var reportsForReportAfterEach map[string]types.SpecReport

	BeforeEach(func() {
		conf.OutputCaptureLimit = "40B"
		reportsForReportAfterEach = map[string]types.SpecReport{}
		success, _ := RunFixture("output capture limit", func() {
			ReportAfterEach(func(report types.SpecReport) {
				reportsForReportAfterEach[report.LeafNodeText] = report
			})
			BeforeEach(func() {
				writer.Print("before-each\n")
				By("in the head")
			})
			It("prints a lot", func() {
				outputInterceptor.AppendInterceptedOutput("stdout-start\n" + strings.Repeat("o", 100) + "\n")
				writer.Print(strings.Repeat("m", 100))
				By("in the middle")
				writer.Print(strings.Repeat("n", 100))
				writer.Print("end of it\n")
				By("in the tail")
				AddReportEntry("an entry")
				F("failed in the tail")
			})
			AfterEach(func() {
				outputInterceptor.AppendInterceptedOutput("stdout-end\n")
				writer.Print("after-each\n")
			})
			It("prints a little", func() {
				writer.Print("a little\n")
				By("after a little")
			})
		})
		Ω(success).Should(BeFalse())
	})

	It("keeps the start and end of the spec's GinkgoWriter output, across its nodes, and says exactly how much it dropped", func() {
		report := reporter.Did.Find("prints a lot")
		// 12 + 100 + 100 + 10 + 11 bytes were written, of which 40 are kept
		Ω(report.CapturedGinkgoWriterOutput).Should(Equal(keptHead + "\n…[193 bytes truncated, see --output-capture-limit]…\n" + keptTail))
	})

	It("keeps the start and end of the spec's stdout/stderr output, across its nodes", func() {
		report := reporter.Did.Find("prints a lot")
		Ω(report.CapturedStdOutErr).Should(Equal("stdout-start\nooooooo" + internal.TruncationMarker(85) + "oooooooo\nstdout-end\n"))
	})

	It("leaves output under the limit untouched", func() {
		report := reporter.Did.Find("prints a little")
		Ω(report.CapturedGinkgoWriterOutput).Should(Equal("before-each\na little\nafter-each\n"))
		Ω(report.CapturedStdOutErr).Should(Equal("stdout-end\n"))
		Ω(report.SpecEvents.WithType(types.SpecEventByStart)[1].TimelineLocation.Offset).Should(Equal(len("before-each\na little\n")))
	})

	Describe("the timeline", func() {
		splitAtEvent := func(report types.SpecReport, message string) (string, string) {
			GinkgoHelper()
			for _, event := range report.SpecEvents.WithType(types.SpecEventByStart) {
				if event.Message == message {
					offset := event.TimelineLocation.Offset
					Ω(offset).Should(BeNumerically("<=", len(report.CapturedGinkgoWriterOutput)))
					return report.CapturedGinkgoWriterOutput[:offset], report.CapturedGinkgoWriterOutput[offset:]
				}
			}
			Fail("no By event for " + message)
			return "", ""
		}

		assertOffsetsPointIntoTheKeptOutput := func(report types.SpecReport) {
			GinkgoHelper()
			marker := internal.TruncationMarker(193)

			before, _ := splitAtEvent(report, "in the head")
			Ω(before).Should(Equal("before-each\n"))

			before, after := splitAtEvent(report, "in the middle")
			Ω(before).Should(Equal(keptHead))
			Ω(after).Should(Equal(marker + keptTail))

			before, after = splitAtEvent(report, "in the tail")
			Ω(before).Should(Equal(keptHead + marker + "nd of it\n"))
			Ω(after).Should(Equal("after-each\n"))

			Ω(report.ReportEntries[0].TimelineLocation.Offset).Should(Equal(len(keptHead + marker + "nd of it\n")))
			Ω(report.Failure.TimelineLocation.Offset).Should(Equal(len(keptHead + marker + "nd of it\n")))
			for _, event := range report.SpecEvents {
				Ω(event.TimelineLocation.Offset).Should(BeNumerically("<=", len(report.CapturedGinkgoWriterOutput)))
			}
		}

		It("points every offset into the output that was kept, an event in the dropped middle at the truncation marker", func() {
			assertOffsetsPointIntoTheKeptOutput(reporter.Did.Find("prints a lot"))
		})

		It("does the same for the report handed to ReportAfterEach", func() {
			assertOffsetsPointIntoTheKeptOutput(reportsForReportAfterEach["prints a lot"])
		})

		It("is rendered by the default reporter with each event in place", func() {
			buffer := gbytes.NewBuffer()
			reporters.NewDefaultReporter(types.ReporterConfig{NoColor: true}, buffer).DidRun(reporter.Did.Find("prints a lot"))
			Ω(buffer).Should(gbytes.Say(`before-each`))
			Ω(buffer).Should(gbytes.Say(`STEP: in the head`))
			Ω(buffer).Should(gbytes.Say(`mmmmmmmm`))
			Ω(buffer).Should(gbytes.Say(`STEP: in the middle`))
			Ω(buffer).Should(gbytes.Say(`…\[193 bytes truncated, see --output-capture-limit\]…`))
			Ω(buffer).Should(gbytes.Say(`nd of it`))
			Ω(buffer).Should(gbytes.Say(`STEP: in the tail`))
			Ω(buffer).Should(gbytes.Say(`an entry`))
			Ω(buffer).Should(gbytes.Say(`\[FAILED\] in \[It\]`))
			Ω(buffer).Should(gbytes.Say(`after-each`))
		})
	})
})

var _ = Describe("CurrentSpecReport while a spec's output is truncated", func() {
	// with a 40 byte limit a spec keeps the first 20 and the last 20 bytes of its GinkgoWriter output
	const keptHead = "before-each\nmmmmmmmm"
	var duringIt, duringReportAfterEach types.SpecReport
	var timelineDuringIt, timelineDuringReportAfterEach string

	BeforeEach(func() {
		GinkgoT().Setenv("GINKGO_NO_COLOR", "TRUE")
		conf.OutputCaptureLimit = "40B"
		success, _ := RunFixture("output capture limit", func() {
			BeforeEach(func() {
				writer.Print("before-each\n")
				By("in the head")
			})
			It("prints a lot", func() {
				writer.Print(strings.Repeat("m", 100))
				By("in the middle")
				writer.Print(strings.Repeat("n", 100))
				writer.Print("end of it\n")
				By("in the tail")
				AddReportEntry("an entry")
				triggerProgressSignal()
				duringIt = CurrentSpecReport()
				timelineDuringIt = GinkgoT().RenderTimeline()
				F("failed in the tail")
			})
			AfterEach(func() {
				writer.Print("after-each\n")
			})
			ReportAfterEach(func(_ types.SpecReport) {
				writer.Print("report\n")
				duringReportAfterEach = CurrentSpecReport()
				timelineDuringReportAfterEach = GinkgoT().RenderTimeline()
			})
		})
		Ω(success).Should(BeFalse())
	})

	offsetsIn := func(report types.SpecReport) []int {
		offsets := []int{report.Failure.TimelineLocation.Offset}
		for _, event := range report.SpecEvents {
			offsets = append(offsets, event.TimelineLocation.Offset)
		}
		for _, entry := range report.ReportEntries {
			offsets = append(offsets, entry.TimelineLocation.Offset)
		}
		for _, progressReport := range report.ProgressReports {
			offsets = append(offsets, progressReport.TimelineLocation.Offset)
		}
		return offsets
	}

	offsetOfBy := func(report types.SpecReport, message string) int {
		GinkgoHelper()
		for _, event := range report.SpecEvents.WithType(types.SpecEventByStart) {
			if event.Message == message {
				return event.TimelineLocation.Offset
			}
		}
		Fail("no By event for " + message)
		return 0
	}

	Describe("in the It, once the spec has written past the limit", func() {
		It("reports the output that was kept, and an offset for each event that points into it", func() {
			output := keptHead + internal.TruncationMarker(182) + "nnnnnnnnnnend of it\n"
			Ω(duringIt.CapturedGinkgoWriterOutput).Should(Equal(output))

			Ω(offsetOfBy(duringIt, "in the head")).Should(Equal(len("before-each\n")))
			Ω(offsetOfBy(duringIt, "in the middle")).Should(Equal(len(keptHead)), "an event in the dropped stretch points at the marker")
			Ω(offsetOfBy(duringIt, "in the tail")).Should(Equal(len(output)))
			Ω(duringIt.ReportEntries[0].TimelineLocation.Offset).Should(Equal(len(output)))
			Ω(duringIt.ProgressReports[0].TimelineLocation.Offset).Should(Equal(len(output)))
			Ω(offsetsIn(duringIt)).Should(HaveEach(BeNumerically("<=", len(output))))
		})

		It("renders the timeline with each event in place", func() {
			Ω(timelineDuringIt).Should(MatchRegexp(`(?s)before-each\n.*STEP: in the head.*mmmmmmmm\n.*STEP: in the middle.*…\[182 bytes truncated, see --output-capture-limit\]….*nnnnnnnnnnend of it\n.*STEP: in the tail`))
		})
	})

	Describe("in a ReportAfterEach, where the spec's earlier output is in the capture and the node's own is still in the writer", func() {
		It("reports all the output that was kept, and an offset for each event that points into it", func() {
			marker := internal.TruncationMarker(200)
			output := keptHead + marker + "t\nafter-each\nreport\n"
			Ω(duringReportAfterEach.CapturedGinkgoWriterOutput).Should(Equal(output))

			atTheEndOfTheIt := len(keptHead + marker + "t\n")
			Ω(offsetOfBy(duringReportAfterEach, "in the head")).Should(Equal(len("before-each\n")))
			Ω(offsetOfBy(duringReportAfterEach, "in the middle")).Should(Equal(len(keptHead)), "an event in the dropped stretch points at the marker")
			Ω(offsetOfBy(duringReportAfterEach, "in the tail")).Should(Equal(atTheEndOfTheIt))
			Ω(duringReportAfterEach.ReportEntries[0].TimelineLocation.Offset).Should(Equal(atTheEndOfTheIt))
			Ω(duringReportAfterEach.ProgressReports[0].TimelineLocation.Offset).Should(Equal(atTheEndOfTheIt))
			Ω(duringReportAfterEach.Failure.TimelineLocation.Offset).Should(Equal(atTheEndOfTheIt))
			Ω(offsetsIn(duringReportAfterEach)).Should(HaveEach(BeNumerically("<=", len(output))))
		})

		It("renders the timeline with each event in place", func() {
			Ω(timelineDuringReportAfterEach).Should(MatchRegexp(`(?s)before-each\n.*STEP: in the head.*mmmmmmmm\n.*STEP: in the middle.*…\[200 bytes truncated, see --output-capture-limit\]….*t\n.*STEP: in the tail.*\[FAILED\] failed in the tail.*after-each\n.*report\n`))
		})
	})
})
