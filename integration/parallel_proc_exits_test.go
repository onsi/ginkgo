package integration_test

import (
	"regexp"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

var _ = Describe("When a parallel process exits without reporting back", func() {
	Context("when a process exits in the middle of a spec", func() {
		It("names the process and its exit, prints only its output, and still prints the summary", func() {
			fm.MountFixture("parallel_proc_dies")
			session := startGinkgo(fm.PathTo("parallel_proc_dies"), "--no-color", "--procs=2")
			Eventually(session).Should(gexec.Exit(1))
			out, errOut := string(session.Out.Contents()), string(session.Err.Contents())
			output := out + errOut

			Ω(output).ShouldNot(ContainSubstring("timed out"))
			Ω(errOut).Should(MatchRegexp(`Ginkgo parallel process \d exited before reporting its results\.\n  Exit: exit status 3\n  Running: \[It\] The Ginkgo specs when a library calls os.Exit creates a cluster  .*parallel_proc_dies_suite_test.go:\d+\n`))
			Ω(out).Should(ContainSubstring("Ran "))
			Ω(out).Should(ContainSubstring("FAIL!"))
			Ω(out).Should(ContainSubstring("exited before reporting its results"))

			dead := regexp.MustCompile(`Ginkgo parallel process (\d) exited`).FindStringSubmatch(errOut)[1]
			Ω(errOut).Should(ContainSubstring("boot-of-proc-" + dead))
			Ω(regexp.MustCompile(`boot-of-proc-`).FindAllString(output, -1)).Should(HaveLen(1))
		})
	})

	Context("when a process exits in BeforeSuite", func() {
		It("fails the suite even though the process exited cleanly", func() {
			fm.MountFixture("parallel_proc_exits")
			session := startGinkgo(fm.PathTo("parallel_proc_exits"), "--no-color", "--procs=2")
			Eventually(session).Should(gexec.Exit(1))
			errOut := string(session.Err.Contents())
			Ω(errOut).Should(ContainSubstring("Ginkgo parallel process 2 exited before reporting its results.\n  Exit: exit status 0\n  Running: [BeforeSuite]  "))
			Ω(string(session.Out.Contents()) + errOut).ShouldNot(ContainSubstring("timed out"))
		})
	})

	Context("when a process exits before reaching RunSpecs", func() {
		It("still prints the reports of the other processes and fails the run", func() {
			fm.MountFixture("proc_exits_before_run_specs")
			session := startGinkgo(fm.PathTo("proc_exits_before_run_specs"), "--no-color", "--procs=3", "-v")
			Eventually(session).Should(gexec.Exit(1))
			out, errOut := string(session.Out.Contents()), string(session.Err.Contents())

			Ω(regexp.MustCompile(`The Ginkgo specs passes`).FindAllString(out, -1)).Should(HaveLen(4))
			Ω(out).Should(ContainSubstring("Parallel process 2 exited before reporting its results"))
			Ω(errOut).Should(ContainSubstring("Ginkgo parallel process 2 exited before reporting its results.\n  Exit: exit status 4\n  Running: (it had not started the suite)\n"))
			Ω(errOut).ShouldNot(ContainSubstring("Ginkgo parallel process 1"))
			Ω(errOut).ShouldNot(ContainSubstring("Ginkgo parallel process 3"))
		})
	})
})
