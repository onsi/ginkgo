package internal_test

import (
	"bytes"
	"os"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/ginkgo/v2/ginkgo/internal"
	. "github.com/onsi/gomega"
)

var _ = Describe("PlanSchedule", func() {
	var expired bool
	schedule := func(maxProcs int, keepGoing bool, suites ...PlanScheduleSuite) *PlanSchedule {
		return NewPlanSchedule(maxProcs, keepGoing, func() bool { return expired }, suites)
	}
	suite := func(procs int) PlanScheduleSuite { return PlanScheduleSuite{Procs: procs} }
	alone := func(procs int) PlanScheduleSuite { return PlanScheduleSuite{Procs: procs, Alone: true} }
	start := func(idx ...int) []PlanAction {
		out := []PlanAction{}
		for _, i := range idx {
			out = append(out, PlanAction{Suite: i, Start: true})
		}
		return out
	}
	settle := func(idx int, state TestSuiteState) PlanAction { return PlanAction{Suite: idx, State: state} }
	// compileAll hands the schedule every compile result in order, as the compiler does, and returns everything it decided
	compileAll := func(s *PlanSchedule, n int) []PlanAction {
		out := []PlanAction{}
		for i := 0; i < n; i++ {
			out = append(out, s.Compiled(i, TestSuiteStateCompiled)...)
		}
		return out
	}

	BeforeEach(func() {
		expired = false
	})

	Describe("the head of the queue", func() {
		It("starts a suite only once it has compiled", func() {
			s := schedule(2, false, suite(1), suite(1))
			Ω(s.Running()).Should(Equal(0))
			Ω(s.Compiled(0, TestSuiteStateCompiled)).Should(Equal(start(0)))
			Ω(s.Compiled(1, TestSuiteStateCompiled)).Should(Equal(start(1)))
		})

		It("starts nothing behind a head that does not fit, even a suite that would", func() {
			s := schedule(4, false, suite(2), suite(3), suite(1))
			Ω(compileAll(s, 3)).Should(Equal(start(0)), "1 does not fit beside 0, and 2 would, but 2 is behind 1")
			Ω(s.Exited(0, false)).Should(Equal(start(1, 2)))
		})

		It("starts several suites in one check", func() {
			s := schedule(4, false, suite(4), suite(1), suite(2), suite(1), suite(1))
			Ω(compileAll(s, 5)).Should(Equal(start(0)))
			Ω(s.Exited(0, false)).Should(Equal(start(1, 2, 3)), "4 does not fit beside them")
			Ω(s.Running()).Should(Equal(3))
		})

		It("checks the head again when its compile result arrives after an exit", func() {
			s := schedule(2, false, suite(2), suite(1), suite(1))
			Ω(s.Compiled(0, TestSuiteStateCompiled)).Should(Equal(start(0)))
			Ω(s.Exited(0, false)).Should(BeEmpty(), "1 has not compiled")
			Ω(s.Compiled(1, TestSuiteStateCompiled)).Should(Equal(start(1)))
			Ω(s.Compiled(2, TestSuiteStateCompiled)).Should(Equal(start(2)))
		})

		It("checks the head again when a suite exits", func() {
			s := schedule(3, false, suite(2), suite(2), suite(1))
			Ω(compileAll(s, 3)).Should(Equal(start(0)))
			Ω(s.Exited(0, false)).Should(Equal(start(1, 2)))
		})

		It("starts a suite that asks for more than max-procs once nothing else runs, rather than never", func() {
			s := schedule(2, false, suite(1), suite(3))
			Ω(compileAll(s, 2)).Should(Equal(start(0)))
			Ω(s.Exited(0, false)).Should(Equal(start(1)))
		})
	})

	Describe("alone", func() {
		It("waits for everything running to finish before an alone suite starts, even when it fits", func() {
			s := schedule(4, false, suite(1), alone(1), suite(1))
			Ω(compileAll(s, 3)).Should(Equal(start(0)))
			Ω(s.Exited(0, false)).Should(Equal(start(1)), "nothing starts beside an alone suite")
			Ω(s.Exited(1, false)).Should(Equal(start(2)))
		})

		It("runs an alone entry's suites one after another", func() {
			s := schedule(4, false, alone(1), alone(1), alone(1))
			Ω(compileAll(s, 3)).Should(Equal(start(0)))
			Ω(s.Exited(0, false)).Should(Equal(start(1)))
			Ω(s.Exited(1, false)).Should(Equal(start(2)))
		})

		It("lets suites behind an alone suite start together once it finishes", func() {
			s := schedule(2, false, alone(2), suite(1), suite(1))
			Ω(compileAll(s, 3)).Should(Equal(start(0)))
			Ω(s.Exited(0, false)).Should(Equal(start(1, 2)))
		})
	})

	Describe("compile results", func() {
		It("takes a suite with no test files out of the queue at once", func() {
			s := schedule(1, false, suite(1), suite(1), suite(1))
			Ω(s.Compiled(0, TestSuiteStateCompiled)).Should(Equal(start(0)))
			Ω(s.Compiled(1, TestSuiteStateSkippedDueToEmptyCompilation)).Should(Equal([]PlanAction{settle(1, TestSuiteStateSkippedDueToEmptyCompilation)}))
			Ω(s.Compiled(2, TestSuiteStateCompiled)).Should(BeEmpty())
			Ω(s.Exited(0, false)).Should(Equal(start(2)))
			Ω(s.Stopped()).Should(BeFalse())
		})

		It("takes a suite that failed to compile out of the queue at once, and counts it as a failure", func() {
			s := schedule(1, false, suite(1), suite(1), suite(1))
			Ω(s.Compiled(0, TestSuiteStateCompiled)).Should(Equal(start(0)))
			Ω(s.Compiled(1, TestSuiteStateFailedToCompile)).Should(Equal([]PlanAction{settle(1, TestSuiteStateFailedToCompile)}))
			Ω(s.Stopped()).Should(BeTrue())
			Ω(s.Compiled(2, TestSuiteStateUncompiled)).Should(Equal([]PlanAction{settle(2, TestSuiteStateSkippedDueToPriorFailures)}))
			Ω(s.Exited(0, false)).Should(BeEmpty())
		})
	})

	Describe("a compile result behind the head", func() {
		It("waits for the head: a compile failure behind it does not stop suites listed before it", func() {
			s := schedule(2, false, suite(2), suite(1), suite(1))
			Ω(s.Compiled(0, TestSuiteStateCompiled)).Should(Equal(start(0)))
			Ω(s.Compiled(1, TestSuiteStateCompiled)).Should(BeEmpty())
			Ω(s.Compiled(2, TestSuiteStateFailedToCompile)).Should(BeEmpty())
			Ω(s.Stopped()).Should(BeFalse())
			Ω(s.Exited(0, false)).Should(Equal([]PlanAction{{Suite: 1, Start: true}, settle(2, TestSuiteStateFailedToCompile)}))
			Ω(s.Stopped()).Should(BeTrue())
		})

		It("waits for the head before settling a suite with no test files", func() {
			s := schedule(2, false, suite(2), suite(1), suite(1))
			Ω(s.Compiled(0, TestSuiteStateCompiled)).Should(Equal(start(0)))
			Ω(s.Compiled(1, TestSuiteStateCompiled)).Should(BeEmpty())
			Ω(s.Compiled(2, TestSuiteStateSkippedDueToEmptyCompilation)).Should(BeEmpty())
			Ω(s.Exited(0, false)).Should(Equal([]PlanAction{{Suite: 1, Start: true}, settle(2, TestSuiteStateSkippedDueToEmptyCompilation)}))
			Ω(s.Stopped()).Should(BeFalse())
		})
	})

	Describe("failure", func() {
		It("stops starting suites at the first failure, alone ones included, and lets running suites finish", func() {
			s := schedule(2, false, suite(1), suite(1), alone(1), suite(1))
			Ω(compileAll(s, 2)).Should(Equal(start(0, 1)))
			Ω(s.Exited(0, true)).Should(BeEmpty())
			Ω(s.Stopped()).Should(BeTrue())
			Ω(s.IsRunning(1)).Should(BeTrue())
			Ω(s.Compiled(2, TestSuiteStateCompiled)).Should(Equal([]PlanAction{settle(2, TestSuiteStateSkippedDueToPriorFailures)}))
			Ω(s.Compiled(3, TestSuiteStateUncompiled)).Should(Equal([]PlanAction{settle(3, TestSuiteStateSkippedDueToPriorFailures)}))
			Ω(s.Exited(1, false)).Should(BeEmpty())
			Ω(s.Running()).Should(Equal(0))
		})

		It("settles the suites already waiting as soon as the failure is known", func() {
			s := schedule(2, false, suite(2), suite(1), suite(1))
			Ω(compileAll(s, 3)).Should(Equal(start(0)))
			Ω(s.Exited(0, true)).Should(Equal([]PlanAction{settle(1, TestSuiteStateSkippedDueToPriorFailures), settle(2, TestSuiteStateSkippedDueToPriorFailures)}))
		})

		It("counts a failing suite at once, while it still holds its procs", func() {
			s := schedule(2, false, suite(2), suite(1))
			Ω(compileAll(s, 2)).Should(Equal(start(0)))
			Ω(s.Failing(0)).Should(Equal([]PlanAction{settle(1, TestSuiteStateSkippedDueToPriorFailures)}))
			Ω(s.Stopped()).Should(BeTrue())
			Ω(s.IsRunning(0)).Should(BeTrue())
			Ω(s.Exited(0, true)).Should(BeEmpty())
		})

		It("lets a failing suite hold its procs, and keeps going, with --keep-going", func() {
			s := schedule(2, true, suite(2), suite(1))
			Ω(compileAll(s, 2)).Should(Equal(start(0)))
			Ω(s.Failing(0)).Should(BeEmpty())
			Ω(s.Stopped()).Should(BeFalse())
			Ω(s.Exited(0, true)).Should(Equal(start(1)))
		})

		It("keeps going with --keep-going", func() {
			s := schedule(1, true, suite(1), suite(1), suite(1))
			Ω(compileAll(s, 3)).Should(Equal(start(0)))
			Ω(s.Exited(0, true)).Should(Equal(start(1)))
			Ω(s.Stopped()).Should(BeFalse())
			Ω(s.Exited(1, false)).Should(Equal(start(2)))
		})

		It("keeps going past a compile failure with --keep-going", func() {
			s := schedule(1, true, suite(1), suite(1))
			Ω(s.Compiled(0, TestSuiteStateFailedToCompile)).Should(Equal([]PlanAction{settle(0, TestSuiteStateFailedToCompile)}))
			Ω(s.Compiled(1, TestSuiteStateCompiled)).Should(Equal(start(1)))
		})
	})

	Describe("the deadline", func() {
		It("fails the suites still queued once the deadline has passed, and stops compiling", func() {
			s := schedule(1, true, suite(1), suite(1), suite(1))
			Ω(compileAll(s, 2)).Should(Equal(start(0)))
			expired = true
			Ω(s.Exited(0, false)).Should(Equal([]PlanAction{settle(1, TestSuiteStateFailedDueToTimeout)}))
			Ω(s.Stopped()).Should(BeTrue())
			Ω(s.Compiled(2, TestSuiteStateUncompiled)).Should(Equal([]PlanAction{settle(2, TestSuiteStateFailedDueToTimeout)}))
		})

		It("counts the first suite to time out as a failure, without --keep-going", func() {
			s := schedule(1, false, suite(1), suite(1), suite(1))
			Ω(compileAll(s, 2)).Should(Equal(start(0)))
			expired = true
			Ω(s.Exited(0, false)).Should(Equal([]PlanAction{settle(1, TestSuiteStateFailedDueToTimeout)}))
			Ω(s.Compiled(2, TestSuiteStateUncompiled)).Should(Equal([]PlanAction{settle(2, TestSuiteStateSkippedDueToPriorFailures)}))
		})

		It("fails a compiled head once the deadline has passed, whether or not it fits", func() {
			s := schedule(2, false, suite(1), suite(2))
			Ω(s.Compiled(0, TestSuiteStateCompiled)).Should(Equal(start(0)))
			expired = true
			Ω(s.Running()).Should(Equal(1))
			Ω(s.Compiled(1, TestSuiteStateCompiled)).Should(Equal([]PlanAction{settle(1, TestSuiteStateFailedDueToTimeout)}))
		})
	})

	Describe("an interrupt", func() {
		It("starts nothing as the running suites exit", func() {
			s := schedule(3, false, suite(1), suite(1), suite(1), suite(1))
			Ω(compileAll(s, 4)).Should(Equal(start(0, 1, 2)))
			s.Interrupt()
			Ω(s.Exited(0, false)).Should(BeEmpty())
			Ω(s.Exited(1, true)).Should(BeEmpty())
			Ω(s.Running()).Should(Equal(1))
			Ω(s.Exited(2, false)).Should(BeEmpty())
			Ω(s.Running()).Should(Equal(0))
			Ω(s.IsRunning(3)).Should(BeFalse())
		})

		It("starts and settles nothing more, and leaves the queued suites as they are", func() {
			s := schedule(1, false, suite(1), suite(1))
			Ω(s.Compiled(0, TestSuiteStateCompiled)).Should(Equal(start(0)))
			s.Interrupt()
			Ω(s.Stopped()).Should(BeTrue())
			Ω(s.Compiled(1, TestSuiteStateFailedToCompile)).Should(BeEmpty())
			Ω(s.Exited(0, true)).Should(BeEmpty())
			Ω(s.Running()).Should(Equal(0))
		})
	})
})

var _ = DescribeTable("PlanSuitesCanOverlap",
	func(maxProcs int, expected bool, suites ...PlanScheduleSuite) {
		Ω(PlanSuitesCanOverlap(maxProcs, suites)).Should(Equal(expected))
	},
	Entry("a single suite", 4, false, PlanScheduleSuite{Procs: 1}),
	Entry("suites that each use all of max-procs", 4, false, PlanScheduleSuite{Procs: 4}, PlanScheduleSuite{Procs: 4}),
	Entry("suites that are alone", 4, false, PlanScheduleSuite{Procs: 1, Alone: true}, PlanScheduleSuite{Procs: 1, Alone: true}),
	Entry("one suite beside alone ones", 4, false, PlanScheduleSuite{Procs: 1}, PlanScheduleSuite{Procs: 1, Alone: true}),
	Entry("no two suites that fit together", 4, false, PlanScheduleSuite{Procs: 3}, PlanScheduleSuite{Procs: 2}, PlanScheduleSuite{Procs: 4}),
	Entry("two suites that fit together", 4, true, PlanScheduleSuite{Procs: 3}, PlanScheduleSuite{Procs: 4}, PlanScheduleSuite{Procs: 1}),
	Entry("two suites that fit exactly", 4, true, PlanScheduleSuite{Procs: 2}, PlanScheduleSuite{Procs: 2}),
)

var _ = Describe("PlanOutput", func() {
	var stdout, stderr *bytes.Buffer
	var plan *PlanOutput

	BeforeEach(func() {
		stdout, stderr = &bytes.Buffer{}, &bytes.Buffer{}
		plan = NewPlanOutput(stdout, stderr)
	})

	It("holds what a suite prints until it streams, then prints it once, stdout and stderr apart, and passes the rest straight through", func() {
		suite := plan.NewSuiteOutput()
		out := suite.SuiteOutput()
		out.Stdout.Write([]byte("one "))
		out.ColorStdout.Write([]byte("two\n"))
		out.Stderr.Write([]byte("oops\n"))
		Ω(stdout.String()).Should(BeEmpty())
		Ω(stderr.String()).Should(BeEmpty())

		suite.Stream()
		Ω(stdout.String()).Should(Equal("one two\n"))
		Ω(stderr.String()).Should(Equal("oops\n"))

		out.Stdout.Write([]byte("three\n"))
		Ω(stdout.String()).Should(Equal("one two\nthree\n"))
	})

	It("prints a held suite whole on a line of its own, between the streaming suite's writes", func() {
		live, held := plan.NewSuiteOutput(), plan.NewSuiteOutput()
		live.Stream()
		live.SuiteOutput().Stdout.Write([]byte("••"))
		held.SuiteOutput().Stdout.Write([]byte("held\n"))
		held.Stream()
		live.SuiteOutput().Stdout.Write([]byte("•\n"))
		Ω(stdout.String()).Should(Equal("••\nheld\n•\n"))
	})

	It("writes the CLI's own output between the suites' writes, on a line of its own", func() {
		live := plan.NewSuiteOutput()
		live.Stream()
		live.SuiteOutput().Stdout.Write([]byte("••"))
		plan.Stdout().Write([]byte("ld: warning\n"))
		live.SuiteOutput().Stdout.Write([]byte("•\n"))
		Ω(stdout.String()).Should(Equal("••\nld: warning\n•\n"))
	})

	It("gives suites the CLI's own stdout and stderr, holding nothing, when no two suites can run at once", func() {
		direct := NewDirectPlanOutput()
		suite := direct.NewSuiteOutput()
		Ω(suite.SuiteOutput()).Should(Equal(StandardSuiteOutput()))
		Ω(direct.Stdout()).Should(BeIdenticalTo(os.Stdout))
		suite.Stream()
	})
})
