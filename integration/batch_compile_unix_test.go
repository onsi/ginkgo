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
		pidFile := fm.AbsPathTo("batch_compile", "batch.pid")
		GinkgoT().Setenv("CUSTOM_GO_HANG_ON_BATCH", pidFile)

		session := startGinkgo(fm.PathTo("batch_compile"), "-r", "--dry-run", "--compilers=2")
		Eventually(pidFile).Should(BeAnExistingFile())
		Eventually(func() string { return fm.ContentOf("batch_compile", "batch.pid") }).ShouldNot(BeEmpty())
		pid, err := strconv.Atoi(fm.ContentOf("batch_compile", "batch.pid"))
		Ω(err).ShouldNot(HaveOccurred())

		session.Interrupt()
		Eventually(session, 10*time.Second).Should(gexec.Exit())
		Eventually(func() error { return syscall.Kill(pid, 0) }).Should(MatchError(syscall.ESRCH))
	})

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
		Eventually(session).Should(gexec.Exit(1))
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
