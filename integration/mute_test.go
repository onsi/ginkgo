package integration_test

import (
	"encoding/json"
	"os"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

var _ = Describe("Muting Ginkgo's output with --mute", func() {
	const passingMarker = "reporting node: 2 specs, suite succeeded: true\n"
	const failingMarker = "reporting node: 2 specs, suite succeeded: false\n"

	BeforeEach(func() {
		fm.MountFixture("mute")
	})

	readFixtureFile := func(name string) string {
		GinkgoHelper()
		content, err := os.ReadFile(fm.PathTo("mute", name))
		Expect(err).NotTo(HaveOccurred())
		return string(content)
	}

	Context("when the suite passes", func() {
		It("prints only what the reporting node writes, when run serially", func() {
			session := startGinkgo(fm.PathTo("mute"), "--no-color", "--mute", "--skip=fails")
			Eventually(session).Should(gexec.Exit(0))

			Expect(string(session.Out.Contents())).To(Equal(passingMarker))
			Expect(session.Err.Contents()).To(BeEmpty())
		})

		It("prints nothing in a parallel run, but still runs the reporting node", func() {
			session := startGinkgo(fm.PathTo("mute"), "--no-color", "--mute", "--skip=fails", "--procs=2")
			Eventually(session).Should(gexec.Exit(0))

			Expect(session.Out.Contents()).To(BeEmpty())
			Expect(session.Err.Contents()).To(BeEmpty())
			Expect(readFixtureFile("reporting-node.out")).To(Equal(passingMarker))
		})

		It("keeps what a spec prints, even when it looks like a line from Go's testing package", func() {
			fm.MountFixture("mute_print")
			session := startGinkgo(fm.PathTo("mute_print"), "--no-color", "--mute")
			Eventually(session).Should(gexec.Exit(0))

			Expect(string(session.Out.Contents())).To(Equal(
				"a spec writes to stdout\n" +
					"=== RUN   not a test name\n" +
					"  --- PASS: TestIndented (0.00s)\n" +
					"coverage: whatever\n" +
					"a partial line, then the rest of it\n"))
			Expect(session.Err.Contents()).To(BeEmpty())
		})

		It("does not print the coverage summary when run serially", func() {
			session := startGinkgo(fm.PathTo("mute"), "--no-color", "--mute", "--skip=fails", "--cover")
			Eventually(session).Should(gexec.Exit(0))

			Expect(string(session.Out.Contents())).To(Equal(passingMarker))
			Expect(session.Err.Contents()).To(BeEmpty())
		})

		It("outranks the verbosity flags", func() {
			session := startGinkgo(fm.PathTo("mute"), "--no-color", "--mute", "-vv", "--skip=fails")
			Eventually(session).Should(gexec.Exit(0))

			Expect(string(session.Out.Contents())).To(Equal(passingMarker))
		})
	})

	Context("when a spec fails", func() {
		It("exits non-zero, keeps stdout clean, says so on stderr and writes the report when run serially", func() {
			session := startGinkgo(fm.PathTo("mute"), "--no-color", "--mute", "--json-report=report.json")
			Eventually(session).Should(gexec.Exit(1))

			Expect(string(session.Out.Contents())).To(Equal(failingMarker))
			Expect(string(session.Err.Contents())).To(Equal("Ginkgo: 1 suite failed\n"))

			var reports []types.Report
			Expect(json.Unmarshal([]byte(readFixtureFile("report.json")), &reports)).To(Succeed())
			Expect(reports).To(HaveLen(1))
			Expect(reports[0].SuiteSucceeded).To(BeFalse())
		})

		It("exits non-zero, keeps stdout clean, says so on stderr and writes the report when run in parallel", func() {
			session := startGinkgo(fm.PathTo("mute"), "--no-color", "--mute", "--json-report=report.json", "--procs=2")
			Eventually(session).Should(gexec.Exit(1))

			Expect(session.Out.Contents()).To(BeEmpty())
			Expect(string(session.Err.Contents())).To(Equal("Ginkgo: 1 suite failed\n"))
			Expect(readFixtureFile("reporting-node.out")).To(Equal(failingMarker))

			var reports []types.Report
			Expect(json.Unmarshal([]byte(readFixtureFile("report.json")), &reports)).To(Succeed())
			Expect(reports).To(HaveLen(1))
			Expect(reports[0].SuiteSucceeded).To(BeFalse())
		})
	})

	Context("when the suite is a plain Go test suite", func() {
		BeforeEach(func() {
			fm.MountFixture("mute_plain")
		})

		It("prints nothing", func() {
			session := startGinkgo(fm.PathTo("mute_plain"), "--no-color", "--mute")
			Eventually(session).Should(gexec.Exit(0))

			Expect(session.Out.Contents()).To(BeEmpty())
			Expect(session.Err.Contents()).To(BeEmpty())
		})
	})

	Context("when the test binary reports a problem on stderr", func() {
		BeforeEach(func() {
			fm.MountFixture("malformed")
		})

		It("keeps it off stdout when run serially", func() {
			session := startGinkgo(fm.PathTo("malformed"), "--no-color", "--mute")
			Eventually(session).Should(gexec.Exit(1))

			Expect(session.Out.Contents()).To(BeEmpty())
			Expect(string(session.Err.Contents())).To(ContainSubstring("Ginkgo detected an issue with your spec structure"))
			Expect(string(session.Err.Contents())).To(ContainSubstring("malformed_fixture_test.go:9"))
		})
	})

	Context("when several suites fail", func() {
		BeforeEach(func() {
			fm.MountFixture("fail")
		})

		It("names the failed suites on stderr", func() {
			session := startGinkgo(fm.TmpDir, "--no-color", "--mute", "--keep-going", "-r")
			Eventually(session).Should(gexec.Exit(1))

			Expect(string(session.Out.Contents())).To(Equal(failingMarker))
			Expect(string(session.Err.Contents())).To(Equal("Ginkgo: 2 suites failed: ./fail, ./mute\n"))
		})
	})

	Context("when a suite does not compile", func() {
		BeforeEach(func() {
			fm.MountFixture("does_not_compile")
		})

		It("still shows the compilation error, on stderr", func() {
			session := startGinkgo(fm.PathTo("does_not_compile"), "--no-color", "--mute")
			Eventually(session).Should(gexec.Exit(1))

			Expect(session.Out.Contents()).To(BeEmpty())
			Expect(string(session.Err.Contents())).To(ContainSubstring("Failed to compile does_not_compile"))
			Expect(string(session.Err.Contents())).To(ContainSubstring("Ginkgo: 1 suite failed"))
		})
	})
})
