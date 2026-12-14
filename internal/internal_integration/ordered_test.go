package internal_integration_test

import (
	"fmt"
	"time"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/internal/interrupt_handler"
	. "github.com/onsi/ginkgo/v2/internal/test_helpers"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
)

const SKIP_DUE_TO_EARLIER_FAILURE = "Spec skipped because an earlier spec in an ordered container failed"
const SKIP_DUE_TO_FAILURE_IN_BEFORE_ALL = "Spec skipped because a BeforeAll node failed"
const SKIP_DUE_TO_BEFORE_ALL_SKIP = "Spec skipped because Skip() was called in BeforeAll"
const SKIP_DUE_TO_BEFORE_EACH_SKIP = "Spec skipped because Skip() was called in BeforeEach"

var DC = func(label string, callback ...func()) func() {
	return func() {
		DeferCleanup(rt.T(label, callback...))
	}
}

var FlakeyFailer = func(n int) func() {
	i := 0
	return func() {
		i += 1
		if i <= n {
			F("fail")
		}
	}
}

var FlakeyFailerWithCleanup = func(n int, cleanupLabel string) func() {
	i := 0
	return func() {
		i += 1
		DeferCleanup(rt.T(cleanupLabel + "-pre"))
		if i <= n {
			F("fail")
		}
		DeferCleanup(rt.T(cleanupLabel + "-post"))
	}
}

// HaveKeptSkipReason matches a spec that was skipped and then failed by its Ordered container's teardown: why it was
// skipped is kept in a single "Skipped" report entry, shown when the spec fails, that comes before the failure in its timeline
func HaveKeptSkipReason(message string) OmegaMatcher {
	skipEntries := func(report types.SpecReport) []types.ReportEntry {
		entries := []types.ReportEntry{}
		for _, entry := range report.ReportEntries {
			if entry.Name == "Skipped" {
				entries = append(entries, entry)
			}
		}
		return entries
	}
	return And(
		WithTransform(func(report types.SpecReport) []string {
			out := []string{}
			for _, entry := range skipEntries(report) {
				out = append(out, entry.StringRepresentation())
			}
			return out
		}, Equal([]string{message})),
		WithTransform(func(report types.SpecReport) bool {
			entries := skipEntries(report)
			return len(entries) == 1 && entries[0].Visibility == types.ReportEntryVisibilityFailureOrVerbose &&
				entries[0].TimelineLocation.Order > 0 && entries[0].TimelineLocation.Order < report.Failure.TimelineLocation.Order
		}, BeTrue()),
	)
}

func HaveRepeatAttempts(attempts ...int) OmegaMatcher {
	return WithTransform(func(report types.SpecReport) []int {
		actual := []int{}
		for _, event := range report.SpecEvents.WithType(types.SpecEventSpecRepeat) {
			actual = append(actual, event.Attempt)
		}
		return actual
	}, Equal(attempts))
}

var _ = DescribeTable("Ordered Containers",
	func(expectedSuccess bool, fixture func(), runs []string, args ...any) {
		success, _ := RunFixture(CurrentSpecReport().LeafNodeText, fixture)
		Ω(success).Should(Equal(expectedSuccess))
		Ω(rt).Should(HaveTracked(runs...))
		specs := Reports{}
		for i := 0; i < len(args); i += 1 {
			switch v := args[i].(type) {
			case string:
				specs = append(specs, reporter.Did.Find(v))
			case OmegaMatcher:
				Ω(specs).ShouldNot(BeEmpty(), "Got a matcher but expected a spec to look up")
				for _, spec := range specs {
					Ω(spec).Should(v, "Spec that failed: %s", spec.LeafNodeText)
				}
				specs = Reports{}
			default:
				Fail(fmt.Sprintf("Unexpected type %T", args[i]))
			}
		}
		Ω(specs).Should(BeEmpty(), "Trailing spec - missing a matcher")
	},
	// basic ordering
	Entry("simply happy path", true, func() {
		Context("container", Ordered, func() {
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			It("C", rt.T("C"))
		})
	}, []string{"A", "B", "C"},
		"A", "B", "C", HavePassed(),
	),
	Entry("when a spec fails", false, func() {
		Context("outer container", func() {
			Context("container", Ordered, func() {
				It("A", rt.T("A"))
				It("B", rt.T("B"))
				It("C", rt.T("C", func() { F("fail") }))
				It("D", rt.T("D"))
				It("E", rt.T("E"))
			})
			Context("container", Ordered, func() {
				It("F", FlakeAttempts(3), rt.T("F", FlakeyFailer(2)))
				It("G", rt.T("G"))
			})
		})
	}, []string{"A", "B", "C", "F", "F", "F", "G"},
		"A", "B", HavePassed(),
		"C", HaveFailed(),
		"D", "E", HaveBeenSkippedWithMessage(SKIP_DUE_TO_EARLIER_FAILURE),
		"F", HavePassed(NumAttempts(3)),
		"G", HavePassed(NumAttempts(1)),
	),
	// BeforeAll and AfterAll - happy paths
	Entry("BeforeAll and AfterAll Happy Path", true, func() {
		BeforeEach(rt.T("BE1"))
		JustBeforeEach(rt.T("JBE1"))
		AfterEach(rt.T("AE1"))
		Context("container", Ordered, func() {
			BeforeEach(rt.T("BE2"))
			JustBeforeEach(rt.T("JBE2"))
			BeforeAll(rt.T("BA1"))
			BeforeEach(rt.T("BE3"))
			JustBeforeEach(rt.T("JBE3"))
			BeforeAll(rt.T("BA2"))
			BeforeEach(rt.T("BE4"))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			It("C", rt.T("C"))
			JustAfterEach(rt.T("JAE1"))
			AfterEach(rt.T("AE2"))
			AfterAll(rt.T("AA1"))
			AfterEach(rt.T("AE3"))
			JustAfterEach(rt.T("JAE2"))
			AfterAll(rt.T("AA2"))
			AfterEach(rt.T("AE4"))
			JustAfterEach(rt.T("JAE3"))
		})
		JustAfterEach(rt.T("JAE4"))
		AfterEach(rt.T("AE5"))
		BeforeEach(rt.T("BE5"))
		JustBeforeEach(rt.T("JBE4"))
	}, []string{
		"BE1", "BE5",
		"BA1", "BA2", "BE2", "BE3", "BE4",
		"JBE1", "JBE4", "JBE2", "JBE3",
		"A",
		"JAE1", "JAE2", "JAE3", "JAE4",
		"AE2", "AE3", "AE4",
		"AE1", "AE5",
		"BE1", "BE5",
		"BE2", "BE3", "BE4",
		"JBE1", "JBE4", "JBE2", "JBE3",
		"B",
		"JAE1", "JAE2", "JAE3", "JAE4",
		"AE2", "AE3", "AE4",
		"AE1", "AE5",
		"BE1", "BE5",
		"BE2", "BE3", "BE4",
		"JBE1", "JBE4", "JBE2", "JBE3",
		"C",
		"JAE1", "JAE2", "JAE3", "JAE4",
		"AE2", "AE3", "AE4", "AA1", "AA2",
		"AE1", "AE5",
	}),
	Entry("when there is only one spec", true, func() {
		Context("container", Ordered, func() {
			BeforeEach(rt.T("BE"))
			BeforeAll(rt.T("BA"))
			It("A", rt.T("A"))
			AfterAll(rt.T("AA"))
			AfterEach(rt.T("AE"))
		})
	}, []string{
		"BA", "BE", "A", "AE", "AA",
	}),
	Entry("when there are focused specs", true, func() {
		Context("container", Ordered, func() {
			BeforeEach(rt.T("BE"))
			BeforeAll(rt.T("BA"))
			It("A", rt.T("A"))
			FIt("B", rt.T("B"))
			FIt("C", rt.T("C"))
			It("D", rt.T("D"))
			AfterAll(rt.T("AA"))
			AfterEach(rt.T("AE"))
		})
	}, []string{
		"BA", "BE", "B", "AE", "BE", "C", "AE", "AA",
	},
		"B", "C", HavePassed(),
		"A", "D", HaveBeenSkipped(),
	),
	Entry("when there is nothing to run", true, func() {
		Context("container", Ordered, func() {
			BeforeEach(rt.T("BE"))
			BeforeAll(rt.T("BA"))
			PIt("A", rt.T("A"))
			PIt("B", rt.T("B"))
			PIt("C", rt.T("C"))
			AfterAll(rt.T("AA"))
			AfterEach(rt.T("AE"))
		})
	}, []string{}, "A", "B", "C", BePending()),
	// BeforeAll and AfterAll - when skips are called
	Entry("when a skip occurs in a BeforeAll, it skips the entire group", true, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA", func() { DeferCleanup(rt.T("DC")); Skip("skip") }))
			It("A", FlakeAttempts(3), rt.T("A"))
			It("B", rt.T("B"))
			It("C", rt.T("C"))
			AfterAll(rt.T("AA"))
		})
	}, []string{"BA", "AA", "DC"},
		"A", HaveBeenSkippedWithMessage("skip", NumAttempts(1)),
		"B", "C", HaveBeenSkippedWithMessage(SKIP_DUE_TO_BEFORE_ALL_SKIP),
	),
	Entry("when a skip occurs in a test", true, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA"))
			It("A", rt.T("A"))
			It("B", rt.T("B", func() { Skip("skip") }))
			It("C", rt.T("C"))
			AfterAll(rt.T("AA"))
		})
	}, []string{"BA", "A", "B", "C", "AA"},
		"A", "C", HavePassed(),
		"B", HaveBeenSkippedWithMessage("skip"),
	),
	Entry("when a skip occurs in the last test", true, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA"))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			It("C", rt.T("C", func() { Skip("skip") }))
			AfterAll(rt.T("AA"))
		})
	}, []string{"BA", "A", "B", "C", "AA"},
		"A", "B", HavePassed(),
		"C", HaveBeenSkippedWithMessage("skip"),
	),
	// BeforeAll and AfterAll - when failures, panics, interrupts, and aborts happen
	Entry("when a failure occurs prior to the BeforeAll, it doesn't run the Alls", false, func() {
		BeforeEach(rt.T("BE-outer", func() { F("fail") }))
		Context("container", Ordered, func() {
			BeforeEach(rt.T("BE"))
			BeforeAll(rt.T("BA"))
			It("A", rt.T("A"))
			AfterAll(rt.T("AA"))
			AfterEach(rt.T("AE"))
		})
		AfterEach(rt.T("AE-outer"))
	}, []string{
		"BE-outer", "AE-outer",
	}, "A", HaveFailed(types.FailureNodeAtTopLevel, FailureNodeType(types.NodeTypeBeforeEach), "fail")),
	Entry("when an outer BeforeEach skips the last spec after the BeforeAll has run, it runs the AfterAll", true, func() {
		BeforeEach(func() {
			if CurrentSpecReport().LeafNodeText == "B" {
				Skip("skip")
			}
		})
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA", DC("DC-BA")))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			AfterAll(rt.T("AA"))
			AfterEach(rt.T("AE"))
		})
	}, []string{"BA", "A", "AE", "AA", "DC-BA"},
		"A", HavePassed(),
		"B", HaveBeenSkippedWithMessage("skip"),
	),
	Entry("when an outer BeforeEach fails on the last spec after the BeforeAll has run, it runs the AfterAll", false, func() {
		BeforeEach(func() {
			if CurrentSpecReport().LeafNodeText == "B" {
				F("fail")
			}
		})
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA", DC("DC-BA")))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			AfterAll(rt.T("AA"))
			AfterEach(rt.T("AE"))
		})
	}, []string{"BA", "A", "AE", "AA", "DC-BA"},
		"A", HavePassed(),
		"B", HaveFailed(types.FailureNodeAtTopLevel, FailureNodeType(types.NodeTypeBeforeEach), "fail"),
	),
	Entry("when an outer BeforeEach fails on a middle spec after the BeforeAll has run, it runs the AfterAll and skips subsequent specs", false, func() {
		BeforeEach(func() {
			if CurrentSpecReport().LeafNodeText == "B" {
				F("fail")
			}
		})
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA", DC("DC-BA")))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			It("C", rt.T("C"))
			AfterAll(rt.T("AA"))
		})
	}, []string{"BA", "A", "AA", "DC-BA"},
		"A", HavePassed(),
		"B", HaveFailed(types.FailureNodeAtTopLevel, FailureNodeType(types.NodeTypeBeforeEach), "fail"),
		"C", HaveBeenSkippedWithMessage(SKIP_DUE_TO_EARLIER_FAILURE),
	),
	Entry("when an outer BeforeEach is interrupted after the BeforeAll has run, it runs the AfterAll", false, func() {
		BeforeEach(func() {
			if CurrentSpecReport().LeafNodeText == "B" {
				interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
				time.Sleep(time.Minute)
			}
		})
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA", DC("DC-BA")))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			It("C", rt.T("C"))
			AfterAll(rt.T("AA"))
		})
	}, []string{"BA", "A", "AA", "DC-BA"},
		"A", HavePassed(),
		"B", HaveBeenInterrupted(interrupt_handler.InterruptCauseSignal),
		"C", HaveBeenSkipped(),
	),
	Entry("when an outer JustBeforeEach fails after the BeforeAll has run, it runs the AfterAll but not the inner AfterEach", false, func() {
		JustBeforeEach(rt.T("JBE-outer", func() { F("fail") }))
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA", DC("DC-BA")))
			BeforeEach(rt.T("BE"))
			It("A", rt.T("A"))
			AfterAll(rt.T("AA"))
			AfterEach(rt.T("AE"))
		})
		AfterEach(rt.T("AE-outer"))
	}, []string{"BA", "BE", "JBE-outer", "AA", "DC-BA", "AE-outer"},
		"A", HaveFailed(types.FailureNodeAtTopLevel, FailureNodeType(types.NodeTypeJustBeforeEach), "fail"),
	),
	Entry("when an outer BeforeEach fails on a middle spec of a ContinueOnFailure container, it waits for the last spec to run the AfterAll", false, func() {
		BeforeEach(func() {
			if CurrentSpecReport().LeafNodeText == "B" {
				F("fail")
			}
		})
		Context("container", Ordered, ContinueOnFailure, func() {
			BeforeAll(rt.T("BA", DC("DC-BA")))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			It("C", rt.T("C"))
			AfterAll(rt.T("AA"))
		})
	}, []string{"BA", "A", "C", "AA", "DC-BA"},
		"A", "C", HavePassed(),
		"B", HaveFailed(types.FailureNodeAtTopLevel, FailureNodeType(types.NodeTypeBeforeEach), "fail"),
	),
	Entry("when the AfterAll already ran for a failed BeforeAll and an outer BeforeEach fails on the retry, it doesn't run the AfterAll again", false, func() {
		calls := 0
		BeforeEach(rt.T("BE-outer", func() {
			calls += 1
			if calls == 2 {
				F("fail")
			}
		}))
		Context("container", Ordered, FlakeAttempts(2), func() {
			BeforeAll(rt.T("BA", FlakeyFailer(1)))
			It("A", rt.T("A"))
			AfterAll(rt.T("AA"))
		})
	}, []string{"BE-outer", "BA", "AA", "BE-outer"},
		"A", HaveFailed(types.FailureNodeAtTopLevel, FailureNodeType(types.NodeTypeBeforeEach), "fail"),
	),
	Entry("when an outer BeforeEach skips the last spec of a container with an AfterAll and no BeforeAll, it runs the AfterAll", true, func() {
		BeforeEach(func() {
			if CurrentSpecReport().LeafNodeText == "B" {
				Skip("skip")
			}
		})
		Context("container", Ordered, func() {
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			AfterAll(rt.T("AA"))
		})
	}, []string{"A", "AA"},
		"A", HavePassed(),
		"B", HaveBeenSkippedWithMessage("skip"),
	),
	Entry("when an outer BeforeEach fails on the last spec of a container with an AfterAll and no BeforeAll, it runs the AfterAll", false, func() {
		BeforeEach(func() {
			if CurrentSpecReport().LeafNodeText == "B" {
				F("fail")
			}
		})
		Context("container", Ordered, func() {
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			AfterAll(rt.T("AA"))
		})
	}, []string{"A", "AA"},
		"A", HavePassed(),
		"B", HaveFailed(types.FailureNodeAtTopLevel, FailureNodeType(types.NodeTypeBeforeEach), "fail"),
	),
	Entry("when an outer BeforeEach skips the last spec after a OncePerOrdered BeforeEach has run, it runs the OncePerOrdered AfterEach", true, func() {
		BeforeEach(func() {
			if CurrentSpecReport().LeafNodeText == "B" {
				Skip("skip")
			}
		})
		Context("wrapper", func() {
			BeforeEach(rt.T("OBE", DC("DC-OBE")), OncePerOrdered)
			AfterEach(rt.T("OAE"), OncePerOrdered)
			AfterEach(rt.T("AE"))
			Context("container", Ordered, func() {
				It("A", rt.T("A"))
				It("B", rt.T("B"))
			})
		})
	}, []string{"OBE", "A", "AE", "OAE", "DC-OBE"},
		"A", HavePassed(),
		"B", HaveBeenSkippedWithMessage("skip"),
	),
	Entry("when an outer JustBeforeEach fails before a OncePerOrdered JustBeforeEach has run, it doesn't run the OncePerOrdered JustAfterEach", false, func() {
		JustBeforeEach(rt.T("JBE-outer", func() { F("fail") }))
		Context("wrapper", func() {
			JustBeforeEach(rt.T("OJBE"), OncePerOrdered)
			JustAfterEach(rt.T("OJAE"), OncePerOrdered)
			JustAfterEach(rt.T("JAE"))
			Context("container", Ordered, func() {
				It("A", rt.T("A"))
				It("B", rt.T("B"))
			})
		})
	}, []string{"JBE-outer"},
		"A", HaveFailed(types.FailureNodeAtTopLevel, FailureNodeType(types.NodeTypeJustBeforeEach), "fail"),
		"B", HaveBeenSkippedWithMessage(SKIP_DUE_TO_EARLIER_FAILURE),
	),
	Entry("when a failure occurs in a spec, it runs the AfterAll and skips subsequent specs", false, func() {
		BeforeEach(rt.T("BE-outer"))
		Context("container", Ordered, func() {
			BeforeEach(rt.T("BE"))
			BeforeAll(rt.T("BA"))
			It("A", rt.T("A", func() { F("fail") }))
			It("B", rt.T("B"))
			AfterAll(rt.T("AA"))
			AfterEach(rt.T("AE"))
		})
		AfterEach(rt.T("AE-outer"))
	}, []string{"BE-outer", "BA", "BE", "A", "AE", "AA", "AE-outer"},
		"A", HaveFailed(types.FailureNodeIsLeafNode, FailureNodeType(types.NodeTypeIt), "fail"),
		"B", HaveBeenSkippedWithMessage(SKIP_DUE_TO_EARLIER_FAILURE),
	),
	Entry("when a failure occurs in a BeforeAll", false, func() {
		BeforeEach(rt.T("BE-outer"))
		Context("container", Ordered, func() {
			BeforeEach(rt.T("BE"))
			BeforeAll(rt.T("BA", func() { F("fail") }))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			AfterAll(rt.T("AA"))
			AfterEach(rt.T("AE"))
		})
		AfterEach(rt.T("AE-outer"))
	}, []string{"BE-outer", "BA", "AE", "AA", "AE-outer"},
		"A", HaveFailed(types.FailureNodeInContainer, FailureNodeType(types.NodeTypeBeforeAll), "fail"),
		"B", HaveBeenSkippedWithMessage(SKIP_DUE_TO_EARLIER_FAILURE),
	),
	Entry("when a failure occurs in an AfterAll", false, func() {
		BeforeEach(rt.T("BE-outer"))
		Context("container", Ordered, func() {
			BeforeEach(rt.T("BE"))
			BeforeAll(rt.T("BA"))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			AfterAll(rt.T("AA", func() { F("fail") }))
			AfterEach(rt.T("AE"))
		})
		AfterEach(rt.T("AE-outer"))
	}, []string{
		"BE-outer", "BA", "BE", "A", "AE", "AE-outer",
		"BE-outer", "BE", "B", "AE", "AA", "AE-outer",
	}, "A", HavePassed(),
		"B", HaveFailed(types.FailureNodeInContainer, FailureNodeType(types.NodeTypeAfterAll), "fail"),
	),
	Entry("when a panic occurs in a BeforeAll", false, func() {
		BeforeEach(rt.T("BE-outer"))
		Context("container", Ordered, func() {
			BeforeEach(rt.T("BE"))
			BeforeAll(rt.T("BA", func() { panic("boom") }))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			AfterAll(rt.T("AA"))
			AfterEach(rt.T("AE"))
		})
		AfterEach(rt.T("AE-outer"))
	}, []string{"BE-outer", "BA", "AE", "AA", "AE-outer"},
		"A", HavePanicked(types.FailureNodeInContainer, FailureNodeType(types.NodeTypeBeforeAll), "boom"),
		"B", HaveBeenSkippedWithMessage(SKIP_DUE_TO_EARLIER_FAILURE),
	),
	Entry("when a panic occurs in an AfterAll", false, func() {
		BeforeEach(rt.T("BE-outer"))
		Context("container", Ordered, func() {
			BeforeEach(rt.T("BE"))
			BeforeAll(rt.T("BA"))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			AfterAll(rt.T("AA", func() { panic("boom") }))
			AfterEach(rt.T("AE"))
		})
		AfterEach(rt.T("AE-outer"))
	}, []string{
		"BE-outer", "BA", "BE", "A", "AE", "AE-outer",
		"BE-outer", "BE", "B", "AE", "AA", "AE-outer",
	}, "A", HavePassed(),
		"B", HavePanicked(types.FailureNodeInContainer, FailureNodeType(types.NodeTypeAfterAll), "boom"),
	),
	Entry("when a timeout occurs in a BeforeAll", false, func() {
		BeforeEach(rt.T("BE-outer"))
		Context("container", Ordered, func() {
			BeforeEach(rt.T("BE"))
			BeforeAll(rt.TSC("BA", func(ctx SpecContext) { <-ctx.Done() }), NodeTimeout(time.Millisecond*10))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			AfterAll(rt.T("AA"))
			AfterEach(rt.T("AE"))
		})
		AfterEach(rt.T("AE-outer"))
	}, []string{"BE-outer", "BA", "AE", "AA", "AE-outer"},
		"A", HaveTimedOut(types.FailureNodeInContainer, FailureNodeType(types.NodeTypeBeforeAll)),
		"B", HaveBeenSkippedWithMessage(SKIP_DUE_TO_EARLIER_FAILURE),
	),
	Entry("when a timeout occurs in an AfterAll", false, func() {
		BeforeEach(rt.T("BE-outer"))
		Context("container", Ordered, func() {
			BeforeEach(rt.T("BE"))
			BeforeAll(rt.T("BA"))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			AfterAll(rt.TSC("AA", func(ctx SpecContext) { <-ctx.Done() }), NodeTimeout(time.Millisecond*10))
			AfterEach(rt.T("AE"))
		})
		AfterEach(rt.T("AE-outer"))
	}, []string{
		"BE-outer", "BA", "BE", "A", "AE", "AE-outer",
		"BE-outer", "BE", "B", "AE", "AA", "AE-outer",
	}, "A", HavePassed(),
		"B", HaveTimedOut(types.FailureNodeInContainer, FailureNodeType(types.NodeTypeAfterAll)),
	),
	Entry("when a failure occurs in an AfterEach, it runs the AfterAll", false, func() {
		BeforeEach(rt.T("BE-outer"))
		Context("container", Ordered, func() {
			BeforeEach(rt.T("BE"))
			BeforeAll(rt.T("BA"))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			AfterAll(rt.T("AA"))
			AfterEach(rt.T("AE", func() { F("fail") }))
		})
		AfterEach(rt.T("AE-outer"))
	}, []string{"BE-outer", "BA", "BE", "A", "AE", "AA", "AE-outer"},
		"A", HaveFailed(types.FailureNodeInContainer, FailureNodeType(types.NodeTypeAfterEach), "fail"),
		"B", HaveBeenSkippedWithMessage(SKIP_DUE_TO_EARLIER_FAILURE),
	),
	Entry("when a failure occurs in a DeferCleanup, it runs the AfterAll", false, func() {
		BeforeEach(rt.T("BE-outer"))
		Context("container", Ordered, func() {
			BeforeEach(rt.T("BE"))
			BeforeAll(rt.T("BA"))
			It("A", rt.T("A", func() {
				DeferCleanup(func() {
					rt.Run("cleanup")
					Fail("fail")
				})
			}))
			It("B", rt.T("B"))
			AfterAll(rt.T("AA"))
			AfterEach(rt.T("AE"))
		})
		AfterEach(rt.T("AE-outer"))
	}, []string{"BE-outer", "BA", "BE", "A", "AE", "AE-outer", "cleanup", "AA"},
		"A", HaveFailed(types.FailureNodeInContainer, FailureNodeType(types.NodeTypeCleanupAfterEach), "fail"),
		"B", HaveBeenSkippedWithMessage(SKIP_DUE_TO_EARLIER_FAILURE),
	),
	Entry("when an interruption occurs, run the AfterAll and skip subsequent specs", false, func() {
		BeforeEach(rt.T("BE-outer"))
		Context("container", Ordered, FlakeAttempts(4), func() {
			BeforeEach(rt.T("BE"))
			BeforeAll(rt.T("BA"))
			It("A", rt.T("A", func() {
				interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
				time.Sleep(time.Minute)
			}))
			It("B", rt.T("B"))
			AfterAll(rt.T("AA"))
			AfterEach(rt.T("AE"))
		})
		AfterEach(rt.T("AE-outer"))
	}, []string{"BE-outer", "BA", "BE", "A", "AE", "AA", "AE-outer"},
		"A", HaveBeenInterrupted(interrupt_handler.InterruptCauseSignal),
		"B", HaveBeenSkipped(),
	),
	Entry("when an interruption occurs in a BeforeAll, run the AfterAll and skip subsequent specs", false, func() {
		BeforeEach(rt.T("BE-outer"))
		Context("container", Ordered, FlakeAttempts(4), func() {
			BeforeEach(rt.T("BE"))
			BeforeAll(rt.T("BA", func() {
				DeferCleanup(rt.T("DC-BA"))
				interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
				time.Sleep(time.Minute)
			}))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			AfterAll(rt.T("AA"))
			AfterEach(rt.T("AE"))
		})
		AfterEach(rt.T("AE-outer"))
	}, []string{"BE-outer", "BA", "AE", "AA", "DC-BA", "AE-outer"},
		"A", HaveBeenInterrupted(interrupt_handler.InterruptCauseSignal),
		"B", HaveBeenSkipped(),
	),
	Entry("when an interruption occurs in an AfterAll, run any remaining cleanup", false, func() {
		BeforeEach(rt.T("BE-outer"))
		Context("container", Ordered, FlakeAttempts(4), func() {
			BeforeEach(rt.T("BE"))
			BeforeAll(rt.T("BA", DC("DC-BA")))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			AfterAll(rt.T("AA", func() {
				DeferCleanup(rt.T("DC-AA"))
				interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
				time.Sleep(time.Minute)
			}))
			AfterEach(rt.T("AE"))
		})
		AfterEach(rt.T("AE-outer"))
	}, []string{
		"BE-outer", "BA", "BE", "A", "AE", "AE-outer",
		"BE-outer", "BE", "B", "AE", "AA", "DC-AA", "DC-BA", "AE-outer",
	},
		"A", HavePassed(),
		"B", HaveBeenInterrupted(interrupt_handler.InterruptCauseSignal),
	),
	Entry("when an abort occurs, run the AfterAll and skip subsequent specs", false, func() {
		BeforeEach(rt.T("BE-outer"))
		Context("container", Ordered, FlakeAttempts(4), func() {
			BeforeEach(rt.T("BE"))
			BeforeAll(rt.T("BA"))
			It("A", rt.T("A", func() {
				Abort("abort!")
			}))
			It("B", rt.T("B"))
			AfterAll(rt.T("AA"))
			AfterEach(rt.T("AE"))
		})
		AfterEach(rt.T("AE-outer"))
	}, []string{"BE-outer", "BA", "BE", "A", "AE", "AA", "AE-outer"},
		"A", HaveAborted("abort!"),
		"B", HaveBeenSkipped(),
	),
	Entry("when an abort occurs in a BeforeAll, run the AfterAll and skip subsequent specs", false, func() {
		BeforeEach(rt.T("BE-outer"))
		Context("container", Ordered, FlakeAttempts(4), func() {
			BeforeEach(rt.T("BE"))
			BeforeAll(rt.T("BA", func() {
				DeferCleanup(rt.T("DC-BA"))
				Abort("abort!")
			}))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			AfterAll(rt.T("AA"))
			AfterEach(rt.T("AE"))
		})
		AfterEach(rt.T("AE-outer"))
	}, []string{"BE-outer", "BA", "AE", "AA", "DC-BA", "AE-outer"},
		"A", HaveAborted("abort!"),
		"B", HaveBeenSkipped(),
	),
	Entry("when an abort occurs in an AfterAll, run any remaining cleanup", false, func() {
		BeforeEach(rt.T("BE-outer"))
		Context("container", Ordered, FlakeAttempts(4), func() {
			BeforeEach(rt.T("BE"))
			BeforeAll(rt.T("BA", DC("DC-BA")))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			AfterAll(rt.T("AA", func() {
				DeferCleanup(rt.T("DC-AA"))
				Abort("abort!")
			}))
			AfterEach(rt.T("AE"))
		})
		AfterEach(rt.T("AE-outer"))
	}, []string{
		"BE-outer", "BA", "BE", "A", "AE", "AE-outer",
		"BE-outer", "BE", "B", "AE", "AA", "DC-AA", "DC-BA", "AE-outer",
	},
		"A", HavePassed(),
		"B", HaveAborted("abort!"),
	),
	//here be dragons: the interplay between BeforeAll/AfterAll and FlakeAttempts
	Entry("when the first spec is flaky, it runs the BeforeAll just once", true, func() {
		Context("container", Ordered, FlakeAttempts(4), func() {
			BeforeAll(rt.T("BA"))
			It("A", rt.T("A", FlakeyFailer(2)))
			It("B", rt.T("B"))
			It("C", rt.T("C"))
			AfterAll(rt.T("AA"))
		})
	}, []string{"BA", "A", "A", "A", "B", "C", "AA"},
		"A", HavePassed(NumAttempts(3)),
		"B", "C", HavePassed(NumAttempts(1)),
	),
	Entry("when a spec is flaky and never succeeds, it runs the AfterAll (just once) when the spec ultimately fails", false, func() {
		Context("container", Ordered, FlakeAttempts(4), func() {
			BeforeAll(rt.T("BA"))
			It("A", rt.T("A"))
			It("B", rt.T("B", FlakeyFailer(4)))
			It("C", rt.T("C"))
			AfterAll(rt.T("AA"))
		})
	}, []string{"BA", "A", "B", "B", "B", "B", "AA"},
		"A", HavePassed(),
		"B", HaveFailed("fail", NumAttempts(4)),
		"C", HaveBeenSkippedWithMessage(SKIP_DUE_TO_EARLIER_FAILURE),
	),
	Entry("when the last spec is flaky, it runs the AFterAll just once", true, func() {
		Context("container", Ordered, FlakeAttempts(4), func() {
			BeforeAll(rt.T("BA"))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			It("C", rt.T("C", FlakeyFailer(2)))
			AfterAll(rt.T("AA"))
		})
	}, []string{"BA", "A", "B", "C", "C", "C", "AA"},
		"A", "B", HavePassed(NumAttempts(1)),
		"C", HavePassed(NumAttempts(3)),
	),
	Entry("when a non-final spec must pass repeatedly, it runs BeforeAll and AfterAll just once", true, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA-outer"))
			BeforeEach(rt.T("BE"))
			Context("inner", func() {
				BeforeAll(rt.T("BA-inner"))
				It("A", rt.T("A"), MustPassRepeatedly(3))
				AfterAll(rt.T("AA-inner"))
			})
			It("B", rt.T("B"))
			AfterEach(rt.T("AE"))
			AfterAll(rt.T("AA-outer"))
		})
	}, []string{"BA-outer", "BE", "BA-inner", "A", "AE", "BE", "A", "AE", "BE", "A", "AA-inner", "AE", "BE", "B", "AE", "AA-outer"},
		"A", And(HavePassed(NumAttempts(3)), HaveRepeatAttempts(1, 2)),
		"B", HavePassed(NumAttempts(1)),
	),
	Entry("when the final spec must pass repeatedly, it runs BeforeAll and AfterAll just once", true, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA"))
			BeforeEach(rt.T("BE"))
			It("A", rt.T("A"))
			It("B", rt.T("B"), MustPassRepeatedly(3))
			AfterEach(rt.T("AE"))
			AfterAll(rt.T("AA"))
		})
	}, []string{"BA", "BE", "A", "AE", "BE", "B", "AE", "BE", "B", "AE", "BE", "B", "AE", "AA"},
		"A", HavePassed(NumAttempts(1)),
		"B", And(HavePassed(NumAttempts(3)), HaveRepeatAttempts(1, 2)),
	),
	Entry("when the final spec fails while it must pass repeatedly, it runs AfterAll after the failure", false, func() {
		attempt := 0
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA"))
			BeforeEach(rt.T("BE"))
			It("A", rt.T("A"))
			It("B", rt.T("B", func() {
				attempt++
				if attempt == 2 {
					F("fail")
				}
			}), MustPassRepeatedly(3))
			AfterEach(rt.T("AE"))
			AfterAll(rt.T("AA"))
		})
	}, []string{"BA", "BE", "A", "AE", "BE", "B", "AE", "BE", "B", "AE", "AA"},
		"A", HavePassed(NumAttempts(1)),
		"B", And(HaveFailed("fail", NumAttempts(2)), HaveRepeatAttempts(1)),
	),
	Entry("When the BeforeAll is flaky", true, func() {
		Context("container", Ordered, FlakeAttempts(5), func() {
			BeforeAll(rt.T("BA", FlakeyFailerWithCleanup(2, "DC-BA")))
			It("A", rt.T("A", FlakeyFailer(2)))
			It("B", rt.T("B"))
			It("C", rt.T("C"))
			AfterAll(rt.T("AA"))
		})
	}, []string{
		"BA", "AA", "DC-BA-pre",
		"BA", "AA", "DC-BA-pre",
		"BA", "A", "A", "A",
		"B", "C",
		"AA", "DC-BA-post", "DC-BA-pre",
	},
		"A", HavePassed(NumAttempts(5)),
		"B", "C", HavePassed(),
	),
	Entry("When the AFterAll is flaky", true, func() {
		Context("container", Ordered, FlakeAttempts(4), func() {
			BeforeAll(rt.T("BA", DC("DC-BA")))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			It("C", rt.T("C"))
			AfterAll(rt.T("AA", FlakeyFailerWithCleanup(2, "DC-AA")))
		})
	}, []string{
		"BA", "A", "B", "C", "AA", "DC-AA-pre",
		"C", "AA", "DC-AA-pre",
		"C", "AA", "DC-AA-post", "DC-AA-pre", "DC-BA",
	},
		"A", "B", HavePassed(),
		"C", HavePassed(NumAttempts(3)),
	),

	// teardown order on the last spec: the setup chain unwinds from the inside out, each ending container a layer of its own
	Entry("on the last spec, the spec's DeferCleanups run before the AfterAll", true, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA"))
			It("A", rt.T("A", DC("DC-A")))
			It("B", rt.T("B", DC("DC-B")))
			AfterAll(rt.T("AA"))
		})
	}, []string{"BA", "A", "DC-A", "B", "DC-B", "AA"},
		"A", "B", HavePassed(),
	),
	Entry("on the last spec, an outer AfterEach and its DeferCleanup run after the AfterAll and the BeforeAll's DeferCleanups", true, func() {
		AfterEach(rt.T("AE-outer", DC("DC-AE-outer")))
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA", DC("DC-BA")))
			It("A", rt.T("A"))
			It("B", rt.T("B", DC("DC-B")))
			AfterAll(rt.T("AA"))
		})
	}, []string{
		"BA", "A", "AE-outer", "DC-AE-outer",
		"B", "DC-B", "AA", "DC-BA", "AE-outer", "DC-AE-outer",
	},
		"A", "B", HavePassed(),
	),
	Entry("when the last spec is in a nested container, the containers are torn down innermost first", true, func() {
		Context("outer", Ordered, func() {
			BeforeAll(rt.T("BA-O", DC("DC-BA-O")))
			It("A", rt.T("A"))
			Context("inner", func() {
				BeforeAll(rt.T("BA-I", DC("DC-BA-I")))
				BeforeEach(rt.T("BE-I", DC("DC-BE-I")))
				It("B", rt.T("B", DC("DC-B")))
				AfterAll(rt.T("AA-I"))
			})
			AfterEach(rt.T("AE-O"))
			AfterAll(rt.T("AA-O"))
		})
	}, []string{
		"BA-O", "A", "AE-O",
		"BA-I", "BE-I", "B", "DC-B", "DC-BE-I", "AA-I", "DC-BA-I", "AE-O", "AA-O", "DC-BA-O",
	},
		"A", "B", HavePassed(),
	),
	Entry("a DeferCleanup registered in an AfterAll runs right after it, before the enclosing container's AfterAll", true, func() {
		Context("outer", Ordered, func() {
			BeforeAll(rt.T("BA-O", DC("DC-BA-O")))
			Context("inner", func() {
				It("A", rt.T("A", DC("DC-A")))
				AfterAll(rt.T("AA-I", DC("DC-AA-I")))
			})
			AfterAll(rt.T("AA-O", DC("DC-AA-O")))
		})
	}, []string{"BA-O", "A", "DC-A", "AA-I", "DC-AA-I", "AA-O", "DC-AA-O", "DC-BA-O"},
		"A", HavePassed(),
	),
	Entry("when the last spec is flaky, each attempt runs its DeferCleanups and the final attempt then runs the AfterAll", true, func() {
		attempt := 0
		Context("container", Ordered, FlakeAttempts(2), func() {
			BeforeAll(rt.T("BA", DC("DC-BA")))
			It("A", rt.T("A"))
			It("B", func() {
				attempt++
				rt.Run(fmt.Sprintf("B#%d", attempt))
				DeferCleanup(rt.T(fmt.Sprintf("DC-B#%d", attempt)))
				if attempt == 1 {
					F("fail")
				}
			})
			AfterEach(rt.T("AE"))
			AfterAll(rt.T("AA"))
		})
	}, []string{
		"BA", "A", "AE",
		"B#1", "AE", "DC-B#1",
		"B#2", "AE", "DC-B#2", "AA", "DC-BA",
	},
		"A", HavePassed(NumAttempts(1)),
		"B", HavePassed(NumAttempts(2)),
	),
	Entry("when the last spec must pass repeatedly, each attempt runs its DeferCleanups and the final attempt then runs the AfterAll", true, func() {
		attempt := 0
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA", DC("DC-BA")))
			It("A", rt.T("A"))
			It("B", func() {
				attempt++
				rt.Run(fmt.Sprintf("B#%d", attempt))
				DeferCleanup(rt.T(fmt.Sprintf("DC-B#%d", attempt)))
			}, MustPassRepeatedly(2))
			AfterAll(rt.T("AA"))
		})
	}, []string{
		"BA", "A",
		"B#1", "DC-B#1",
		"B#2", "DC-B#2", "AA", "DC-BA",
	},
		"A", HavePassed(NumAttempts(1)),
		"B", And(HavePassed(NumAttempts(2)), HaveRepeatAttempts(1)),
	),
	Entry("when the last spec's own DeferCleanup fails on a flaky attempt, the BeforeAll's DeferCleanups still run on that attempt with the AfterAll", true, func() {
		Context("container", Ordered, FlakeAttempts(2), func() {
			BeforeAll(rt.T("BA", DC("DC-BA")))
			It("A", rt.T("A"))
			It("B", func() {
				attempt := CurrentSpecReport().NumAttempts
				rt.Run(fmt.Sprintf("B#%d", attempt))
				DeferCleanup(func() {
					rt.Run(fmt.Sprintf("DC-B#%d", attempt))
					if attempt == 1 {
						F("fail")
					}
				})
			})
			AfterAll(func() { rt.Run(fmt.Sprintf("AA#%d", CurrentSpecReport().NumAttempts)) })
		})
	}, []string{
		"BA", "A",
		"B#1", "DC-B#1", "AA#1", "DC-BA",
		"B#2", "DC-B#2", "AA#2",
	},
		"A", HavePassed(NumAttempts(1)),
		"B", HavePassed(NumAttempts(2)),
	),

	//Let's enter the dragons nest!
	Entry("happy-path for nested containers", true, func() {
		BeforeEach(rt.T("BE-L0"))
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA-1-L1", DC("DC-BA-L1")))
			BeforeAll(rt.T("BA-2-L1"))
			BeforeEach(rt.T("BE-L1"))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			Context("inner", func() {
				BeforeAll(rt.T("BA-1-L2", DC("DC-BA-L2")))
				BeforeAll(rt.T("BA-2-L2"))
				BeforeEach(rt.T("BE-L2"))
				It("C", rt.T("C"))
				It("D", rt.T("D"))
				AfterEach(rt.T("AE-L2"))
				AfterAll(rt.T("AA-1-L2", DC("DC-AA-L2")))
				AfterAll(rt.T("AA-2-L2"))
			})
			It("E", rt.T("E"))
			AfterEach(rt.T("AE-L1"))
			AfterAll(rt.T("AA-1-L1", DC("DC-AA-L1")))
			AfterAll(rt.T("AA-2-L1"))
		})
		AfterEach(rt.T("AE-L0"))
	}, []string{
		"BE-L0", "BA-1-L1", "BA-2-L1", "BE-L1", "A", "AE-L1", "AE-L0",
		"BE-L0", "BE-L1", "B", "AE-L1", "AE-L0",
		"BE-L0", "BE-L1", "BA-1-L2", "BA-2-L2", "BE-L2", "C", "AE-L2", "AE-L1", "AE-L0",
		"BE-L0", "BE-L1", "BE-L2", "D", "AE-L2", "AA-1-L2", "AA-2-L2", "DC-AA-L2", "DC-BA-L2", "AE-L1", "AE-L0",
		"BE-L0", "BE-L1", "E", "AE-L1", "AA-1-L1", "AA-2-L1", "DC-AA-L1", "DC-BA-L1", "AE-L0",
	}),
	Entry("happy-path where last spec is in nested container", true, func() {
		BeforeEach(rt.T("BE-L0"))
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA-1-L1", DC("DC-BA-L1")))
			BeforeAll(rt.T("BA-2-L1"))
			BeforeEach(rt.T("BE-L1"))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			Context("inner", func() {
				BeforeAll(rt.T("BA-1-L2", DC("DC-BA-L2")))
				BeforeAll(rt.T("BA-2-L2"))
				BeforeEach(rt.T("BE-L2"))
				It("C", rt.T("C"))
				It("D", rt.T("D"))
				AfterEach(rt.T("AE-L2"))
				AfterAll(rt.T("AA-1-L2", DC("DC-AA-L2")))
				AfterAll(rt.T("AA-2-L2"))
			})
			AfterEach(rt.T("AE-L1"))
			AfterAll(rt.T("AA-1-L1", DC("DC-AA-L1")))
			AfterAll(rt.T("AA-2-L1"))
		})
		AfterEach(rt.T("AE-L0"))
	}, []string{
		"BE-L0", "BA-1-L1", "BA-2-L1", "BE-L1", "A", "AE-L1", "AE-L0",
		"BE-L0", "BE-L1", "B", "AE-L1", "AE-L0",
		"BE-L0", "BE-L1", "BA-1-L2", "BA-2-L2", "BE-L2", "C", "AE-L2", "AE-L1", "AE-L0",
		"BE-L0", "BE-L1", "BE-L2", "D", "AE-L2", "AA-1-L2", "AA-2-L2", "DC-AA-L2", "DC-BA-L2", "AE-L1", "AA-1-L1", "AA-2-L1", "DC-AA-L1", "DC-BA-L1", "AE-L0",
	}),
	Entry("when an outer spec is skipped", true, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA-O", DC("DC-O")))
			It("A", rt.T("A", func() { Skip("skip") }))
			It("B", rt.T("B"))
			Context("inner", func() {
				BeforeAll(rt.T("BA-I", DC("DC-I")))
				It("C", rt.T("C"))
				It("D", rt.T("D"))
				AfterAll(rt.T("AA-I"))
			})
			It("E", rt.T("E"))
			AfterAll(rt.T("AA-O"))
		})
	}, []string{"BA-O", "A", "B", "BA-I", "C", "D", "AA-I", "DC-I", "E", "AA-O", "DC-O"},
		"A", HaveBeenSkippedWithMessage("skip"),
		"B", "C", "D", "E", HavePassed(),
	),
	Entry("when an inner spec is skipped", true, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA-O", DC("DC-O")))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			Context("inner", func() {
				BeforeAll(rt.T("BA-I", DC("DC-I")))
				It("C", rt.T("C", func() { Skip("skip") }))
				It("D", rt.T("D"))
				AfterAll(rt.T("AA-I"))
			})
			It("E", rt.T("E"))
			AfterAll(rt.T("AA-O"))
		})
	}, []string{"BA-O", "A", "B", "BA-I", "C", "D", "AA-I", "DC-I", "E", "AA-O", "DC-O"},
		"C", HaveBeenSkippedWithMessage("skip"),
		"A", "B", "D", "E", HavePassed(),
	),
	Entry("when an outer BeforeAll is skipped", true, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA-O", func() { DeferCleanup(rt.T("DC-O")); Skip("skip") }))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			Context("inner", func() {
				BeforeAll(rt.T("BA-I"))
				It("C", rt.T("C"))
				It("D", rt.T("D"))
				AfterAll(rt.T("AA-I"))
			})
			It("E", rt.T("E"))
			AfterAll(rt.T("AA-O"))
		})
	}, []string{"BA-O", "AA-O", "DC-O"},
		"A", HaveBeenSkippedWithMessage("skip"),
		"B", "C", "D", "E", HaveBeenSkippedWithMessage(SKIP_DUE_TO_BEFORE_ALL_SKIP),
	),
	Entry("when an inner BeforeAll is skipped", true, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA-O", DC("DC-O")))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			Context("inner", func() {
				BeforeAll(rt.T("BA-I", func() { DeferCleanup(rt.T("DC-I")); Skip("skip") }))
				It("C", rt.T("C"))
				It("D", rt.T("D"))
				AfterAll(rt.T("AA-I"))
			})
			It("E", rt.T("E"))
			AfterAll(rt.T("AA-O"))
		})
	}, []string{"BA-O", "A", "B", "BA-I", "AA-I", "DC-I", "E", "AA-O", "DC-O"},
		"A", "B", "E", HavePassed(),
		"C", HaveBeenSkippedWithMessage("skip"),
		"D", HaveBeenSkippedWithMessage(SKIP_DUE_TO_BEFORE_ALL_SKIP),
	),
	Entry("when an inner BeforeAll is skipped and the inner container holds the last spec", true, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA-O", DC("DC-O")))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			Context("inner", func() {
				BeforeAll(rt.T("BA-I", func() { DeferCleanup(rt.T("DC-I")); Skip("skip") }))
				It("C", rt.T("C"))
				It("D", rt.T("D"))
				AfterAll(rt.T("AA-I"))
			})
			AfterAll(rt.T("AA-O"))
		})
	}, []string{"BA-O", "A", "B", "BA-I", "AA-I", "DC-I", "AA-O", "DC-O"},
		"A", "B", HavePassed(),
		"C", HaveBeenSkippedWithMessage("skip"),
		"D", HaveBeenSkippedWithMessage(SKIP_DUE_TO_BEFORE_ALL_SKIP),
	),
	Entry("when an inner BeforeAll is skipped and the last spec is in a container nested inside it", true, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA-O", DC("DC-O")))
			It("A", rt.T("A"))
			Context("inner", func() {
				BeforeAll(rt.T("BA-I", func() { Skip("skip") }))
				It("C", rt.T("C"))
				Context("innermost", func() {
					BeforeAll(rt.T("BA-II", DC("DC-II")))
					It("D", rt.T("D"))
					AfterAll(rt.T("AA-II"))
				})
				AfterAll(rt.T("AA-I"))
			})
			AfterAll(rt.T("AA-O"))
		})
	}, []string{"BA-O", "A", "BA-I", "AA-I", "AA-O", "DC-O"},
		"A", HavePassed(),
		"C", HaveBeenSkippedWithMessage("skip"),
		"D", HaveBeenSkippedWithMessage(SKIP_DUE_TO_BEFORE_ALL_SKIP),
	),
	Entry("when a OncePerOrdered BeforeEach is skipped and the container it runs once for holds the last spec", true, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA-O", DC("DC-O")))
			It("A", rt.T("A"))
			Context("inner", func() {
				BeforeEach(rt.T("BE-I", func() { DeferCleanup(rt.T("DC-BE-I")); Skip("skip") }), OncePerOrdered)
				Context("innermost", func() {
					It("C", rt.T("C"))
					It("D", rt.T("D"))
				})
			})
			AfterAll(rt.T("AA-O"))
		})
	}, []string{"BA-O", "A", "BE-I", "DC-BE-I", "AA-O", "DC-O"},
		"A", HavePassed(),
		"C", HaveBeenSkippedWithMessage("skip"),
		"D", HaveBeenSkippedWithMessage(SKIP_DUE_TO_BEFORE_EACH_SKIP),
	),
	Entry("when an inner BeforeAll is skipped and the inner container holds the last spec of a flakey container", true, func() {
		Context("container", Ordered, FlakeAttempts(3), func() {
			BeforeAll(rt.T("BA-O", DC("DC-O")))
			It("A", rt.T("A"))
			Context("inner", func() {
				BeforeAll(rt.T("BA-I", func() { Skip("skip") }))
				It("C", rt.T("C"))
				It("D", rt.T("D"))
			})
			AfterAll(rt.T("AA-O"))
		})
	}, []string{"BA-O", "A", "BA-I", "AA-O", "DC-O"},
		"A", HavePassed(),
		"C", HaveBeenSkippedWithMessage("skip", NumAttempts(1)),
		"D", HaveBeenSkippedWithMessage(SKIP_DUE_TO_BEFORE_ALL_SKIP),
	),
	Entry("when an inner BeforeAll is skipped and the inner container holds the last spec of a container that must pass repeatedly", true, func() {
		Context("container", Ordered, MustPassRepeatedly(2), func() {
			BeforeAll(rt.T("BA-O", DC("DC-O")))
			It("A", rt.T("A"))
			Context("inner", func() {
				BeforeAll(rt.T("BA-I", func() { Skip("skip") }))
				It("C", rt.T("C"))
				It("D", rt.T("D"))
			})
			AfterAll(rt.T("AA-O"))
		})
	}, []string{"BA-O", "A", "A", "BA-I", "AA-O", "DC-O"},
		"A", HavePassed(),
		"C", HaveBeenSkippedWithMessage("skip", NumAttempts(1)),
		"D", HaveBeenSkippedWithMessage(SKIP_DUE_TO_BEFORE_ALL_SKIP),
	),
	Entry("when an inner BeforeAll is skipped and its container holds the last spec, three levels deep", true, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA-O", DC("DC-O")))
			It("A", rt.T("A"))
			Context("mid", func() {
				BeforeAll(rt.T("BA-M", DC("DC-M")))
				It("B", rt.T("B"))
				Context("inner", func() {
					BeforeAll(rt.T("BA-I", func() { Skip("skip") }))
					It("C", rt.T("C"))
					It("D", rt.T("D"))
				})
				AfterAll(rt.T("AA-M"))
			})
			AfterAll(rt.T("AA-O"))
		})
	}, []string{"BA-O", "A", "BA-M", "B", "BA-I", "AA-M", "DC-M", "AA-O", "DC-O"},
		"A", "B", HavePassed(),
		"C", HaveBeenSkippedWithMessage("skip"),
		"D", HaveBeenSkippedWithMessage(SKIP_DUE_TO_BEFORE_ALL_SKIP),
	),
	Entry("when an inner BeforeAll is skipped and the inner container holds the last focused spec", true, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA-O", DC("DC-O")))
			FIt("A", rt.T("A"))
			It("B", rt.T("B"))
			FContext("inner", func() {
				BeforeAll(rt.T("BA-I", func() { Skip("skip") }))
				It("C", rt.T("C"))
				It("D", rt.T("D"))
			})
			It("E", rt.T("E"))
			AfterAll(rt.T("AA-O"))
		})
	}, []string{"BA-O", "A", "BA-I", "AA-O", "DC-O"},
		"A", HavePassed(),
		"C", HaveBeenSkippedWithMessage("skip"),
		"D", HaveBeenSkippedWithMessage(SKIP_DUE_TO_BEFORE_ALL_SKIP),
		"B", "E", HaveBeenSkipped(),
	),
	Entry("when the last spec is marked as pending", true, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA-O", DC("DC-O")))
			FIt("A", rt.T("A"))
			FIt("B", rt.T("B"))
			FContext("inner", func() {
				BeforeAll(rt.T("BA-I", DC("DC-I")))
				It("C", rt.T("C"))
				PIt("D", rt.T("D"))
				AfterAll(rt.T("AA-I"))
			})
			FIt("E", rt.T("E"))
			It("F", rt.T("F"))
			AfterAll(rt.T("AA-O"))
		})
	}, []string{"BA-O", "A", "B", "BA-I", "C", "AA-I", "DC-I", "E", "AA-O", "DC-O"},
		"A", "B", "C", "E", HavePassed(),
		"D", BePending(), "F", HaveBeenSkipped(),
	),
	Entry("when an outer spec fails", false, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA-O", DC("DC-O")))
			It("A", rt.T("A"))
			It("B", rt.T("B", func() { F("fail") }))
			Context("inner", func() {
				BeforeAll(rt.T("BA-I", DC("DC-I")))
				It("C", rt.T("C"))
				It("D", rt.T("D"))
				AfterAll(rt.T("AA-I"))
			})
			It("E", rt.T("E"))
			AfterAll(rt.T("AA-O"))
		})
	}, []string{"BA-O", "A", "B", "AA-O", "DC-O"},
		"A", HavePassed(), "B", HaveFailed("fail"),
		"C", "D", "E", HaveBeenSkippedWithMessage(SKIP_DUE_TO_EARLIER_FAILURE),
	),
	Entry("when an inner spec fails", false, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA-O", DC("DC-O")))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			Context("inner", func() {
				BeforeAll(rt.T("BA-I", DC("DC-I")))
				It("C", rt.T("C", func() { F("fail") }))
				It("D", rt.T("D"))
				AfterAll(rt.T("AA-I"))
			})
			It("E", rt.T("E"))
			AfterAll(rt.T("AA-O"))
		})
	}, []string{"BA-O", "A", "B", "BA-I", "C", "AA-I", "DC-I", "AA-O", "DC-O"},
		"A", HavePassed(), "B", HavePassed(), "C", HaveFailed("fail"),
		"D", "E", HaveBeenSkippedWithMessage(SKIP_DUE_TO_EARLIER_FAILURE),
	),
	Entry("when flakey, and an outer BeforeAll flakes", true, func() {
		i := 0
		Context("container", Ordered, FlakeAttempts(4), func() {
			BeforeAll(rt.T("BA-O", func() {
				i += 1
				DeferCleanup(rt.T("DC-O"))
				if i < 3 {
					F("fail")
				}
			}))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			Context("inner", func() {
				BeforeAll(rt.T("BA-I", DC("DC-I")))
				It("C", rt.T("C"))
				It("D", rt.T("D"))
				AfterAll(rt.T("AA-I"))
			})
			It("E", rt.T("E"))
			AfterAll(rt.T("AA-O"))
		})
	}, []string{
		"BA-O", "AA-O", "DC-O",
		"BA-O", "AA-O", "DC-O",
		"BA-O", "A", "B", "BA-I", "C", "D", "AA-I", "DC-I", "E", "AA-O", "DC-O"},
		"A", HavePassed(NumAttempts(3)),
		"B", "C", "D", "E", HavePassed(),
	),
	Entry("when flakey, and an inner BeforeAll flakes", true, func() {
		i := 0
		Context("container", Ordered, FlakeAttempts(4), func() {
			BeforeAll(rt.T("BA-O", DC("DC-O")))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			Context("inner", func() {
				BeforeAll(rt.T("BA-I", func() {
					i += 1
					DeferCleanup(rt.T("DC-I"))
					if i < 3 {
						F("fail")
					}
				}))
				It("C", rt.T("C"))
				It("D", rt.T("D"))
				AfterAll(rt.T("AA-I"))
			})
			It("E", rt.T("E"))
			AfterAll(rt.T("AA-O"))
		})
	}, []string{
		"BA-O", "A", "B",
		"BA-I", "AA-I", "DC-I",
		"BA-I", "AA-I", "DC-I",
		"BA-I", "C", "D", "AA-I", "DC-I", "E", "AA-O", "DC-O"},
		"A", "B", "D", "E", HavePassed(),
		"C", HavePassed(NumAttempts(3)),
	),
	Entry("when specs are flakey", true, func() {
		Context("container", Ordered, FlakeAttempts(4), func() {
			BeforeAll(rt.T("BA-O", DC("DC-O")))
			It("A", rt.T("A", FlakeyFailer(2)))
			It("B", rt.T("B", FlakeyFailer(2)))
			Context("inner", func() {
				BeforeAll(rt.T("BA-I", DC("DC-I")))
				It("C", rt.T("C", FlakeyFailer(2)))
				It("D", rt.T("D", FlakeyFailer(2)))
				AfterAll(rt.T("AA-I"))
			})
			It("E", rt.T("E", FlakeyFailer(2)))
			AfterAll(rt.T("AA-O"))
		})
	}, []string{
		"BA-O", "A", "A", "A",
		"B", "B", "B",
		"BA-I", "C", "C", "C",
		"D", "D", "D", "AA-I", "DC-I",
		"E", "E", "E", "AA-O", "DC-O",
	},
		"A", "B", "C", "D", "E", HavePassed(NumAttempts(3)),
	),
	Entry("when AfterAlls are flakey", true, func() {
		Context("container", Ordered, FlakeAttempts(4), func() {
			BeforeAll(rt.T("BA-O", DC("DC-O")))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			Context("inner", func() {
				BeforeAll(rt.T("BA-I", DC("DC-I")))
				It("C", rt.T("C"))
				It("D", rt.T("D"))
				AfterAll(rt.T("AA-I", FlakeyFailer(2)))
			})
			It("E", rt.T("E"))
			AfterAll(rt.T("AA-O", FlakeyFailer(2)))
		})
	}, []string{
		"BA-O", "A", "B", "BA-I", "C",
		"D", "AA-I", "D", "AA-I", "D", "AA-I", "DC-I",
		"E", "AA-O", "E", "AA-O", "E", "AA-O", "DC-O",
	},
		"A", "B", "C", "D", "E", HavePassed(),
	),
	//this behavior is a bit weird, but it's such an edge case that we're going to leave it
	//unless an issue gets opened
	Entry("when DeferCleanups are flakey", true, func() {
		Context("container", Ordered, FlakeAttempts(4), func() {
			BeforeAll(rt.T("BA-O", DC("DC-O", FlakeyFailer(2))))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			Context("inner", func() {
				BeforeAll(rt.T("BA-I", DC("DC-I", FlakeyFailer(2))))
				It("C", rt.T("C"))
				It("D", rt.T("D"))
				AfterAll(rt.T("AA-I"))
			})
			It("E", rt.T("E"))
			AfterAll(rt.T("AA-O"))
		})
	}, []string{
		"BA-O", "A", "B", "BA-I", "C", "D", "AA-I", "DC-I", "D", "AA-I",
		"E", "AA-O", "DC-O", "E", "AA-O",
	},
		"A", "B", "C", "D", "E", HavePassed(),
	),

	//can you believe there are even more dragons?
	Entry("Basic OncePerOrdered flow", true, func() {
		BeforeEach(rt.T("BE-O-HO", DC("DC-BE-O-HO")), OncePerOrdered)
		AfterEach(rt.T("AE-O-HO", DC("DC-AE-O-HO")), OncePerOrdered)

		Context("derandomizer", func() {
			It("A", rt.T("A"))
			It("B", rt.T("B"))

			Context("container", Ordered, func() {
				BeforeEach(rt.T("BE-I-HO", DC("DC-BE-I-HO")), OncePerOrdered) //OncePerOrdered doesn't matter here because there are no nested containers
				AfterEach(rt.T("AE-I-HO", DC("DC-AE-I-HO")), OncePerOrdered)  //OncePerOrdered doesn't matter here because there are no nested containers
				It("C", rt.T("C"))
				It("D", rt.T("D"))
				It("E", rt.T("E"))
				PIt("F", rt.T("F"))
			})
		})
	}, []string{
		"BE-O-HO", "A", "AE-O-HO", "DC-AE-O-HO", "DC-BE-O-HO",
		"BE-O-HO", "B", "AE-O-HO", "DC-AE-O-HO", "DC-BE-O-HO",
		"BE-O-HO", "BE-I-HO", "C", "AE-I-HO", "DC-AE-I-HO", "DC-BE-I-HO",
		"BE-I-HO", "D", "AE-I-HO", "DC-AE-I-HO", "DC-BE-I-HO",
		"BE-I-HO", "E", "AE-I-HO", "DC-AE-I-HO", "DC-BE-I-HO", "AE-O-HO", "DC-AE-O-HO", "DC-BE-O-HO",
	},
		"A", "B", "C", "D", "E", HavePassed(), "F", BePending(),
	),

	Entry("Basic OncePerOrdered flow when a failure occurs", false, func() {
		BeforeEach(rt.T("BE-O-HO", DC("DC-BE-O-HO")), OncePerOrdered)
		AfterEach(rt.T("AE-O-HO", DC("DC-AE-O-HO")), OncePerOrdered)

		Context("container", Ordered, func() {
			It("A", rt.T("A"))
			It("B", rt.T("B", FlakeyFailerWithCleanup(1, "B")))
			It("C", rt.T("C"))
		})
	}, []string{
		"BE-O-HO", "A",
		"B", "B-pre", "AE-O-HO", "DC-AE-O-HO", "DC-BE-O-HO",
	},
		"A", HavePassed(), "B", HaveFailed(), "C", HaveBeenSkippedWithMessage(SKIP_DUE_TO_EARLIER_FAILURE),
	),

	Entry("Basic OncePerOrdered flow when a failure occurs in a OncePerOrdered BeforeEach", false, func() {
		BeforeEach(rt.T("BE-O-HO", FlakeyFailerWithCleanup(1, "BE-O-HO")), OncePerOrdered)
		AfterEach(rt.T("AE-O-HO", DC("DC-AE-O-HO")), OncePerOrdered)

		Context("container", Ordered, func() {
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			It("C", rt.T("C"))
		})
	}, []string{
		"BE-O-HO", "AE-O-HO", "DC-AE-O-HO", "BE-O-HO-pre",
	},
		"A", HaveFailed(), "B", "C", HaveBeenSkippedWithMessage(SKIP_DUE_TO_EARLIER_FAILURE),
	),

	Entry("Basic OncePerOrdered flow when a skip occurs in a OncePerOrdered BeforeEach", true, func() {
		BeforeEach(rt.T("BE-O-HO", func() { DeferCleanup(rt.T("DC-BE-O-HO")); Skip("skip") }), OncePerOrdered)
		AfterEach(rt.T("AE-O-HO", DC("DC-AE-O-HO")), OncePerOrdered)

		Context("container", Ordered, func() {
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			It("C", rt.T("C"))
		})
	}, []string{
		"BE-O-HO", "AE-O-HO", "DC-AE-O-HO", "DC-BE-O-HO",
	},
		"A", HaveBeenSkippedWithMessage("skip"), "B", "C", HaveBeenSkippedWithMessage(SKIP_DUE_TO_BEFORE_EACH_SKIP),
	),

	Entry("OncePerOrdered when there's a nested container in an ordered container", true, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA"))
			AfterAll(rt.T("AA"))
			BeforeEach(rt.T("BE", DC("DC-BE")), OncePerOrdered)
			AfterEach(rt.T("AE", DC("DC-AE")), OncePerOrdered)

			It("A", rt.T("A"))
			It("B", rt.T("B"))
			Context("nested", Ordered, func() {
				BeforeEach(rt.T("BE-I"))
				AfterEach(rt.T("AE-I"))
				It("C", rt.T("C"))
				It("D", rt.T("D"))
				It("E", rt.T("E"))
			})
			It("F", rt.T("F"))
		})
	}, []string{
		"BA", "BE", "A", "AE", "DC-AE", "DC-BE",
		"BE", "B", "AE", "DC-AE", "DC-BE",
		"BE", "BE-I", "C", "AE-I",
		"BE-I", "D", "AE-I",
		"BE-I", "E", "AE-I", "AE", "DC-AE", "DC-BE",
		"BE", "F", "AE", "DC-AE", "DC-BE", "AA",
	},
		"A", "B", "C", "D", "E", "F", HavePassed(),
	),

	Entry("Flakey Failures", true, func() {
		BeforeEach(rt.T("BE-O-HO", FlakeyFailerWithCleanup(2, "BE")), OncePerOrdered)
		AfterEach(rt.T("AE-O-HO", FlakeyFailerWithCleanup(4, "AE")), OncePerOrdered)

		Context("container", Ordered, FlakeAttempts(3), func() {
			It("A", rt.T("A"))
			It("B", rt.T("B", FlakeyFailerWithCleanup(2, "B")))
			It("C", rt.T("C"))
			It("D", rt.T("D"))
		})
	},
		[]string{
			"BE-O-HO", "AE-O-HO", "AE-pre", "BE-pre",
			"BE-O-HO", "AE-O-HO", "AE-pre", "BE-pre",
			"BE-O-HO", "A",
			"B", "B-pre", "B", "B-pre", "B", "B-post", "B-pre",
			"C",
			"D", "AE-O-HO", "AE-pre",
			"D", "AE-O-HO", "AE-pre",
			"D", "AE-O-HO", "AE-post", "AE-pre", "BE-post", "BE-pre",
		},
		"A", "B", "D", HavePassed(NumAttempts(3)), "C", HavePassed(NumAttempts(1)),
	),
	//Oh look, we made some new dragons
	Entry("ContinueOnFailure - happy path when nothing fails", true, func() {
		BeforeEach(rt.T("BE", DC("DC-BE")), OncePerOrdered)
		AfterEach(rt.T("AE", DC("DC-AE")), OncePerOrdered)
		Context("container", Ordered, ContinueOnFailure, func() {
			BeforeAll(rt.T("BA", DC("DC-BA")))
			AfterAll(rt.T("AA", DC("DC-AA")))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			It("C", rt.T("C"))
		})
	}, []string{
		"BE", "BA", "A", "B", "C", "AA", "DC-AA", "DC-BA", "AE", "DC-AE", "DC-BE",
	},
		"A", "B", "C", HavePassed(),
	),
	Entry("ContinueOnFailure - when the first It fails", false, func() {
		BeforeEach(rt.T("BE", DC("DC-BE")), OncePerOrdered)
		AfterEach(rt.T("AE", DC("DC-AE")), OncePerOrdered)
		Context("container", Ordered, ContinueOnFailure, func() {
			BeforeAll(rt.T("BA", DC("DC-BA")))
			AfterAll(rt.T("AA", DC("DC-AA")))
			It("A", rt.T("A", func() { F("fail") }))
			It("B", rt.T("B"))
			It("C", rt.T("C"))
		})
	}, []string{
		"BE", "BA", "A", "B", "C", "AA", "DC-AA", "DC-BA", "AE", "DC-AE", "DC-BE",
	},
		"A", HaveFailed(types.FailureNodeIsLeafNode, FailureNodeType(types.NodeTypeIt), "fail"), "B", "C", HavePassed(),
	),
	Entry("ContinueOnFailure - when a middle It fails", false, func() {
		BeforeEach(rt.T("BE", DC("DC-BE")), OncePerOrdered)
		AfterEach(rt.T("AE", DC("DC-AE")), OncePerOrdered)
		Context("container", Ordered, ContinueOnFailure, func() {
			BeforeAll(rt.T("BA", DC("DC-BA")))
			AfterAll(rt.T("AA", DC("DC-AA")))
			It("A", rt.T("A"))
			It("B", rt.T("B", func() { F("fail") }))
			It("C", rt.T("C"))
		})
	}, []string{
		"BE", "BA", "A", "B", "C", "AA", "DC-AA", "DC-BA", "AE", "DC-AE", "DC-BE",
	},
		"A", HavePassed(), "B", HaveFailed(types.FailureNodeIsLeafNode, FailureNodeType(types.NodeTypeIt), "fail"), "C", HavePassed(),
	),
	Entry("ContinueOnFailure - when the last It fails", false, func() {
		BeforeEach(rt.T("BE", DC("DC-BE")), OncePerOrdered)
		AfterEach(rt.T("AE", DC("DC-AE")), OncePerOrdered)
		Context("container", Ordered, ContinueOnFailure, func() {
			BeforeAll(rt.T("BA", DC("DC-BA")))
			AfterAll(rt.T("AA", DC("DC-AA")))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			It("C", rt.T("C", func() { F("fail") }))
		})
	}, []string{
		"BE", "BA", "A", "B", "C", "AA", "DC-AA", "DC-BA", "AE", "DC-AE", "DC-BE",
	},
		"A", "B", HavePassed(), "C", HaveFailed(types.FailureNodeIsLeafNode, FailureNodeType(types.NodeTypeIt), "fail"),
	),
	Entry("ContinueOnFailure - when the first It fails and we have flake attempts", false, func() {
		BeforeEach(rt.T("BE", DC("DC-BE")), OncePerOrdered)
		AfterEach(rt.T("AE", DC("DC-AE")), OncePerOrdered)
		Context("container", Ordered, ContinueOnFailure, FlakeAttempts(2), func() {
			BeforeAll(rt.T("BA", DC("DC-BA")))
			AfterAll(rt.T("AA", DC("DC-AA")))
			It("A", rt.T("A", func() { F("fail") }))
			It("B", rt.T("B"))
			It("C", rt.T("C"))
		})
	}, []string{
		"BE", "BA", "A", "A", "B", "C", "AA", "DC-AA", "DC-BA", "AE", "DC-AE", "DC-BE",
	},
		"A", HaveFailed(types.FailureNodeIsLeafNode, FailureNodeType(types.NodeTypeIt), "fail", NumAttempts(2)), "B", "C", HavePassed(),
	),
	Entry("ContinueOnFailure - when a middle It fails and we have flake attempts", false, func() {
		BeforeEach(rt.T("BE", DC("DC-BE")), OncePerOrdered)
		AfterEach(rt.T("AE", DC("DC-AE")), OncePerOrdered)
		Context("container", Ordered, ContinueOnFailure, FlakeAttempts(2), func() {
			BeforeAll(rt.T("BA", DC("DC-BA")))
			AfterAll(rt.T("AA", DC("DC-AA")))
			It("A", rt.T("A"))
			It("B", rt.T("B", func() { F("fail") }))
			It("C", rt.T("C"))
		})
	}, []string{
		"BE", "BA", "A", "B", "B", "C", "AA", "DC-AA", "DC-BA", "AE", "DC-AE", "DC-BE",
	},
		"A", HavePassed(), "B", HaveFailed(types.FailureNodeIsLeafNode, FailureNodeType(types.NodeTypeIt), "fail", NumAttempts(2)), "C", HavePassed(),
	),
	Entry("ContinueOnFailure - when the last It fails and we have flake attempts", false, func() {
		BeforeEach(rt.T("BE", DC("DC-BE")), OncePerOrdered)
		AfterEach(rt.T("AE", DC("DC-AE")), OncePerOrdered)
		Context("container", Ordered, ContinueOnFailure, FlakeAttempts(2), func() {
			BeforeAll(rt.T("BA", DC("DC-BA")))
			AfterAll(rt.T("AA", DC("DC-AA")))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			It("C", rt.T("C", func() { F("fail") }))
		})
	}, []string{
		"BE", "BA", "A", "B", "C", "C", "AA", "DC-AA", "DC-BA", "AE", "DC-AE", "DC-BE",
	},
		"A", "B", HavePassed(), "C", HaveFailed(types.FailureNodeIsLeafNode, FailureNodeType(types.NodeTypeIt), "fail", NumAttempts(2)),
	),
	Entry("ContinueOnFailure - when a repeating setup node fails", false, func() {
		BeforeEach(rt.T("BE", DC("DC-BE")), OncePerOrdered)
		AfterEach(rt.T("AE", DC("DC-AE")), OncePerOrdered)
		Context("container", Ordered, ContinueOnFailure, func() {
			BeforeAll(rt.T("BA", DC("DC-BA")))
			AfterAll(rt.T("AA", DC("DC-AA")))
			BeforeEach(rt.T("BE-inner", func() { F("fail") }))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			It("C", rt.T("C"))
		})
	}, []string{
		"BE", "BA", "BE-inner", "BE-inner", "BE-inner", "AA", "DC-AA", "DC-BA", "AE", "DC-AE", "DC-BE",
	},
		"A", "B", "C", HaveFailed(types.FailureNodeInContainer, FailureNodeType(types.NodeTypeBeforeEach), "fail"),
	),

	Entry("ContinueOnFailure - when a BeforeAllFails", false, func() {
		BeforeEach(rt.T("BE", DC("DC-BE")), OncePerOrdered)
		AfterEach(rt.T("AE", DC("DC-AE")), OncePerOrdered)
		Context("container", Ordered, ContinueOnFailure, func() {
			BeforeAll(rt.T("BA", func() {
				DeferCleanup(rt.T("DC-BA"))
				F("fail")
			}))
			AfterAll(rt.T("AA", DC("DC-AA")))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			It("C", rt.T("C"))
		})
	}, []string{
		"BE", "BA", "AA", "DC-AA", "DC-BA", "AE", "DC-AE", "DC-BE",
	},
		"A", HaveFailed(types.FailureNodeInContainer, FailureNodeType(types.NodeTypeBeforeAll), "fail"),
		"B", "C", HaveBeenSkippedWithMessage(SKIP_DUE_TO_FAILURE_IN_BEFORE_ALL),
	),

	Entry("ContinueOnFailure - when a BeforeAllFails and flakey attempts are allowed", false, func() {
		BeforeEach(rt.T("BE", DC("DC-BE")), OncePerOrdered)
		AfterEach(rt.T("AE", DC("DC-AE")), OncePerOrdered)
		Context("container", Ordered, FlakeAttempts(2), ContinueOnFailure, func() {
			BeforeAll(rt.T("BA", func() {
				DeferCleanup(rt.T("DC-BA"))
				F("fail")
			}))
			AfterAll(rt.T("AA", DC("DC-AA")))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			It("C", rt.T("C"))
		})
	}, []string{
		"BE", "BA", "AA", "DC-AA", "DC-BA", "BA", "AA", "DC-AA", "DC-BA", "AE", "DC-AE", "DC-BE",
	},
		"A", HaveFailed(types.FailureNodeInContainer, FailureNodeType(types.NodeTypeBeforeAll), "fail"),
		"B", "C", HaveBeenSkippedWithMessage(SKIP_DUE_TO_FAILURE_IN_BEFORE_ALL),
	),

	Entry("ContinueOnFailure - when a BeforeAll fails at first, but then succeeds and flakes are allowed", true, func() {
		BeforeEach(rt.T("BE", DC("DC-BE")), OncePerOrdered)
		AfterEach(rt.T("AE", DC("DC-AE")), OncePerOrdered)
		Context("container", Ordered, ContinueOnFailure, FlakeAttempts(3), func() {
			BeforeAll(rt.T("BA", FlakeyFailer(2)))
			AfterAll(rt.T("AA", DC("DC-AA")))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			It("C", rt.T("C"))
		})
	}, []string{
		"BE", "BA", "AA", "DC-AA", "BA", "AA", "DC-AA", "BA", "A", "B", "C", "AA", "DC-AA", "AE", "DC-AE", "DC-BE",
	},
		"A", "B", "C", HavePassed(),
	),

	Entry("ContinueOnFailure - when a BeforeAllFails and flakey attempts are allowed", false, func() {
		BeforeEach(rt.T("BE", func() {
			DeferCleanup(rt.T("DC-BE"))
			F("fail")
		}), OncePerOrdered)
		AfterEach(rt.T("AE", DC("DC-AE")), OncePerOrdered)
		Context("container", Ordered, FlakeAttempts(2), ContinueOnFailure, func() {
			BeforeAll(rt.T("BA", DC("DC-BA")))
			AfterAll(rt.T("AA", DC("DC-AA")))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			It("C", rt.T("C"))
		})
	}, []string{
		"BE", "AE", "DC-AE", "DC-BE", "BE", "AE", "DC-AE", "DC-BE",
	},
		"A", HaveFailed(types.FailureNodeAtTopLevel, FailureNodeType(types.NodeTypeBeforeEach), "fail"),
		"B", "C", HaveBeenSkippedWithMessage(SKIP_DUE_TO_FAILURE_IN_BEFORE_ALL),
	),

	// when a reporter decides a spec's fate after (or instead of) its teardown
	Entry("when a ReportAfterEach fails a spec, the next spec is skipped and runs the teardown", false, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA", DC("DC-BA")))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			It("C", rt.T("C"))
			AfterAll(rt.T("AA"))
		})
		ReportAfterEach(func(report types.SpecReport) {
			if report.LeafNodeText == "A" {
				F("report-fail")
			}
		})
	}, []string{"BA", "A", "AA", "DC-BA"},
		"A", HaveFailed("report-fail"),
		"B", "C", HaveBeenSkippedWithMessage(SKIP_DUE_TO_EARLIER_FAILURE),
	),
	Entry("when a ReportBeforeEach fails the last spec, that spec runs the teardown", false, func() {
		Context("container", Ordered, ContinueOnFailure, func() {
			BeforeAll(rt.T("BA", DC("DC-BA")))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			AfterAll(rt.T("AA"))
		})
		ReportBeforeEach(func(report types.SpecReport) {
			if report.LeafNodeText == "B" {
				F("report-fail")
			}
		})
	}, []string{"BA", "A", "AA", "DC-BA"},
		"A", HavePassed(),
		"B", HaveFailed("report-fail"),
	),
	Entry("when a ReportBeforeEach fails the last spec of an inner container, that spec runs the inner teardown", false, func() {
		Context("container", Ordered, ContinueOnFailure, func() {
			Context("inner", func() {
				BeforeAll(rt.T("BA-I", DC("DC-BA-I")))
				It("A", rt.T("A"))
				It("B", rt.T("B"))
				AfterAll(rt.T("AA-I"))
			})
			It("C", rt.T("C"))
			AfterAll(rt.T("AA"))
		})
		ReportBeforeEach(func(report types.SpecReport) {
			if report.LeafNodeText == "B" {
				F("report-fail")
			}
		})
	}, []string{"BA-I", "A", "AA-I", "DC-BA-I", "C", "AA"},
		"A", "C", HavePassed(),
		"B", HaveFailed("report-fail"),
	),
	Entry("when the skipped spec that runs the teardown after a ReportAfterEach fails a spec fails in it, it keeps why it was skipped", false, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA", DC("DC-BA")))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			It("C", rt.T("C"))
			AfterAll(rt.T("AA", func() { F("aa-fail") }))
		})
		ReportAfterEach(func(report types.SpecReport) {
			if report.LeafNodeText == "A" {
				F("report-fail")
			}
		})
	}, []string{"BA", "A", "AA", "DC-BA"},
		"A", HaveFailed("report-fail"),
		"B", And(HaveFailed("aa-fail", FailureNodeType(types.NodeTypeAfterAll), NumAttempts(0)), HaveKeptSkipReason(SKIP_DUE_TO_EARLIER_FAILURE)),
		"C", HaveBeenSkippedWithMessage(SKIP_DUE_TO_EARLIER_FAILURE),
	),

	// when a spec skips itself and a teardown node of its Ordered container then fails
	Entry("when the last spec skips and the AfterAll fails, the spec fails and keeps why it was skipped", false, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA", DC("DC-BA")))
			It("A", rt.T("A"))
			It("B", rt.T("B", func() { Skip("skip") }))
			AfterAll(rt.T("AA", func() { F("aa-fail") }))
		})
	}, []string{"BA", "A", "B", "AA", "DC-BA"},
		"A", HavePassed(),
		"B", And(HaveFailed("aa-fail", FailureNodeType(types.NodeTypeAfterAll), NumAttempts(1)), HaveKeptSkipReason("skip")),
	),
	Entry("when the last spec skips and a BeforeAll's DeferCleanup fails, the spec fails, keeps why it was skipped and runs the BeforeAll's DeferOnFailure", false, func() {
		Context("container", Ordered, func() {
			BeforeAll(func() {
				rt.Run("BA")
				DeferCleanup(rt.T("DC-BA", func() { F("dc-fail") }))
				DeferOnFailure(rt.T("OF-BA"))
			})
			It("A", rt.T("A"))
			It("B", rt.T("B", func() { Skip("skip") }))
			AfterAll(rt.T("AA"))
		})
	}, []string{"BA", "A", "B", "AA", "DC-BA", "OF-BA"},
		"A", HavePassed(),
		"B", And(HaveFailed("dc-fail", FailureNodeType(types.NodeTypeCleanupAfterAll)), HaveKeptSkipReason("skip")),
	),
	Entry("when the last spec skips and a OncePerOrdered AfterEach fails, the spec fails and keeps why it was skipped", false, func() {
		Context("wrapper", func() {
			BeforeEach(rt.T("OBE", DC("DC-OBE")), OncePerOrdered)
			AfterEach(rt.T("OAE", func() { F("oae-fail") }), OncePerOrdered)
			Context("container", Ordered, func() {
				It("A", rt.T("A"))
				It("B", rt.T("B", func() { Skip("skip") }))
			})
		})
	}, []string{"OBE", "A", "B", "OAE", "DC-OBE"},
		"A", HavePassed(),
		"B", And(HaveFailed("oae-fail", FailureNodeType(types.NodeTypeAfterEach)), HaveKeptSkipReason("skip")),
	),
	Entry("when the last spec skips and a OncePerOrdered JustAfterEach fails, the spec fails and keeps why it was skipped", false, func() {
		Context("wrapper", func() {
			JustBeforeEach(rt.T("OJBE"), OncePerOrdered)
			JustAfterEach(rt.T("OJAE", func() { F("ojae-fail") }), OncePerOrdered)
			Context("container", Ordered, func() {
				It("A", rt.T("A"))
				It("B", rt.T("B", func() { Skip("skip") }))
			})
		})
	}, []string{"OJBE", "A", "B", "OJAE"},
		"A", HavePassed(),
		"B", And(HaveFailed("ojae-fail", FailureNodeType(types.NodeTypeJustAfterEach)), HaveKeptSkipReason("skip")),
	),
	Entry("when a BeforeEach skips the last spec and the AfterAll fails, the spec fails and keeps why it was skipped", false, func() {
		Context("container", Ordered, func() {
			BeforeEach(func() {
				if CurrentSpecReport().LeafNodeText == "B" {
					Skip("skip")
				}
			})
			BeforeAll(rt.T("BA"))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			AfterAll(rt.T("AA", func() { F("aa-fail") }))
		})
	}, []string{"BA", "A", "AA"},
		"A", HavePassed(),
		"B", And(HaveFailed("aa-fail", FailureNodeType(types.NodeTypeAfterAll)), HaveKeptSkipReason("skip")),
	),
	Entry("when a BeforeAll skips and the AfterAll fails, the spec fails and keeps why it was skipped", false, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA", func() { DeferCleanup(rt.T("DC")); Skip("skip") }))
			It("A", rt.T("A"))
			It("B", rt.T("B"))
			AfterAll(rt.T("AA", func() { F("aa-fail") }))
		})
	}, []string{"BA", "AA", "DC"},
		"A", And(HaveFailed("aa-fail", FailureNodeType(types.NodeTypeAfterAll)), HaveKeptSkipReason("skip")),
		"B", HaveBeenSkippedWithMessage(SKIP_DUE_TO_EARLIER_FAILURE),
	),
	Entry("when a BeforeAll skips the last spec and its DeferCleanup fails, the spec fails and keeps why it was skipped", false, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA", func() { DeferCleanup(rt.T("DC", func() { F("dc-fail") })); Skip("skip") }))
			It("A", rt.T("A"))
		})
	}, []string{"BA", "DC"},
		"A", And(HaveFailed("dc-fail", FailureNodeType(types.NodeTypeCleanupAfterAll)), HaveKeptSkipReason("skip")),
	),
	Entry("when an inner BeforeAll skips the last spec and the outer AfterAll fails, the spec fails and keeps why it was skipped", false, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA-O", DC("DC-O")))
			It("A", rt.T("A"))
			Context("inner", func() {
				BeforeAll(rt.T("BA-I", func() { DeferCleanup(rt.T("DC-I")); Skip("skip") }))
				It("B", rt.T("B"))
				It("C", rt.T("C"))
				AfterAll(rt.T("AA-I"))
			})
			AfterAll(rt.T("AA-O", func() { F("aa-fail") }))
		})
	}, []string{"BA-O", "A", "BA-I", "AA-I", "DC-I", "AA-O", "DC-O"},
		"A", HavePassed(),
		"B", And(HaveFailed("aa-fail", FailureNodeType(types.NodeTypeAfterAll)), HaveKeptSkipReason("skip")),
		"C", HaveBeenSkippedWithMessage(SKIP_DUE_TO_EARLIER_FAILURE),
	),
	Entry("when a OncePerOrdered BeforeEach skips the last spec and its OncePerOrdered AfterEach fails, the spec fails and keeps why it was skipped", false, func() {
		Context("wrapper", func() {
			BeforeEach(rt.T("OBE", func() {
				if CurrentSpecReport().LeafNodeText == "A" {
					Skip("skip")
				}
			}), OncePerOrdered)
			AfterEach(rt.T("OAE", func() { F("oae-fail") }), OncePerOrdered)
			Context("container", Ordered, func() {
				It("A", rt.T("A"))
			})
		})
	}, []string{"OBE", "OAE"},
		"A", And(HaveFailed("oae-fail", FailureNodeType(types.NodeTypeAfterEach)), HaveKeptSkipReason("skip")),
	),
	Entry("with ContinueOnFailure, when an inner BeforeAll skips and the inner AfterAll fails, the inner specs are still reported as skipped by the BeforeAll and the outer specs run", false, func() {
		Context("container", Ordered, ContinueOnFailure, func() {
			BeforeAll(rt.T("BA-O", DC("DC-O")))
			Context("inner", func() {
				BeforeAll(rt.T("BA-I", func() { Skip("skip") }))
				It("A", rt.T("A"))
				It("B", rt.T("B"))
				AfterAll(rt.T("AA-I", func() { F("aa-fail") }))
			})
			It("C", rt.T("C"))
			AfterAll(rt.T("AA-O"))
		})
	}, []string{"BA-O", "BA-I", "AA-I", "C", "AA-O", "DC-O"},
		"A", And(HaveFailed("aa-fail", FailureNodeType(types.NodeTypeAfterAll)), HaveKeptSkipReason("skip")),
		"B", HaveBeenSkippedWithMessage(SKIP_DUE_TO_BEFORE_ALL_SKIP),
		"C", HavePassed(),
	),
	Entry("when a spec with FlakeAttempts skips and the AfterAll fails, the spec fails without another attempt", false, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA", DC("DC-BA")))
			It("A", rt.T("A"))
			It("B", FlakeAttempts(3), rt.T("B", func() { Skip("skip") }))
			AfterAll(rt.T("AA", func() { F("aa-fail") }))
		})
	}, []string{"BA", "A", "B", "AA", "DC-BA"},
		"A", HavePassed(),
		"B", And(HaveFailed("aa-fail", FailureNodeType(types.NodeTypeAfterAll), NumAttempts(1)), HaveKeptSkipReason("skip"), HaveField("AdditionalFailures", BeEmpty())),
	),
	Entry("when a BeforeAll skips a spec with FlakeAttempts and the AfterAll fails, the BeforeAll is not run again", false, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA", func() { DeferCleanup(rt.T("DC")); Skip("skip") }))
			It("A", FlakeAttempts(3), rt.T("A"))
			It("B", rt.T("B"))
			AfterAll(rt.T("AA", func() { F("aa-fail") }))
		})
	}, []string{"BA", "AA", "DC"},
		"A", And(HaveFailed("aa-fail", FailureNodeType(types.NodeTypeAfterAll), NumAttempts(1)), HaveKeptSkipReason("skip")),
		"B", HaveBeenSkippedWithMessage(SKIP_DUE_TO_EARLIER_FAILURE),
	),
	Entry("when the last spec skips and its own AfterEach fails, the spec stays skipped", true, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA"))
			It("A", rt.T("A", func() { Skip("skip") }))
			AfterEach(rt.T("AE", func() { F("ae-fail") }))
			AfterAll(rt.T("AA"))
		})
	}, []string{"BA", "A", "AE", "AA"},
		"A", And(HaveBeenSkippedWithMessage("skip"), HaveField("AdditionalFailures", HaveLen(1))),
	),
	Entry("when the last spec is pending, a failing AfterAll fails the last spec that ran", false, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA", DC("DC-BA")))
			It("A", rt.T("A"))
			PIt("B", rt.T("B"))
			AfterAll(rt.T("AA", func() { F("aa-fail") }))
		})
	}, []string{"BA", "A", "AA", "DC-BA"},
		"A", HaveFailed("aa-fail", FailureNodeType(types.NodeTypeAfterAll)),
		"B", BePending(),
	),
	Entry("when the last spec is filtered out, a failing AfterAll fails the last spec that ran", false, func() {
		Context("container", Ordered, func() {
			BeforeAll(rt.T("BA", DC("DC-BA")))
			FIt("A", rt.T("A"))
			It("B", rt.T("B"))
			AfterAll(rt.T("AA", func() { F("aa-fail") }))
		})
	}, []string{"BA", "A", "AA", "DC-BA"},
		"A", HaveFailed("aa-fail", FailureNodeType(types.NodeTypeAfterAll)),
		"B", HaveBeenSkipped(),
	),

	//All together now!
	Entry("Exhaustive example for setup nodes that run once per ordered container", true, func() {
		JustBeforeEach(rt.T("JBE-O", DC("DC-JBE-O")))
		JustBeforeEach(rt.T("JBE-O-HO", DC("DC-JBE-O-HO")), OncePerOrdered)
		BeforeEach(rt.T("BE-O", DC("DC-O")))
		BeforeEach(rt.T("BE-O-HO", DC("DC-O-HO")), OncePerOrdered)

		AfterEach(rt.T("AE-O-HO", DC("DC-AE-HO")), OncePerOrdered)
		AfterEach(rt.T("AE-O", DC("DC-AE-O")))
		JustAfterEach(rt.T("JAE-O", DC("DC-JAE-O")))
		JustAfterEach(rt.T("JAE-O-HO", DC("DC-JAE-O-HO")), OncePerOrdered)

		Context("container", func() {
			It("A", rt.T("A", DC("DC-A")))
			It("B", rt.T("B"))

			Context("container", Ordered, func() {
				BeforeAll(rt.T("BA-1", DC("DC-BA-1")))
				It("C", rt.T("C", DC("DC-C")))
				It("D", rt.T("D"))
				AfterAll(rt.T("AA-1", DC("DC-AA-1")))
			})

			It("E", rt.T("E"))

			Context("container", Ordered, func() {
				BeforeAll(rt.T("BA-2", DC("DC-BA-2")))
				AfterAll(rt.T("AA-2", DC("DC-AA-2")))
				JustBeforeEach(rt.T("JBE-I", DC("DC-JBE-I")))
				JustBeforeEach(rt.T("JBE-I-HO", DC("DC-JBE-I-HO")), OncePerOrdered)
				BeforeEach(rt.T("BE-I", DC("DC-BE-I")))
				BeforeEach(rt.T("BE-I-HO", DC("DC-BE-I-HO")), OncePerOrdered)
				AfterEach(rt.T("AE-I-HO", DC("DC-AE-I-HO")), OncePerOrdered)
				AfterEach(rt.T("AE-I", DC("DC-AE-I")))
				JustAfterEach(rt.T("JAE-I", DC("DC-JAE-I")))
				JustAfterEach(rt.T("JAE-I-HO", DC("DC-JAE-I-HO")), OncePerOrdered)

				It("F", rt.T("F", DC("DC-F")))
				It("G", rt.T("G"))
				Context("inner", func() {
					BeforeAll(rt.T("BA-3", DC("DC-BA-3")))
					BeforeEach(rt.T("BE-II", DC("DC-BE-II")))
					BeforeEach(rt.T("BE-II-HO", DC("DC-BE-II-HO")), OncePerOrdered)
					AfterEach(rt.T("AE-II-HO", DC("DC-AE-II-HO")), OncePerOrdered)
					AfterEach(rt.T("AE-II", DC("DC-AE-II")))
					It("H", rt.T("H", DC("DC-H")))
					It("I", rt.T("I"))
					AfterAll(rt.T("AA-3", DC("DC-AA-3")))
				})
				It("J", rt.T("J"))
			})
			It("K", rt.T("K"))
		})
	}, []string{
		"BE-O", "BE-O-HO", "JBE-O", "JBE-O-HO", "A", "JAE-O", "JAE-O-HO", "AE-O-HO", "AE-O", "DC-AE-O", "DC-AE-HO", "DC-JAE-O-HO", "DC-JAE-O", "DC-A", "DC-JBE-O-HO", "DC-JBE-O", "DC-O-HO", "DC-O",
		"BE-O", "BE-O-HO", "JBE-O", "JBE-O-HO", "B", "JAE-O", "JAE-O-HO", "AE-O-HO", "AE-O", "DC-AE-O", "DC-AE-HO", "DC-JAE-O-HO", "DC-JAE-O", "DC-JBE-O-HO", "DC-JBE-O", "DC-O-HO", "DC-O",
		"BE-O", "BE-O-HO", "BA-1", "JBE-O", "JBE-O-HO", "C", "JAE-O", "AE-O", "DC-AE-O", "DC-JAE-O", "DC-C", "DC-JBE-O", "DC-O",
		"BE-O", "JBE-O", "D", "JAE-O-HO", "DC-JAE-O-HO", "DC-JBE-O-HO", "JAE-O", "DC-JAE-O", "DC-JBE-O", "AA-1", "DC-AA-1", "DC-BA-1", "AE-O-HO", "DC-AE-HO", "DC-O-HO", "AE-O", "DC-AE-O", "DC-O",
		"BE-O", "BE-O-HO", "JBE-O", "JBE-O-HO", "E", "JAE-O", "JAE-O-HO", "AE-O-HO", "AE-O", "DC-AE-O", "DC-AE-HO", "DC-JAE-O-HO", "DC-JAE-O", "DC-JBE-O-HO", "DC-JBE-O", "DC-O-HO", "DC-O",
		"BE-O", "BE-O-HO", "BA-2", "BE-I", "BE-I-HO", "JBE-O", "JBE-O-HO", "JBE-I", "JBE-I-HO", "F", "JAE-I", "JAE-I-HO", "JAE-O", "AE-I-HO", "AE-I", "AE-O", "DC-AE-O", "DC-AE-I", "DC-AE-I-HO", "DC-JAE-O", "DC-JAE-I-HO", "DC-JAE-I", "DC-F", "DC-JBE-I-HO", "DC-JBE-I", "DC-JBE-O", "DC-BE-I-HO", "DC-BE-I", "DC-O",
		"BE-O", "BE-I", "BE-I-HO", "JBE-O", "JBE-I", "JBE-I-HO", "G", "JAE-I", "JAE-I-HO", "JAE-O", "AE-I-HO", "AE-I", "AE-O", "DC-AE-O", "DC-AE-I", "DC-AE-I-HO", "DC-JAE-O", "DC-JAE-I-HO", "DC-JAE-I", "DC-JBE-I-HO", "DC-JBE-I", "DC-JBE-O", "DC-BE-I-HO", "DC-BE-I", "DC-O",
		"BE-O", "BE-I", "BE-I-HO", "BA-3", "BE-II", "BE-II-HO", "JBE-O", "JBE-I", "JBE-I-HO", "H", "JAE-I", "JAE-O", "AE-II-HO", "AE-II", "AE-I", "AE-O", "DC-AE-O", "DC-AE-I", "DC-AE-II", "DC-AE-II-HO", "DC-JAE-O", "DC-JAE-I", "DC-H", "DC-JBE-I", "DC-JBE-O", "DC-BE-II-HO", "DC-BE-II", "DC-BE-I", "DC-O",
		"BE-O", "BE-I", "BE-II", "BE-II-HO", "JBE-O", "JBE-I", "I", "JAE-I-HO", "DC-JAE-I-HO", "DC-JBE-I-HO", "JAE-I", "JAE-O", "AE-II-HO", "AE-II", "DC-AE-II", "DC-AE-II-HO", "DC-JAE-O", "DC-JAE-I", "DC-JBE-I", "DC-JBE-O", "DC-BE-II-HO", "DC-BE-II", "AA-3", "DC-AA-3", "DC-BA-3", "AE-I-HO", "DC-AE-I-HO", "DC-BE-I-HO", "AE-I", "AE-O", "DC-AE-O", "DC-AE-I", "DC-BE-I", "DC-O",
		"BE-O", "BE-I", "BE-I-HO", "JBE-O", "JBE-I", "JBE-I-HO", "J", "JAE-I", "JAE-I-HO", "DC-JAE-I-HO", "DC-JAE-I", "DC-JBE-I-HO", "DC-JBE-I", "JAE-O-HO", "DC-JAE-O-HO", "DC-JBE-O-HO", "JAE-O", "AE-I-HO", "AE-I", "DC-AE-I", "DC-AE-I-HO", "DC-JAE-O", "DC-JBE-O", "DC-BE-I-HO", "DC-BE-I", "AA-2", "DC-AA-2", "DC-BA-2", "AE-O-HO", "DC-AE-HO", "DC-O-HO", "AE-O", "DC-AE-O", "DC-O",
		"BE-O", "BE-O-HO", "JBE-O", "JBE-O-HO", "K", "JAE-O", "JAE-O-HO", "AE-O-HO", "AE-O", "DC-AE-O", "DC-AE-HO", "DC-JAE-O-HO", "DC-JAE-O", "DC-JBE-O-HO", "DC-JBE-O", "DC-O-HO", "DC-O",
	},
		"A", "B", "C", "D", "E", "F", "G", "H", "I", "J", "K", HavePassed(),
	),

	// Bug reported in #1198
	Entry("bug reported in #1198 - probably due to attempts to ensure deterministic order", true, func() {
		Describe("outer", func() { // the only non-Ordered Describe
			OrderedRun("a")
			OrderedRun("b")
			OrderedRun("c")
		})
	}, []string{"a1", "a2", "a3", "a4", "a5", "b1", "b2", "b3", "b4", "b5", "c1", "c2", "c3", "c4", "c5"}),
)

// OrderedRun creates a sequence of tests, all are intended to be Ordered - this is the reproducer provided in #1198
func OrderedRun(description string) {
	Describe(description, Ordered, func() {
		It(fmt.Sprint(description, "1"), func() {
			rt.Run(description + "1")
		})

		Sub2(description)
		Sub3(description)

		Describe("inner", func() {
			Sub4(description)
		})
	})
}

func Sub2(description string) {
	It(fmt.Sprint(description, "2"), func() {
		rt.Run(description + "2")
	})
}

func Sub3(description string) {
	It(fmt.Sprint(description, "3"), func() {
		rt.Run(description + "3")
	})
}

func Sub4(description string) {
	Describe("deeply nested 1", func() {
		It(fmt.Sprint(description, "4"), func() {
			rt.Run(description + "4")
		})
	})

	Describe("deeply nested 2", func() {
		It(fmt.Sprint(description, "5"), func() {
			rt.Run(description + "5")
		})
	})
}
