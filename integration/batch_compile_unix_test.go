//go:build !windows

package integration_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"
)

var _ = Describe("Interrupting batched compilation", Label("build"), func() {
	BeforeEach(func() {
		fm.MountFixture("batch_compile")
	})

	It("kills a batched go test -c when interrupted", func() {
		useGoOnPath("batch_compile")
		pidFile := hangOn("TestBeta]")

		session := startGinkgo(fm.PathTo("batch_compile"), "-r", "--dry-run", "--compilers=2")
		pid := hungPid(pidFile)

		session.Interrupt()
		Eventually(session, 10*time.Second).Should(gexec.Exit())
		Eventually(func() error { return syscall.Kill(pid, 0) }).Should(MatchError(syscall.ESRCH))
	})

	DescribeTable("failing a compile that ^C interrupts, as when each suite is compiled alone",
		func(hang string, build bool, modes ...string) {
			useGoOnPath("batch_compile")
			args := []string{"-r", "--compilers=2"}
			if build {
				args = append([]string{"build"}, args...)
			}
			for _, batch := range modes {
				pidFile := hangOn(hang)
				cmd := ginkgoCommand(fm.PathTo("batch_compile"), args...)
				cmd.Env = append(cmd.Env, "GINKGO_COMPILE_BATCH="+batch)
				cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
				session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
				Ω(err).ShouldNot(HaveOccurred())
				hungPid(pidFile)
				Ω(syscall.Kill(-cmd.Process.Pid, syscall.SIGINT)).Should(Succeed())
				// an interrupted run dies by the signal, which gexec reports as 128+2; an interrupted build fails
				exitCode := 130
				if build {
					exitCode = 1
				}
				Eventually(session).Should(gexec.Exit(exitCode), "GINKGO_COMPILE_BATCH="+batch)
				if build {
					Ω(session.Err).Should(gbytes.Say("Failed to compile all tests"))
				} else {
					Ω(session.Out).Should(gbytes.Say("Test Suite Failed"))
				}
				Ω(os.Remove(pidFile)).Should(Succeed())
			}
		},
		Entry("run, while the first suite compiles", "TestAlpha]", false, "", "0"),
		// compiled alone, the interrupted suite is not the one the run waits for, which then passes
		Entry("run, while the others compile", onlyInBatches, false, ""),
		Entry("build, while the first suite compiles", "TestAlpha]", true, "", "0"),
		Entry("build, while the others compile", "TestBeta]", true, "", "0"),
	)

	It("stops compiling as soon as a suite fails without --keep-going", func() {
		useGoOnPath("batch_compile")
		pidFile := hangOn(onlyInBatches)
		GinkgoT().Setenv("BATCH_FIXTURE_FAIL_ONCE_EXISTS", pidFile)
		session := startGinkgo(fm.PathTo("batch_compile"), "-r", "--compilers=2")
		pid := hungPid(pidFile)
		Eventually(session, 20*time.Second).Should(gexec.Exit(1))
		Ω(session.Out).Should(gbytes.Say("Alpha Suite"))
		Eventually(func() error { return syscall.Kill(pid, 0) }).Should(MatchError(syscall.ESRCH))
	})

	It("fails a run that ^C interrupts while a later suite compiles, even when the suites that ran passed", func() {
		useGoOnPath("batch_compile")
		pidFile := hangOn("TestTwoInternal]")
		release := fm.AbsPathTo("batch_compile", "release")
		GinkgoT().Setenv("BATCH_FIXTURE_PASS_ONCE_EXISTS", release)
		session := startGinkgo(fm.PathTo("batch_compile"), "-r", "--no-color", "--compilers=2")
		pid := hungPid(pidFile)
		Eventually(fm.PathTo("batch_compile", "beta", "beta.test"), 20*time.Second).Should(BeAnExistingFile())

		session.Interrupt()
		Eventually(func() error { return syscall.Kill(pid, 0) }).Should(MatchError(syscall.ESRCH))
		fm.WriteFile("batch_compile", "release", "")
		Eventually(session, 20*time.Second).Should(gexec.Exit(130))
		Ω(session.Out).Should(gbytes.Say("Alpha Suite"))
		Ω(session.Out).Should(gbytes.Say(`two/internal \[Suite did not run because the run was interrupted\]`))
		Ω(session.Out).Should(gbytes.Say("Test Suite Failed"))
	})

	DescribeTable("ending a run promptly when ^C interrupts the go command that inspects a suite compiled alone",
		func(command string, hang string, args ...string) {
			useGoOnPath("batch_compile")
			GinkgoT().Setenv("CUSTOM_GO_HANG_COMMAND", command)
			pidFile := hangOn(hang)
			session := startGinkgo(fm.PathTo("batch_compile"), args...)
			pid := hungPid(pidFile)
			session.Interrupt()
			exitCode := 130
			if args[0] == "build" {
				exitCode = 1
			}
			Eventually(session, 10*time.Second).Should(gexec.Exit(exitCode))
			Eventually(func() error { return syscall.Kill(pid, 0) }).Should(MatchError(syscall.ESRCH))
		},
		Entry("go list, which finds its entrypoint", "list", "{{range .TestGoFiles}}", "-r", "--compilers=2"),
		// --tags spares the go env GOFLAGS that finding suites runs
		Entry("go env GOFLAGS, which decides its -ldflags", "env", "env GOFLAGS", "build", "-r", "--compilers=2", "--tags=batch_fixture"),
	)

	// startInGroup runs ginkgo in a process group of its own, which the spec kills once it is done
	startInGroup := func(dir string, args ...string) *gexec.Session {
		GinkgoHelper()
		cmd := ginkgoCommand(dir, args...)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
		Ω(err).ShouldNot(HaveOccurred())
		DeferCleanup(func() { syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
		return session
	}
	threeSIGTERMs := func(session *gexec.Session) {
		for range 3 {
			session.Signal(syscall.SIGTERM)
			time.Sleep(250 * time.Millisecond)
		}
	}

	DescribeTable("stops waiting, a while after the third interrupt, for the output that a leftover child of a go command it killed holds open",
		func(command string, hang string) {
			useGoOnPath("batch_compile")
			GinkgoT().Setenv("CUSTOM_GO_HANG_COMMAND", command)
			GinkgoT().Setenv("CUSTOM_GO_HOLD_STDOUT", "1")
			pidFile := hangOn(hang)
			session := startInGroup(fm.PathTo("batch_compile"), "-r", "--compilers=2")
			pid := hungPid(pidFile)
			threeSIGTERMs(session)
			Eventually(session, 20*time.Second).Should(gexec.Exit(143), "gexec reports death by SIGTERM as 143")
			Ω(syscall.Kill(pid, 0)).Should(MatchError(syscall.ESRCH))
		},
		Entry("a batched go test -c", "test", onlyInBatches),
		Entry("the go list that describes a batch's suites", "list", "-json=ImportPath"),
		Entry("the go env that decides whether suites compile in batches", "env", "-json"),
	)

	DescribeTable("ends a run interrupted while it checks the suites' Ginkgo version as interrupted, once the kill deadline has ended the check",
		func(args ...string) {
			if len(args) > 0 {
				fm.MkEmpty(filepath.Join("batch_compile", ".ginkgo"))
				fm.WriteFile("batch_compile", ".ginkgo/plans.jsonc", `{"plans": {"p": {"max-procs": 1, "run": [{"packages": ["./alpha", "./beta"], "procs": 1}]}}}`)
			} else {
				args = []string{"./alpha", "./beta"}
			}
			invocations := useGoOnPath("batch_compile")
			GinkgoT().Setenv("CUSTOM_GO_HANG_COMMAND", "list")
			pidFile := hangOn("-m github.com/onsi/ginkgo/v2")
			session := startInGroup(fm.PathTo("batch_compile"), append([]string{"--no-color"}, args...)...)
			pid := hungPid(pidFile)
			threeSIGTERMs(session)
			Eventually(session, 20*time.Second).Should(gexec.Exit(143), "gexec reports death by SIGTERM as 143")
			Ω(syscall.Kill(pid, 0)).Should(MatchError(syscall.ESRCH))
			Ω(session.Out).Should(gbytes.Say(`Ginkgo ran 0 of 2 suites in .* \(interrupted by SIGTERM\)`))
			Ω(versionChecks(invocations)).Should(Equal(1), "no check starts once the run is interrupted")
			Ω(compilations(invocations)).Should(BeEmpty())
		},
		Entry("in a run"),
		Entry("in a plan", "-plan=p"),
	)

	It("fails a build interrupted while it checks the suites' Ginkgo version, once the kill deadline has ended the check", func() {
		invocations := useGoOnPath("batch_compile")
		GinkgoT().Setenv("CUSTOM_GO_HANG_COMMAND", "list")
		pidFile := hangOn("-m github.com/onsi/ginkgo/v2")
		session := startInGroup(fm.PathTo("batch_compile"), "build", "./alpha", "./beta")
		pid := hungPid(pidFile)
		threeSIGTERMs(session)
		Eventually(session, 20*time.Second).Should(gexec.Exit(1))
		Ω(syscall.Kill(pid, 0)).Should(MatchError(syscall.ESRCH))
		Ω(session.Err).Should(gbytes.Say("Failed to compile all tests"))
		Ω(versionChecks(invocations)).Should(Equal(1), "no check starts once the build is interrupted")
		Ω(compilations(invocations)).Should(BeEmpty())
	})

	DescribeTable("compiles nothing once interrupted before compilation starts",
		func(args ...string) {
			if len(args) > 0 {
				fm.MkEmpty(filepath.Join("batch_compile", ".ginkgo"))
				fm.WriteFile("batch_compile", ".ginkgo/plans.jsonc", `{"plans": {"p": {"max-procs": 1, "run": [{"packages": ["./alpha", "./beta"], "procs": 1}]}}}`)
			} else {
				args = []string{"./alpha", "./beta"}
			}
			invocations := useGoOnPath("batch_compile")
			GinkgoT().Setenv("CUSTOM_GO_HANG_COMMAND", "list")
			release := fm.AbsPathTo("batch_compile", "release")
			GinkgoT().Setenv("CUSTOM_GO_HANG_UNTIL", release)
			pidFile := hangOn("-m github.com/onsi/ginkgo/v2")
			session := startInGroup(fm.PathTo("batch_compile"), append([]string{"--no-color"}, args...)...)
			hungPid(pidFile)
			session.Signal(syscall.SIGTERM)
			// the CLI handles the signal on a goroutine of its own, and has nothing to show for it until the check returns
			time.Sleep(time.Second)
			fm.WriteFile("batch_compile", "release", "")
			Eventually(session, 20*time.Second).Should(gexec.Exit(143), "gexec reports death by SIGTERM as 143")
			Ω(session.Out).Should(gbytes.Say(`Ginkgo ran 0 of 2 suites in .* \(interrupted by SIGTERM\)`))
			Ω(compilations(invocations)).Should(BeEmpty())
		},
		Entry("in a run"),
		Entry("in a plan", "-plan=p"),
	)

	It("removes the binaries of suites it compiled but did not run when interrupted", func() {
		GinkgoT().Setenv("BATCH_FIXTURE_HANG", "1")
		cmd := ginkgoCommand(fm.PathTo("batch_compile"), "-r", "--compilers=2")
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
		Ω(err).ShouldNot(HaveOccurred())
		Eventually(session).Should(gbytes.Say("Alpha Suite"))
		for _, binary := range []string{"beta/beta.test", "cases/Kappa/Kappa.test", "cases/more/kappa/kappa.test", "one/internal/internal.test", "two/internal/internal.test", "plain/plain.test"} {
			Eventually(fm.PathTo("batch_compile", binary)).Should(BeAnExistingFile())
		}

		Ω(syscall.Kill(-cmd.Process.Pid, syscall.SIGINT)).Should(Succeed())
		Eventually(session).Should(gexec.Exit(130))
		leftovers := []string{}
		Ω(filepath.WalkDir(fm.PathTo("batch_compile"), func(path string, d os.DirEntry, err error) error {
			if strings.HasSuffix(path, ".test") {
				leftovers = append(leftovers, path)
			}
			return err
		})).Should(Succeed())
		Ω(leftovers).Should(BeEmpty())
	})
})

const onlyInBatches = "ginkgo.invalid/no-such-package"

func hangOn(text string) string {
	pidFile := fm.AbsPathTo("batch_compile", "hung.pid")
	GinkgoT().Setenv("CUSTOM_GO_HANG_ON", text)
	GinkgoT().Setenv("CUSTOM_GO_PID_FILE", pidFile)
	return pidFile
}

func hungPid(pidFile string) int {
	Eventually(func() string {
		content, _ := os.ReadFile(pidFile)
		return string(content)
	}).ShouldNot(BeEmpty())
	content, err := os.ReadFile(pidFile)
	Ω(err).ShouldNot(HaveOccurred())
	pid, err := strconv.Atoi(string(content))
	Ω(err).ShouldNot(HaveOccurred())
	return pid
}

func versionChecks(invocations string) int {
	content, err := os.ReadFile(invocations)
	Ω(err).ShouldNot(HaveOccurred())
	return strings.Count(string(content), "list -m github.com/onsi/ginkgo/v2\n")
}
