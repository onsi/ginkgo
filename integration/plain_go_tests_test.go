package integration_test

import (
	"os"
	"os/exec"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

var _ = Describe("Running plain Go tests alongside a parallel suite", func() {
	var recordDir string

	plainTestRuns := func() int {
		entries, err := os.ReadDir(recordDir)
		ExpectWithOffset(1, err).NotTo(HaveOccurred())
		return len(entries)
	}

	BeforeEach(func() {
		fm.MountFixture("plain_go_tests")
		recordDir = fm.AbsPathTo("plain_go_tests", "records")
		Ω(os.MkdirAll(recordDir, 0777)).Should(Succeed())
		GinkgoT().Setenv("PLAIN_GO_TESTS_RECORD_DIR", recordDir)
		GinkgoT().Setenv("GINKGO_RUN_GO_TESTS_ON_ALL_PROCS", "")
	})

	It("runs the plain Go tests only once when running from source", func() {
		session := startGinkgo(fm.PathTo("plain_go_tests"), "--no-color", "--procs=3")
		Eventually(session).Should(gexec.Exit(0))
		Ω(string(session.Out.Contents())).Should(ContainSubstring("Ran 6 of 6 Specs"))
		Ω(plainTestRuns()).Should(Equal(1))
	})

	It("runs the plain Go tests only once when running a binary built by ginkgo build", func() {
		session := startGinkgo(fm.PathTo("plain_go_tests"), "build")
		Eventually(session).Should(gexec.Exit(0))

		session = startGinkgo(fm.PathTo("plain_go_tests"), "--no-color", "--procs=3", "./plain_go_tests.test")
		Eventually(session).Should(gexec.Exit(0))
		Ω(string(session.Out.Contents())).Should(ContainSubstring("Ran 6 of 6 Specs"))
		Ω(plainTestRuns()).Should(Equal(1))
	})

	It("falls back to running the plain Go tests on every process for a binary built by go test -c", func() {
		cmd := exec.Command("go", "test", "-c", "-o", "plain.test", ".")
		cmd.Dir = fm.PathTo("plain_go_tests")
		session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
		Ω(err).ShouldNot(HaveOccurred())
		Eventually(session).Should(gexec.Exit(0))

		session = startGinkgo(fm.PathTo("plain_go_tests"), "--no-color", "--procs=3", "./plain.test")
		Eventually(session).Should(gexec.Exit(0))
		Ω(string(session.Out.Contents())).Should(ContainSubstring("Ran 6 of 6 Specs"))
		Ω(plainTestRuns()).Should(Equal(3))
	})

	It("runs the plain Go tests on every process when GINKGO_RUN_GO_TESTS_ON_ALL_PROCS is set", func() {
		GinkgoT().Setenv("GINKGO_RUN_GO_TESTS_ON_ALL_PROCS", "1")
		session := startGinkgo(fm.PathTo("plain_go_tests"), "--no-color", "--procs=3")
		Eventually(session).Should(gexec.Exit(0))
		Ω(string(session.Out.Contents())).Should(ContainSubstring("Ran 6 of 6 Specs"))
		Ω(plainTestRuns()).Should(Equal(3))
	})

	It("runs the plain Go tests on every process when the user passes their own -test.run", func() {
		session := startGinkgo(fm.PathTo("plain_go_tests"), "--no-color", "--procs=3", "--", "-test.run=Test")
		Eventually(session).Should(gexec.Exit(0))
		Ω(string(session.Out.Contents())).Should(ContainSubstring("Ran 6 of 6 Specs"))
		Ω(plainTestRuns()).Should(Equal(3))
	})

	It("runs the plain Go tests once per run when running serially", func() {
		session := startGinkgo(fm.PathTo("plain_go_tests"), "--no-color")
		Eventually(session).Should(gexec.Exit(0))
		Ω(plainTestRuns()).Should(Equal(1))
	})

	Describe("the entrypoint stamp", func() {
		const marker = "ginkgo-suite-entrypoint[TestPlainGoTests]"

		buildAndRead := func(args ...string) string {
			session := startGinkgo(fm.PathTo("plain_go_tests"), append([]string{"build"}, args...)...)
			Eventually(session).Should(gexec.Exit(0))
			content, err := os.ReadFile(fm.PathTo("plain_go_tests", "plain_go_tests.test"))
			Ω(err).ShouldNot(HaveOccurred())
			return string(content)
		}

		It("is present in a binary built with symbols", func() {
			Ω(buildAndRead()).Should(ContainSubstring(marker))
		})

		It("survives -w -s, the flags ginkgo run compiles with by default", func() {
			Ω(buildAndRead("--ldflags=-w -s")).Should(ContainSubstring(marker))
		})

		It("is left out when -ldflags uses the pattern=args form", func() {
			Ω(buildAndRead("--ldflags=all=-w -s")).ShouldNot(ContainSubstring("ginkgo-suite-entrypoint["))
		})

		Describe("when the stamp names a different test than the one that calls RunSpecs", func() {
			runAsProcessOne := func(stamp string) string {
				cmd := exec.Command("go", "test", "-c", "-o", "stamped.test", "-ldflags", "-w -s -X github.com/onsi/ginkgo/v2/internal.SuiteEntrypoint="+stamp, ".")
				cmd.Dir = fm.PathTo("plain_go_tests")
				session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
				Ω(err).ShouldNot(HaveOccurred())
				Eventually(session).Should(gexec.Exit(0))

				cmd = exec.Command("./stamped.test", "--ginkgo.parallel.total=2", "--ginkgo.parallel.process=1", "--ginkgo.parallel.host=127.0.0.1:1")
				cmd.Dir = fm.PathTo("plain_go_tests")
				session, err = gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
				Ω(err).ShouldNot(HaveOccurred())
				Eventually(session).Should(gexec.Exit())
				return string(session.Err.Contents())
			}

			It("warns on process 1", func() {
				stderr := runAsProcessOne("ginkgo-suite-entrypoint[TestSomethingElse]")
				Ω(stderr).Should(ContainSubstring("TestSomethingElse"))
				Ω(stderr).Should(ContainSubstring("TestPlainGoTests"))
				Ω(stderr).Should(ContainSubstring("GINKGO_RUN_GO_TESTS_ON_ALL_PROCS"))
			})

			It("does not warn when they agree", func() {
				Ω(runAsProcessOne(marker)).ShouldNot(ContainSubstring("GINKGO_RUN_GO_TESTS_ON_ALL_PROCS"))
			})
		})
	})
})
