package reporters_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mfridman/tparse/parse"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/gkampitakis/go-snaps/snaps"
	"github.com/onsi/ginkgo/v2/reporters"
	"github.com/onsi/ginkgo/v2/types"
)

var _ = Describe("GoJSONReport", func() {
	var report types.Report

	BeforeEach(func() {
		report = types.Report{
			SuiteDescription: "My Suite",
			SuitePath:        "/path/to/suite",
			PreRunStats:      types.PreRunStats{SpecsThatWillRun: 15, TotalSpecs: 20},
			SuiteConfig:      types.SuiteConfig{RandomSeed: 17, ParallelTotal: 1},
			RunTime:          time.Minute,
			SpecReports: types.SpecReports{
				S(types.NodeTypeIt, Label("cat", "dog"), CLabels(Label("dolphin"), Label("gorilla", "cow")), CTS("A", "B"), CLS(cl0, cl1), "C", cl2, types.SpecStateTimedout, STD("some captured stdout\n"), GW("ginkgowriter\noutput\ncleanup!"), SE(types.SpecEventByStart, "a by step", cl0),
					SE(types.SpecEventNodeStart, types.NodeTypeIt, "C", cl2, TL(0)),
					F("failure\nmessage", cl3, types.FailureNodeIsLeafNode, FailureNodeLocation(cl2), types.NodeTypeIt, TL("ginkgowriter\n"), AF(types.SpecStatePanicked, cl4, types.FailureNodeIsLeafNode, FailureNodeLocation(cl2), types.NodeTypeIt, TL("ginkgowriter\noutput\n"), ForwardedPanic("the panic!"))),
					SE(types.SpecEventNodeEnd, types.NodeTypeIt, "C", cl2, TL("ginkgowriter\noutput\n"), time.Microsecond*87230),
					RE("a report entry", cl1, TL("ginkgowriter\noutput\n")),
					RE("a hidden report entry", cl1, TL("ginkgowriter\noutput\n"), types.ReportEntryVisibilityNever),
					AF(types.SpecStateFailed, "a subsequent failure", types.FailureNodeInContainer, FailureNodeLocation(cl3), types.NodeTypeAfterEach, 0, TL("ginkgowriter\noutput\ncleanup!")),
				),
				S(types.NodeTypeIt, "A", cl0, STD("some captured stdout\n"), GW("some GinkgoWriter\noutput is interspersed\nhere and there\n"), Label("cat", "owner:frank", "OWNer:bob"),
					SE(types.SpecEventNodeStart, types.NodeTypeIt, "A", cl0),
					PR("my progress report", LeafNodeText("A"), TL("some GinkgoWriter\n")),
					SE(types.SpecEventByStart, "My Step", cl1, TL("some GinkgoWriter\n")),
					RE("my entry", cl1, types.ReportEntryVisibilityFailureOrVerbose, TL("some GinkgoWriter\noutput is interspersed\n")),
					RE("my hidden entry", cl1, types.ReportEntryVisibilityNever, TL("some GinkgoWriter\noutput is interspersed\n")),
					SE(types.SpecEventByEnd, "My Step", cl1, time.Millisecond*200, TL("some GinkgoWriter\noutput is interspersed\n")),
					SE(types.SpecEventNodeEnd, types.NodeTypeIt, "A", cl0, time.Millisecond*300, TL("some GinkgoWriter\noutput is interspersed\nhere and there\n")),
				),
				S(types.NodeTypeIt, "A", cl0, types.SpecStatePending, CLabels(Label("owner:org")), Label("owner:team")),
				S(types.NodeTypeIt, "A", cl0, types.SpecStatePanicked, CLabels(Label("owner:org")), STD("some captured stdout\n"),
					SE(types.SpecEventNodeStart, types.NodeTypeIt, "A", cl0),
					F("failure\nmessage", cl1, types.FailureNodeIsLeafNode, FailureNodeLocation(cl0), types.NodeTypeIt, ForwardedPanic("the panic")),
					SE(types.SpecEventNodeEnd, types.NodeTypeIt, "A", cl0, time.Millisecond*300, TL("some GinkgoWriter\noutput is interspersed\nhere and there\n")),
				),
				S(types.NodeTypeBeforeSuite, "A", cl0, types.SpecStatePassed),
			},
		}
	})

	Describe("when configured to write the report inside a folder", func() {
		var folderPath string
		var filePath string

		BeforeEach(func() {
			folderPath = filepath.Join(fmt.Sprintf("test_outputs_%d", GinkgoParallelProcess()))
			fileName := fmt.Sprintf("report-%d", GinkgoParallelProcess())
			filePath = filepath.Join(folderPath, fileName)

			Ω(reporters.GenerateGoTestJSONReport(report, filePath)).Should(Succeed())
			DeferCleanup(os.RemoveAll, folderPath)
		})

		It("creates the folder and the report file", func(ctx SpecContext) {
			_, err := os.Stat(folderPath)
			Ω(err).Should(Succeed(), "Parent folder should be created")
			_, err = os.Stat(filePath)
			Ω(err).Should(Succeed(), "Report file should be created")
			reportBytes, err := os.ReadFile(filePath)
			Ω(err).Should(Succeed(), "Report file should be read")
			snaps.MatchSnapshot(GinkgoT(), string(reportBytes))
			// Read report and snapshot
			reader, err := os.Open(filePath)
			Ω(err).Should(Succeed(), "Report file should be opened")
			var testOutput bytes.Buffer
			summary, err := parse.Process(
				reader,
				parse.WithFollowOutput(true),
				parse.WithFollowVersboseOutput(true),
				parse.WithWriter(&testOutput),
			)
			Ω(err).Should(Succeed(), "gojson output should be parsed")
			snaps.MatchSnapshot(GinkgoT(), testOutput.String(), "output should match")

			var summaryOutput bytes.Buffer
			writeSummary := func(in []byte) {
				_, err := summaryOutput.Write(in)
				Ω(err).Should(Succeed(), "writing to summary should succeed")
			}
			packages := summary.GetSortedPackages(parse.SortByPackageName)
			for _, pkg := range packages {
				writeSummary([]byte(fmt.Sprintf("SUITE: %s, tests: %d \n", pkg.Summary.Package, len(pkg.Tests))))
				for _, test := range pkg.Tests {
					writeSummary([]byte(fmt.Sprintf("---- TEST: %s, status: %s\n", test.Name, test.Status())))
				}
				writeSummary([]byte(""))
			}
			snaps.MatchSnapshot(GinkgoT(), summaryOutput.String(), "package summary output match")
		})
	})

	DescribeTable("the suite's result",
		func(specsThatWillRun int, succeeded bool, expectedAction string) {
			report.PreRunStats.SpecsThatWillRun = specsThatWillRun
			report.SpecReports = nil
			report.SuiteSucceeded = succeeded

			dst := filepath.Join(GinkgoT().TempDir(), "report.go.json")
			Ω(reporters.GenerateGoTestJSONReport(report, dst)).Should(Succeed())
			content, err := os.ReadFile(dst)
			Ω(err).ShouldNot(HaveOccurred())
			lines := strings.Split(strings.TrimSpace(string(content)), "\n")
			Ω(lines).Should(HaveLen(2))
			Ω(lines[1]).Should(ContainSubstring(`"Action":"` + expectedAction + `"`))
		},
		Entry("is pass when the suite ran specs and succeeded", 1, true, "pass"),
		Entry("is fail when the suite ran specs and failed", 1, false, "fail"),
		Entry("is skip when the suite ran no specs and succeeded", 0, true, "skip"),
		Entry("is fail when the suite ran no specs and failed", 0, false, "fail"),
	)

	Describe("MergeAndCleanupGoTestJSONReports", func() {
		var dir string

		BeforeEach(func() {
			dir = GinkgoT().TempDir()
		})

		write := func(name, content string) string {
			p := filepath.Join(dir, name)
			Ω(os.WriteFile(p, []byte(content), 0666)).Should(Succeed())
			return p
		}

		It("merges the sources into the destination and removes the sources", func() {
			a := write("a.json", "a\n")
			b := write("b.json", "b\n")
			dst := filepath.Join(dir, "out", "merged.json")
			messages, err := reporters.MergeAndCleanupGoTestJSONReports([]string{a, b}, dst)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(messages).Should(BeEmpty())
			Ω(os.ReadFile(dst)).Should(Equal([]byte("a\nb\n")))
			Ω(a).ShouldNot(BeAnExistingFile())
			Ω(b).ShouldNot(BeAnExistingFile())
		})

		It("keeps the destination's content when it is also the only source", func() {
			dst := write("g.json", "events\n")
			messages, err := reporters.MergeAndCleanupGoTestJSONReports([]string{dst}, dst)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(messages).Should(BeEmpty())
			Ω(os.ReadFile(dst)).Should(Equal([]byte("events\n")))
		})

		It("recognizes the destination as a source however the paths are spelled", func() {
			other := write("other.json", "other\n")
			dst := write("g.json", "events\n")
			spelledDifferently := filepath.Join(dir, "sub", "..", "g.json")
			Ω(os.MkdirAll(filepath.Join(dir, "sub"), 0770)).Should(Succeed())
			_, err := reporters.MergeAndCleanupGoTestJSONReports([]string{spelledDifferently, other}, dst)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(os.ReadFile(dst)).Should(Equal([]byte("events\nother\n")))
			Ω(other).ShouldNot(BeAnExistingFile())
		})

		It("reports sources it cannot read and still writes the rest", func() {
			a := write("a.json", "a\n")
			dst := filepath.Join(dir, "merged.json")
			messages, err := reporters.MergeAndCleanupGoTestJSONReports([]string{filepath.Join(dir, "missing.json"), a}, dst)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(messages).Should(HaveLen(1))
			Ω(messages[0]).Should(ContainSubstring("Could not open"))
			Ω(os.ReadFile(dst)).Should(Equal([]byte("a\n")))
		})
	})
})
