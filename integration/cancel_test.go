//go:build !windows

package integration_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/pprof"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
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
		} else if len(args) == 0 || args[0] != "build" {
			args = append([]string{"--no-color"}, args...)
		}
		cmd := ginkgoCommand(fm.PathTo("cancel"), args...)
		cmd.Env = append(append(cmd.Env, "CANCEL_LOG="+log), env...)
		if slices.Contains(env, "CANCEL_IGNORE=INT") {
			cmd.Args = append([]string{"sh", "-c", `trap '' INT; exec "$0" "$@"`, cmd.Path}, cmd.Args[1:]...)
			cmd.Path = "/bin/sh"
		}
		return startFixture(cmd)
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
	// fakeGo puts a go on PATH that, when the CLI runs go tool cover, notes in cover.log whether $CANCEL_REPORT exists, and waits for the file
	// $CANCEL_COVER_HOLD if that is set
	fakeGo := func(env ...string) []string {
		GinkgoHelper()
		realGo, err := exec.LookPath("go")
		Ω(err).ShouldNot(HaveOccurred())
		dir := GinkgoT().TempDir()
		script := "#!/bin/sh\nif [ \"$1\" = tool ] && [ \"$2\" = cover ]; then\n" +
			"  if [ -n \"$CANCEL_REPORT\" ] && [ -f \"$CANCEL_REPORT\" ]; then echo present >> \"$CANCEL_COVER_LOG\"; else echo absent >> \"$CANCEL_COVER_LOG\"; fi\n" +
			"  if [ -n \"$CANCEL_COVER_HOLD\" ]; then touch \"$CANCEL_COVER_HOLD.started\"; while [ ! -f \"$CANCEL_COVER_HOLD\" ]; do sleep 0.05; done; fi\n" +
			"fi\nexec \"$CANCEL_REAL_GO\" \"$@\"\n"
		Ω(os.WriteFile(filepath.Join(dir, "go"), []byte(script), 0o755)).Should(Succeed())
		return append(env, "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"), "CANCEL_REAL_GO="+realGo, "CANCEL_COVER_LOG="+fm.AbsPathTo("cancel", "cover.log"))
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

	DescribeTable("names the signal that interrupted the suite, on the console and in the report",
		func(sig syscall.Signal, toGroup bool, reason string, otherReason string, flags ...string) {
			procs := procsFor(flags)
			session := startInGroup([]string{"CANCEL_A_WAIT=1"}, append(flags, "--json-report=out.json", "./a")...)
			awaitStart(procs)
			if toGroup {
				Ω(syscall.Kill(-session.Command.Process.Pid, sig)).Should(Succeed())
			} else {
				session.Signal(sig)
			}

			Ω(signaledBy(session)).Should(Equal(sig))
			cleanedUp(procs)
			out := string(session.Out.Contents())
			Ω(out).Should(MatchRegexp(reason + `\n\s*First interrupt received`))
			Ω(out).Should(MatchRegexp(`(?m)^  \[INTERRUPTED\] ` + reason + `$`))
			Ω(out).Should(ContainSubstring("FAIL! - " + reason))
			Ω(out).ShouldNot(ContainSubstring(otherReason))

			reports := fm.LoadJSONReports("cancel", "out.json")
			Ω(reports).Should(HaveLen(1))
			Ω(reports[0].SpecialSuiteFailureReasons).Should(ConsistOf(reason))
			interrupted := reports[0].SpecReports.WithState(types.SpecStateInterrupted)
			Ω(interrupted).Should(HaveLen(procs))
			for _, spec := range interrupted {
				Ω(spec.Failure.Message).Should(Equal(reason))
			}
		},
		Entry("a SIGTERM to the CLI alone, serially", syscall.SIGTERM, false, "Interrupted by SIGTERM", "Interrupted by User"),
		Entry("a SIGTERM to the CLI alone, in parallel", syscall.SIGTERM, false, "Interrupted by SIGTERM", "Interrupted by User", "--procs=2"),
		Entry("a SIGINT to the CLI alone, serially", syscall.SIGINT, false, "Interrupted by User", "Interrupted by SIGTERM"),
		Entry("a SIGINT to the CLI alone, in parallel", syscall.SIGINT, false, "Interrupted by User", "Interrupted by SIGTERM", "--procs=2"),
		Entry("a SIGTERM to the whole group, serially", syscall.SIGTERM, true, "Interrupted by SIGTERM", "Interrupted by User"),
		Entry("a SIGTERM to the whole group, in parallel", syscall.SIGTERM, true, "Interrupted by SIGTERM", "Interrupted by User", "--procs=2"),
	)

	It("runs cleanup on every process under --fail-fast when one ^C reaches a process after the abort it caused", func() {
		session := startInGroup([]string{"CANCEL_A_WAIT=1", "CANCEL_A_CLEANUP=3s"}, "--procs=2", "--fail-fast", "./a")
		awaitStart(2)
		pids := map[int]int{}
		for _, line := range lines() {
			var pid, proc int
			if _, err := fmt.Sscanf(line, "pid a %d %d", &pid, &proc); err == nil {
				pids[proc] = pid
			}
		}
		Ω(pids).Should(HaveLen(2))

		// the ^C reaches process 1 first, whose interrupted spec fails and so aborts process 2 before the ^C reaches it and the CLI
		Ω(syscall.Kill(pids[1], syscall.SIGINT)).Should(Succeed())
		Eventually(count("interrupted a 2"), time.Minute).Should(Equal(1))
		Ω(syscall.Kill(pids[2], syscall.SIGINT)).Should(Succeed())
		session.Signal(syscall.SIGINT)

		Ω(signaledBy(session)).Should(Equal(syscall.SIGINT))
		cleanedUp(2)
		Ω(string(session.Out.Contents())).ShouldNot(ContainSubstring("Second interrupt received"))
	})

	// thirdInterrupt sends the second and third SIGTERMs, and returns when it sent the third.  Signals that arrive together can merge into one, and
	// nothing outside the CLI shows that it has counted one.
	thirdInterrupt := func(session *gexec.Session) time.Time {
		session.Signal(syscall.SIGTERM)
		time.Sleep(250 * time.Millisecond)
		session.Signal(syscall.SIGTERM)
		return time.Now()
	}
	exitsSoonAfter := func(session *gexec.Session, third time.Time) {
		GinkgoHelper()
		Ω(signaledBy(session)).Should(Equal(syscall.SIGTERM))
		Ω(time.Since(third)).Should(BeNumerically(">=", 5*time.Second))
		Ω(time.Since(third)).Should(BeNumerically("<", 15*time.Second), "the CLI waits only briefly for output a killed process's child holds open")
	}

	DescribeTable("kills the processes still running a while after the third interrupt, and still reports and exits by the signal",
		func(flags ...string) {
			procs := procsFor(flags)
			session := startInGroup([]string{"CANCEL_A_WAIT=1", "CANCEL_A_LINGER=1"}, append(flags, "./a", "./b", "./c")...)
			awaitStart(procs, "b", "c")
			session.Signal(syscall.SIGTERM)
			Eventually(count("lingering a"), time.Minute).Should(Equal(procs))
			third := thirdInterrupt(session)

			exitsSoonAfter(session, third)
			for _, line := range lines() {
				var pid, holder, proc int
				if _, err := fmt.Sscanf(line, "lingering a %d %d %d", &pid, &holder, &proc); err == nil {
					Ω(syscall.Kill(pid, 0)).Should(MatchError(syscall.ESRCH), "the lingering process was killed")
					Ω(syscall.Kill(holder, 0)).Should(Succeed(), "the CLI kills the process alone, not its children")
				}
			}
			Ω(string(session.Out.Contents())).Should(MatchRegexp(`(?m)^  b \./b \[` + notRunReason + `\]$`))
		},
		Entry("serially"),
		Entry("in parallel", "--procs=2"),
	)

	It("doesn't blame plain Go tests for the failure of parallel processes the CLI killed after their suite passed", func() {
		session := startInGroup([]string{"CANCEL_A_LINGER=1"}, "--procs=2", "./a", "./b", "./c")
		Eventually(count("lingering a"), time.Minute).Should(Equal(2))
		Eventually(fm.PathTo("cancel", "c", "c.test"), time.Minute).Should(BeAnExistingFile())
		session.Signal(syscall.SIGTERM)
		time.Sleep(250 * time.Millisecond)
		third := thirdInterrupt(session)

		exitsSoonAfter(session, third)
		output := string(session.Out.Contents()) + string(session.Err.Contents())
		Ω(output).Should(ContainSubstring("returned signal: killed after Ginkgo reported a successful suite"))
		Ω(output).ShouldNot(ContainSubstring("Plain Go tests"))
	})

	It("doesn't merge the per-process profiles an earlier run left for those of parallel processes the CLI killed before they wrote theirs", func() {
		for proc := 1; proc <= 2; proc++ {
			path := fm.PathTo("cancel", "a", fmt.Sprintf("mem.out.%d", proc))
			f, err := os.Create(path)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(pprof.Lookup("goroutine").WriteTo(f, 0)).Should(Succeed())
			Ω(f.Close()).Should(Succeed())
			earlier := time.Now().Add(-time.Hour)
			Ω(os.Chtimes(path, earlier, earlier)).Should(Succeed())
		}
		session := startInGroup([]string{"CANCEL_A_LINGER=1"}, "--procs=2", "--memprofile=mem.out", "./a")
		Eventually(count("lingering a"), time.Minute).Should(Equal(2))
		session.Signal(syscall.SIGTERM)
		time.Sleep(250 * time.Millisecond)
		third := thirdInterrupt(session)

		exitsSoonAfter(session, third)
		Ω(string(session.Out.Contents())).Should(ContainSubstring("Failed to combine memprofiles after the interrupt"))
		Ω(fm.PathTo("cancel", "a", "mem.out")).ShouldNot(BeAnExistingFile())
	})

	It("stops waiting a while after the third interrupt for the output a suite's leftover child holds open", func() {
		session := startInGroup([]string{"CANCEL_A_WAIT=1", "CANCEL_A_HOLD=1"}, "./a", "./b", "./c")
		awaitStart(1, "b", "c")
		session.Signal(syscall.SIGTERM)
		Eventually(count("after-suite a 1"), time.Minute).Should(Equal(1))
		third := thirdInterrupt(session)

		exitsSoonAfter(session, third)
		Ω(string(session.Out.Contents())).Should(MatchRegexp(`(?m)^  b \./b \[` + notRunReason + `\]$`))
	})

	It("kills an after-run hook still running a while after the third interrupt", func() {
		started := fm.AbsPathTo("cancel", "hook-started")
		fm.WriteFile("cancel", "hook.sh", "#!/bin/sh\ntouch \""+started+"\"\nsleep 3600\n")
		Ω(os.Chmod(fm.PathTo("cancel", "hook.sh"), 0o755)).Should(Succeed())
		session := startInGroup([]string{"CANCEL_A_WAIT=1"}, "--after-run-hook="+fm.AbsPathTo("cancel", "hook.sh"), "./a", "./b", "./c")
		awaitStart(1, "b", "c")
		session.Signal(syscall.SIGTERM)
		Eventually(started, time.Minute).Should(BeAnExistingFile())
		third := thirdInterrupt(session)

		exitsSoonAfter(session, third)
		Ω(string(session.Out.Contents())).Should(MatchRegexp(`(?m)^  b \./b \[` + notRunReason + `\]$`))
	})

	It("ends by the signal when interrupted as it finishes a run that passed, and kills the coverage tool still running a while after the third interrupt", func() {
		hold, held := fm.AbsPathTo("cancel", "release-cover"), fm.AbsPathTo("cancel", "release-cover.started")
		session := startInGroup(fakeGo("CANCEL_COVER_HOLD="+hold), "--cover", "./a", "./b")
		Eventually(held, time.Minute).Should(BeAnExistingFile())
		session.Signal(syscall.SIGTERM)
		time.Sleep(250 * time.Millisecond)
		third := thirdInterrupt(session)

		exitsSoonAfter(session, third)
		Ω(hold).ShouldNot(BeAnExistingFile())
		out := string(session.Out.Contents())
		Ω(out).ShouldNot(ContainSubstring("Test Suite Passed"))
		Ω(out).Should(ContainSubstring("Ginkgo ran 2 of 2 suites"))
		Ω(out).Should(ContainSubstring("(interrupted by SIGTERM)"))
	})

	It("writes an interrupted parallel suite's reports before it merges the suite's profiles", func() {
		session := startInGroup(fakeGo("CANCEL_REPORT="+fm.AbsPathTo("cancel", "out.json"), "CANCEL_A_WAIT=1"), "--procs=2", "--cover", "--json-report=out.json", "./a")
		awaitStart(2)
		session.Signal(syscall.SIGTERM)

		Ω(signaledBy(session)).Should(Equal(syscall.SIGTERM))
		Ω(fm.ContentOf("cancel", "cover.log")).Should(HavePrefix("present\n"), "the report was there when the CLI first computed coverage")
	})

	It("merges the coverage of a plan's parallel suite that the interrupt found running", func() {
		fm.MkEmpty(filepath.Join("cancel", ".ginkgo"))
		fm.WriteFile("cancel", ".ginkgo/plans.jsonc", `{"plans": {"p": {"max-procs": 2, "flags": ["--no-color"], "run": [
			{"packages": ["./a"], "procs": 2}
		]}}}`)
		session := startInGroup([]string{"CANCEL_A_WAIT=1"}, "-plan=p", "--cover")
		awaitStart(2)
		session.Signal(syscall.SIGTERM)

		Ω(signaledBy(session)).Should(Equal(syscall.SIGTERM))
		cleanedUp(2)
		Ω(string(session.Out.Contents())).Should(ContainSubstring("composite coverage:"))
		Ω(fm.PathTo("cancel", "coverprofile.out")).Should(BeAnExistingFile())
	})

	It("ends by the signal without delay when it was started with the signal ignored, and so cannot die by it", func() {
		session := startInGroup([]string{"CANCEL_A_WAIT=1", "CANCEL_IGNORE=INT"}, "./a")
		awaitStart(1)
		session.Signal(syscall.SIGINT)
		Eventually(session.Out, time.Minute).Should(gbytes.Say("Test Suite Failed"))
		failed := time.Now()
		Eventually(session).Should(gexec.Exit(130))
		Ω(session.Command.ProcessState.Sys().(syscall.WaitStatus).Signaled()).Should(BeFalse())
		Ω(time.Since(failed)).Should(BeNumerically("<", 700*time.Millisecond))
		cleanedUp(1)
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

	It("reports the suites a plan had queued as not run, and the suites it was running as interrupted", func() {
		fm.MkEmpty(filepath.Join("cancel", ".ginkgo"))
		fm.WriteFile("cancel", ".ginkgo/plans.jsonc", `{"plans": {"p": {"max-procs": 2, "flags": ["--no-color"], "run": [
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
		Ω(out).Should(MatchRegexp(`(?m)^  \./a +.* INTERRUPTED$`))
		Ω(out).Should(MatchRegexp(`(?m)^  \./b +.* INTERRUPTED$`))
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

	It("doesn't take the report an earlier --repeat attempt wrote for that of an attempt the CLI killed before it wrote one", func() {
		session := startInGroup([]string{"CANCEL_A_STALL=" + fm.AbsPathTo("cancel", "stall")}, "--repeat=1", "--json-report=out.json", "./a")
		Eventually(count("stalling a"), time.Minute).Should(Equal(1))
		session.Signal(syscall.SIGTERM)
		time.Sleep(250 * time.Millisecond)
		third := thirdInterrupt(session)

		exitsSoonAfter(session, third)
		Ω(string(session.Out.Contents())).Should(ContainSubstring("This was attempt 1 of 2"))
		reports := fm.LoadJSONReports("cancel", "out.json")
		Ω(reports).Should(HaveLen(1))
		Ω(reports[0].SuiteSucceeded).Should(BeFalse())
		Ω(reports[0].SpecialSuiteFailureReasons).Should(ConsistOf(notRunReason))
	})

	It("doesn't merge the coverprofile an earlier --repeat attempt wrote for that of an attempt the CLI killed before it wrote one", func() {
		session := startInGroup([]string{"CANCEL_A_STALL=" + fm.AbsPathTo("cancel", "stall")}, "--repeat=1", "--cover", "./a")
		Eventually(count("stalling a"), time.Minute).Should(Equal(1))
		Ω(fm.PathTo("cancel", "a", "coverprofile.out")).Should(BeAnExistingFile(), "the first attempt wrote it")
		session.Signal(syscall.SIGTERM)
		time.Sleep(250 * time.Millisecond)
		third := thirdInterrupt(session)

		exitsSoonAfter(session, third)
		Ω(string(session.Out.Contents())).Should(ContainSubstring("This was attempt 1 of 2"))
		Ω(string(session.Out.Contents())).Should(MatchRegexp(`after the interrupt: .*coverprofile\.out`))
		Ω(fm.PathTo("cancel", "coverprofile.out")).ShouldNot(BeAnExistingFile())
	})

	// stuckCompiler is a GINKGO_GOBINARY that never compiles: it notes that it started, and waits
	stuckCompiler := func() (string, string) {
		goBinary, compiling := fm.AbsPathTo("cancel", "go.sh"), fm.AbsPathTo("cancel", "compiling")
		fm.WriteFile("cancel", "go.sh", "#!/bin/sh\ntouch \""+compiling+"\"\nwhile true; do sleep 0.05; done\n")
		Ω(os.Chmod(goBinary, 0o755)).Should(Succeed())
		return goBinary, compiling
	}

	DescribeTable("never passes a run interrupted before any suite starts, and reports every suite as not run",
		func(sig syscall.Signal, env ...string) {
			goBinary, compiling := stuckCompiler()
			session := startInGroup(append(env, "GINKGO_GOBINARY="+goBinary), "--json-report=out.json", "./a", "./b", "./c")
			Eventually(compiling, time.Minute).Should(BeAnExistingFile())
			if sig == syscall.SIGINT {
				Ω(syscall.Kill(-session.Command.Process.Pid, syscall.SIGINT)).Should(Succeed())
			} else {
				session.Signal(sig)
			}
			Ω(signaledBy(session)).Should(Equal(sig))

			out := string(session.Out.Contents())
			Ω(out).ShouldNot(ContainSubstring("Test Suite Passed"))
			Ω(out).Should(ContainSubstring("Ginkgo ran 0 of 3 suites"))
			for _, suite := range []string{"a", "b", "c"} {
				Ω(out).Should(MatchRegexp(`(?m)^  ` + suite + ` \./` + suite + ` \[` + notRunReason + `\]$`))
			}
			Ω(count("start a")()).Should(BeZero())
			reports := fm.LoadJSONReports("cancel", "out.json")
			Ω(reports).Should(HaveLen(3))
			for _, report := range reports {
				Ω(report.SuiteSucceeded).Should(BeFalse())
				Ω(report.SpecialSuiteFailureReasons).Should(ConsistOf(notRunReason))
			}
		},
		Entry("a SIGTERM to the CLI alone, which kills the compile", syscall.SIGTERM),
		Entry("a ^C, which kills a compile, when suites compile one by one", syscall.SIGINT, "GINKGO_COMPILE_BATCH=0"),
	)

	DescribeTable("ends a ginkgo build that compiles suites one by one by the signal, and claims no binary, when interrupted before it compiles",
		func(out string) {
			realGo, err := exec.LookPath("go")
			Ω(err).ShouldNot(HaveOccurred())
			dir, checking := GinkgoT().TempDir(), fm.AbsPathTo("cancel", "checking")
			// a shell that is waiting for a child which exits as the ^C arrives survives the ^C, unless it traps it
			script := "#!/bin/sh\nif [ \"$1\" = list ] && [ \"$2\" = -m ]; then\n  trap 'exit 130' INT\n  touch \"" + checking + "\"\n  while true; do sleep 0.05; done\nfi\nexec \"" + realGo + "\" \"$@\"\n"
			Ω(os.WriteFile(filepath.Join(dir, "go"), []byte(script), 0o755)).Should(Succeed())
			Ω(os.MkdirAll(fm.PathTo("cancel", "out"), 0o755)).Should(Succeed())

			session := startInGroup([]string{"PATH=" + dir + string(os.PathListSeparator) + os.Getenv("PATH")}, "build", "-o", fm.AbsPathTo("cancel", out), "./a")
			Eventually(checking, time.Minute).Should(BeAnExistingFile())
			Ω(syscall.Kill(-session.Command.Process.Pid, syscall.SIGINT)).Should(Succeed())

			Ω(signaledBy(session)).Should(Equal(syscall.SIGINT))
			Ω(string(session.Out.Contents())).ShouldNot(ContainSubstring("Compiled"))
			Ω(string(session.Err.Contents())).ShouldNot(ContainSubstring("panic"))
			Ω(fm.PathTo("cancel", "out", "a.test")).ShouldNot(BeAnExistingFile())
		},
		Entry("into a directory", "out"),
		Entry("to a path that does not exist", filepath.Join("missing", "a.test")),
	)

	It("lists a single suite that an interrupt kept from running", func() {
		goBinary, compiling := stuckCompiler()
		session := startInGroup([]string{"GINKGO_GOBINARY=" + goBinary}, "./a")
		Eventually(compiling, time.Minute).Should(BeAnExistingFile())
		Ω(syscall.Kill(-session.Command.Process.Pid, syscall.SIGINT)).Should(Succeed())

		Ω(signaledBy(session)).Should(Equal(syscall.SIGINT))
		Ω(string(session.Out.Contents())).Should(MatchRegexp(`(?m)^  a \./a \[` + notRunReason + `\]$`))
	})

	// fakeCompiler is a GINKGO_GOBINARY that runs script in place of the compile
	fakeCompiler := func(script string) string {
		GinkgoHelper()
		path := fm.AbsPathTo("cancel", "go.sh")
		Ω(os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o755)).Should(Succeed())
		return "GINKGO_GOBINARY=" + path
	}

	DescribeTable("takes a SIGINT that ends the compiler for the ^C, before the CLI has received its own",
		func(expected string, args ...string) {
			fm.MkEmpty(filepath.Join("cancel", ".ginkgo"))
			fm.WriteFile("cancel", ".ginkgo/plans.jsonc", `{"plans": {"p": {"max-procs": 2, "flags": ["--no-color"], "run": [
				{"packages": ["./a", "./b", "./c"], "procs": 1}
			]}}}`)
			session := startInGroup([]string{fakeCompiler("kill -INT $$"), "GINKGO_COMPILE_BATCH=0"}, args...)

			Ω(signaledBy(session)).Should(Equal(syscall.SIGINT))
			out := string(session.Out.Contents())
			Ω(out).ShouldNot(ContainSubstring("Failed to compile"))
			Ω(out).Should(MatchRegexp(expected))
		},
		Entry("running one suite", `(?m)^  a \./a \[`+notRunReason+`\]$`, "./a"),
		Entry("running several suites with --keep-going", `(?m)^  a \./a \[`+notRunReason+`\]\n  b \./b \[`+notRunReason+`\]$`, "--keep-going", "./a", "./b"),
		Entry("running a plan", `(?m)^  \./a +.* NOT RUN$`, "-plan=p"),
		Entry("watching", "Watching 1 suite", "watch", "./a"),
	)

	It("takes a SIGINT that ends the compile of a batch of suites for the ^C, before the CLI has received its own", func() {
		realGo, err := exec.LookPath("go")
		Ω(err).ShouldNot(HaveOccurred())
		dir, batch := GinkgoT().TempDir(), fm.AbsPathTo("cancel", "batch")
		// the first suite compiles alone, and only a batch names more than one package
		script := "#!/bin/sh\ncase \"$*\" in \"test -c \"*/cancel/b*/cancel/c*)\n  echo \"$*\" >> \"" + batch + "\"\n" +
			"  until grep -q '^start a' \"$CANCEL_LOG\"; do sleep 0.05; done\n  kill -INT $$\nesac\nexec \"" + realGo + "\" \"$@\"\n"
		Ω(os.WriteFile(filepath.Join(dir, "go"), []byte(script), 0o755)).Should(Succeed())
		session := startInGroup([]string{"PATH=" + dir + string(os.PathListSeparator) + os.Getenv("PATH"), "CANCEL_A_WAIT=1"}, "./a", "./b", "./c")

		Ω(signaledBy(session)).Should(Equal(syscall.SIGINT))
		Ω(strings.Count(fm.ContentOf("cancel", "batch"), "\n")).Should(Equal(1), "b and c were compiled as one batch")
		cleanedUp(1)
		out := string(session.Out.Contents())
		Ω(out).ShouldNot(ContainSubstring("Failed to compile"))
		Ω(out).Should(MatchRegexp(`(?m)^  b \./b \[` + notRunReason + `\]\n  c \./c \[` + notRunReason + `\]$`))
	})

	It("takes a SIGINT that ends the compiler for the ^C when it was started with SIGINT ignored, and so cannot die by it", func() {
		session := startInGroup([]string{fakeCompiler("kill -INT $$"), "CANCEL_IGNORE=INT"}, "./a")
		Eventually(session, time.Minute).Should(gexec.Exit(130))
		Ω(session.Command.ProcessState.Sys().(syscall.WaitStatus).Signaled()).Should(BeFalse())
		out := string(session.Out.Contents())
		Ω(out).ShouldNot(ContainSubstring("Failed to compile"))
		Ω(out).Should(MatchRegexp(`(?m)^  a \./a \[` + notRunReason + `\]$`))
	})

	It("ends ginkgo build by a SIGINT that ends the compiler before the CLI has received its own", func() {
		session := startInGroup([]string{fakeCompiler("kill -INT $$")}, "build", "./a")
		Ω(signaledBy(session)).Should(Equal(syscall.SIGINT))
		Ω(string(session.Out.Contents())).ShouldNot(ContainSubstring("Compiled"))
	})

	It("interrupts a plan's running suite once when a ^C ends the compiles beside it before it reaches the CLI and the suite", func() {
		fm.MkEmpty(filepath.Join("cancel", ".ginkgo"))
		fm.WriteFile("cancel", ".ginkgo/plans.jsonc", `{"plans": {"p": {"max-procs": 2, "flags": ["--no-color"], "run": [
			{"packages": ["./a", "./b", "./c"], "procs": 1}
		]}}}`)
		compiler := fakeCompiler("case \"$PWD\" in */a) exec go \"$@\";; esac\nuntil grep -q '^start a' \"$CANCEL_LOG\"; do sleep 0.05; done\nkill -INT $$")
		session := startInGroup([]string{compiler, "GINKGO_COMPILE_BATCH=0", "CANCEL_A_WAIT=1", "CANCEL_A_CLEANUP=3s"}, "-plan=p")
		Eventually(count("interrupted a 1"), time.Minute).Should(Equal(1))
		Ω(syscall.Kill(-session.Command.Process.Pid, syscall.SIGINT)).Should(Succeed())

		Ω(signaledBy(session)).Should(Equal(syscall.SIGINT))
		cleanedUp(1)
		out := string(session.Out.Contents())
		Ω(out).ShouldNot(ContainSubstring("Second interrupt received"))
		Ω(out).ShouldNot(ContainSubstring("Failed to compile"))
		Ω(out).Should(MatchRegexp(`(?m)^  \./a +.* INTERRUPTED$`))
		Ω(out).Should(MatchRegexp(`(?m)^  \./b +.* NOT RUN$`))
		Ω(out).Should(MatchRegexp(`(?m)^  \./c +.* NOT RUN$`))
	})

	DescribeTable("reports a compile failure when the compiler ends by itself in any other way",
		func(script string, reason string) {
			session := startInGroup([]string{fakeCompiler(script)}, "./a")
			Eventually(session, time.Minute).Should(gexec.Exit(1))
			out := string(session.Out.Contents())
			Ω(out).Should(ContainSubstring("Failed to compile a\n" + reason))
			Ω(out).ShouldNot(ContainSubstring("interrupted by"))
			Ω(out).Should(HaveSuffix("Test Suite Failed\n"))
		},
		Entry("a SIGTERM", "kill -TERM $$", "signal: terminated"),
		Entry("a SIGKILL", "kill -KILL $$", "signal: killed"),
		Entry("exit code 130", "exit 130", "exit status 130"),
	)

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

	It("ends ginkgo watch by the signal when interrupted as it finalizes a run", func() {
		hold, held := fm.AbsPathTo("cancel", "release-cover"), fm.AbsPathTo("cancel", "release-cover.started")
		session := startInGroup(fakeGo("CANCEL_COVER_HOLD="+hold), "watch", "--cover", "./a")
		Eventually(held, time.Minute).Should(BeAnExistingFile())
		session.Signal(syscall.SIGTERM)
		fm.WriteFile("cancel", "release-cover", "")

		Ω(signaledBy(session)).Should(Equal(syscall.SIGTERM))
	})
})
