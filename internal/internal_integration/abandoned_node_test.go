package internal_integration_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/internal"
	"github.com/onsi/ginkgo/v2/internal/global"
	"github.com/onsi/ginkgo/v2/internal/interrupt_handler"
	. "github.com/onsi/ginkgo/v2/internal/test_helpers"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
)

func recurseThenRun(depth int, f func()) int {
	if depth == 0 {
		f()
		return 0
	}
	return recurseThenRun(depth-1, f) + 1
}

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
			rt, release, lateDone, interruptHandler := rt, release, lateDone, interruptHandler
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

		It("queues the late cleanup and runs it after the cleanups registered earlier", func() {
			Ω(rt).Should(HaveTracked("before-suite", "cleanup-registered-second", "cleanup-registered-first", "late-cleanup"))
			Ω(reporter.Did.FindByLeafNodeType(types.NodeTypeBeforeSuite)).Should(HaveBeenInterrupted(interrupt_handler.InterruptCauseSignal))
			Ω(reporter.Did.WithLeafNodeType(types.NodeTypeCleanupAfterSuite)).Should(HaveLen(2))
			Ω(reporter.Did.WithLeafNodeType(types.NodeTypeCleanupAfterSuite)).Should(HaveEach(HavePassed()))
		})

		It("warns, naming the call site and the abandoned node, in the output and in the report of the node that was running", func() {
			Ω(warnings()).Should(HaveLen(2))
			Ω(warnings()[0]).Should(ContainSubstring("DeferCleanup was called at "))
			Ω(warnings()[0]).Should(ContainSubstring("abandoned_node_test.go:"))
			Ω(warnings()[0]).Should(ContainSubstring("by a node Ginkgo has abandoned"))
			Ω(warnings()[0]).Should(ContainSubstring("[BeforeSuite]{{/}} at"))
			Ω(warnings()[0]).Should(ContainSubstring("Ginkgo will run the callback at the end of the suite"))
			Ω(warnings()[0]).ShouldNot(ContainSubstring("The callback succeeded."))
			Ω(warnings()[1]).Should(ContainSubstring("ran at the end of the suite"))
			Ω(warnings()[1]).Should(ContainSubstring("abandoned_node_test.go:"))
			Ω(warnings()[1]).Should(ContainSubstring("[BeforeSuite]{{/}} at"))
			Ω(warnings()[1]).Should(ContainSubstring("The callback succeeded."))

			var reports []types.ProgressReport
			for _, report := range reporter.Did.WithLeafNodeType(types.NodeTypeCleanupAfterSuite) {
				reports = append(reports, report.ProgressReports...)
			}
			Ω(reports).Should(ContainElement(HaveField("Message", warnings()[0])))
		})
	})

	Context("when a goroutine spawned by an interrupted BeforeSuite calls DeferCleanup while a cleanup node runs", func() {
		BeforeEach(func() {
			rt, release, lateDone, interruptHandler := rt, release, lateDone, interruptHandler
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

		It("takes the call to come from the BeforeSuite, queues the late cleanup and warns", func() {
			Ω(rt).Should(HaveTracked("before-suite", "cleanup-registered-second", "cleanup-registered-first", "late-cleanup"))
			Ω(warnings()).Should(HaveLen(2))
			Ω(warnings()[0]).Should(ContainSubstring("by a node Ginkgo has abandoned"))
			Ω(warnings()[0]).Should(ContainSubstring("[BeforeSuite]{{/}} at"))
			Ω(warnings()[1]).Should(ContainSubstring("[BeforeSuite]{{/}} at"))
			Ω(warnings()[1]).Should(ContainSubstring("The callback succeeded."))
		})
	})

	Context("when the suite is interrupted again before the queued cleanup runs", func() {
		BeforeEach(func() {
			rt, release, lateDone, interruptHandler := rt, release, lateDone, interruptHandler
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				BeforeSuite(func() {
					rt.Run("before-suite")
					DeferCleanup(func() {
						rt.Run("cleanup")
						awaitLate()
						interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
					})
					interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
					<-release
					DeferCleanup(rt.T("late-cleanup"))
					close(lateDone)
				})
				It("A", rt.T("A"))
			})
			Ω(success).Should(BeFalse())
		})

		It("doesn't run it, and says that it didn't because of the second interrupt", func() {
			Ω(rt).Should(HaveTracked("before-suite", "cleanup"))
			Ω(warnings()).Should(HaveLen(2))
			Ω(warnings()[1]).Should(ContainSubstring("by a node Ginkgo had abandoned was not run because the suite was interrupted again"))
			Ω(warnings()[1]).ShouldNot(ContainSubstring("ran at the end of the suite"))
		})
	})

	Context("when a goroutine two levels below an interrupted BeforeSuite calls DeferCleanup while a cleanup node runs", func() {
		BeforeEach(func() {
			rt, release, lateDone, interruptHandler := rt, release, lateDone, interruptHandler
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				BeforeSuite(func() {
					rt.Run("before-suite")
					DeferCleanup(rt.T("cleanup-registered-first"))
					DeferCleanup(rt.T("cleanup-registered-second", awaitLate))
					go func() {
						go func() {
							<-release
							DeferCleanup(rt.T("late-cleanup"))
							close(lateDone)
						}()
					}()
					interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
					select {}
				})
				It("A", rt.T("A"))
			})
			Ω(success).Should(BeFalse())
		})

		It("queues the late cleanup instead of exiting, and warns", func() {
			Ω(rt).Should(HaveTracked("before-suite", "cleanup-registered-second", "cleanup-registered-first", "late-cleanup"))
			Ω(warnings()).Should(HaveLen(2))
			Ω(warnings()[0]).Should(ContainSubstring("where it can't be registered, while a node Ginkgo has abandoned is still running"))
			Ω(warnings()[1]).Should(ContainSubstring("while a node Ginkgo had abandoned was still running ran at the end of the suite"))
			Ω(warnings()[1]).Should(ContainSubstring("The callback succeeded."))
		})
	})

	Context("when a goroutine spawned by a timed-out spec calls DeferCleanup while another spec runs", func() {
		BeforeEach(func() {
			rt, release, lateDone := rt, release, lateDone
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Describe("container", func() {
					It("A", func(_ SpecContext) {
						rt.Run("A")
						go func() {
							<-release
							DeferCleanup(rt.T("late-cleanup"))
							close(lateDone)
						}()
						<-release
						<-lateDone
					}, NodeTimeout(50*time.Millisecond), GracePeriod(10*time.Millisecond))
					It("B", func() {
						rt.Run("B")
						awaitLate()
						rt.Run("B-end")
					})
					It("C", rt.T("C"))
				})
			})
			Ω(success).Should(BeFalse())
		})

		It("takes the call to come from the abandoned spec and queues the cleanup instead of attaching it to the other spec", func() {
			Ω(rt).Should(HaveTracked("A", "B", "B-end", "C", "late-cleanup"))
			Ω(reporter.Did.Find("B")).Should(HavePassed())
			Ω(warnings()).Should(HaveLen(2))
			Ω(warnings()[0]).Should(ContainSubstring("by a node Ginkgo has abandoned"))
			Ω(reporter.Did.Find("B").ProgressReports).Should(ContainElement(HaveField("Message", warnings()[0])))
		})
	})

	Context("when Ginkgo has abandoned a node and the node running now misuses DeferCleanup", func() {
		var errs map[string]error
		BeforeEach(func() {
			errs = map[string]error{}
			var lock sync.Mutex
			push := func(key string) {
				node, errors := internal.NewCleanupNode(&types.DeprecationTracker{}, nil, cl, func() {})
				Ω(errors).Should(BeEmpty())
				err := global.Suite.PushNode(node)
				lock.Lock()
				errs[key] = err
				lock.Unlock()
			}
			release := release
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Describe("container", func() {
					It("A", func(_ SpecContext) {
						<-release
					}, NodeTimeout(50*time.Millisecond), GracePeriod(10*time.Millisecond))
					It("B", func() {
						DeferCleanup(func() {
							push("in-cleanup")
							done := make(chan struct{})
							go func() {
								push("in-cleanup-goroutine")
								close(done)
							}()
							<-done
						})
					})
					ReportAfterEach(func(report SpecReport) {
						if report.LeafNodeText == "B" {
							push("in-report-after-each")
						}
					})
				})
			})
			close(release)
			Ω(success).Should(BeFalse())
		})

		It("still errors, as it would had nothing been abandoned", func() {
			Ω(errs).Should(HaveKeyWithValue("in-cleanup", MatchError(types.GinkgoErrors.PushingCleanupInCleanupNode(cl))))
			Ω(errs).Should(HaveKeyWithValue("in-cleanup-goroutine", MatchError(types.GinkgoErrors.PushingCleanupInCleanupNode(cl))))
			Ω(errs).Should(HaveKeyWithValue("in-report-after-each", MatchError(types.GinkgoErrors.PushingCleanupInReportingNode(cl, types.NodeTypeReportAfterEach))))
			Ω(warnings()).Should(BeEmpty())
		})
	})

	Context("when a late callback that runs at once starts a goroutine that fails", func() {
		BeforeEach(func() {
			rt, release, lateDone := rt, release, lateDone
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Describe("container", func() {
					It("A", func(_ SpecContext) {
						<-release
						DeferOnFailure(func() {
							done := make(chan struct{})
							go func() {
								defer GinkgoRecover()
								defer close(done)
								Fail("from the callback's goroutine")
							}()
							<-done
						})
						close(lateDone)
					}, NodeTimeout(50*time.Millisecond), GracePeriod(10*time.Millisecond))
					It("B", func() {
						awaitLate()
						rt.Run("B-end")
					})
				})
			})
			Ω(success).Should(BeFalse())
		})

		It("reports the failure in the warning, not as a failure of the spec that was running", func() {
			Ω(rt).Should(HaveTracked("B-end"))
			Ω(reporter.Did.Find("B")).Should(HavePassed())
			Ω(warnings()).Should(HaveLen(1))
			Ω(warnings()[0]).Should(ContainSubstring("The callback failed:{{/}} from the callback's goroutine"))
		})
	})

	Context("when a node Ginkgo has abandoned calls DeferCleanup over and over while specs run", func() {
		const lateCalls, specs = 1000, 200
		BeforeEach(func() {
			release, lateDone := release, lateDone
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Describe("container", func() {
					It("A", func(_ SpecContext) {
						<-release
						for range lateCalls {
							DeferCleanup(func() {})
						}
						close(lateDone)
					}, NodeTimeout(50*time.Millisecond), GracePeriod(10*time.Millisecond))
					It("releases A", func() {
						close(release)
					})
					for i := range specs {
						It(fmt.Sprintf("spec %d", i), func() {})
					}
					It("waits for A", func() {
						<-lateDone
					})
				})
			})
			Ω(success).Should(BeFalse())
		})

		It("reports every spec and every late call without a data race", func() {
			Ω(reporter.Did.WithLeafNodeType(types.NodeTypeIt)).Should(HaveLen(specs + 3))
			Ω(warnings()).Should(HaveLen(2 * lateCalls))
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
			rt, release, lateDone := rt, release, lateDone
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

		It("runs the cleanup at the end of the suite, with a live context, instead of attaching it to the other spec", func() {
			Ω(rt).Should(HaveTracked("A", "B", "B-end", "late-cleanup"))
			Ω(rt.DataFor("late-cleanup")).Should(HaveKeyWithValue("ctx-err", BeNil()))
			Ω(reporter.Did.Find("A")).Should(HaveTimedOut())
			Ω(reporter.Did.Find("B")).Should(HavePassed())
		})

		It("warns in the report of the spec that was running, and again when the cleanup has run", func() {
			Ω(warnings()).Should(HaveLen(2))
			Ω(warnings()[0]).Should(ContainSubstring("[It]{{/}} at"))
			Ω(reporter.Did.Find("B").ProgressReports).Should(ContainElement(HaveField("Message", warnings()[0])))
			Ω(warnings()[1]).Should(ContainSubstring("ran at the end of the suite"))
			Ω(warnings()[1]).Should(ContainSubstring("The callback succeeded."))
		})

		Context("and the cleanup fails", func() {
			BeforeEach(func() {
				lateCleanupErr = errors.New("boom")
			})

			It("reports the failure in the warning, not as a failure of the spec that was running", func() {
				Ω(rt).Should(HaveTracked("A", "B", "B-end", "late-cleanup"))
				Ω(reporter.Did.Find("B")).Should(HavePassed())
				Ω(warnings()).Should(HaveLen(2))
				Ω(warnings()[1]).Should(ContainSubstring("The callback failed:{{/}} DeferCleanup callback returned error: boom"))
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
				Ω(rt).Should(HaveTracked("A", "B", "B-end", "late-cleanup"))
				Ω(reporter.Did.Find("B")).Should(HavePassed())
				Ω(warnings()).Should(HaveLen(2))
				Ω(warnings()[1]).Should(ContainSubstring("The callback panicked:{{/}} Test Panicked"))
				Ω(warnings()[1]).Should(ContainSubstring("bam"))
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
				Ω(rt).Should(HaveTracked("A", "B", "B-end", "late-cleanup"))
				Ω(reporter.Did.Find("B")).Should(HavePassed())
				Ω(warnings()).Should(HaveLen(2))
				Ω(warnings()[1]).Should(ContainSubstring("The callback failed:{{/}} nope"))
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
				Ω(rt).Should(HaveTracked("A", "B", "B-end", "late-cleanup"))
				Ω(rt.DataFor("late-cleanup")).Should(HaveKeyWithValue("cause", "node timeout occurred"))
				Ω(warnings()[1]).Should(ContainSubstring("The callback timedout:{{/}} A node timeout occurred"))
			})
		})
	})

	Context("when a timed-out spec calls DeferOnFailure while another spec runs", func() {
		BeforeEach(func() {
			rt, release, lateDone := rt, release, lateDone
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
			Ω(warnings()[0]).Should(ContainSubstring("Ginkgo ran the callback right away"))
			Ω(warnings()[0]).Should(ContainSubstring("The callback succeeded."))
		})
	})

	Context("when a timed-out spec calls GinkgoT() helpers that register their cleanup before they act", func() {
		const envKey = "GINKGO_ABANDONED_NODE_TEST_ENV"
		var dir string
		var ctx context.Context

		BeforeEach(func() {
			dir, ctx = "", nil
			Ω(os.Unsetenv(envKey)).Should(Succeed())
			DeferCleanup(os.Unsetenv, envKey)
			check := func(text string) {
				_, statErr := os.Stat(dir)
				rt.RunWithData(text, "dir-err", statErr, "env", os.Getenv(envKey), "ctx-err", ctx.Err())
			}
			rt, release, lateDone := rt, release, lateDone
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Describe("container", func() {
					It("A", func(_ SpecContext) {
						rt.Run("A")
						<-release
						dir = GinkgoT().TempDir()
						GinkgoT().Setenv(envKey, "late")
						ctx = GinkgoT().Context()
						close(lateDone)
					}, NodeTimeout(50*time.Millisecond), GracePeriod(10*time.Millisecond))
					It("B", func() {
						awaitLate()
						check("B")
					})
					It("C", func() {
						check("C")
					})
				})
			})
			Ω(success).Should(BeFalse())
		})

		It("keeps what they set up until the end of the suite, and cleans it up then", func() {
			Ω(rt).Should(HaveTracked("A", "B", "C"))
			for _, spec := range []string{"B", "C"} {
				Ω(rt.DataFor(spec)).Should(HaveKeyWithValue("dir-err", BeNil()), spec)
				Ω(rt.DataFor(spec)).Should(HaveKeyWithValue("env", "late"), spec)
				Ω(rt.DataFor(spec)).Should(HaveKeyWithValue("ctx-err", BeNil()), spec)
			}
			Ω(reporter.Did.Find("B")).Should(HavePassed())
			Ω(reporter.Did.Find("C")).Should(HavePassed())

			Ω(dir).ShouldNot(BeAnExistingFile())
			_, set := os.LookupEnv(envKey)
			Ω(set).Should(BeFalse())
			Ω(ctx.Err()).Should(MatchError(context.Canceled))
			Ω(warnings()).Should(HaveLen(6))
		})
	})

	Context("when a node Ginkgo has abandoned calls DeferCleanup after the queue has run", func() {
		BeforeEach(func() {
			rt, release, lateDone := rt, release, lateDone
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				It("A", func(_ SpecContext) {
					rt.Run("A")
					<-release
					DeferCleanup(rt.T("late-cleanup"))
					close(lateDone)
				}, NodeTimeout(50*time.Millisecond), GracePeriod(10*time.Millisecond))
				ReportAfterSuite("report", func(_ Report) {
					rt.Run("report")
					awaitLate()
					rt.Run("report-end")
				})
			})
			Ω(success).Should(BeFalse())
		})

		It("runs the cleanup at once, and warns", func() {
			Ω(rt).Should(HaveTracked("A", "report", "late-cleanup", "report-end"))
			Ω(reporter.Did.Find("report")).Should(HavePassed())
			Ω(warnings()).Should(ContainElement(SatisfyAll(
				ContainSubstring("DeferCleanup was called at"),
				ContainSubstring("Ginkgo ran the callback right away"),
				ContainSubstring("The callback succeeded."),
			)))
		})
	})

	Describe("waiting at the end of the suite", func() {
		var stuck chan struct{}
		BeforeEach(func() {
			stuck = make(chan struct{})
			DeferCleanup(func() { close(stuck) })
		})

		Context("when a node Ginkgo has abandoned is still running", func() {
			var elapsed time.Duration
			BeforeEach(func() {
				start := time.Now()
				rt := rt
				success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
					It("A", func(_ SpecContext) {
						rt.Run("A")
						time.Sleep(500 * time.Millisecond)
						DeferCleanup(rt.T("late-cleanup"))
						rt.Run("A-end")
					}, NodeTimeout(50*time.Millisecond), GracePeriod(300*time.Millisecond))
				})
				elapsed = time.Since(start)
				Ω(success).Should(BeFalse())
			})

			It("waits, up to the node's grace period, for it to finish, so that a DeferCleanup it calls still runs", func() {
				Ω(rt).Should(HaveTracked("A", "A-end", "late-cleanup"))
				Ω(elapsed).Should(BeElapsedAround(500*time.Millisecond, 0))
				Ω(warnings()).ShouldNot(ContainElement(ContainSubstring("Waiting up to")))
			})
		})

		Context("when the wait may last a second or more", func() {
			BeforeEach(func() {
				rt := rt
				success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
					It("A", func(_ SpecContext) {
						rt.Run("A")
						time.Sleep(1200 * time.Millisecond)
					}, NodeTimeout(50*time.Millisecond), GracePeriod(time.Second))
				})
				Ω(success).Should(BeFalse())
			})

			It("says why it waits", func() {
				Ω(warnings()).Should(HaveLen(1))
				Ω(warnings()[0]).Should(ContainSubstring("Waiting up to"))
				Ω(warnings()[0]).Should(ContainSubstring("1 node(s) that did not exit after a timeout or an interrupt are still running in the background"))
			})
		})

		Context("when a node Ginkgo has abandoned never finishes", func() {
			var elapsed time.Duration
			BeforeEach(func() {
				start := time.Now()
				rt, stuck := rt, stuck
				success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
					It("A", func(_ SpecContext) {
						rt.Run("A")
						<-stuck
					}, NodeTimeout(50*time.Millisecond), GracePeriod(200*time.Millisecond))
					Describe("container", func() {
						BeforeEach(func() {
							rt.Run("B-before")
							<-stuck
						})
						It("B", func(_ SpecContext) {
							rt.Run("B")
						}, SpecTimeout(50*time.Millisecond))
					})
				})
				elapsed = time.Since(start)
				Ω(success).Should(BeFalse())
			})

			It("waits no longer than the node's grace period, and not at all for a node without a context", func() {
				Ω(rt).Should(HaveTracked("A", "B-before"))
				Ω(elapsed).Should(BeElapsedAround(250*time.Millisecond+50*time.Millisecond+200*time.Millisecond, 0))
			})
		})

		Context("when the suite was interrupted", func() {
			var elapsed time.Duration
			BeforeEach(func() {
				start := time.Now()
				rt, interruptHandler, stuck := rt, interruptHandler, stuck
				success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
					It("A", func(_ SpecContext) {
						rt.Run("A")
						<-stuck
					}, NodeTimeout(50*time.Millisecond), GracePeriod(400*time.Millisecond))
					It("B", func() {
						rt.Run("B")
						interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
						<-stuck
					})
				})
				elapsed = time.Since(start)
				Ω(success).Should(BeFalse())
			})

			It("doesn't wait, as the nodes had their grace period at the interrupt", func() {
				Ω(rt).Should(HaveTracked("A", "B"))
				Ω(elapsed).Should(BeElapsedAround(450*time.Millisecond, 0))
			})
		})

		Context("when the suite's timeout has passed", func() {
			var elapsed time.Duration
			BeforeEach(func() {
				conf.Timeout = 100 * time.Millisecond
				start := time.Now()
				rt, stuck := rt, stuck
				success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
					It("A", func(_ SpecContext) {
						rt.Run("A")
						<-stuck
					}, GracePeriod(500*time.Millisecond))
				})
				elapsed = time.Since(start)
				Ω(success).Should(BeFalse())
			})

			It("doesn't wait", func() {
				Ω(rt).Should(HaveTracked("A"))
				Ω(reporter.Did.Find("A")).Should(HaveTimedOut("A suite timeout occurred"))
				Ω(elapsed).Should(BeElapsedAround(600*time.Millisecond, 0))
			})
		})

		Context("when the suite's timeout comes before the node's grace period ends", func() {
			var elapsed time.Duration
			BeforeEach(func() {
				conf.Timeout = 800 * time.Millisecond
				start := time.Now()
				rt, stuck := rt, stuck
				success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
					It("A", func(_ SpecContext) {
						rt.Run("A")
						<-stuck
					}, NodeTimeout(50*time.Millisecond), GracePeriod(600*time.Millisecond))
				})
				elapsed = time.Since(start)
				Ω(success).Should(BeFalse())
			})

			It("waits only until the suite's timeout", func() {
				Ω(rt).Should(HaveTracked("A"))
				Ω(elapsed).Should(BeElapsedAround(800*time.Millisecond, 0))
			})
		})

		Context("when the suite is interrupted while it waits", func() {
			var elapsed time.Duration
			BeforeEach(func() {
				rt, release, interruptHandler, stuck := rt, release, interruptHandler, stuck
				started := make(chan struct{})
				start := time.Now()
				success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
					It("A", func(_ SpecContext) {
						rt.Run("A")
						<-release
						DeferCleanup(func() {
							close(started)
							<-stuck
						})
					}, NodeTimeout(50*time.Millisecond), GracePeriod(10*time.Millisecond))
					ReportAfterSuite("report", func(_ Report) {
						close(release)
						<-started
						go func() {
							time.Sleep(300 * time.Millisecond)
							interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
						}()
					})
				})
				elapsed = time.Since(start)
				Ω(success).Should(BeFalse())
			})

			It("stops waiting", func() {
				Ω(elapsed).Should(BeElapsedAround(360*time.Millisecond, 0))
			})
		})

		Context("when a late callback that runs at once is still running before the suite ends", func() {
			BeforeEach(func() {
				started := make(chan struct{})
				rt, release := rt, release
				success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
					It("A", func(_ SpecContext) {
						rt.Run("A")
						<-release
						DeferCleanup(func() {
							close(started)
							time.Sleep(200 * time.Millisecond)
							rt.Run("late-cleanup-end")
						})
					}, NodeTimeout(50*time.Millisecond), GracePeriod(10*time.Millisecond))
					ReportAfterSuite("report", func(_ Report) {
						close(release)
						<-started
						rt.Run("report-end")
					})
				})
				Ω(success).Should(BeFalse())
			})

			It("waits for it before the suite ends", func() {
				Ω(rt).Should(HaveTracked("A", "report-end", "late-cleanup-end"))
			})
		})
	})

	Context("when a node Ginkgo has abandoned returns while another spec runs", func() {
		BeforeEach(func() {
			aReturning := make(chan struct{})
			rt, release := rt, release
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Describe("container", func() {
					It("A", func(_ SpecContext) {
						rt.Run("A")
						<-release
						close(aReturning)
						Fail("A failed after Ginkgo abandoned it")
					}, NodeTimeout(50*time.Millisecond), GracePeriod(10*time.Millisecond))
					It("B", func() {
						rt.Run("B")
						done := make(chan struct{})
						go func() {
							defer GinkgoRecover()
							defer close(done)
							Fail("B failed")
						}()
						<-done
						close(release)
						<-aReturning
						time.Sleep(100 * time.Millisecond)
						rt.Run("B-end")
					})
				})
			})
			Ω(success).Should(BeFalse())
		})

		It("leaves the failure the other spec recorded alone, and doesn't add its own", func() {
			Ω(rt).Should(HaveTracked("A", "B", "B-end"))
			Ω(reporter.Did.Find("A")).Should(HaveTimedOut())
			Ω(reporter.Did.Find("B")).Should(HaveFailed("B failed"))
			Ω(reporter.Did.Find("B").AdditionalFailures).Should(BeEmpty())
		})

		It("reports the abandoned node's failure as a warning in the other spec's report", func() {
			Ω(warnings()).Should(HaveLen(1))
			Ω(warnings()[0]).Should(HavePrefix("{{bold}}{{orange}}A failure that a node Ginkgo abandoned recorded after it moved on:{{/}} {{red}}A failed after Ginkgo abandoned it{{/}}"))
			Ω(reporter.Did.Find("B").ProgressReports).Should(ContainElement(HaveField("Message", warnings()[0])))
		})
	})

	Context("when a goroutine started by a timed-out spec calls Fail while another spec runs", func() {
		BeforeEach(func() {
			rt, release := rt, release
			x, failed := make(chan struct{}), make(chan struct{})
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Describe("container", func() {
					It("A", func(_ SpecContext) {
						rt.Run("A")
						go func() {
							defer close(failed)
							defer GinkgoRecover()
							<-x
							Fail("late")
						}()
						<-release
					}, NodeTimeout(50*time.Millisecond), GracePeriod(10*time.Millisecond))
					It("B", func() {
						rt.Run("B")
						close(x)
						<-failed
						rt.Run("B-end")
					})
				})
			})
			close(release)
			Ω(success).Should(BeFalse())
		})

		It("doesn't fail the spec that is running, and warns in its report", func() {
			Ω(rt).Should(HaveTracked("A", "B", "B-end"))
			Ω(reporter.Did.Find("A")).Should(HaveTimedOut())
			Ω(reporter.Did.Find("B")).Should(HavePassed())
			Ω(warnings()).Should(HaveLen(1))
			Ω(warnings()[0]).Should(HavePrefix("{{bold}}{{orange}}A failure that a node Ginkgo abandoned recorded after it moved on:{{/}} {{red}}late{{/}}"))
			Ω(warnings()[0]).Should(ContainSubstring("[It]{{/}} at"))
			Ω(warnings()[0]).Should(ContainSubstring("abandoned_node_test.go:"))
			Ω(reporter.Did.Find("B").ProgressReports).Should(ContainElement(HaveField("Message", warnings()[0])))
		})
	})

	Context("when a node Ginkgo has abandoned is so deep in recursion that the runtime elides frames from its stack, and fails late", func() {
		BeforeEach(func() {
			rt := rt
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Describe("container", func() {
					It("A", func(_ SpecContext) {
						rt.Run("A")
						recurseThenRun(300, func() {
							defer GinkgoRecover()
							time.Sleep(400 * time.Millisecond)
							Fail("deep late fail")
						})
					}, NodeTimeout(100*time.Millisecond), GracePeriod(50*time.Millisecond))
					It("B", func() {
						rt.Run("B")
						time.Sleep(700 * time.Millisecond)
					})
				})
			})
			Ω(success).Should(BeFalse())
		})

		It("doesn't fail the spec that is running", func() {
			Ω(rt).Should(HaveTracked("A", "B"))
			Ω(reporter.Did.Find("A")).Should(HaveTimedOut())
			Ω(reporter.Did.Find("B")).Should(HavePassed())
		})
	})

	Context("when Ginkgo has abandoned a node and reports progress on the node running now", func() {
		BeforeEach(func() {
			rt, release := rt, release
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Describe("container", func() {
					It("A", func(_ SpecContext) {
						rt.Run("A")
						<-release
					}, NodeTimeout(50*time.Millisecond), GracePeriod(10*time.Millisecond))
					It("B", func() {
						cl = types.NewCodeLocation(0)
						time.Sleep(200 * time.Millisecond)
					}, PollProgressAfter(50*time.Millisecond))
				})
			})
			close(release)
			Ω(success).Should(BeFalse())
		})

		It("points the progress report at the node running now, not at the abandoned one", func() {
			reports := reporter.Did.Find("B").ProgressReports
			Ω(reports).ShouldNot(BeEmpty())
			Ω(reports[0].Message).Should(ContainSubstring("Automatically polling progress"))
			Ω(reports[0].SpecGoroutine().Stack).Should(HaveHighlightedStackLine(clLine(1)))
		})
	})

	Context("when a node records a failure during its grace period and Ginkgo then abandons it", func() {
		BeforeEach(func() {
			rt, release := rt, release
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Describe("container", func() {
					It("A", func(ctx SpecContext) {
						rt.Run("A")
						<-ctx.Done()
						done := make(chan struct{})
						go func() {
							defer GinkgoRecover()
							defer close(done)
							Fail("A failed after its timeout")
						}()
						<-done
						<-release
					}, NodeTimeout(50*time.Millisecond), GracePeriod(100*time.Millisecond))
					It("B", func() {
						rt.Run("B")
						close(release)
					})
				})
			})
			Ω(success).Should(BeFalse())
		})

		It("reports the failure with the abandoned node instead of with the next spec", func() {
			Ω(rt).Should(HaveTracked("A", "B"))
			Ω(reporter.Did.Find("B")).Should(HavePassed())
			Ω(reporter.Did.Find("A")).Should(HaveTimedOut())
			Ω(reporter.Did.Find("A").Failure.AdditionalFailure).ShouldNot(BeNil())
			Ω(reporter.Did.Find("A").Failure.AdditionalFailure.State).Should(Equal(types.SpecStateFailed))
			Ω(reporter.Did.Find("A").Failure.AdditionalFailure.Failure.Message).Should(Equal("A node timeout occurred and then the following failure was recorded in the timedout node before Ginkgo abandoned it:\nA failed after its timeout"))
		})
	})
})
