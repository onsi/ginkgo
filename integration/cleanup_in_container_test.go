package integration_test

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

var ansiRE = regexp.MustCompile(`\x1b\[[0-9;]*m`)

var _ = Describe("A rejected DeferCleanup", func() {
	BeforeEach(func() {
		fm.MountFixture("cleanup_in_container")
	})

	reportedLine := func(pkg string) string {
		file := pkg + "_suite_test.go"
		content, err := os.ReadFile(fm.PathToFixtureFile("cleanup_in_container", pkg+"/"+file))
		Ω(err).ShouldNot(HaveOccurred())
		for i, line := range strings.Split(string(content), "\n") {
			if strings.HasSuffix(line, "// reported") {
				return fmt.Sprintf("%s:%d", file, i+1)
			}
		}
		Fail("no line is marked as reported in " + file)
		return ""
	}

	const (
		inContainer   = "DeferCleanup must be called inside a setup or subject node"
		inReportNode  = "DeferCleanup cannot be called in ReportAfterEach"
		inCleanupNode = "DeferCleanup cannot be called in a DeferCleanup callback"
		inOnFailure   = "DeferCleanup cannot be called in a DeferOnFailure callback"
		libraryAdvice = "such as mock controllers - create those in a setup node like BeforeEach, not in a container."
	)

	// each fixture's error exits the suite, so each case is a suite of its own
	DescribeTable("the location the error points at",
		func(pkg string, heading string, withLibraryAdvice bool) {
			session := startGinkgo(fm.PathTo("cleanup_in_container", pkg), "--no-color")
			Eventually(session).Should(gexec.Exit(1))

			// an error raised while the package initializes comes before --no-color is parsed
			out := ansiRE.ReplaceAllString(string(session.Out.Contents())+string(session.Err.Contents()), "")
			Ω(out).Should(ContainSubstring(heading))
			if withLibraryAdvice {
				Ω(strings.Join(strings.Fields(out), " ")).Should(ContainSubstring(libraryAdvice))
			} else {
				Ω(strings.Join(strings.Fields(out), " ")).ShouldNot(ContainSubstring(libraryAdvice))
			}
			Ω(out).Should(MatchRegexp(`(?m)/` + regexp.QuoteMeta(reportedLine(pkg)) + `$`))
		},
		Entry("a library that is given GinkgoT(), called from a container", "library_in_describe", inContainer, true),
		Entry("a library that is given GinkgoT(), called from a DescribeTableSubtree body", "library_in_table_subtree", inContainer, true),
		Entry("a library that is given GinkgoT(), called from a top-level var", "toplevel_var", inContainer, true),
		Entry("DeferCleanup called directly in a DescribeTableSubtree body", "direct_in_table_subtree", inContainer, true),
		Entry("DeferCleanup called in a helper that a container calls", "direct_in_helper", inContainer, true),
		Entry("DeferCleanup called in a GinkgoHelper that a container calls", "ginkgo_helper_in_container", inContainer, true),
		Entry("GinkgoT().TempDir()", "temp_dir_in_describe", inContainer, true),
		Entry("GinkgoT().Cleanup in a helper that a container calls", "test_helper_cleanup", inContainer, true),
		Entry("a library that is given GinkgoT(), called from a ReportAfterEach", "library_in_report_after_each", inReportNode, false),
		Entry("a library that is given GinkgoT(), called from a DeferCleanup callback", "library_in_cleanup", inCleanupNode, false),
		Entry("a library that is given GinkgoT(), called from a DeferOnFailure callback", "library_in_on_failure", inOnFailure, false),
	)
})
