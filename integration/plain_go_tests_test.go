package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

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

	Describe("choosing the entrypoint the way the go command chooses files", func() {
		useGoEnvFile := func(contents string) {
			goEnvFile := filepath.Join(GinkgoT().TempDir(), "env")
			Ω(os.WriteFile(goEnvFile, []byte(contents), 0666)).Should(Succeed())
			GinkgoT().Setenv("GOENV", goEnvFile)
			GinkgoT().Setenv("GOFLAGS", "")
			GinkgoT().Setenv("CGO_ENABLED", "")
		}

		mount := func(name string) {
			fm.MountFixture(name)
			recordDir = fm.AbsPathTo(name, "records")
			Ω(os.MkdirAll(recordDir, 0777)).Should(Succeed())
			GinkgoT().Setenv("PLAIN_GO_TESTS_RECORD_DIR", recordDir)
		}

		It("honors build tags set in the go env file", func() {
			mount("plain_go_tests_tagged")
			useGoEnvFile("GOFLAGS=-tags=e2e\n")
			session := startGinkgo(fm.PathTo("plain_go_tests_tagged"), "--no-color", "--procs=3")
			Eventually(session).Should(gexec.Exit(0))
			output := string(session.Out.Contents()) + string(session.Err.Contents())
			Ω(output).Should(ContainSubstring("Ran 6 of 6 Specs"))
			Ω(output).Should(ContainSubstring("E2E Suite"))
			Ω(output).ShouldNot(ContainSubstring("timed out waiting"))
			Ω(plainTestRuns()).Should(Equal(1))
		})

		It("honors cgo being disabled in the go env file", func() {
			mount("plain_go_tests_cgo")
			useGoEnvFile("CGO_ENABLED=0\n")
			session := startGinkgo(fm.PathTo("plain_go_tests_cgo"), "--no-color", "--procs=3")
			Eventually(session).Should(gexec.Exit(0))
			output := string(session.Out.Contents()) + string(session.Err.Contents())
			Ω(output).Should(ContainSubstring("Ran 6 of 6 Specs"))
			Ω(output).Should(ContainSubstring("Without cgo Suite"))
			Ω(output).ShouldNot(ContainSubstring("timed out waiting"))
			Ω(plainTestRuns()).Should(Equal(1))
		})
	})

	Describe("when the build is configured with -ldflags through GOFLAGS", func() {
		It("keeps the user's linker flags in a binary built by ginkgo build", func() {
			fm.MountFixture("plain_go_tests_ldflags")
			dir := fm.PathTo("plain_go_tests_ldflags")
			cmd := exec.Command("go", "list", "-f", "{{.ImportPath}}", ".")
			cmd.Dir = dir
			importPath, err := cmd.Output()
			Ω(err).ShouldNot(HaveOccurred())

			GinkgoT().Setenv("GOFLAGS", "-ldflags=-X="+strings.TrimSpace(string(importPath))+".Version=1.2.3")
			session := startGinkgo(dir, "build")
			Eventually(session).Should(gexec.Exit(0))

			GinkgoT().Setenv("GOFLAGS", "")
			cmd = exec.Command("./plain_go_tests_ldflags.test", "--ginkgo.v")
			cmd.Dir = dir
			session, err = gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
			Ω(err).ShouldNot(HaveOccurred())
			Eventually(session).Should(gexec.Exit(0))
			Ω(string(session.Out.Contents())).Should(ContainSubstring("VERSION=1.2.3"))
		})
	})

	Describe("when processes 2..N cannot find the entrypoint the CLI told them to run", func() {
		It("fails the suite and points at the escape hatch", func() {
			cmd := exec.Command("go", "test", "-c", "-o", "wrong.test", "-ldflags", "-X github.com/onsi/ginkgo/v2/internal.SuiteEntrypoint=ginkgo-suite-entrypoint[TestNope]", ".")
			cmd.Dir = fm.PathTo("plain_go_tests")
			session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
			Ω(err).ShouldNot(HaveOccurred())
			Eventually(session).Should(gexec.Exit(0))

			session = startGinkgo(fm.PathTo("plain_go_tests"), "--no-color", "--procs=3", "./wrong.test")
			Eventually(session).Should(gexec.Exit(1))
			stderr := string(session.Err.Contents())
			Ω(stderr).Should(ContainSubstring("TestNope"))
			Ω(stderr).Should(ContainSubstring("GINKGO_RUN_GO_TESTS_ON_ALL_PROCS"))
		})

		It("runs everything on every process when the escape hatch is set", func() {
			cmd := exec.Command("go", "test", "-c", "-o", "wrong.test", "-ldflags", "-X github.com/onsi/ginkgo/v2/internal.SuiteEntrypoint=ginkgo-suite-entrypoint[TestNope]", ".")
			cmd.Dir = fm.PathTo("plain_go_tests")
			session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
			Ω(err).ShouldNot(HaveOccurred())
			Eventually(session).Should(gexec.Exit(0))

			GinkgoT().Setenv("GINKGO_RUN_GO_TESTS_ON_ALL_PROCS", "1")
			session = startGinkgo(fm.PathTo("plain_go_tests"), "--no-color", "--procs=3", "./wrong.test")
			Eventually(session).Should(gexec.Exit(0))
			Ω(plainTestRuns()).Should(Equal(3))
		})
	})

	Describe("when no process ever reaches RunSpecs", func() {
		BeforeEach(func() {
			fm.MountFixture("skip_before_run_specs")
		})

		It("passes when the suite skips itself before RunSpecs", func() {
			session := startGinkgo(fm.PathTo("skip_before_run_specs"), "--no-color", "--procs=3")
			Eventually(session).Should(gexec.Exit(0))
			Ω(string(session.Err.Contents())).ShouldNot(ContainSubstring("GINKGO_RUN_GO_TESTS_ON_ALL_PROCS"))
		})

		It("passes when the suite skips itself before RunSpecs and the escape hatch is set", func() {
			GinkgoT().Setenv("GINKGO_RUN_GO_TESTS_ON_ALL_PROCS", "1")
			session := startGinkgo(fm.PathTo("skip_before_run_specs"), "--no-color", "--procs=3")
			Eventually(session).Should(gexec.Exit(0))
		})

		It("passes when the user selects only a plain Go test", func() {
			session := startGinkgo(fm.PathTo("plain_go_tests"), "--no-color", "--procs=3", "--", "-test.run=^TestPlain$")
			Eventually(session).Should(gexec.Exit(0))
			Ω(string(session.Err.Contents())).ShouldNot(ContainSubstring("GINKGO_RUN_GO_TESTS_ON_ALL_PROCS"))
			Ω(plainTestRuns()).Should(Equal(3))
		})
	})

	Describe("when a parallel process exits without reporting back", func() {
		It("fails the suite even though every process exited cleanly", func() {
			fm.MountFixture("parallel_proc_exits")
			session := startGinkgo(fm.PathTo("parallel_proc_exits"), "--no-color", "--procs=2")
			Eventually(session).Should(gexec.Exit(1))
			Ω(string(session.Err.Contents())).Should(ContainSubstring("Ginkgo timed out waiting for all parallel procs to report back"))
		})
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
