package internal_integration_test

import (
	"context"
	"strconv"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/internal/interrupt_handler"
	. "github.com/onsi/ginkgo/v2/internal/test_helpers"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
)

type TimeMap struct {
	m    map[string]time.Duration
	lock *sync.Mutex
}

func NewTimeMap() *TimeMap {
	return &TimeMap{
		m:    map[string]time.Duration{},
		lock: &sync.Mutex{},
	}
}

func (tm *TimeMap) Set(key string, d time.Duration) {
	tm.lock.Lock()
	defer tm.lock.Unlock()
	tm.m[key] = d
}

func (tm *TimeMap) Get(key string) time.Duration {
	tm.lock.Lock()
	defer tm.lock.Unlock()
	return tm.m[key]
}

var _ = Describe("Interrupts and Timeouts", SpecPriority(10), func() {
	Describe("when it is interrupted in a BeforeSuite", func() {
		BeforeEach(func() {
			success, _ := RunFixture("interrupted test", func() {
				BeforeSuite(rt.T("before-suite", func() {
					interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
					time.Sleep(time.Hour)
				}))
				AfterSuite(rt.T("after-suite"))
				It("A", rt.T("A"))
				It("B", rt.T("B"))
			})
			Ω(success).Should(Equal(false))
		})

		It("runs the AfterSuite and skips all the tests", func() {
			Ω(rt).Should(HaveTracked("before-suite", "after-suite"))
			Ω(reporter.Did.FindByLeafNodeType(types.NodeTypeIt)).Should(BeZero())
		})

		It("reports the correct failure", func() {
			summary := reporter.Did.FindByLeafNodeType(types.NodeTypeBeforeSuite)
			Ω(summary.State).Should(Equal(types.SpecStateInterrupted))
			Ω(summary.Failure.Message).Should(ContainSubstring("Interrupted by User"))
			Ω(summary.Failure.ProgressReport.Message).Should(Equal("{{bold}}This is the Progress Report generated when the interrupt was received:{{/}}"))
			Ω(summary.Failure.ProgressReport.CurrentNodeType).Should(Equal(types.NodeTypeBeforeSuite))
		})

		It("emits a progress report", func() {
			Ω(reporter.ProgressReports).Should(HaveLen(1))
			pr := reporter.ProgressReports[0]
			Ω(pr.Message).Should(ContainSubstring("Interrupted by User"))
			Ω(pr.Message).Should(ContainSubstring("First interrupt received"))
			Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeBeforeSuite))
		})

		It("reports the correct statistics", func() {
			Ω(reporter.End).Should(BeASuiteSummary(false, NSpecs(2), NWillRun(2), NPassed(0), NSkipped(0), NFailed(0)))
		})

		It("reports the correct special failure reason", func() {
			Ω(reporter.End.SpecialSuiteFailureReasons).Should(ContainElement("Interrupted by User"))
		})
	})

	Describe("when aborted", func() {
		BeforeEach(func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				BeforeEach(rt.T("bef-outer"))
				Context("nested", func() {
					BeforeEach(rt.T("bef-inner"))
					It("A", rt.T("A", func() {
						interruptHandler.Interrupt(interrupt_handler.InterruptCauseAbortByOtherProcess)
						time.Sleep(time.Hour)
					}))

					It("B", rt.T("B"))
					AfterEach(rt.T("aft-inner"))
				})
				AfterEach(rt.T("aft-outer"))
			})
			Ω(success).Should(Equal(false))
		})

		It("interrupts the current spec and doesn't run any others", func() {
			Ω(rt).Should(HaveTracked("bef-outer", "bef-inner", "A", "aft-inner", "aft-outer"))
			Ω(reporter.Did.Find("A")).Should(HaveBeenInterrupted(interrupt_handler.InterruptCauseAbortByOtherProcess))
			Ω(reporter.Did.Find("B")).Should(HaveBeenSkipped())
		})

		It("does not include a progress report", func() {
			Ω(reporter.Did.Find("A").Failure.ProgressReport).Should(BeZero())
		})
	})

	Describe("when interrupted in a spec", func() {
		Context("with no SpecContext", func() {
			Context("when subsequent nodes exit right away", func() {
				BeforeEach(func() {
					success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
						BeforeEach(rt.T("bef-outer"))
						Context("nested", func() {
							BeforeEach(rt.T("bef-inner"))
							It("A", rt.T("A", func() {
								interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
								time.Sleep(time.Hour)
							}))

							It("B", rt.T("B"))
							AfterEach(rt.T("aft-inner"))
						})
						AfterEach(rt.T("aft-outer"))
					})
					Ω(success).Should(Equal(false))
				})

				It("starts cleaning up immediately and runs no other specs", func() {
					Ω(rt).Should(HaveTracked("bef-outer", "bef-inner", "A", "aft-inner", "aft-outer"))
					Ω(reporter.Did.Find("A")).Should(HaveBeenInterrupted(interrupt_handler.InterruptCauseSignal))
					Ω(reporter.Did.Find("B")).Should(HaveBeenSkipped())
				})

				It("includes a ProgressReport in the spec with a full stack trace", func() {
					Ω(reporter.Did.Find("A").Failure.ProgressReport.OtherGoroutines()).ShouldNot(BeEmpty())
				})

				It("emits a condensed ProgressReport with a shorter stack trace - note that it does not say anything about a leaked goroutine becuase the grace period is not enforced", func() {
					Ω(reporter.ProgressReports).Should(HaveLen(1))
					pr := reporter.ProgressReports[0]
					Ω(pr.Message).Should(ContainSubstring("Interrupted by User"))
					Ω(pr.Message).Should(ContainSubstring("First interrupt received"))
					Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeIt))
					Ω(pr.OtherGoroutines()).Should(BeEmpty())
				})
			})

			Context("when subsequent nodes get stuck", func() {
				BeforeEach(func(_ SpecContext) {
					conf.GracePeriod = time.Millisecond * 100
					success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
						BeforeEach(rt.T("bef-outer"))
						Context("nested", func() {
							BeforeEach(rt.T("bef-inner"))
							It("A", rt.T("A", func() {
								interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
								time.Sleep(time.Hour)
							}))

							It("B", rt.T("B"))
							AfterEach(rt.T("aft-inner", func() {
								time.Sleep(time.Hour)
							}))
						})
						AfterEach(rt.T("aft-outer"))
					})
					Ω(success).Should(Equal(false))
				}, NodeTimeout(time.Second*10))

				It("waits for a grace-period interval, only", func() {
					Ω(rt).Should(HaveTracked("bef-outer", "bef-inner", "A", "aft-inner", "aft-outer"))
					Ω(reporter.Did.Find("A")).Should(HaveBeenInterrupted(interrupt_handler.InterruptCauseSignal))
					Ω(reporter.Did.Find("B")).Should(HaveBeenSkipped())
					Ω(reporter.Did.Find("A").Failure.ProgressReport.CurrentNodeType).Should(Equal(types.NodeTypeIt))
					Ω(reporter.ProgressReports).Should(HaveLen(1))
				})
			})
		})

		Context("with a SpecContext", func() {
			Context("when the node exits before the grace period elapses", func() {
				BeforeEach(func(_ SpecContext) {
					success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
						BeforeEach(rt.T("bef-outer"))
						Context("nested", func() {
							BeforeEach(rt.T("bef-inner"))
							It("A", rt.TSC("A", func(c SpecContext) {
								interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
								select {
								case <-c.Done():
									Ω(context.Cause(c)).Should(MatchError(interrupt_handler.InterruptCauseSignal.String()))
									F("bam")
								case <-time.After(time.Hour):
								}
							}))

							It("B", rt.T("B"))
							AfterEach(rt.T("aft-inner"))
						})
						AfterEach(rt.T("aft-outer"))
					})
					Ω(success).Should(Equal(false))
				}, NodeTimeout(time.Second*10))

				It("cancels the context, captures any subsequent failures, proceeds to clean up and runs no other specs; and it doesn't emit a grace-period related Progress Report", func() {
					Ω(rt).Should(HaveTracked("bef-outer", "bef-inner", "A", "aft-inner", "aft-outer"))
					Ω(reporter.Did.Find("A")).Should(HaveBeenInterrupted(interrupt_handler.InterruptCauseSignal))
					Ω(reporter.Did.Find("A").Failure.AdditionalFailure).Should(HaveFailed("bam"))

					Ω(reporter.Did.Find("B")).Should(HaveBeenSkipped())

					Ω(reporter.Did.Find("A").Failure.ProgressReport.OtherGoroutines()).ShouldNot(BeEmpty())

					Ω(reporter.ProgressReports).Should(HaveLen(1))
					pr := reporter.ProgressReports[0]
					Ω(pr.Message).Should(ContainSubstring("Interrupted by User"))
					Ω(pr.Message).Should(ContainSubstring("First interrupt received"))
					Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeIt))
					Ω(pr.OtherGoroutines()).Should(BeEmpty())
				})
			})

			Context("when the node does not exit before the grace period elapses", func() {
				BeforeEach(func(_ SpecContext) {
					success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
						BeforeEach(rt.T("bef-outer"))
						Context("nested", func() {
							BeforeEach(rt.T("bef-inner"))
							It("A", rt.TSC("A", func(c SpecContext) {
								interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
								select {
								case <-c.Done():
									Ω(context.Cause(c)).Should(MatchError(interrupt_handler.InterruptCauseSignal.String()))
									time.Sleep(time.Hour)
								case <-time.After(time.Hour):
								}
							}), GracePeriod(time.Millisecond*100))

							It("B", rt.T("B"))
							AfterEach(rt.T("aft-inner"))
						})
						AfterEach(rt.T("aft-outer"))
					})
					Ω(success).Should(Equal(false))
				}, NodeTimeout(time.Second*10))

				It("leaks the goroutine, continues with cleanup", func() {
					Ω(rt).Should(HaveTracked("bef-outer", "bef-inner", "A", "aft-inner", "aft-outer"))
					Ω(reporter.Did.Find("A")).Should(HaveBeenInterrupted(interrupt_handler.InterruptCauseSignal))
					Ω(reporter.Did.Find("B")).Should(HaveBeenSkipped())

					Ω(reporter.Did.Find("A").Failure.ProgressReport.OtherGoroutines()).ShouldNot(BeEmpty())

					Ω(reporter.ProgressReports).Should(HaveLen(1))
					pr := reporter.ProgressReports[0]
					Ω(pr.Message).Should(ContainSubstring("Interrupted by User"))
					Ω(pr.Message).Should(ContainSubstring("First interrupt received"))
					Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeIt))
					Ω(pr.OtherGoroutines()).Should(BeEmpty())
				})
			})

			Context("when the node does not exit and the spec is interrupted again before the GracePeriod elapses", func() {
				BeforeEach(func(_ SpecContext) {
					success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
						BeforeEach(rt.T("bef-outer"))
						Context("nested", func() {
							BeforeEach(rt.T("bef-inner"))
							It("A", rt.TSC("A", func(c SpecContext) {
								interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
								select {
								case <-c.Done():
									Ω(context.Cause(c)).Should(MatchError(interrupt_handler.InterruptCauseSignal.String()))
									time.Sleep(time.Millisecond * 100)
									interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
									time.Sleep(time.Hour)
								case <-time.After(time.Hour):
								}
							}), GracePeriod(time.Minute))

							It("B", rt.T("B"))
							AfterEach(rt.T("aft-inner"))
						})
						AfterEach(rt.T("aft-outer"))
						ReportAfterEach(func(_ SpecReport) { rt.Run("report-after-each") })
					})
					Ω(success).Should(Equal(false))
				}, NodeTimeout(time.Second*10))

				It("moves on past the goroutine but skips cleanup (since this is the second interrupt)", func() {
					Ω(rt).Should(HaveTracked("bef-outer", "bef-inner", "A", "report-after-each", "report-after-each"))
					Ω(reporter.Did.Find("A")).Should(HaveBeenInterrupted(interrupt_handler.InterruptCauseSignal))
					Ω(reporter.Did.Find("B")).Should(HaveBeenSkipped())

					Ω(reporter.Did.Find("A").Failure.ProgressReport.OtherGoroutines()).ShouldNot(BeEmpty())

					Ω(reporter.ProgressReports).Should(HaveLen(2))

					pr := reporter.ProgressReports[0]
					Ω(pr.Message).Should(ContainSubstring("Interrupted by User"))
					Ω(pr.Message).Should(ContainSubstring("First interrupt received"))
					Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeIt))
					Ω(pr.OtherGoroutines()).Should(BeEmpty())

					pr = reporter.ProgressReports[1]
					Ω(pr.Message).Should(ContainSubstring("Interrupted by User"))
					Ω(pr.Message).Should(ContainSubstring("Second interrupt received"))
					Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeIt))
					Ω(pr.OtherGoroutines()).Should(BeEmpty())
				})
			})

			Context("if subsequent nodes take a SpecContext but don't have a timeout", func() {
				var times *TimeMap
				BeforeEach(func(_ SpecContext) {
					times = NewTimeMap()
					success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
						BeforeEach(rt.T("bef-outer"))
						Context("nested", func() {
							BeforeEach(rt.T("bef-inner"))
							It("A", rt.TSC("A", func(c SpecContext) {
								interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
								<-c.Done()
								Ω(context.Cause(c)).Should(MatchError(interrupt_handler.InterruptCauseSignal.String()))
							}))
							It("B", rt.T("B"))
							AfterEach(rt.TSC("aft-inner", func(c SpecContext) {
								t := time.Now()
								select {
								case <-c.Done():
									Ω(context.Cause(c)).Should(MatchError("grace period timeout occurred"))
									times.Set("aft-inner", time.Since(t))
									time.Sleep(time.Second)
								case <-time.After(time.Second):
								}
							}), GracePeriod(time.Millisecond*300))
						})
						AfterEach(rt.T("aft-outer"))
					})
					Ω(success).Should(Equal(false))
				}, NodeTimeout(time.Second*10))

				It("waits for a GracePeriod then interrupts, then waits for a grace period again, then leaks and lets the user know a leak occured", func() {
					Ω(rt).Should(HaveTracked("bef-outer", "bef-inner", "A", "aft-inner", "aft-outer"))
					Ω(reporter.Did.Find("A")).Should(HaveBeenInterrupted(interrupt_handler.InterruptCauseSignal))
					Ω(reporter.Did.Find("B")).Should(HaveBeenSkipped())

					Ω(reporter.Did.Find("A").Failure.ProgressReport.OtherGoroutines()).ShouldNot(BeEmpty())

					Ω(times.Get("aft-inner")).Should(BeElapsedAround(300*time.Millisecond, 25*time.Millisecond))

					Ω(reporter.ProgressReports).Should(HaveLen(2))

					pr := reporter.ProgressReports[0]
					Ω(pr.Message).Should(ContainSubstring("Interrupted by User"))
					Ω(pr.Message).Should(ContainSubstring("First interrupt received"))
					Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeIt))
					Ω(pr.OtherGoroutines()).Should(BeEmpty())

					pr = reporter.ProgressReports[1]
					Ω(pr.Message).Should(ContainSubstring("A running node failed to exit in time"))
					Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeAfterEach))
					Ω(pr.OtherGoroutines()).Should(BeEmpty())
				})
			})

			Context("if subsequent nodes take a SpecContext and have a timeout", func() {
				var times *TimeMap
				BeforeEach(func(_ SpecContext) {
					times = NewTimeMap()
					success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
						var t time.Time
						BeforeEach(rt.T("bef-outer", func() {
							t = time.Now()
						}))
						Context("nested", func() {
							BeforeEach(rt.T("bef-inner"))
							It("A", rt.TSC("A", func(c SpecContext) {
								interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
								<-c.Done()
								Ω(context.Cause(c)).Should(MatchError(interrupt_handler.InterruptCauseSignal.String()))
							}))
							It("B", rt.T("B"))
							AfterEach(rt.TSC("aft-inner", func(c SpecContext) {
								select {
								case <-c.Done():
									Ω(context.Cause(c)).Should(MatchError("node timeout occurred"))
									times.Set("aft-inner", time.Since(t))
									time.Sleep(time.Second)
								case <-time.After(time.Second):
								}
							}), NodeTimeout(time.Millisecond*300), GracePeriod(time.Millisecond*300))
						})
						AfterEach(rt.T("aft-outer", func() {
							times.Set("aft-outer", time.Since(t))
						}))
					})
					Ω(success).Should(Equal(false))
				}, NodeTimeout(time.Second*10))

				It("waits for the timeout and then the grace period", func() {
					Ω(rt).Should(HaveTracked("bef-outer", "bef-inner", "A", "aft-inner", "aft-outer"))
					Ω(reporter.Did.Find("A")).Should(HaveBeenInterrupted(interrupt_handler.InterruptCauseSignal))
					Ω(reporter.Did.Find("B")).Should(HaveBeenSkipped())
					Ω(reporter.Did.Find("A").Failure.ProgressReport.OtherGoroutines()).ShouldNot(BeEmpty())

					Ω(times.Get("aft-inner")).Should(BeElapsedAround(300*time.Millisecond, 0))
					Ω(times.Get("aft-outer") - times.Get("aft-inner")).Should(BeElapsedAround(300*time.Millisecond, 25*time.Millisecond))

					Ω(reporter.ProgressReports).Should(HaveLen(2))

					pr := reporter.ProgressReports[0]
					Ω(pr.Message).Should(ContainSubstring("Interrupted by User"))
					Ω(pr.Message).Should(ContainSubstring("First interrupt received"))
					Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeIt))
					Ω(pr.OtherGoroutines()).Should(BeEmpty())

					pr = reporter.ProgressReports[1]
					Ω(pr.Message).Should(ContainSubstring("A running node failed to exit in time"))
					Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeAfterEach))
					Ω(pr.OtherGoroutines()).Should(BeEmpty())
				})
			})
		})

		Context("when interrupted twice", func() {
			BeforeEach(func(_ SpecContext) {
				success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
					BeforeEach(rt.T("bef-outer"))
					Context("nested", func() {
						BeforeEach(rt.T("bef-inner"))
						It("A", rt.TSC("A", func(c SpecContext) {
							interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
							<-c.Done()
							Ω(context.Cause(c)).Should(MatchError(interrupt_handler.InterruptCauseSignal.String()))
						}))
						It("B", rt.T("B"))
						AfterEach(rt.TSC("aft-inner", func(c SpecContext) {
							interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
							<-c.Done()
							Ω(context.Cause(c)).Should(MatchError(interrupt_handler.InterruptCauseSignal.String()))
						}))
					})
					AfterEach(rt.T("aft-outer"))
					ReportAfterEach(func(_ SpecReport) { rt.Run("report-after-each") })
					ReportAfterSuite("Report After Suite", func(_ Report) { rt.Run("report-after-suite") })
					AfterSuite(rt.T("after-suite"))
				})
				Ω(success).Should(Equal(false))
			}, NodeTimeout(time.Second*10))

			It("bails out on future cleanup nodes, but runs reporting nodes", func() {
				Ω(rt).Should(HaveTracked("bef-outer", "bef-inner", "A", "aft-inner", "report-after-each", "report-after-each", "report-after-suite"))
				Ω(reporter.Did.Find("A")).Should(HaveBeenInterrupted(interrupt_handler.InterruptCauseSignal))
				Ω(reporter.Did.Find("B")).Should(HaveBeenSkipped())
				Ω(reporter.Did.Find("A").Failure.ProgressReport.OtherGoroutines()).ShouldNot(BeEmpty())
				Ω(reporter.Did.Find("A").Failure.ProgressReport.CurrentNodeType).Should(Equal(types.NodeTypeIt))

				Ω(reporter.ProgressReports).Should(HaveLen(2))

				pr := reporter.ProgressReports[0]
				Ω(pr.Message).Should(ContainSubstring("Interrupted by User"))
				Ω(pr.Message).Should(ContainSubstring("First interrupt received"))
				Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeIt))
				Ω(pr.OtherGoroutines()).Should(BeEmpty())

				pr = reporter.ProgressReports[1]
				Ω(pr.Message).Should(ContainSubstring("Interrupted by User"))
				Ω(pr.Message).Should(ContainSubstring("Second interrupt received"))
				Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeAfterEach))
				Ω(pr.OtherGoroutines()).Should(BeEmpty())
			})
		})

		Context("when interrupted three times", func() {
			BeforeEach(func(_ SpecContext) {
				success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
					BeforeEach(rt.T("bef-outer"))
					Context("nested", func() {
						BeforeEach(rt.T("bef-inner"))
						It("A", rt.TSC("A", func(c SpecContext) {
							interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
							<-c.Done()
							Ω(context.Cause(c)).Should(MatchError(interrupt_handler.InterruptCauseSignal.String()))
						}))
						It("B", rt.T("B"))
						AfterEach(rt.TSC("aft-inner", func(c SpecContext) {
							interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
							<-c.Done()
							Ω(context.Cause(c)).Should(MatchError(interrupt_handler.InterruptCauseSignal.String()))
						}))
					})
					AfterEach(rt.T("aft-outer"))
					ReportAfterEach(func(_ SpecReport) {
						rt.Run("report-after-each")
						interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
						time.Sleep(time.Hour)
					})
					ReportAfterEach(func(_ SpecReport) { rt.Run("report-after-each-2") })
					ReportAfterSuite("Report After Suite", func(_ Report) { rt.Run("report-after-suite") })
					AfterSuite(rt.T("after-suite"))
				})
				Ω(success).Should(Equal(false))
			}, NodeTimeout(time.Second*10))

			It("bails out on everything and just exits ASAP", func() {
				Ω(rt).Should(HaveTracked("bef-outer", "bef-inner", "A", "aft-inner", "report-after-each"))
				Ω(reporter.Did.Find("A")).Should(HaveBeenInterrupted(interrupt_handler.InterruptCauseSignal))
				Ω(reporter.Did.Find("B")).Should(HaveBeenSkipped())
				Ω(reporter.Did.Find("A").Failure.ProgressReport.OtherGoroutines()).ShouldNot(BeEmpty())
				Ω(reporter.Did.Find("A").Failure.ProgressReport.CurrentNodeType).Should(Equal(types.NodeTypeIt))

				Ω(reporter.ProgressReports).Should(HaveLen(3))

				pr := reporter.ProgressReports[0]
				Ω(pr.Message).Should(ContainSubstring("Interrupted by User"))
				Ω(pr.Message).Should(ContainSubstring("First interrupt received"))
				Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeIt))
				Ω(pr.OtherGoroutines()).Should(BeEmpty())

				pr = reporter.ProgressReports[1]
				Ω(pr.Message).Should(ContainSubstring("Interrupted by User"))
				Ω(pr.Message).Should(ContainSubstring("Second interrupt received"))
				Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeAfterEach))
				Ω(pr.OtherGoroutines()).Should(BeEmpty())

				pr = reporter.ProgressReports[2]
				Ω(pr.Message).Should(ContainSubstring("Interrupted by User"))
				Ω(pr.Message).Should(ContainSubstring("Final interrupt received"))
				Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeReportAfterEach))
				Ω(pr.OtherGoroutines()).Should(BeEmpty())
			})
		})

		Context("when interrupted in a BeforeEach", func() {
			BeforeEach(func(_ SpecContext) {
				success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
					BeforeEach(rt.T("bef-outer"))
					Context("nested", func() {
						BeforeEach(rt.TSC("bef-inner", func(c SpecContext) {
							interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
							<-c.Done()
							Ω(context.Cause(c)).Should(MatchError(interrupt_handler.InterruptCauseSignal.String()))
						}))

						Context("even more nested", func() {
							BeforeEach(rt.T("bef-even-innerer"))
							It("A", rt.T("A"))
							AfterEach(rt.T("aft-even-innerer"))
							ReportAfterEach(func(_ SpecReport) { rt.Run("report-after-each-even-innerer") })
						})
						AfterEach(rt.T("aft-inner"))
						ReportAfterEach(func(_ SpecReport) { rt.Run("report-after-each-inner") })
					})
					AfterEach(rt.T("aft-outer"))
					ReportAfterEach(func(_ SpecReport) { rt.Run("report-after-each-outer") })

					ReportAfterSuite("Report After Suite", func(_ Report) { rt.Run("report-after-suite") })
					AfterSuite(rt.T("after-suite"))
				})
				Ω(success).Should(Equal(false))
			}, NodeTimeout(time.Second*10))

			It("only cleans up at the matching nesting level", func() {
				Ω(rt).Should(HaveTracked("bef-outer", "bef-inner", "aft-inner", "aft-outer", "report-after-each-even-innerer", "report-after-each-inner", "report-after-each-outer", "after-suite", "report-after-suite"))
				Ω(reporter.Did.Find("A")).Should(HaveBeenInterrupted(interrupt_handler.InterruptCauseSignal))
				Ω(reporter.Did.Find("A").Failure.ProgressReport.OtherGoroutines()).ShouldNot(BeEmpty())
				Ω(reporter.Did.Find("A").Failure.ProgressReport.CurrentNodeType).Should(Equal(types.NodeTypeBeforeEach))

				Ω(reporter.ProgressReports).Should(HaveLen(1))

				pr := reporter.ProgressReports[0]
				Ω(pr.Message).Should(ContainSubstring("Interrupted by User"))
				Ω(pr.Message).Should(ContainSubstring("First interrupt received"))
				Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeBeforeEach))
				Ω(pr.OtherGoroutines()).Should(BeEmpty())
			})
		})

		Context("when a timeout has already occured", func() {
			BeforeEach(func() {
				success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
					It("A", func(c SpecContext) {
						rt.Run("A")
						<-c.Done() // the context is only cancelled once the timeout has been recorded
						interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
						time.Sleep(time.Second)
					}, NodeTimeout(time.Millisecond*10))
					AfterEach(rt.T("aft-1"))
				})
				Ω(success).Should(Equal(false))
			})

			It("does not overwrite the timeout", func() {
				Ω(rt).Should(HaveTracked("A", "aft-1"))
				Ω(reporter.Did.Find("A")).Should(HaveTimedOut())
			})
		})

		Context("when a failure has already occured", func() {
			BeforeEach(func() {
				success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
					It("A", rt.T("A", func() {
						F("boom")
					}))
					AfterEach(rt.T("aft-1", func() {
						interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
					}))
					AfterEach(rt.T("aft-2"))
				})
				Ω(success).Should(Equal(false))
			})

			It("does not overwrite the failure", func() {
				Ω(rt).Should(HaveTracked("A", "aft-1", "aft-2"))
				Ω(reporter.Did.Find("A")).Should(HaveFailed("boom"))
				Ω(reporter.Did.Find("A").Failure.ProgressReport).Should(BeZero())
			})
		})
	})

	Describe("when a node times out", func() {
		var times *TimeMap

		BeforeEach(func() {
			times = NewTimeMap()

			conf.GracePeriod = time.Millisecond * 400
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Context("container", func() {
					var t time.Time
					BeforeEach(rt.T("bef", func() { t = time.Now() }))

					Describe("when it exits in time", func() {
						It("A", rt.TSC("A", func(c SpecContext) {
							<-c.Done()
							Ω(context.Cause(c)).Should(MatchError("node timeout occurred"))
							rt.Run("A-cancelled")
							Fail("subsequent failure message")
						}), NodeTimeout(time.Millisecond*300))
					})

					Describe("with no configured grace period", func() {
						It("B", rt.TSC("B", func(c SpecContext) {
							<-c.Done()
							Ω(context.Cause(c)).Should(MatchError("node timeout occurred"))
							time.Sleep(time.Hour)
						}), NodeTimeout(time.Millisecond*100))
					})

					Describe("with a configured grace period", func() {
						It("C", rt.TSC("C", func(c SpecContext) {
							<-c.Done()
							Ω(context.Cause(c)).Should(MatchError("node timeout occurred"))
							time.Sleep(time.Hour)
						}), NodeTimeout(time.Millisecond*100), GracePeriod(time.Millisecond*100))
					})

					It("D", rt.T("D"))
					It("E", rt.T("E", func() { F("boom") }))

					AfterEach(rt.T("aft", func() { times.Set(CurrentSpecReport().LeafNodeText, time.Since(t)) }))
				})
			})
			Ω(success).Should(Equal(false))
		})

		It("runs all the specs - a node timeout is just a failure, not an interrupt", func() {
			Ω(rt).Should(HaveTracked(
				"bef", "A", "A-cancelled", "aft",
				"bef", "B", "aft",
				"bef", "C", "aft",
				"bef", "D", "aft",
				"bef", "E", "aft",
			))

			Ω(reporter.Did.Find("A")).Should(HaveTimedOut("A node timeout occurred"))
			Ω(reporter.Did.Find("A").Failure.AdditionalFailure).Should(HaveFailed("A node timeout occurred and then the following failure was recorded in the timedout node before it exited:\nsubsequent failure message"))
			Ω(reporter.Did.Find("B")).Should(HaveTimedOut())
			Ω(reporter.Did.Find("C")).Should(HaveTimedOut())
			Ω(reporter.Did.Find("D")).Should(HavePassed())
			Ω(reporter.Did.Find("E")).Should(HaveFailed())
		})

		It("times out after the configured NodeTimeout", func() {
			Ω(times.Get("A")).Should(BeElapsedAround(300*time.Millisecond, 0))
		})

		It("waits for the grace-period if the node doesn't exit in time", func() {
			// B (default 400ms grace) and C (its own 100ms grace) must be told apart: their windows do not overlap
			Ω(times.Get("B")).Should(BeElapsedAround(500*time.Millisecond, 0))
			Ω(times.Get("C")).Should(BeElapsedAround(200*time.Millisecond, 0))
		})

		It("attaches progress reports to the timout failures", func() {
			Ω(reporter.Did.Find("A").Failure.ProgressReport.LeafNodeText).Should(Equal("A"))
			Ω(reporter.Did.Find("A").Failure.ProgressReport.Message).Should(Equal("{{bold}}This is the Progress Report generated when the node timeout occurred:{{/}}"))
			Ω(reporter.Did.Find("B").Failure.ProgressReport.LeafNodeText).Should(Equal("B"))
			Ω(reporter.Did.Find("C").Failure.ProgressReport.LeafNodeText).Should(Equal("C"))
			Ω(reporter.Did.Find("D").Failure.ProgressReport).Should(BeZero())
			Ω(reporter.Did.Find("E").Failure.ProgressReport).Should(BeZero())
		})

		It("emits progress reports when it has to leak a goroutine", func() {
			Ω(reporter.ProgressReports).Should(HaveLen(2))
			Ω(reporter.ProgressReports[0].Message).Should(ContainSubstring("A running node failed to exit in time"))
			Ω(reporter.ProgressReports[0].LeafNodeText).Should(Equal("B"))
			Ω(reporter.ProgressReports[1].Message).Should(ContainSubstring("A running node failed to exit in time"))
			Ω(reporter.ProgressReports[1].LeafNodeText).Should(Equal("C"))
		})
	})

	Describe("when a BeforeSuite/AfterSuite node times out", func() {
		var times *TimeMap
		BeforeEach(func(_ SpecContext) {
			times = NewTimeMap()
			var t time.Time
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				SynchronizedBeforeSuite(func() []byte {
					t = time.Now()
					rt.Run("befs-proc-1")
					return []byte("befs-all-proc")
				}, func(c SpecContext, b []byte) {
					rt.Run(string(b))
					<-c.Done()
					Ω(context.Cause(c)).Should(MatchError("node timeout occurred"))
					times.Set(string(b), time.Since(t))
				}, NodeTimeout(time.Millisecond*100))

				It("A", rt.T("A"))

				SynchronizedAfterSuite(func() {
					rt.Run("afts-all-proc")
				}, func(c SpecContext) {
					rt.Run("afts-proc-1")
					<-c.Done()
					Ω(context.Cause(c)).Should(MatchError("node timeout occurred"))
					times.Set("afts-proc-1", time.Since(t))
				}, NodeTimeout(time.Millisecond*200))
			})
			Ω(success).Should(Equal(false))
		}, NodeTimeout(time.Second*10))

		It("marks the nodes as timed out", func() {
			Ω(rt).Should(HaveTracked("befs-proc-1", "befs-all-proc", "afts-all-proc", "afts-proc-1"))
			Ω(reporter.Did.FindByLeafNodeType(types.NodeTypeSynchronizedBeforeSuite)).Should(HaveTimedOut())
			Ω(reporter.Did.FindByLeafNodeType(types.NodeTypeSynchronizedBeforeSuite).Failure.ProgressReport.CurrentNodeType).Should(Equal(types.NodeTypeSynchronizedBeforeSuite))
			Ω(reporter.Did.Find("A")).Should(BeZero())
			Ω(reporter.Did.FindByLeafNodeType(types.NodeTypeSynchronizedAfterSuite)).Should(HaveTimedOut())
			Ω(reporter.Did.FindByLeafNodeType(types.NodeTypeSynchronizedAfterSuite).Failure.ProgressReport.CurrentNodeType).Should(Equal(types.NodeTypeSynchronizedAfterSuite))

			Ω(times.Get("befs-all-proc")).Should(BeElapsedAround(100*time.Millisecond, 0))

			Ω(times.Get("afts-proc-1") - times.Get("befs-all-proc")).Should(BeElapsedAround(200*time.Millisecond, 0))
		})
	})

	Describe("when a (spec or suite) timeout elapses and the node has no SpecContext", func() {
		var times *TimeMap
		BeforeEach(func(_ SpecContext) {
			times = NewTimeMap()

			conf.Timeout = time.Millisecond * 200
			conf.GracePeriod = time.Millisecond * 400
			start := time.Now()
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Context("container", func() {
					BeforeEach(rt.T("bef"))

					It("A", rt.T("A", func() {
						time.Sleep(time.Hour)
					}))

					AfterEach(rt.TSC("aft-1", func(c SpecContext) {
						times.Set("A", time.Since(start))
						<-c.Done()
						Ω(context.Cause(c)).Should(MatchError("grace period timeout occurred"))
						times.Set("aft-1-cancel", time.Since(start))
						writer.Println("aft-1")
						time.Sleep(time.Hour)
					}))

					AfterEach(rt.TSC("aft-2", func(c SpecContext) {
						times.Set("aft-1-out", time.Since(start))
						<-c.Done()
						Ω(context.Cause(c)).Should(MatchError("grace period timeout occurred"))
						times.Set("aft-2-cancel", time.Since(start))
						writer.Println("aft-2")
						time.Sleep(time.Hour)
					}), GracePeriod(time.Millisecond*100))

					AfterEach(rt.TSC("aft-3", func(c SpecContext) {
						times.Set("aft-2-out", time.Since(start))
						<-c.Done()
						Ω(context.Cause(c)).Should(MatchError("node timeout occurred"))
						times.Set("aft-3-cancel", time.Since(start))
						writer.Println("aft-3")
						time.Sleep(time.Hour)
					}), GracePeriod(time.Millisecond*100), NodeTimeout(time.Millisecond*150))

					AfterEach(rt.T("aft-4", func() {
						times.Set("aft-3-out", time.Since(start))
						time.Sleep(time.Hour)
					}))

					AfterEach(rt.T("aft-5", func() {
						times.Set("aft-4-out", time.Since(start))
					}))
				})
			})
			Ω(success).Should(Equal(false))
		}, NodeTimeout(time.Second*15))

		It("timesout the node in question and proceeds with other nodes without waiting; subsequent nodes are subject to the timeout if present, otherwise the grace period", func() {
			Ω(rt).Should(HaveTracked("bef", "A", "aft-1", "aft-2", "aft-3", "aft-4", "aft-5"))

			// start precedes the suite deadline and each wait is a timer created once the previous wait was over, so
			// every time since start is at least the running total of waits.  a late event could hide a skipped wait from
			// that, so each gap also has a lower bound (the allowance covers the observing goroutine waking late) and an
			// upper bound, which is what a loaded machine stretches.
			// the 100ms and 400ms grace periods are told apart because LoadSlack is smaller than their difference.
			gracePeriod := 400 * time.Millisecond
			steps := []struct {
				key  string
				wait time.Duration
			}{
				{"A", 200 * time.Millisecond}, // the suite timeout; a node with no SpecContext is not waited on
				{"aft-1-cancel", gracePeriod},
				{"aft-1-out", gracePeriod},
				{"aft-2-cancel", 100 * time.Millisecond}, // aft-2's own GracePeriod
				{"aft-2-out", 100 * time.Millisecond},
				{"aft-3-cancel", 150 * time.Millisecond}, // aft-3's own NodeTimeout
				{"aft-3-out", 100 * time.Millisecond},
				{"aft-4-out", gracePeriod},
			}
			var total, previous time.Duration
			for _, step := range steps {
				total += step.wait
				gap := times.Get(step.key) - previous
				Ω(times.Get(step.key)).Should(BeNumerically(">=", total), step.key)
				Ω(gap).Should(BeNumerically(">=", step.wait-50*time.Millisecond), step.key)
				Ω(gap).Should(BeNumerically("<=", step.wait+LoadSlack), step.key)
				previous = times.Get(step.key)
			}

			Ω(reporter.Did.Find("A")).Should(HaveTimedOut("A suite timeout occurred"))
			Ω(reporter.Did.Find("A").Failure.ProgressReport.LeafNodeText).Should(Equal("A"))

			Ω(reporter.ProgressReports).Should(HaveLen(3))
			Ω(reporter.ProgressReports[0].Message).Should(ContainSubstring("A running node failed to exit in time"))
			Ω(reporter.ProgressReports[0].CapturedGinkgoWriterOutput).Should(Equal("aft-1\n"))

			Ω(reporter.ProgressReports[1].Message).Should(ContainSubstring("A running node failed to exit in time"))
			Ω(reporter.ProgressReports[1].CapturedGinkgoWriterOutput).Should(Equal("aft-1\naft-2\n"))

			Ω(reporter.ProgressReports[2].Message).Should(ContainSubstring("A running node failed to exit in time"))
			Ω(reporter.ProgressReports[2].CapturedGinkgoWriterOutput).Should(Equal("aft-1\naft-2\naft-3\n"))

		})
	})

	Describe("the interaction of suite, spec, and node timeouts", func() {
		var times *TimeMap
		BeforeEach(func(_ SpecContext) {
			times = NewTimeMap()

			// longer than A and B can take even when both are late, so bef-C always starts before the suite timeout
			conf.Timeout = time.Second
			start := time.Now()
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Context("container", func() {
					Context("when the node timeout is shortest", func() {
						BeforeEach(rt.TSC("bef-A", func(c SpecContext) {
							t := time.Now()
							<-c.Done()
							Ω(context.Cause(c)).Should(MatchError("node timeout occurred"))
							times.Set("bef-A", time.Since(t))
						}), NodeTimeout(time.Millisecond*100))

						It("A", rt.TSC("A", func(c SpecContext) {}), SpecTimeout(time.Millisecond*200))
					})

					Context("when the spec timeout is shortest", func() {
						BeforeEach(rt.TSC("bef-B", func(c SpecContext) {
							t := time.Now()
							<-c.Done()
							Ω(context.Cause(c)).Should(MatchError("spec timeout occurred"))
							times.Set("bef-B", time.Since(t))
						}), NodeTimeout(time.Millisecond*250))

						It("B", rt.TSC("B", func(c SpecContext) {}), SpecTimeout(time.Millisecond*150))
					})

					Context("when the suite timeout is the shortest", func() {
						BeforeEach(rt.TSC("bef-C", func(c SpecContext) {
							<-c.Done()
							Ω(context.Cause(c)).Should(MatchError("suite timeout occurred"))
							times.Set("bef-C", time.Since(start))
						}), NodeTimeout(time.Millisecond*1500)) // more than can ever be left of the suite timeout

						It("C", rt.TSC("C", func(c SpecContext) {}), SpecTimeout(time.Second))
					})
				})
			})
			Ω(success).Should(Equal(false))
		}, NodeTimeout(time.Second*5))

		It("should always favor the shorter timeout", func() {
			Ω(rt).Should(HaveTracked("bef-A", "bef-B", "bef-C"))
			Ω(reporter.Did.Find("A")).Should(HaveTimedOut("A node timeout occurred"))
			Ω(reporter.Did.Find("B")).Should(HaveTimedOut("A spec timeout occurred"))
			Ω(reporter.Did.Find("C")).Should(HaveTimedOut("A suite timeout occurred"))

			// the timeout that fired is already pinned down by the failure messages above (and by context.Cause in the fixture)
			Ω(times.Get("bef-A")).Should(BeElapsedAround(100*time.Millisecond, 50*time.Millisecond))
			Ω(times.Get("bef-B")).Should(BeElapsedAround(150*time.Millisecond, 50*time.Millisecond))
			// the suite timeout is absolute: it fires a full Timeout after the suite started, however long A and B took
			Ω(times.Get("bef-C")).Should(BeElapsedAround(time.Second, 0))

			Ω(reporter.End.SpecialSuiteFailureReasons).Should(Equal([]string{"Suite Timeout Elapsed"}))
		})
	})

	Describe("using timeouts with Gomega's Eventually", func() {
		BeforeEach(func(ctx SpecContext) {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Context("container", func() {
					It("A", rt.TSC("A", func(c SpecContext) {
						cl = types.NewCodeLocation(0)
						Eventually(func() string { return "foo" }).WithTimeout(time.Hour).WithContext(c).Should(Equal("bar"))
						rt.Run("A-dont-see") //never see this because Eventually fails which panics and ends execution
					}), SpecTimeout(time.Millisecond*200))
				})
			})
			Ω(success).Should(Equal(false))
		}, NodeTimeout(time.Second*10))

		It("doesn't get stuck because Eventually will exit and it includes the additional report provided by eventually", func() {
			Ω(rt).Should(HaveTracked("A"))
			Ω(reporter.Did.Find("A")).Should(HaveTimedOut(clLine(-1)))
			Ω(reporter.Did.Find("A")).Should(HaveTimedOut(`A spec timeout occurred`))
			Ω(reporter.Did.Find("A").Failure.AdditionalFailure).Should(HaveFailed(MatchRegexp("A spec timeout occurred and then the following failure was recorded in the timedout node before it exited:\nContext was cancelled \\(cause: spec timeout occurred\\) after .*\nExpected\n    <string>: foo\nto equal\n    <string>: bar"), clLine(1)))
			Ω(reporter.Did.Find("A").Failure.ProgressReport.Message).Should(Equal("{{bold}}This is the Progress Report generated when the spec timeout occurred:{{/}}"))
			Ω(reporter.Did.Find("A").Failure.ProgressReport.AdditionalReports).Should(ConsistOf("Expected\n    <string>: foo\nto equal\n    <string>: bar"))
		})
	})

	Describe("when a suite timeout occurs", func() {
		BeforeEach(func(_ SpecContext) {
			conf.Timeout = time.Millisecond * 100
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Context("container", func() {
					It("A", rt.TSC("A", func(c SpecContext) {
						<-c.Done()
						Ω(context.Cause(c)).Should(MatchError("suite timeout occurred"))
					}))

					It("B", rt.T("B"))
					It("C", rt.TSC("C"))

					AfterEach(rt.T("aft-each"))
				})

				AfterSuite(rt.T("aft-suite"))
			})
			Ω(success).Should(Equal(false))
		}, NodeTimeout(time.Second*5))

		It("skips all subsequent specs", func() {
			Ω(rt).Should(HaveTracked("A", "aft-each", "aft-suite"))
			Ω(reporter.Did.Find("A")).Should(HaveTimedOut())
			Ω(reporter.Did.Find("B")).Should(HaveBeenSkipped())
			Ω(reporter.Did.Find("C")).Should(HaveBeenSkipped())
			Ω(reporter.End.SpecialSuiteFailureReasons).Should(Equal([]string{"Suite Timeout Elapsed"}))
		})
	})

	Describe("when a suite timeout occurs in an Ordered container with ContinueOnFailure", func() {
		BeforeEach(func(_ SpecContext) {
			conf.Timeout = time.Millisecond * 100
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Context("container", Ordered, ContinueOnFailure, func() {
					BeforeAll(rt.T("BA", DC("DC-BA")))
					It("A", rt.TSC("A", func(c SpecContext) { <-c.Done() }))
					It("B", rt.T("B"))
					AfterAll(rt.T("AA"))
				})
			})
			Ω(success).Should(Equal(false))
		}, NodeTimeout(time.Second*5))

		It("skips the remaining specs but runs the AfterAll and the BeforeAll's DeferCleanup", func() {
			Ω(rt).Should(HaveTracked("BA", "A", "AA", "DC-BA"))
			Ω(reporter.Did.Find("A")).Should(HaveTimedOut())
			Ω(reporter.Did.Find("B")).Should(HaveBeenSkipped())
		})
	})

	Describe("when the remaining specs of an Ordered container are skipped after a spec's teardown has run", func() {
		// interruptAfter returns a ReportAfterEach body that interrupts once spec's report is in, as an interrupt landing between two specs would
		interruptAfter := func(spec string, cause interrupt_handler.InterruptCause) func(SpecContext, types.SpecReport) {
			return func(ctx SpecContext, report types.SpecReport) {
				rt.Run("RAE-" + report.LeafNodeText)
				if report.LeafNodeText == spec {
					interruptHandler.Interrupt(cause)
					if cause == interrupt_handler.InterruptCauseSignal {
						<-ctx.Done()
					}
				}
			}
		}

		It("runs the container's teardown once, with the first skipped spec, when an interrupt lands between specs", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Context("container", Ordered, func() {
					BeforeAll(rt.T("BA", DC("DC-BA")))
					It("A", rt.T("A"))
					It("B", rt.T("B"))
					It("C", rt.T("C"))
					AfterAll(rt.T("AA"))
				})
				ReportAfterEach(interruptAfter("A", interrupt_handler.InterruptCauseSignal))
			})
			Ω(success).Should(BeFalse())
			Ω(rt).Should(HaveTracked("BA", "A", "RAE-A", "AA", "DC-BA", "RAE-B", "RAE-C"))
			Ω(reporter.Did.Find("A")).Should(HaveBeenInterrupted(interrupt_handler.InterruptCauseSignal))
			Ω(reporter.Did.Find("B")).Should(HaveBeenSkipped())
			Ω(reporter.Did.Find("C")).Should(HaveBeenSkipped())
		})

		It("runs the teardown of every open scope, innermost first, OncePerOrdered nodes included", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				BeforeEach(rt.T("BE-O", DC("DC-BE-O")), OncePerOrdered)
				AfterEach(rt.T("AE-O"), OncePerOrdered)
				AfterEach(rt.T("AE"))
				Context("outer", Ordered, func() {
					BeforeAll(rt.T("BA-O", DC("DC-BA-O")))
					Context("inner", func() {
						BeforeAll(rt.T("BA-I", DC("DC-BA-I")))
						It("A", rt.T("A"))
						It("B", rt.T("B"))
						AfterAll(rt.T("AA-I", DC("DC-AA-I")))
					})
					It("C", rt.T("C"))
					AfterAll(rt.T("AA-O"))
				})
				ReportAfterEach(interruptAfter("A", interrupt_handler.InterruptCauseSignal))
			})
			Ω(success).Should(BeFalse())
			Ω(rt).Should(HaveTracked(
				"BE-O", "BA-O", "BA-I", "A", "AE", "RAE-A",
				"AA-I", "DC-AA-I", "DC-BA-I", "AA-O", "DC-BA-O", "AE-O", "DC-BE-O", "RAE-B",
				"RAE-C",
			))
			Ω(reporter.Did.Find("B")).Should(HaveBeenSkipped())
			Ω(reporter.Did.Find("C")).Should(HaveBeenSkipped())
		})

		It("reports a failure in that teardown on the skipped spec that ran it, and still runs the remaining cleanup", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Context("container", Ordered, func() {
					BeforeAll(rt.T("BA", DC("DC-BA")))
					It("A", rt.T("A"))
					It("B", rt.T("B"))
					It("C", rt.T("C"))
					AfterAll(rt.T("AA", func() { F("aa-fail") }))
				})
				ReportAfterEach(interruptAfter("A", interrupt_handler.InterruptCauseSignal))
			})
			Ω(success).Should(BeFalse())
			Ω(rt).Should(HaveTracked("BA", "A", "RAE-A", "AA", "DC-BA", "RAE-B", "RAE-C"))
			Ω(reporter.Did.Find("A")).Should(HaveBeenInterrupted(interrupt_handler.InterruptCauseSignal))
			Ω(reporter.Did.Find("B")).Should(HaveFailed("aa-fail", types.FailureNodeInContainer, FailureNodeType(types.NodeTypeAfterAll)))
			Ω(reporter.Did.Find("C")).Should(HaveBeenSkipped())
		})

		It("keeps why the spec that ran that teardown was skipped when it fails there", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Context("container", Ordered, func() {
					BeforeAll(rt.T("BA", DC("DC-BA")))
					It("A", rt.T("A"))
					It("B", rt.T("B"))
					It("C", rt.T("C"))
					AfterAll(rt.T("AA", func() { F("aa-fail") }))
				})
				ReportAfterEach(interruptAfter("A", interrupt_handler.InterruptCauseSignal))
			})
			Ω(success).Should(BeFalse())
			Ω(rt).Should(HaveTracked("BA", "A", "RAE-A", "AA", "DC-BA", "RAE-B", "RAE-C"))
			Ω(reporter.Did.Find("B")).Should(HaveFailed("aa-fail", FailureNodeType(types.NodeTypeAfterAll), NumAttempts(0)))
			Ω(reporter.Did.Find("B")).Should(HaveKeptSkipReason("Spec skipped because the suite was interrupted (Interrupted by User)"))
			Ω(reporter.Did.Find("C")).Should(HaveBeenSkipped())
		})

		It("keeps why the spec that ran that teardown was skipped when another process aborted the suite", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Context("container", Ordered, func() {
					BeforeAll(rt.T("BA", func() { DeferCleanup(rt.T("DC-BA", func() { F("dc-fail") })) }))
					It("A", rt.T("A"))
					It("B", rt.T("B"))
				})
				ReportAfterEach(interruptAfter("A", interrupt_handler.InterruptCauseAbortByOtherProcess))
			})
			Ω(success).Should(BeFalse())
			Ω(rt).Should(HaveTracked("BA", "A", "RAE-A", "DC-BA", "RAE-B"))
			Ω(reporter.Did.Find("A")).Should(HavePassed())
			Ω(reporter.Did.Find("B")).Should(HaveFailed("dc-fail", FailureNodeType(types.NodeTypeCleanupAfterAll)))
			Ω(reporter.Did.Find("B")).Should(HaveKeptSkipReason("Spec skipped because the suite was interrupted (Interrupted by Other Ginkgo Process)"))
		})

		It("runs a BeforeAll's DeferOnFailure callbacks when its DeferCleanup fails in that teardown", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Context("container", Ordered, func() {
					BeforeAll(func() {
						rt.Run("BA")
						DeferCleanup(func() {
							rt.Run("DC-BA")
							F("dc-fail")
						})
						DeferOnFailure(rt.Run, "OF-BA")
					})
					It("A", rt.T("A"))
					It("B", rt.T("B"))
					It("C", rt.T("C"))
				})
				ReportAfterEach(interruptAfter("A", interrupt_handler.InterruptCauseSignal))
			})
			Ω(success).Should(BeFalse())
			Ω(rt).Should(HaveTracked("BA", "A", "RAE-A", "DC-BA", "OF-BA", "RAE-B", "RAE-C"))
			Ω(reporter.Did.Find("B")).Should(HaveFailed("dc-fail"))
			Ω(reporter.Did.Find("C")).Should(HaveBeenSkipped())
		})

		It("runs that teardown with a later skipped spec rather than one filtered out of the run", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Context("container", Ordered, func() {
					BeforeAll(rt.T("BA", DC("DC-BA")))
					It("A", rt.T("A"))
					PIt("B", rt.T("B"))
					It("C", rt.T("C"))
					AfterAll(rt.T("AA"))
				})
				ReportAfterEach(interruptAfter("A", interrupt_handler.InterruptCauseSignal))
			})
			Ω(success).Should(BeFalse())
			Ω(rt).Should(HaveTracked("BA", "A", "RAE-A", "RAE-B", "AA", "DC-BA", "RAE-C"))
			Ω(reporter.Did.Find("B")).Should(BePending())
			Ω(reporter.Did.Find("C")).Should(HaveBeenSkipped())
		})

		It("runs the teardown when another process aborts the suite between specs", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Context("container", Ordered, func() {
					BeforeAll(rt.T("BA", DC("DC-BA")))
					It("A", rt.T("A"))
					It("B", rt.T("B"))
					AfterAll(rt.T("AA"))
				})
				ReportAfterEach(interruptAfter("A", interrupt_handler.InterruptCauseAbortByOtherProcess))
			})
			Ω(success).Should(BeFalse())
			Ω(rt).Should(HaveTracked("BA", "A", "RAE-A", "AA", "DC-BA", "RAE-B"))
			Ω(reporter.Did.Find("A")).Should(HavePassed())
			Ω(reporter.Did.Find("B")).Should(HaveBeenSkipped())
		})

		It("treats an interrupt during that teardown as it does one during any teardown", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Context("container", Ordered, func() {
					BeforeAll(rt.T("BA", DC("DC-BA")))
					It("A", rt.T("A"))
					It("B", rt.T("B"))
					AfterAll(rt.TSC("AA", func(ctx SpecContext) {
						interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
						<-ctx.Done()
					}))
				})
				ReportAfterEach(interruptAfter("A", interrupt_handler.InterruptCauseSignal))
			})
			Ω(success).Should(BeFalse())
			// the second interrupt skips the cleanup that is left
			Ω(rt).Should(HaveTracked("BA", "A", "RAE-A", "AA", "RAE-B"))
			Ω(reporter.Did.Find("B")).Should(HaveBeenInterrupted(interrupt_handler.InterruptCauseSignal))
		})

		It("skips that teardown after a second interrupt", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Context("container", Ordered, func() {
					BeforeAll(rt.T("BA", DC("DC-BA")))
					It("A", rt.T("A"))
					It("B", rt.T("B"))
					AfterAll(rt.T("AA"))
				})
				ReportAfterEach(func(report types.SpecReport) {
					rt.Run("RAE-" + report.LeafNodeText)
					if report.LeafNodeText == "A" {
						interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
						interruptHandler.Interrupt(interrupt_handler.InterruptCauseSignal)
					}
				})
			})
			Ω(success).Should(BeFalse())
			Ω(rt).Should(HaveTracked("BA", "A", "RAE-A", "RAE-B"))
			Ω(reporter.Did.Find("B")).Should(HaveBeenSkipped())
		})

		It("runs the teardown once when a spec needed a retry", func() {
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Context("container", Ordered, func() {
					BeforeAll(rt.T("BA", DC("DC-BA")))
					It("A", FlakeAttempts(2), rt.T("A", FlakeyFailer(1)))
					It("B", rt.T("B"))
					AfterAll(rt.T("AA"))
				})
				ReportAfterEach(interruptAfter("A", interrupt_handler.InterruptCauseSignal))
			})
			Ω(success).Should(BeFalse())
			Ω(rt).Should(HaveTracked("BA", "A", "A", "RAE-A", "AA", "DC-BA", "RAE-B"))
			Ω(reporter.Did.Find("B")).Should(HaveBeenSkipped())
		})

		It("runs the teardown when the suite timeout elapses during a ReportAfterEach", func(_ SpecContext) {
			conf.Timeout = time.Millisecond * 100
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Context("container", Ordered, ContinueOnFailure, func() {
					BeforeAll(rt.T("BA", DC("DC-BA")))
					It("A", rt.T("A"))
					It("B", rt.T("B"))
					AfterAll(rt.T("AA"))
				})
				ReportAfterEach(func(ctx SpecContext, report types.SpecReport) {
					if report.LeafNodeText == "A" {
						<-ctx.Done()
					}
				})
			})
			Ω(success).Should(BeFalse())
			Ω(rt).Should(HaveTracked("BA", "A", "AA", "DC-BA"))
			Ω(reporter.Did.Find("A")).Should(HaveTimedOut())
			Ω(reporter.Did.Find("B")).Should(HaveBeenSkipped())
		}, NodeTimeout(time.Second*5))

		It("keeps why the spec that ran that teardown was skipped when the suite timeout elapsed", func(_ SpecContext) {
			conf.Timeout = time.Millisecond * 100
			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				Context("container", Ordered, ContinueOnFailure, func() {
					BeforeAll(rt.T("BA", DC("DC-BA")))
					It("A", rt.T("A"))
					It("B", rt.T("B"))
					AfterAll(rt.T("AA", func() { F("aa-fail") }))
				})
				ReportAfterEach(func(ctx SpecContext, report types.SpecReport) {
					if report.LeafNodeText == "A" {
						<-ctx.Done()
					}
				})
			})
			Ω(success).Should(BeFalse())
			Ω(rt).Should(HaveTracked("BA", "A", "AA", "DC-BA"))
			Ω(reporter.Did.Find("B")).Should(HaveFailed("aa-fail", FailureNodeType(types.NodeTypeAfterAll)))
			Ω(reporter.Did.Find("B")).Should(HaveKeptSkipReason("Spec skipped because the suite timeout elapsed"))
		}, NodeTimeout(time.Second*5))
	})

	Describe("passing contexts to DeferCleanups", func() {
		var times *TimeMap
		BeforeEach(func() {
			times = NewTimeMap()

			success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
				It("A", rt.T("A", func() {
					DeferCleanup(func(c context.Context, key string) {
						rt.Run(key)
						t := time.Now()
						<-c.Done()
						Ω(context.Cause(c)).Should(MatchError("node timeout occurred"))
						times.Set(key, time.Since(t))
					}, NodeTimeout(time.Millisecond*100), "dc-1")

					DeferCleanup(func(c SpecContext, key string) {
						rt.Run(key)
						t := time.Now()
						<-c.Done()
						Ω(context.Cause(c)).Should(MatchError("node timeout occurred"))
						times.Set(key, time.Since(t))
					}, NodeTimeout(time.Millisecond*100), "dc-2")

					DeferCleanup(func(c SpecContext, d context.Context, key string) {
						key = d.Value("key").(string) + key
						rt.Run(key)
						t := time.Now()
						<-c.Done()
						Ω(context.Cause(c)).Should(MatchError("node timeout occurred"))
						times.Set(key, time.Since(t))
					}, NodeTimeout(time.Millisecond*100), context.WithValue(context.Background(), "key", "dc"), "-3")

					DeferCleanup(func(d context.Context, key string) {
						key = d.Value("key").(string) + key
						rt.Run(key)
					}, context.WithValue(context.Background(), "key", "dc"), "-4")
				}))
			})
			Ω(success).Should(Equal(false))
		})

		It("should work", func() {
			Ω(rt).Should(HaveTracked("A", "dc-4", "dc-3", "dc-2", "dc-1"))
			Ω(reporter.Did.Find("A")).Should(HaveTimedOut())
			Ω(reporter.Did.Find("A").Failure.ProgressReport.CurrentNodeType).Should(Equal(types.NodeTypeCleanupAfterEach))

			Ω(times.Get("dc-1")).Should(BeElapsedAround(100*time.Millisecond, 50*time.Millisecond))
			Ω(times.Get("dc-2")).Should(BeElapsedAround(100*time.Millisecond, 50*time.Millisecond))
			Ω(times.Get("dc-3")).Should(BeElapsedAround(100*time.Millisecond, 50*time.Millisecond))
		})
	})

	Describe("passing contexts to TableEntries", func() {
		Describe("the happy path", func() {
			var times *TimeMap
			BeforeEach(func() {
				times = NewTimeMap()

				success, _ := RunFixture(CurrentSpecReport().LeafNodeText, func() {
					Context("container", func() {
						DescribeTable("timeout table",
							func(c SpecContext, d context.Context, key string) {
								key = d.Value("key").(string) + key
								rt.Run(CurrentSpecReport().LeafNodeText)
								t := time.Now()
								<-c.Done()
								times.Set(key, time.Since(t))
							},
							func(d context.Context, key string) string {
								key = d.Value("key").(string) + key
								return key
							},
							Entry(nil, context.WithValue(context.Background(), "key", "entry-"), "1", NodeTimeout(time.Millisecond)*100),
							Entry(nil, context.WithValue(context.Background(), "key", "entry-"), "2", SpecTimeout(time.Millisecond)*150),
						)

						DescribeTable("timeout table",
							func(c context.Context, key string) {
								rt.Run(CurrentSpecReport().LeafNodeText)
								t := time.Now()
								<-c.Done()
								times.Set(key, time.Since(t))
							},
							func(key string) string {
								return key
							},
							Entry(nil, "entry-3", NodeTimeout(time.Millisecond)*100),
							Entry(nil, "entry-4", SpecTimeout(time.Millisecond)*150),
						)

						DescribeTable("timeout table",
							func(c context.Context, key string) {
								key = c.Value("key").(string) + key
								rt.Run(CurrentSpecReport().LeafNodeText + "-" + key)
							},
							func(d context.Context, key string) string {
								key = d.Value("key").(string) + key
								return key
							},
							Entry(nil, context.WithValue(context.Background(), "key", "entry-"), "5"),
							Entry(nil, context.WithValue(context.Background(), "key", "entry-"), "6"),
						)
					})
				})
				Ω(success).Should(Equal(false))
			})

			It("should work", func() {
				Ω(rt).Should(HaveTracked("entry-1", "entry-2", "entry-3", "entry-4", "entry-5-entry-5", "entry-6-entry-6"))
				Ω(reporter.Did.Find("entry-1")).Should(HaveTimedOut())
				Ω(reporter.Did.Find("entry-2")).Should(HaveTimedOut())
				Ω(reporter.Did.Find("entry-3")).Should(HaveTimedOut())
				Ω(reporter.Did.Find("entry-4")).Should(HaveTimedOut())
				Ω(reporter.Did.Find("entry-1").Failure.ProgressReport.CurrentNodeType).Should(Equal(types.NodeTypeIt))

				Ω(times.Get("entry-1")).Should(BeElapsedAround(100*time.Millisecond, 50*time.Millisecond))
				Ω(times.Get("entry-2")).Should(BeElapsedAround(150*time.Millisecond, 50*time.Millisecond))
				Ω(times.Get("entry-3")).Should(BeElapsedAround(100*time.Millisecond, 50*time.Millisecond))
				Ω(times.Get("entry-4")).Should(BeElapsedAround(150*time.Millisecond, 50*time.Millisecond))
			})
		})

		Describe("the edge case in #1415", func() {
			var four = 4
			var nSix = -6
			DescribeTable("it supports receiving a SpecContext and works with nil parameters", func(ctx context.Context, num *int, s string, cVal string) {
				Ω(ctx).ShouldNot(BeNil())
				if num == nil {
					Ω(s).Should(Equal("nil"))
				} else {
					Ω(s).Should(Equal(strconv.Itoa(*num)))
				}
				if cVal != "" {
					Ω(ctx.Value("key")).Should(Equal(cVal))
				}
			},
				Entry("4", &four, "4", ""),
				Entry("-6", &nSix, "-6", ""),
				Entry("nil", nil, "nil", ""),
				Entry("4 with context value", context.WithValue(context.Background(), "key", "val"), &four, "4", "val"),
				Entry("nil with context value", context.WithValue(context.Background(), "key", "val"), nil, "nil", "val"),
			)
		})
	})
})
