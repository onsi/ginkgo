//go:build !windows

package integration_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

var _ = Describe("A CLI that goes away while a suite runs", MarkSlow, func() {
	var log, scratch string

	BeforeEach(func() {
		fm.MountFixture("cli_death_cleanup")
		fm.MkEmpty(filepath.Join("cli_death_cleanup", ".ginkgo"))
		fm.WriteFile("cli_death_cleanup", ".ginkgo/plans.jsonc", `{"plans": {"side-by-side": {"max-procs": 2, "flags": ["--no-color"], "run": [
			{"packages": ["."], "procs": 1},
			{"packages": ["./other"], "procs": 1}
		]}}}`)
		log = filepath.Join(GinkgoT().TempDir(), "log")
		scratch = GinkgoT().TempDir()
	})

	lines := func() []string {
		content, _ := os.ReadFile(log)
		return strings.Split(strings.TrimSpace(string(content)), "\n")
	}
	start := func(args ...string) *gexec.Session {
		GinkgoHelper()
		cmd := ginkgoCommand(fm.PathTo("cli_death_cleanup"), args...)
		cmd.Env = append(cmd.Env, "CLI_DEATH_LOG="+log, "TMPDIR="+scratch)
		return startFixture(cmd)
	}
	// awaitChild returns the pid of the child the SynchronizedBeforeSuite started, which the spec kills
	awaitChild := func() int {
		GinkgoHelper()
		Eventually(lines, time.Minute).Should(ContainElement(MatchRegexp(`^child \d+ 1$`)))
		match := regexp.MustCompile(`(?m)^child (\d+) 1$`).FindStringSubmatch(strings.Join(lines(), "\n"))
		Ω(match).Should(HaveLen(2))
		child, err := strconv.Atoi(match[1])
		Ω(err).ShouldNot(HaveOccurred())
		DeferCleanup(func() { syscall.Kill(-child, syscall.SIGKILL) })
		return child
	}

	DescribeTable("leaves every process to run its cleanup, and process 1 to end what its SynchronizedBeforeSuite started",
		func(procs int, end func(*gexec.Session), args ...string) {
			session := start(args...)
			child := awaitChild()
			for proc := 1; proc <= procs; proc++ {
				Eventually(lines, time.Minute).Should(ContainElement(fmt.Sprintf("start %d", proc)))
			}

			end(session)

			Eventually(lines).Should(ContainElement("killed child 1"))
			Eventually(func() error { return syscall.Kill(child, 0) }).Should(MatchError(syscall.ESRCH))
			for proc := 1; proc <= procs; proc++ {
				Eventually(lines).Should(ContainElement(fmt.Sprintf("exited %d", proc)))
				Ω(lines()).Should(ContainElement(fmt.Sprintf("interrupted %d", proc)))
				Ω(lines()).Should(ContainElement(fmt.Sprintf("cleanup %d", proc)))
				Ω(lines()).Should(ContainElement(fmt.Sprintf("after-suite all procs %d", proc)))
			}
			Ω(lines()).Should(ContainElement("after-suite proc 1 1"))
			Consistently(func() []string { return planLeftovers(scratch) }, 2*time.Second).Should(BeEmpty(), "the suites write no report for a CLI that is gone, and the CLI left none")
		},
		Entry("when the CLI is killed outright", 3, func(session *gexec.Session) { session.Kill() }, "--no-color", "--procs=3"),
		Entry("when the CLI is killed outright and output is not intercepted", 3, func(session *gexec.Session) { session.Kill() }, "--no-color", "--procs=3", "--output-interceptor-mode=none"),
		Entry("when the CLI running a plan, which reads a serial suite's output, is killed outright", 1, func(session *gexec.Session) { session.Kill() }, "-plan=side-by-side"),
		Entry("when a SIGTERM reaches the CLI alone", 3, func(session *gexec.Session) {
			session.Signal(syscall.SIGTERM)
			Eventually(session, time.Minute).Should(gexec.Exit())
		}, "--no-color", "--procs=3"),
	)

	It("still ends a serial suite at once by the SIGPIPE of a write to a stdout whose reader has gone, as when piped to head", func() {
		cmd := ginkgoCommand(fm.PathTo("cli_death_cleanup"), "--no-color", "-v")
		cmd.Env = append(cmd.Env, "CLI_DEATH_LOG="+log)
		cmd.Args = append([]string{"sh", "-c", `"$0" "$@" | head -n 3`, cmd.Path}, cmd.Args[1:]...)
		cmd.Path = "/bin/sh"
		session := startFixture(cmd)
		awaitChild()
		Eventually(session, 10*time.Second).Should(gexec.Exit(0))
		Ω(lines()).ShouldNot(ContainElement("interrupted 1"))
		Ω(lines()).ShouldNot(ContainElement("exited 1"))
	})
})
