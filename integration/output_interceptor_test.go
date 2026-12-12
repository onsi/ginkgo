package integration_test

import (
	"os/exec"
	"runtime"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"
)

var _ = Describe("OutputInterceptor", MarkSlow, func() {
	Context("exercising the edge case reported in issue #851", func() {
		BeforeEach(func() {
			fm.MountFixture("interceptor")

			cmd := exec.Command("go", "build")
			cmd.Dir = fm.PathTo("interceptor")
			session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
			Ω(err).ShouldNot(HaveOccurred())
			Eventually(session).Should(gexec.Exit(0))

			Ω(fm.PathTo("interceptor", "interceptor")).Should(BeAnExistingFile())
		})

		It("exercises the edge case reported in issue #851 - by asserting that output interception does not hang indefinitely if a process is spawned with cmd.Stdout=os.Stdout", func() {
			sess := startGinkgo(fm.PathTo("interceptor"), "--no-color")
			Eventually(sess).Should(gexec.Exit(0))
		})
	})

	Context("pausing/resuming output interception", func() {
		BeforeEach(func() {
			fm.MountFixture("pause_resume_interception")
		})

		It("can pause and resume interception", func() {
			sess := startGinkgo(fm.PathTo("pause_resume_interception"), "--no-color", "--procs=2", "--json-report=report.json")
			Eventually(sess).Should(gexec.Exit(0))

			output := string(sess.Out.Contents())
			Ω(output).Should(ContainSubstring("CAPTURED OUTPUT A\n"))
			Ω(output).Should(ContainSubstring("CAPTURED OUTPUT B\n"))

			Ω(output).ShouldNot(ContainSubstring("OUTPUT TO CONSOLE"))

			report := fm.LoadJSONReports("pause_resume_interception", "report.json")[0]
			Ω(report.SpecReports[0].CapturedStdOutErr).Should(Equal("CAPTURED OUTPUT A\nCAPTURED OUTPUT B\n"))
		})
	})

	Context("ensuring Ginkgo does not hang when a child process does not exit: https://github.com/onsi/ginkgo/issues/1191", func() {
		BeforeEach(func() {
			fm.MountFixture("interceptor_sleep")
		})

		It("exits without hanging", func() {
			sess := startGinkgo(fm.PathTo("interceptor_sleep"), "--no-color", "--procs=2")
			Eventually(sess).WithTimeout(time.Second * 15).Should(gexec.Exit(0))

			Ω(sess).Should(gbytes.Say("Captured StdOut/StdErr Output >>"))
			Ω(sess).Should(gbytes.Say("Some STDOUT output"))
			Ω(sess).Should(gbytes.Say("Some STDERR output"))
			Ω(sess).Should(gbytes.Say("<< Captured StdOut/StdErr Output"))
		})
	})

	Context("when a parallel process dies from a panic in a background goroutine", func() {
		BeforeEach(func() {
			if runtime.GOOS == "windows" {
				Skip("Windows uses the swap interceptor, which does not hide the crash")
			}
			fm.MountFixture("interceptor_crash")
		})

		for _, mode := range []string{"dup", "swap"} {
			It("shows the crash text in the CLI's output under --output-interceptor-mode="+mode, func() {
				sess := startGinkgo(fm.PathTo("interceptor_crash"), "--no-color", "--procs=2", "--output-interceptor-mode="+mode)
				Eventually(sess).WithTimeout(time.Second * 30).Should(gexec.Exit())
				Ω(sess.ExitCode()).ShouldNot(BeZero())

				output := string(sess.Out.Contents()) + string(sess.Err.Contents())
				Ω(output).Should(ContainSubstring("panic: boom from a background goroutine"))
				Ω(output).Should(MatchRegexp(`goroutine \d+ \[running\]`))
			})
		}
	})
})

var _ = Describe("OutputInterceptorMode in serial runs", func() {
	const note = "--output-interceptor-mode has no effect in this serial run"

	allOutput := func(sess *gexec.Session) string {
		return string(sess.Out.Contents()) + string(sess.Err.Contents())
	}

	BeforeEach(func() {
		fm.MountFixture("pause_resume_interception")
	})

	It("warns once when the flag is set in a serial run", func() {
		sess := startGinkgo(fm.PathTo("pause_resume_interception"), "--no-color", "--output-interceptor-mode=dup")
		Eventually(sess).Should(gexec.Exit(0))
		Ω(strings.Count(allOutput(sess), note)).Should(Equal(1))
	})

	It("does not warn when the flag is not set", func() {
		sess := startGinkgo(fm.PathTo("pause_resume_interception"), "--no-color")
		Eventually(sess).Should(gexec.Exit(0))
		Ω(allOutput(sess)).ShouldNot(ContainSubstring(note))
	})

	It("does not warn in a parallel run", func() {
		sess := startGinkgo(fm.PathTo("pause_resume_interception"), "--no-color", "--procs=2", "--output-interceptor-mode=dup")
		Eventually(sess).Should(gexec.Exit(0))
		Ω(allOutput(sess)).ShouldNot(ContainSubstring(note))
	})
})
