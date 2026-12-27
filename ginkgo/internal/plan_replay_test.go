package internal_test

import (
	"slices"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/ginkgo/v2/ginkgo/internal"
	. "github.com/onsi/gomega"
)

// ran is a suite that waited so long that its wait limits no saving
func ran(procs int, seconds float64) PlanReplaySuite {
	return PlanReplaySuite{PlanScheduleSuite: PlanScheduleSuite{Procs: procs}, Duration: time.Duration(seconds * float64(time.Second)), Wait: time.Hour}
}

func waited(wait time.Duration, suite PlanReplaySuite) PlanReplaySuite {
	suite.Wait = wait
	return suite
}

func ranAlone(procs int, seconds float64) PlanReplaySuite {
	suite := ran(procs, seconds)
	suite.Alone = true
	return suite
}

func compiled(at time.Duration, suite PlanReplaySuite) PlanReplaySuite {
	suite.Compiled = at
	return suite
}

var _ = DescribeTable("ReplayPlan",
	func(maxProcs int, expected time.Duration, suites ...PlanReplaySuite) {
		Ω(ReplayPlan(maxProcs, suites)).Should(Equal(expected))
	},
	Entry("no suites", 4, time.Duration(0)),
	Entry("suites that run one after another", 1, 60*time.Second, ran(1, 10), ran(1, 20), ran(1, 30)),
	Entry("suites that run side by side", 4, 30*time.Second, ran(2, 10), ran(2, 30)),
	Entry("suites that start as others exit", 2, 40*time.Second, ran(1, 30), ran(1, 10), ran(1, 20), ran(1, 10)),
	Entry("a head that does not fit, which holds back a suite that would", 4, 25*time.Second, ran(2, 10), ran(3, 10), ran(1, 15)),
	Entry("an alone suite", 4, 60*time.Second, ran(1, 10), ranAlone(1, 20), ran(1, 30)),
	Entry("a suite that asks for all the procs", 4, 60*time.Second, ran(1, 10), ran(4, 20), ran(1, 30)),
	Entry("a suite that never ran, which takes no time and waits for no procs", 2, 10*time.Second, ran(1, 10), ran(2, 0), ran(1, 10)),
	Entry("suites that wait for their compile results", 1, 25*time.Second, compiled(5*time.Second, ran(1, 10)), compiled(6*time.Second, ran(1, 10))),
	Entry("a compile result that arrives after everything else has finished", 2, 46*time.Second, ran(1, 10), compiled(45*time.Second, ran(1, 1))),
	Entry("a compile result that arrives while a suite runs", 2, 25*time.Second, ran(1, 20), compiled(5*time.Second, ran(1, 20))),
	Entry("a late suite that never ran", 2, 45*time.Second, ran(1, 10), compiled(45*time.Second, ran(1, 0))),
)

var _ = Describe("PlanOrderAdvice", func() {
	named := func(expected int, saving time.Duration, maxProcs int, suites ...PlanReplaySuite) {
		GinkgoHelper()
		suite, saved, ok := PlanOrderAdvice(maxProcs, suites)
		Ω(ok).Should(BeTrue())
		Ω(suite).Should(Equal(expected))
		Ω(saved).Should(Equal(saving))
	}
	silent := func(maxProcs int, suites ...PlanReplaySuite) {
		GinkgoHelper()
		_, _, ok := PlanOrderAdvice(maxProcs, suites)
		Ω(ok).Should(BeFalse())
	}

	It("names a long suite listed last", func() {
		named(2, 10*time.Second, 2, ran(1, 10), ran(1, 10), ran(1, 30))
	})

	It("names the long suite of a plan whose other suites all finish before it does", func() {
		suites := []PlanReplaySuite{ran(16, 133), ran(4, 74), ran(4, 34), ran(4, 19), ran(4, 16), ran(4, 29), ran(4, 176)}
		Ω(ReplayPlan(24, suites)).Should(Equal(250 * time.Second))
		named(6, 74*time.Second, 24, suites...)
	})

	It("says nothing when a suite that compiled late, not the order, decided when the run ended", func() {
		suites := []PlanReplaySuite{ran(1, 10), ran(1, 10), ran(1, 20)}
		named(2, 10*time.Second, 2, suites...)
		silent(2, append(suites, compiled(45*time.Second, ran(1, 1)))...)
	})

	It("leaves the compile times with the places in the queue", func() {
		named(2, 10*time.Second, 2, ran(1, 10), ran(1, 10), compiled(5*time.Second, ran(1, 20)))
	})

	It("says nothing of an order that is already good", func() {
		silent(2, ran(1, 30), ran(1, 10), ran(1, 10))
	})

	It("says nothing when the suites can't overlap", func() {
		silent(4, ran(4, 10), ran(3, 20), ran(2, 60))
		silent(4, ranAlone(1, 10), ranAlone(1, 20), ranAlone(1, 60))
	})

	It("says nothing of a long alone suite listed last, which nothing can run beside", func() {
		silent(4, ran(1, 10), ran(1, 10), ranAlone(1, 60))
	})

	It("names the suite held back by an alone suite", func() {
		named(2, 30*time.Second, 4, ran(1, 30), ranAlone(1, 10), ran(1, 30))
	})

	It("speaks up only for a saving of at least 5s", func() {
		named(2, 5*time.Second, 2, ran(1, 5), ran(1, 5), ran(1, 30))
		silent(2, ran(1, 4.999), ran(1, 4.999), ran(1, 30))
	})

	It("speaks up only for a saving of at least 5% of the run", func() {
		named(2, 10*time.Second, 2, ran(1, 10), ran(1, 10), ran(1, 190))
		silent(2, ran(1, 10), ran(1, 10), ran(1, 190.001))
	})

	It("says nothing of a suite that hardly waited, however much the replay saves, as when compiling held up the run", func() {
		silent(2, ran(1, 10), ran(1, 10), waited(time.Second, ran(1, 30)))
	})

	It("saves no more than the suite waited", func() {
		named(2, 7*time.Second, 2, ran(1, 10), ran(1, 10), waited(7*time.Second, ran(1, 30)))
		named(2, 5*time.Second, 2, ran(1, 10), ran(1, 10), waited(5*time.Second, ran(1, 30)))
		silent(2, ran(1, 10), ran(1, 10), waited(4999*time.Millisecond, ran(1, 30)))
		silent(2, ran(1, 10), ran(1, 10), waited(7*time.Second, ran(1, 190)))
	})

	It("picks the move that saves the most once no suite is credited with more than it waited", func() {
		suites := []PlanReplaySuite{ran(1, 20), ran(1, 10), waited(15*time.Second, ran(2, 10)), waited(time.Second, ran(1, 30))}
		for i, took := range map[int]time.Duration{2: 50 * time.Second, 3: 40 * time.Second} {
			Ω(ReplayPlan(2, slices.Concat(suites[i:i+1], suites[:i], suites[i+1:]))).Should(Equal(took))
		}
		Ω(ReplayPlan(2, suites)).Should(Equal(60 * time.Second))
		named(2, 10*time.Second, 2, suites...)
	})

	It("breaks a tie between moves with the longest suite", func() {
		suites := []PlanReplaySuite{ran(1, 10), ran(1, 20), ran(1, 10), ran(1, 20)}
		for _, i := range []int{2, 3} {
			Ω(ReplayPlan(2, slices.Concat(suites[i:i+1], suites[:i], suites[i+1:]))).Should(Equal(30 * time.Second))
		}
		named(3, 10*time.Second, 2, suites...)
	})

	It("breaks a tie between suites of one length with the one listed first", func() {
		suites := []PlanReplaySuite{ran(1, 10), ran(2, 10), ran(1, 10)}
		for _, i := range []int{1, 2} {
			Ω(ReplayPlan(2, slices.Concat(suites[i:i+1], suites[:i], suites[i+1:]))).Should(Equal(20 * time.Second))
		}
		named(1, 10*time.Second, 2, suites...)
	})

	It("never names a suite that never ran", func() {
		named(3, 10*time.Second, 2, ran(1, 10), ran(2, 0), ran(1, 10), ran(1, 30))
	})

	It("names a short suite that blocks the queue, however many longer suites there are", func() {
		suites := []PlanReplaySuite{waited(0, ran(1, 100)), waited(100*time.Second, ran(2, 1)), waited(101*time.Second, ran(1, 50)), waited(101*time.Second, ran(1, 50))}
		for i := range 17 {
			suites = append(suites, waited(time.Duration(151+2*i)*time.Second, ranAlone(1, 2)))
		}
		named(1, 50*time.Second, 2, suites...)
	})

	It("breaks a tie with the longest suite even when it waited less", func() {
		suites := []PlanReplaySuite{ran(1, 10), ran(1, 20), ran(1, 10), waited(10*time.Second, ran(1, 20))}
		named(3, 10*time.Second, 2, suites...)
	})

	It("tries only the 200 suites that waited longest", func() {
		// only moving the 1s suite out of the way saves anything here
		suites := []PlanReplaySuite{ran(1, 1000), waited(30*time.Minute, ran(2, 1)), ran(1, 500), ran(1, 500)}
		for range 197 {
			suites = append(suites, ranAlone(1, 2))
		}
		named(1, 500*time.Second, 2, suites...)
		silent(2, append(suites, ranAlone(1, 2))...)
	})
})
