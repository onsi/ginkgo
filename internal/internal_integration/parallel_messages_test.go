package internal_integration_test

import (
	"fmt"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/internal/parallel_support"
	. "github.com/onsi/ginkgo/v2/internal/test_helpers"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
)

type recordingClient struct {
	parallel_support.Client
	events []string
	texts  []string
}

func (c *recordingClient) PostSpecWillRun(msg parallel_support.SpecWillRun) {
	c.events = append(c.events, fmt.Sprintf("will-run %d", msg.Seq))
	c.texts = append(c.texts, msg.Description())
	c.Client.PostSpecWillRun(msg)
}

func (c *recordingClient) PostDidRun(report types.SpecReport) error {
	c.events = append(c.events, "did-run")
	return c.Client.PostDidRun(report)
}

var _ = Describe("Telling the parallel server what is about to run", func() {
	var recorder *recordingClient

	BeforeEach(func() {
		SetUpForParallel(2)
		server.ProcExited(2, "", nil)
		conf.ParallelProcess = 1
		recorder = &recordingClient{Client: client}
		client = recorder
	})

	expectEveryWillRunToBeFollowedByOneDidRun := func() {
		Ω(recorder.events).ShouldNot(BeEmpty())
		Ω(recorder.events).Should(HaveLen(2 * len(recorder.texts)))
		for i := 0; i < len(recorder.events); i += 2 {
			Ω(recorder.events[i]).Should(Equal(fmt.Sprintf("will-run %d", i/2+1)))
			Ω(recorder.events[i+1]).Should(Equal("did-run"))
		}
		for _, text := range recorder.texts {
			Ω(text).ShouldNot(HaveSuffix(" "))
		}
	}

	It("announces every spec and suite node exactly once, each followed by exactly one DidRun", func() {
		RunFixture("every kind of node", func() {
			SynchronizedBeforeSuite(func() []byte { return nil }, func([]byte) { DeferCleanup(func() {}) })
			SynchronizedAfterSuite(func() {}, func() {})
			ReportBeforeSuite(func(report Report) {})
			ReportAfterSuite("report after suite", func(report Report) {})
			Describe("container", func() {
				BeforeEach(func() { DeferCleanup(func() {}) })
				ReportBeforeEach(func(report SpecReport) {})
				ReportAfterEach(func(report SpecReport) {})
				It("passes", func() {})
				It("fails", func() { F("boom") })
				It("panics", func() { panic("boom") })
				It("skips", func() { Skip("skipped") })
				PIt("is pending", func() {})
				It("flakes", FlakeAttempts(3), func() { F("flake") })
				It("repeats", MustPassRepeatedly(2), func() {})
				It("runs serially", Serial, func() {})
			})
			Describe("ordered", Ordered, func() {
				It("first", func() { F("boom") })
				It("is skipped because the first failed", func() {})
			})
		})

		expectEveryWillRunToBeFollowedByOneDidRun()
		Ω(recorder.texts).Should(ContainElements(
			"[It] container passes",
			"[It] ordered first",
			"[SynchronizedBeforeSuite]",
			"[SynchronizedAfterSuite]",
			"[ReportBeforeSuite]",
			"[ReportAfterSuite] report after suite",
		))
	})

	It("announces BeforeSuite and AfterSuite", func() {
		RunFixture("plain suite nodes", func() {
			BeforeSuite(func() {})
			AfterSuite(func() {})
			It("passes", func() {})
		})

		expectEveryWillRunToBeFollowedByOneDidRun()
		Ω(recorder.texts).Should(Equal([]string{"[BeforeSuite]", "[It] passes", "[AfterSuite]"}))
	})
})

var _ = Describe("Checking that parallel procs built the same spec tree", func() {
	BeforeEach(func() {
		SetUpForParallelWithAllProcs(2)
	})

	It("runs the specs when every proc built the same tree", func() {
		success := RunFixtureInParallel("same tree", func(proc int) {
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			It("C", rt.T("C"))
		})
		Ω(success).Should(BeTrue())
		Ω(rt).Should(HaveRun("A"))
		Ω(rt).Should(HaveRun("B"))
		Ω(rt).Should(HaveRun("C"))
		Ω(server.TreeMismatch()).Should(BeEmpty())
	})

	It("treats trees as the same when specs were merely added in a different order, as when iterating over a map", func() {
		success := RunFixtureInParallel("same specs, different order", func(proc int) {
			names := []string{"A", "B", "C", "D"}
			if proc == 2 {
				names = []string{"D", "C", "B", "A"}
			}
			for _, name := range names {
				It(name, rt.T(name))
			}
		})
		Ω(success).Should(BeTrue())
		Ω(server.TreeMismatch()).Should(BeEmpty())
		for _, name := range []string{"A", "B", "C", "D"} {
			Ω(rt).Should(HaveRun(name))
		}
	})

	It("treats trees as the same when specs were added in a different order inside an Ordered container", func() {
		success := RunFixtureInParallel("same specs, different order, ordered", func(proc int) {
			names := []string{"A", "B", "C", "D"}
			if proc == 2 {
				names = []string{"D", "C", "B", "A"}
			}
			Describe("container", Ordered, func() {
				for _, name := range names {
					It(name, rt.T(name))
				}
			})
		})
		Ω(success).Should(BeTrue())
		Ω(server.TreeMismatch()).Should(BeEmpty())
		for _, name := range []string{"A", "B", "C", "D"} {
			Ω(rt).Should(HaveRun(name))
		}
	})

	It("fails every proc without running any spec when the trees differ", func() {
		success := RunFixtureInParallel("different trees", func(proc int) {
			It("A", rt.T("A"))
			It(fmt.Sprintf("B for proc %d", proc), rt.T("B"))
			It("C", rt.T("C"))
		})
		Ω(success).Should(BeFalse())
		Ω(rt).Should(HaveTracked())
		Ω(reporter.End.SpecialSuiteFailureReasons).Should(ContainElement("Parallel processes built different spec trees"))
		Ω(server.TreeMismatch()).Should(ContainSubstring("The first difference, comparing specs sorted by text and location, is at spec 2 of 3:"))
		Ω(server.TreeMismatch()).Should(ContainSubstring("proc 1:  B for proc 1  ("))
		Ω(server.TreeMismatch()).Should(ContainSubstring("proc 2:  B for proc 2  ("))
	})
})
