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

var _ = Describe("A CLI that goes away while parallel processes run a suite", MarkSlow, func() {
	var log string

	BeforeEach(func() {
		fm.MountFixture("cli_death_cleanup")
		log = filepath.Join(GinkgoT().TempDir(), "log")
	})

	lines := func() []string {
		content, _ := os.ReadFile(log)
		return strings.Split(strings.TrimSpace(string(content)), "\n")
	}

	DescribeTable("leaves every process to run its cleanup, and process 1 to end what its SynchronizedBeforeSuite started",
		func(end func(*gexec.Session), flags ...string) {
			cmd := ginkgoCommand(fm.PathTo("cli_death_cleanup"), append([]string{"--no-color", "--procs=3"}, flags...)...)
			cmd.Env = append(cmd.Env, "CLI_DEATH_LOG="+log)
			session := startFixture(cmd)

			for proc := 1; proc <= 3; proc++ {
				Eventually(lines, time.Minute).Should(ContainElement(fmt.Sprintf("start %d", proc)))
			}
			match := regexp.MustCompile(`(?m)^child (\d+) 1$`).FindStringSubmatch(strings.Join(lines(), "\n"))
			Ω(match).Should(HaveLen(2))
			child, err := strconv.Atoi(match[1])
			Ω(err).ShouldNot(HaveOccurred())
			DeferCleanup(func() { syscall.Kill(-child, syscall.SIGKILL) })

			end(session)

			Eventually(lines).Should(ContainElement("killed child 1"))
			Eventually(func() error { return syscall.Kill(child, 0) }).Should(MatchError(syscall.ESRCH))
			for proc := 1; proc <= 3; proc++ {
				Eventually(lines).Should(ContainElement(fmt.Sprintf("exited %d", proc)))
				Ω(lines()).Should(ContainElement(fmt.Sprintf("interrupted %d", proc)))
				Ω(lines()).Should(ContainElement(fmt.Sprintf("cleanup %d", proc)))
				Ω(lines()).Should(ContainElement(fmt.Sprintf("after-suite all procs %d", proc)))
			}
			Ω(lines()).Should(ContainElement("after-suite proc 1 1"))
		},
		Entry("when the CLI is killed outright", func(session *gexec.Session) { session.Kill() }),
		Entry("when the CLI is killed outright and output is not intercepted", func(session *gexec.Session) { session.Kill() }, "--output-interceptor-mode=none"),
		Entry("when a SIGTERM reaches the CLI alone", func(session *gexec.Session) {
			session.Signal(syscall.SIGTERM)
			Eventually(session, time.Minute).Should(gexec.Exit())
		}),
	)
})
