package internal_integration_test

import (
	"context"
	"errors"
	"time"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/internal/interrupt_handler"
	. "github.com/onsi/ginkgo/v2/internal/test_helpers"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
)

var _ = Describe("Deferring from a node Ginkgo has abandoned", func() {
	var release, lateDone chan struct{}

	awaitLate := func() {
		close(release)
		select {
		case <-lateDone:
		case <-time.After(5 * time.Second):
		}
	}

	BeforeEach(func() {
		release, lateDone = make(chan struct{}), make(chan struct{})
	})

	warnings := func() []string {
		messages := []string{}
		for _, pr := range reporter.ProgressReports {
			if pr.CurrentNodeType == types.NodeTypeInvalid {
				messages = append(messages, pr.Message)
			}
		}
		return messages
	}

	Context("when an interrupted BeforeSuite calls DeferCleanup while a cleanup node runs", func() {
		BeforeEach(func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				BeforeSuite(func() {
					rt.Run("before-suite")
					DeferCleanup(rt.T("cleanup-registered-first"))
					DeferCleanup(rt.T("cleanup-registered-second", awaitLate))
					interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
					<-release
					DeferCleanup(rt.T("late-cleanup"))
					close(lateDone)
				})
				It("A", rt.T("A"))
			})
			Ω(success).Should(BeFalse())
		})

		It("runs the late cleanup at once and still runs the cleanups registered earlier", func() {
			Ω(rt).Should(HaveTracked("before-suite", "cleanup-registered-second", "late-cleanup", "cleanup-registered-first"))
			Ω(reporter.Did.FindByLeafNodeType(types.NodeTypeBeforeSuite)).Should(HaveBeenInterrupted(interrupt_handler.InterruptCauseSignal))
			Ω(reporter.Did.WithLeafNodeType(types.NodeTypeCleanupAfterSuite)).Should(HaveEach(HavePassed()))
		})

		It("warns, naming the call site and the abandoned node, in the output and in the report of the node that was running", func() {
			Ω(warnings()).Should(HaveLen(1))
			Ω(warnings()[0]).Should(ContainSubstring("DeferCleanup was called at "))
			Ω(warnings()[0]).Should(ContainSubstring("abandoned_node_test.go:"))
			Ω(warnings()[0]).Should(ContainSubstring("by a node Ginkgo has abandoned"))
			Ω(warnings()[0]).Should(ContainSubstring("[BeforeSuite]{{/}} at"))
			Ω(warnings()[0]).Should(ContainSubstring("The callback succeeded."))

			var reports []types.ProgressReport
			for _, report := range reporter.Did.WithLeafNodeType(types.NodeTypeCleanupAfterSuite) {
				reports = append(reports, report.ProgressReports...)
			}
			Ω(reports).Should(ContainElement(HaveField("Message", warnings()[0])))
		})
	})

	Context("when a goroutine spawned by an interrupted BeforeSuite calls DeferCleanup while a cleanup node runs", func() {
		BeforeEach(func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				BeforeSuite(func() {
					rt.Run("before-suite")
					DeferCleanup(rt.T("cleanup-registered-first"))
					DeferCleanup(rt.T("cleanup-registered-second", awaitLate))
					go func() {
						<-release
						DeferCleanup(rt.T("late-cleanup"))
						close(lateDone)
					}()
					interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
					select {}
				})
				It("A", rt.T("A"))
			})
			Ω(success).Should(BeFalse())
		})

		It("runs the late cleanup at once instead of exiting, and warns", func() {
			Ω(rt).Should(HaveTracked("before-suite", "cleanup-registered-second", "late-cleanup", "cleanup-registered-first"))
			Ω(warnings()).Should(HaveLen(1))
			Ω(warnings()[0]).Should(ContainSubstring("where it can't be registered, while a node Ginkgo has abandoned is still running"))
			Ω(warnings()[0]).Should(ContainSubstring("The callback succeeded."))
		})
	})

	Context("when a timed-out spec calls DeferCleanup while another spec runs", func() {
		var lateCleanupErr error
		var lateCleanup func(SpecContext) error
		var lateCleanupDecorators []any
		BeforeEach(func() {
			lateCleanupErr, lateCleanupDecorators = nil, nil
			lateCleanup = func(ctx SpecContext) error {
				rt.RunWithData("late-cleanup", "ctx-err", ctx.Err())
				return lateCleanupErr
			}
		})

		JustBeforeEach(func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Describe("container", func() {
					It("A", func(ctx SpecContext) {
						rt.Run("A")
						<-release
						DeferCleanup(append([]any{lateCleanup}, lateCleanupDecorators...)...)
						close(lateDone)
					}, NodeTimeout(50*time.Millisecond), GracePeriod(10*time.Millisecond))
					It("B", func() {
						rt.Run("B")
						awaitLate()
						rt.Run("B-end")
					})
				})
			})
			Ω(success).Should(BeFalse())
		})

		It("runs the cleanup at once, with a live context, instead of attaching it to the other spec", func() {
			Ω(rt).Should(HaveTracked("A", "B", "late-cleanup", "B-end"))
			Ω(rt.DataFor("late-cleanup")).Should(HaveKeyWithValue("ctx-err", BeNil()))
			Ω(reporter.Did.Find("A")).Should(HaveTimedOut())
			Ω(reporter.Did.Find("B")).Should(HavePassed())
		})

		It("warns in the report of the spec that was running", func() {
			Ω(warnings()).Should(HaveLen(1))
			Ω(warnings()[0]).Should(ContainSubstring("[It]{{/}} at"))
			Ω(reporter.Did.Find("B").ProgressReports).Should(ContainElement(HaveField("Message", warnings()[0])))
		})

		Context("and the cleanup fails", func() {
			BeforeEach(func() {
				lateCleanupErr = errors.New("boom")
			})

			It("reports the failure in the warning, not as a failure of the spec that was running", func() {
				Ω(rt).Should(HaveTracked("A", "B", "late-cleanup", "B-end"))
				Ω(reporter.Did.Find("B")).Should(HavePassed())
				Ω(warnings()).Should(HaveLen(1))
				Ω(warnings()[0]).Should(ContainSubstring("The callback failed:{{/}} DeferCleanup callback returned error: boom"))
			})
		})

		Context("and the cleanup panics", func() {
			BeforeEach(func() {
				lateCleanup = func(ctx SpecContext) error {
					rt.Run("late-cleanup")
					panic("bam")
				}
			})

			It("reports the panic in the warning, not as a failure of the spec that was running", func() {
				Ω(rt).Should(HaveTracked("A", "B", "late-cleanup", "B-end"))
				Ω(reporter.Did.Find("B")).Should(HavePassed())
				Ω(warnings()).Should(HaveLen(1))
				Ω(warnings()[0]).Should(ContainSubstring("The callback panicked:{{/}} Test Panicked"))
				Ω(warnings()[0]).Should(ContainSubstring("bam"))
			})
		})

		Context("and the cleanup calls Fail", func() {
			BeforeEach(func() {
				lateCleanup = func(ctx SpecContext) error {
					rt.Run("late-cleanup")
					Fail("nope")
					return nil
				}
			})

			It("reports the failure in the warning, not as a failure of the spec that was running", func() {
				Ω(rt).Should(HaveTracked("A", "B", "late-cleanup", "B-end"))
				Ω(reporter.Did.Find("B")).Should(HavePassed())
				Ω(warnings()).Should(HaveLen(1))
				Ω(warnings()[0]).Should(ContainSubstring("The callback failed:{{/}} nope"))
			})
		})

		Context("and the cleanup has a NodeTimeout", func() {
			BeforeEach(func() {
				lateCleanup = func(ctx SpecContext) error {
					<-ctx.Done()
					rt.RunWithData("late-cleanup", "cause", context.Cause(ctx).Error())
					return nil
				}
				lateCleanupDecorators = []any{NodeTimeout(100 * time.Millisecond)}
			})

			It("cancels the cleanup's context when the NodeTimeout elapses", func() {
				Ω(rt).Should(HaveTracked("A", "B", "late-cleanup", "B-end"))
				Ω(rt.DataFor("late-cleanup")).Should(HaveKeyWithValue("cause", "DeferCleanup callback timeout occurred"))
			})
		})
	})

	Context("when a timed-out spec calls DeferOnFailure while another spec runs", func() {
		BeforeEach(func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Describe("container", func() {
					It("A", func(ctx SpecContext) {
						rt.Run("A")
						<-release
						DeferOnFailure(rt.T("late-on-failure"))
						close(lateDone)
					}, NodeTimeout(50*time.Millisecond), GracePeriod(10*time.Millisecond))
					It("B", func() {
						rt.Run("B")
						awaitLate()
						rt.Run("B-end")
					})
				})
			})
			Ω(success).Should(BeFalse())
		})

		It("runs the callback at once, instead of attaching it to the other spec, and warns", func() {
			Ω(rt).Should(HaveTracked("A", "B", "late-on-failure", "B-end"))
			Ω(reporter.Did.Find("B")).Should(HavePassed())
			Ω(warnings()).Should(HaveLen(1))
			Ω(warnings()[0]).Should(ContainSubstring("DeferOnFailure was called at"))
			Ω(warnings()[0]).Should(ContainSubstring("by a node Ginkgo has abandoned"))
		})
	})
})
