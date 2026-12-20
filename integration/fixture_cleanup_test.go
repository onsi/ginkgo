//go:build !windows

package integration_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"syscall"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Cleaning up the processes a spec started", func() {
	It("kills a fixture's whole process group when the spec ends before its session does", func() {
		fm.MountFixture("cancel")
		log := filepath.Join(GinkgoT().TempDir(), "log")
		Ω(os.Setenv("CANCEL_LOG", log)).Should(Succeed())
		Ω(os.Setenv("CANCEL_A_WAIT", "1")).Should(Succeed())
		Ω(os.Setenv("CANCEL_A_HOLD", "1")).Should(Succeed())
		DeferCleanup(func() {
			os.Unsetenv("CANCEL_LOG")
			os.Unsetenv("CANCEL_A_WAIT")
			os.Unsetenv("CANCEL_A_HOLD")
		})

		var pgid, holder int
		// registered before the fixture starts, so it runs once the fixture's own cleanup has
		DeferCleanup(func() {
			Eventually(func() error { return syscall.Kill(-pgid, 0) }).Should(MatchError(syscall.ESRCH), "no process of the fixture's group survives")
			Eventually(func() error { return syscall.Kill(holder, 0) }).Should(MatchError(syscall.ESRCH), "the fixture's grandchild is gone")
		})

		session := startGinkgo(fm.PathTo("cancel"), "--no-color", "./a")
		pgid = session.Command.Process.Pid
		holding := regexp.MustCompile(`(?m)^holding a (\d+) \d+$`)
		Eventually(func() []string {
			content, _ := os.ReadFile(log)
			return holding.FindStringSubmatch(string(content))
		}).ShouldNot(BeEmpty())
		content, err := os.ReadFile(log)
		Ω(err).ShouldNot(HaveOccurred())
		holder, err = strconv.Atoi(holding.FindStringSubmatch(string(content))[1])
		Ω(err).ShouldNot(HaveOccurred())

		group, err := syscall.Getpgid(holder)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(group).Should(Equal(pgid), "the grandchild is in the group the CLI leads")
	})
})
