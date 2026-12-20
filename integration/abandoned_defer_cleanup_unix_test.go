//go:build !windows

package integration_test

import (
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

var _ = Describe("DeferCleanup from a node Ginkgo has abandoned", func() {
	It("queues the cleanup to the end of the suite and warns, and every process still reports and runs its cleanup", func() {
		fm.MountFixture("abandoned_defer_cleanup")
		session := startGinkgo(fm.PathTo("abandoned_defer_cleanup"), "--no-color", "--procs=2")
		Eventually(fm.PathTo("abandoned_defer_cleanup", "blocking"), time.Minute).Should(BeAnExistingFile())
		session.Interrupt()
		Eventually(session, time.Minute).Should(gexec.Exit(130))
		out, errOut := string(session.Out.Contents()), string(session.Err.Contents())

		Ω(out + errOut).ShouldNot(ContainSubstring("exited before reporting"))
		Ω(out).Should(ContainSubstring("DeferCleanup was called at"))
		Ω(out).Should(ContainSubstring("by a node Ginkgo has abandoned"))
		Ω(out).Should(ContainSubstring("Ginkgo will run the callback at the end of the suite"))
		Ω(out).Should(ContainSubstring("by a node Ginkgo had abandoned ran at the end of the suite"))
		Ω(out).Should(ContainSubstring("The callback succeeded."))
		Ω(out).Should(ContainSubstring("Interrupted by User"))
		Ω(fm.PathTo("abandoned_defer_cleanup", "late-cleanup-ran")).Should(BeAnExistingFile())
		Ω(fm.PathTo("abandoned_defer_cleanup", "early-cleanup-ran")).Should(BeAnExistingFile())
	})
})
