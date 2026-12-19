package integration_test

import (
	"os"
	"os/exec"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"
)

var _ = Describe("Running test binaries through --exec", func() {
	var wrapperLog, execFlag string

	// every line the wrapper wrote, one per test binary it started
	wrapperRuns := func() []string {
		GinkgoHelper()
		content, err := os.ReadFile(wrapperLog)
		if os.IsNotExist(err) {
			return nil
		}
		Expect(err).NotTo(HaveOccurred())
		return strings.Split(strings.TrimSuffix(string(content), "\n"), "\n")
	}

	buildWrapper := func(path string) {
		GinkgoHelper()
		output, err := exec.Command("go", "build", "-o", path, "./_fixtures/exec_wrapper_fixture").CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), string(output))
	}

	BeforeEach(func() {
		fm.MountFixture("passing_ginkgo_tests")
		wrapper := fm.AbsPathTo("passing_ginkgo_tests", "exec wrapper.exe")
		buildWrapper(wrapper)

		wrapperLog = GinkgoT().TempDir() + "/wrapper log"
		execFlag = "--exec='" + wrapper + "' '" + wrapperLog + "'"
	})

	It("runs a serial suite's test binary through the program, from the suite's directory", func() {
		session := startGinkgo(fm.PathTo("passing_ginkgo_tests"), "--no-color", execFlag)
		Eventually(session).Should(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(ContainSubstring("Ran 5 of 5 Specs"))

		Expect(wrapperRuns()).To(ConsistOf(MatchRegexp(`/passing_ginkgo_tests \| \S*passing_ginkgo_tests\.test --test\.timeout=0 .*--ginkgo\.no-color`)),
			"one run: compiling the suite does not go through the program")
	})

	It("runs every process of a parallel suite through the program", func() {
		session := startGinkgo(fm.PathTo("passing_ginkgo_tests"), "--no-color", "--procs=3", execFlag)
		Eventually(session).Should(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(ContainSubstring("Running in parallel across 3 processes"))
		Expect(string(session.Out.Contents())).To(ContainSubstring("Ran 5 of 5 Specs"))

		Expect(wrapperRuns()).To(ConsistOf(
			MatchRegexp(`passing_ginkgo_tests\.test .*--ginkgo\.parallel\.process=1( |$)`),
			MatchRegexp(`passing_ginkgo_tests\.test .*--ginkgo\.parallel\.process=2( |$)`),
			MatchRegexp(`passing_ginkgo_tests\.test .*--ginkgo\.parallel\.process=3( |$)`),
		))
		Expect(wrapperRuns()).To(HaveEach(MatchRegexp(`--ginkgo\.parallel\.host=127\.0\.0\.1:\d+`)))
	})

	It("fails the run when the test binary exits unsuccessfully through the program", func() {
		fm.MountFixture("failing_ginkgo_tests")
		session := startGinkgo(fm.PathTo("failing_ginkgo_tests"), "--no-color", execFlag)
		Eventually(session).Should(gexec.Exit(1))
		Expect(wrapperRuns()).To(HaveLen(1))
	})

	It("passes a programmatic focus through the program", func() {
		fm.MountFixture("focused")
		session := startGinkgo(fm.PathTo("focused"), "--no-color")
		Eventually(session).Should(gexec.Exit(types.GINKGO_FOCUS_EXIT_CODE))

		session = startGinkgo(fm.PathTo("focused"), "--no-color", execFlag)
		Eventually(session).Should(gexec.Exit(types.GINKGO_FOCUS_EXIT_CODE))
		Expect(wrapperRuns()).To(HaveLen(1))
	})

	It("runs a precompiled test binary through the program, but not ginkgo build", func() {
		session := startGinkgo(fm.PathTo("passing_ginkgo_tests"), "build")
		Eventually(session).Should(gexec.Exit(0))
		Expect(wrapperRuns()).To(BeEmpty())

		session = startGinkgo(fm.PathTo("passing_ginkgo_tests"), "--no-color", execFlag, "./passing_ginkgo_tests.test")
		Eventually(session).Should(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(ContainSubstring("Ran 5 of 5 Specs"))
		Expect(wrapperRuns()).To(ConsistOf(ContainSubstring("passing_ginkgo_tests.test --test.timeout=0")))
	})

	It("runs a precompiled test binary in parallel through the program", func() {
		session := startGinkgo(fm.PathTo("passing_ginkgo_tests"), "build")
		Eventually(session).Should(gexec.Exit(0))

		session = startGinkgo(fm.PathTo("passing_ginkgo_tests"), "--no-color", "--procs=2", execFlag, "./passing_ginkgo_tests.test")
		Eventually(session).Should(gexec.Exit(0))
		Expect(wrapperRuns()).To(HaveLen(2))
	})

	It("runs a suite of plain Go tests through the program", func() {
		fm.MountFixture("plain_go_test")
		session := startGinkgo(fm.PathTo("plain_go_test"), "--no-color", execFlag)
		Eventually(session).Should(gexec.Exit(0))
		Expect(wrapperRuns()).To(ConsistOf(MatchRegexp(`plain_go_test\.test `)))
	})

	It("runs the test binary through the program on every run of ginkgo watch", MarkSlow, func() {
		fm.MountFixture("watch", "A")
		fm.MountFixture("watch", "B")
		fm.MountFixture("watch", "C")
		session := startGinkgo(fm.PathTo("watch", "A"), "watch", "--no-color", execFlag)
		DeferCleanup(func() { session.Kill().Wait() })

		// killing ginkgo leaves the wrapper and the test binary running, and gexec waits for them to close the session's pipes
		Eventually(session, 60*time.Second).Should(gbytes.Say(`PASS`))
		Expect(wrapperRuns()).To(ConsistOf(MatchRegexp(`A\.test --test\.timeout=0`)))
	})

	It("runs each suite through a program given by a relative path, resolved from where ginkgo is run", func() {
		fm.MountFixture("build_reporting")
		buildWrapper(fm.AbsPathTo("build_reporting", "wrap"))

		session := startGinkgo(fm.PathTo("build_reporting"), "--no-color", "-r", "--exec=./wrap '"+wrapperLog+"'")
		Eventually(session).Should(gexec.Exit(0))
		Expect(wrapperRuns()).To(ConsistOf(
			MatchRegexp(`/suite1 \| \S*suite1\.test `),
			MatchRegexp(`/suite2 \| \S*suite2\.test `),
		))
	})

	It("runs the test binary directly when --exec is empty", func() {
		session := startGinkgo(fm.PathTo("passing_ginkgo_tests"), "--no-color", "--exec=")
		Eventually(session).Should(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(ContainSubstring("Ran 5 of 5 Specs"))
		Expect(wrapperRuns()).To(BeEmpty())
	})

	Describe("when the program cannot be started", func() {
		It("fails a serial run, naming the program", func() {
			session := startGinkgo(fm.PathTo("passing_ginkgo_tests"), "--no-color", "--exec=nope-no-such-program --flag")
			Eventually(session).Should(gexec.Exit(1))
			Expect(string(session.Err.Contents())).To(MatchRegexp(`Failed to start test suite through --exec program "nope-no-such-program"\s+exec: "nope-no-such-program": executable file not found in \$PATH`))
		})

		It("fails a parallel run, naming the program", func() {
			session := startGinkgo(fm.PathTo("passing_ginkgo_tests"), "--no-color", "--procs=2", "--exec=nope-no-such-program")
			Eventually(session).Should(gexec.Exit(1))
			Expect(string(session.Err.Contents())).To(MatchRegexp(`Failed to start test suite through --exec program "nope-no-such-program"\s+exec: "nope-no-such-program": executable file not found in \$PATH`))
		})
	})

	It("rejects unbalanced quotes before compiling anything", func() {
		session := startGinkgo(fm.PathTo("passing_ginkgo_tests"), "--no-color", `--exec=sudo "-E`)
		Eventually(session).Should(gexec.Exit(1))
		Expect(string(session.Err.Contents())).To(ContainSubstring(`--exec: unterminated " quote`))
		Expect(string(session.Out.Contents())).NotTo(ContainSubstring("Running Suite"))
	})
})
