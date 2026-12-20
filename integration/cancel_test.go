//go:build !windows

package integration_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

const notRunReason = "Suite did not run because the run was interrupted"

var _ = Describe("Interrupting a run with a signal", MarkSlow, func() {
	var log string

	BeforeEach(func() {
		fm.MountFixture("cancel")
		log = filepath.Join(GinkgoT().TempDir(), "log")
	})

	// startInGroup runs ginkgo in a process group of its own, which stands in for a terminal's foreground group
	startInGroup := func(env []string, args ...string) *gexec.Session {
		GinkgoHelper()
		if len(args) > 0 && args[0] == "watch" {
			args = append([]string{"watch", "--no-color"}, args[1:]...)
		} else {
			args = append([]string{"--no-color"}, args...)
		}
		cmd := ginkgoCommand(fm.PathTo("cancel"), args...)
		cmd.Env = append(append(cmd.Env, "CANCEL_LOG="+log), env...)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
		Ω(err).ShouldNot(HaveOccurred())
		DeferCleanup(func() { syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
		return session
	}
	lines := func() []string {
		content, _ := os.ReadFile(log)
		return strings.Split(strings.TrimSpace(string(content)), "\n")
	}
	count := func(line string) func() int {
		return func() int {
			n := 0
			for _, l := range lines() {
				if l == line || strings.HasPrefix(l, line+" ") {
					n += 1
				}
			}
			return n
		}
	}
	// awaitStart waits until every one of procs processes is running a spec of suite a, and the suites in compiled have compiled: an interrupt
	// fails the compiles it finds still running.  Suites after the first compile together, and appear only once they have.
	awaitStart := func(procs int, compiled ...string) {
		GinkgoHelper()
		for _, suite := range compiled {
			Eventually(fm.PathTo("cancel", suite, suite+".test"), time.Minute).Should(BeAnExistingFile())
		}
		for proc := 1; proc <= procs; proc++ {
			Eventually(count(fmt.Sprintf("start a %d", proc)), time.Minute).Should(Equal(1))
		}
	}
	signaledBy := func(session *gexec.Session) syscall.Signal {
		GinkgoHelper()
		Eventually(session, time.Minute).Should(gexec.Exit())
		status := session.Command.ProcessState.Sys().(syscall.WaitStatus)
		if !status.Signaled() {
			return syscall.Signal(-status.ExitStatus())
		}
		return status.Signal()
	}
	// cleanedUp asserts that each of procs processes was interrupted while it ran a spec of suite a, and then ran its cleanup and AfterSuite
	cleanedUp := func(procs int) {
		GinkgoHelper()
		for proc := 1; proc <= procs; proc++ {
			Eventually(count(fmt.Sprintf("after-suite a %d", proc)), time.Minute).Should(Equal(1))
			Ω(count(fmt.Sprintf("interrupted a %d", proc))()).Should(Equal(1))
			Ω(count(fmt.Sprintf("cleanup a %d", proc))()).Should(Equal(1))
		}
	}
	procsFor := func(flags []string) int {
		for _, flag := range flags {
			if procs, found := strings.CutPrefix(flag, "--procs="); found {
				n, _ := strconv.Atoi(procs)
				return n
			}
		}
		return 1
	}

	DescribeTable("a SIGTERM that reaches the CLI alone",
		func(flags ...string) {
			procs := procsFor(flags)
			session := startInGroup([]string{"CANCEL_A_WAIT=1"}, append(flags, "--json-report=out.json", "--junit-report=out.xml", "./a", "./b", "./c")...)
			awaitStart(procs, "b", "c")
			session.Signal(syscall.SIGTERM)

			Ω(signaledBy(session)).Should(Equal(syscall.SIGTERM), "the CLI dies by the signal, as a shell sees with exit code 143")
			cleanedUp(procs)
			out := string(session.Out.Contents())
			Ω(out).ShouldNot(ContainSubstring("Second interrupt received"))
			Ω(out).Should(ContainSubstring("Ginkgo ran 1 of 3 suites in"))
			Ω(out).Should(ContainSubstring("(interrupted by SIGTERM)"))
			Ω(out).Should(MatchRegexp(`(?m)^  a \./a \[Interrupted\]$`))
			Ω(out).Should(MatchRegexp(`(?m)^  b \./b \[` + notRunReason + `\]$`))
			Ω(out).Should(MatchRegexp(`(?m)^  c \./c \[` + notRunReason + `\]$`))
			Ω(out).Should(HaveSuffix("Test Suite Failed\n"))

			reports := fm.LoadJSONReports("cancel", "out.json")
			Ω(reports).Should(HaveLen(3))
			Ω(reports[0].SuiteDescription).Should(Equal("A Suite"))
			Ω(reports[0].SuiteSucceeded).Should(BeFalse())
			for _, report := range reports[1:] {
				Ω(report.SuiteSucceeded).Should(BeFalse())
				Ω(report.SpecialSuiteFailureReasons).Should(ConsistOf(notRunReason))
			}
			junit := fm.LoadJUnitReport("cancel", "out.xml")
			Ω(junit.TestSuites).Should(HaveLen(3))
			for _, suite := range junit.TestSuites[1:] {
				Ω(suite.Tests).Should(Equal(0))
				Ω(suite.Properties.WithName("SpecialSuiteFailureReason")).Should(Equal(notRunReason))
			}
		},
		Entry("serially"),
		Entry("in parallel", "--procs=2"),
	)

	DescribeTable("a ^C, which reaches every process in the group",
		func(flags ...string) {
			procs := procsFor(flags)
			session := startInGroup([]string{"CANCEL_A_WAIT=1"}, append(flags, "./a", "./b")...)
			awaitStart(procs)
			Ω(syscall.Kill(-session.Command.Process.Pid, syscall.SIGINT)).Should(Succeed())

			Ω(signaledBy(session)).Should(Equal(syscall.SIGINT))
			cleanedUp(procs)
			out := string(session.Out.Contents())
			Ω(out).Should(ContainSubstring("First interrupt received"))
			Ω(out).ShouldNot(ContainSubstring("Second interrupt received"), "each process hears exactly one interrupt")
			Ω(out).Should(ContainSubstring("Ginkgo ran 1 of 2 suites"))
			Ω(out).Should(ContainSubstring("(interrupted by SIGINT)"))
		},
		Entry("serially", MustPassRepeatedly(3)),
		Entry("in parallel", MustPassRepeatedly(3), "--procs=2"),
	)

	It("kills the processes still running a while after the third interrupt, and still reports and exits by the signal", func() {
		session := startInGroup([]string{"CANCEL_A_WAIT=1", "CANCEL_A_LINGER=1"}, "./a", "./b", "./c")
		awaitStart(1, "b", "c")
		session.Signal(syscall.SIGTERM)
		Eventually(count("lingering a"), time.Minute).Should(Equal(1))
		// signals that arrive together can merge into one, and nothing outside the CLI shows that it has counted one
		session.Signal(syscall.SIGTERM)
		time.Sleep(250 * time.Millisecond)
		session.Signal(syscall.SIGTERM)
		third := time.Now()

		Ω(signaledBy(session)).Should(Equal(syscall.SIGTERM))
		Ω(time.Since(third)).Should(BeNumerically(">=", 5*time.Second))
		Ω(time.Since(third)).Should(BeNumerically("<", 15*time.Second), "the CLI waits only briefly for output a killed process's child holds open")
		var pid, holder, proc int
		for _, line := range lines() {
			if _, err := fmt.Sscanf(line, "lingering a %d %d %d", &pid, &holder, &proc); err == nil {
				break
			}
		}
		Ω(pid).ShouldNot(BeZero())
		Ω(syscall.Kill(pid, 0)).Should(MatchError(syscall.ESRCH), "the lingering process was killed")
		Ω(syscall.Kill(holder, 0)).Should(Succeed(), "the CLI kills the process alone, not its children")
		Ω(string(session.Out.Contents())).Should(MatchRegexp(`(?m)^  b \./b \[` + notRunReason + `\]$`))
	})

	DescribeTable("a CLI that is killed outright",
		func(flags ...string) {
			procs := procsFor(flags)
			session := startInGroup([]string{"CANCEL_A_WAIT=1"}, append(flags, "./a")...)
			awaitStart(procs)
			session.Kill()
			cleanedUp(procs)
		},
		Entry("serially"),
		Entry("in parallel", "--procs=2"),
	)

	It("interrupts a precompiled suite", func() {
		Eventually(startGinkgo(fm.PathTo("cancel"), "build", "./a", "./b"), time.Minute).Should(gexec.Exit(0))
		session := startInGroup([]string{"CANCEL_A_WAIT=1"}, "./a/a.test", "./b/b.test")
		awaitStart(1)
		session.Signal(syscall.SIGTERM)

		Ω(signaledBy(session)).Should(Equal(syscall.SIGTERM))
		cleanedUp(1)
		Ω(string(session.Out.Contents())).Should(MatchRegexp(`(?m)^  b \./b \[` + notRunReason + `\]$`))
	})

	Describe("an --exec wrapper", func() {
		wrapper := func(name string, script string) string {
			path := fm.AbsPathTo("cancel", name)
			fm.WriteFile("cancel", name, script)
			Ω(os.Chmod(path, 0o755)).Should(Succeed())
			return "--exec=" + path
		}

		It("passes the lifeline on when it keeps fd 3 open", func() {
			session := startInGroup([]string{"CANCEL_A_WAIT=1"}, wrapper("keep.sh", "#!/bin/sh\nexec \"$@\"\n"), "./a")
			awaitStart(1)
			session.Signal(syscall.SIGTERM)
			Ω(signaledBy(session)).Should(Equal(syscall.SIGTERM))
			cleanedUp(1)
		})

		It("leaves the suite unaware of the CLI's interrupts, and unharmed, when it hands on some other fd 3", func() {
			fm.WriteFile("cancel", "bytes", "\x01\x02\x03")
			script := "#!/bin/sh\ncd \"$(dirname \"$0\")\" && echo \"$GINKGO_LIFELINE_FD\" > offered && cd - >/dev/null\nexec \"$@\" 3<\"$(dirname \"$0\")/bytes\"\n"
			session := startInGroup([]string{"CANCEL_A_WAIT=2s"}, wrapper("replace.sh", script), "./a")
			Eventually(session, time.Minute).Should(gexec.Exit(0))
			Ω(fm.ContentOf("cancel", "offered")).Should(Equal("3\n"), "the CLI offered a lifeline")
			Ω(count("not interrupted a 1")()).Should(Equal(2), "the suite never took the bytes on fd 3 for interrupts")
		})
	})

	It("reports the suites a plan had queued as not run, and the suites it was running with their own result", func() {
		fm.MkEmpty(filepath.Join("cancel", ".ginkgo"))
		fm.WriteFile("cancel", ".ginkgo/plans.jsonc", `{"plans": {"p": {"max-procs": 2, "flags": "--no-color", "run": [
			{"packages": ["./a"], "procs": 1},
			{"packages": ["./b", "./c"], "procs": 1}
		]}}}`)
		session := startInGroup([]string{"CANCEL_A_WAIT=1", "CANCEL_B_WAIT=1"}, "-plan=p", "--json-report=out.json")
		awaitStart(1, "c")
		Eventually(count("start b 1"), time.Minute).Should(Equal(1))
		session.Signal(syscall.SIGTERM)

		Ω(signaledBy(session)).Should(Equal(syscall.SIGTERM))
		cleanedUp(1)
		Ω(count("cleanup b 1")()).Should(Equal(1))
		out := string(session.Out.Contents())
		Ω(out).Should(MatchRegexp(`(?m)^  \./a +.* FAILED$`))
		Ω(out).Should(MatchRegexp(`(?m)^  \./b +.* FAILED$`))
		Ω(out).Should(MatchRegexp(`(?m)^  \./c +.* NOT RUN$`))
		Ω(out).Should(ContainSubstring("Ginkgo ran 2 of 3 suites"))
		Ω(out).Should(ContainSubstring("(interrupted by SIGTERM)"))

		reports := fm.LoadJSONReports("cancel", "out.json")
		Ω(reports).Should(HaveLen(3))
		Ω(reports[0].SuiteDescription).Should(Equal("A Suite"))
		Ω(reports[1].SuiteDescription).Should(Equal("B Suite"))
		Ω(reports[2].SpecialSuiteFailureReasons).Should(ConsistOf(notRunReason))
	})

	It("stops --repeat at once", func() {
		session := startInGroup([]string{"CANCEL_A_WAIT=1"}, "--repeat=2", "./a")
		awaitStart(1)
		session.Signal(syscall.SIGTERM)

		Ω(signaledBy(session)).Should(Equal(syscall.SIGTERM))
		cleanedUp(1)
		Ω(count("start a")()).Should(Equal(1))
		Ω(string(session.Out.Contents())).ShouldNot(ContainSubstring("This was attempt"))
	})

	It("never passes a run interrupted before any suite starts", func() {
		goBinary := fm.AbsPathTo("cancel", "go.sh")
		compiling, release := fm.AbsPathTo("cancel", "compiling"), fm.AbsPathTo("cancel", "release")
		fm.WriteFile("cancel", "go.sh", "#!/bin/sh\ntouch \""+compiling+"\"\nwhile [ ! -f \""+release+"\" ]; do sleep 0.05; done\nexec go \"$@\"\n")
		Ω(os.Chmod(goBinary, 0o755)).Should(Succeed())
		session := startInGroup([]string{"GINKGO_GOBINARY=" + goBinary}, "--json-report=out.json", "./a", "./b", "./c")
		Eventually(compiling, time.Minute).Should(BeAnExistingFile())
		session.Signal(syscall.SIGTERM)
		fm.WriteFile("cancel", "release", "")

		Ω(signaledBy(session)).Should(Equal(syscall.SIGTERM))
		out := string(session.Out.Contents())
		Ω(out).ShouldNot(ContainSubstring("Test Suite Passed"))
		Ω(out).Should(ContainSubstring("Ginkgo ran 0 of 3 suites"))
		Ω(count("start a")()).Should(BeZero())
		reports := fm.LoadJSONReports("cancel", "out.json")
		Ω(reports).Should(HaveLen(3))
		for _, report := range reports {
			Ω(report.SuiteSucceeded).Should(BeFalse())
		}
	})

	It("ends an interrupted ginkgo watch by the signal once the suite has reported", func() {
		session := startInGroup([]string{"CANCEL_A_WAIT=1"}, "watch", "--json-report=out.json", "./a")
		awaitStart(1)
		session.Signal(syscall.SIGTERM)

		Ω(signaledBy(session)).Should(Equal(syscall.SIGTERM))
		cleanedUp(1)
		reports := fm.LoadJSONReports("cancel", "out.json")
		Ω(reports).Should(HaveLen(1))
		Ω(reports[0].SpecReports.WithState(types.SpecStateInterrupted)).Should(HaveLen(1))
	})
})
