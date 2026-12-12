package integration_test

import (
	"os"
	"regexp"
	"strings"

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

var _ = Describe("When parallel processes build different spec trees", func() {
	var recordDir string

	BeforeEach(func() {
		fm.MountFixture("parallel_tree_mismatch")
		recordDir = fm.AbsPathTo("parallel_tree_mismatch", "records")
		Ω(os.MkdirAll(recordDir, 0777)).Should(Succeed())
		GinkgoT().Setenv("TREE_MISMATCH_RECORD_DIR", recordDir)
	})

	ranSpecs := func() int {
		entries, err := os.ReadDir(recordDir)
		Ω(err).ShouldNot(HaveOccurred())
		return len(entries)
	}

	It("runs every spec once when every process builds the same tree", func() {
		session := startGinkgo(fm.PathTo("parallel_tree_mismatch"), "--no-color", "--procs=3")
		Eventually(session).Should(gexec.Exit(0))
		Ω(ranSpecs()).Should(Equal(6))
	})

	It("fails the run without running any spec, and explains once", func() {
		GinkgoT().Setenv("TREE_MISMATCH_DIFFER", "1")
		session := startGinkgo(fm.PathTo("parallel_tree_mismatch"), "--no-color", "--procs=3")
		Eventually(session).Should(gexec.Exit(1))
		out, errOut := string(session.Out.Contents()), string(session.Err.Contents())

		Ω(ranSpecs()).Should(BeZero())
		Ω(out).Should(ContainSubstring("FAIL! - Parallel processes built different spec trees"))
		Ω(errOut).Should(ContainSubstring("Ginkgo's parallel processes built different spec trees, so specs cannot be shared between them."))
		Ω(strings.Count(out+errOut, "built different spec trees, so specs")).Should(Equal(1))
		Ω(errOut).Should(ContainSubstring("The first difference, comparing specs sorted by text and location, is at spec 6 of 6:"))
		Ω(errOut).Should(MatchRegexp(`proc 1:  The Ginkgo specs passes on proc 1  \(.*parallel_tree_mismatch_suite_test.go:\d+\)`))
		Ω(errOut).Should(MatchRegexp(`proc 2:  The Ginkgo specs passes on proc 2  \(.*parallel_tree_mismatch_suite_test.go:\d+\)`))
		Ω(errOut).Should(ContainSubstring("GinkgoParallelProcess()"))
	})
})

var _ = Describe("When parallel processes build their specs from a map", func() {
	var recordDir string

	BeforeEach(func() {
		fm.MountFixture("parallel_ordered_map")
		recordDir = fm.AbsPathTo("parallel_ordered_map", "records")
		GinkgoT().Setenv("ORDERED_MAP_RECORD_DIR", recordDir)
	})

	DescribeTable("runs every spec exactly once, including those in an Ordered container",
		func(args ...string) {
			Ω(os.MkdirAll(recordDir, 0777)).Should(Succeed())
			session := startGinkgo(fm.PathTo("parallel_ordered_map"), append([]string{"--no-color", "--procs=2"}, args...)...)
			Eventually(session).Should(gexec.Exit(0))
			Ω(string(session.Out.Contents())).Should(ContainSubstring("Ran 16 of 16 Specs"))
			entries, err := os.ReadDir(recordDir)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(entries).Should(HaveLen(16))
		},
		Entry("in order"),
		Entry("with seed 1", "--seed=1"),
		Entry("with seed 2", "--seed=2"),
		Entry("with seed 3", "--seed=3"),
		Entry("with --randomize-all and seed 1", "--randomize-all", "--seed=1"),
		Entry("with --randomize-all and seed 2", "--randomize-all", "--seed=2"),
		Entry("with --randomize-all and seed 3", "--randomize-all", "--seed=3"),
	)
})
