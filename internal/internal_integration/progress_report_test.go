package internal_integration_test

import (
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/internal"
	. "github.com/onsi/ginkgo/v2/internal/test_helpers"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
)

// pollWatcher counts Ginkgo's progress polls so a node can block until it has been polled a given number of times.
// Call watchProgressPolls inside a RunFixture fixture, so it is attached before any polling timer starts, and Wait from the node.
type pollWatcher struct {
	lock    sync.Mutex
	polls   []time.Time
	want    int
	reached chan struct{}
}

func watchProgressPolls(want int) *pollWatcher {
	w := &pollWatcher{want: want, reached: make(chan struct{})}
	AttachProgressReporter(func() string {
		w.lock.Lock()
		defer w.lock.Unlock()
		w.polls = append(w.polls, time.Now())
		if len(w.polls) == w.want {
			close(w.reached)
		}
		return ""
	})
	return w
}

// Wait returns once the polls have happened, or after a generous cap if polling is broken, in which case
// the caller's assertions on the emitted reports fail.
func (w *pollWatcher) Wait() {
	select {
	case <-w.reached:
	case <-time.After(10 * time.Second):
	}
}

func (w *pollWatcher) Polls() []time.Time {
	w.lock.Lock()
	defer w.lock.Unlock()
	return append([]time.Time{}, w.polls...)
}

var _ = Describe("Progress Reporting", func() {
	AfterEach(func() {
		Ω(triggerProgressSignal).Should(BeNil(), "It should have unregistered the progress signal handler")
	})

	Context("when progress is reported in a BeforeSuite", func() {
		BeforeEach(func() {
			success, _ := RunFixture("emitting spec progress in a BeforeSuite", func() {
				BeforeSuite(func() {
					cl = types.NewCodeLocation(0)
					writer.Print("ginkgo-writer-content")
					triggerProgressSignal()
				})
				It("runs", func() {})
			})
			Ω(success).Should(BeTrue())
		})

		It("emits progress when asked and includes source code", func() {
			Ω(reporter.ProgressReports).Should(HaveLen(1))
			pr := reporter.ProgressReports[0]
			Ω(pr.Message).Should(Equal("{{bold}}You've requested a progress report:{{/}}"))
			Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeBeforeSuite))
			Ω(pr.LeafNodeLocation).Should(Equal(clLine(-1)))
			Ω(pr.CurrentStepText).Should(Equal(""))
			Ω(pr.CapturedGinkgoWriterOutput).Should(Equal("ginkgo-writer-content"))
			Ω(pr.SpecGoroutine().State).Should(Equal("running"))
			Ω(pr.SpecGoroutine().Stack).Should(HaveHighlightedStackLine(clLine(2)))

			By("validating that source code is extracted")
			targetCl := clLine(2)
			var functionCall types.FunctionCall
			for _, call := range pr.SpecGoroutine().Stack {
				if call.Filename == targetCl.FileName && call.Line == targetCl.LineNumber {
					functionCall = call
					break
				}
			}
			Ω(functionCall).ShouldNot(BeZero())
			//note - these are the lines from up above
			Ω(functionCall.Source).Should(Equal([]string{
				"\t\t\t\t\tcl = types.NewCodeLocation(0)",
				"\t\t\t\t\twriter.Print(\"ginkgo-writer-content\")",
				"\t\t\t\t\ttriggerProgressSignal()",
				"\t\t\t\t})",
				"\t\t\t\tIt(\"runs\", func() {})",
			}))
			Ω(functionCall.SourceHighlight).Should(Equal(2))
		})
	})

	Context("when progress is emitted in an It", func() {
		BeforeEach(func() {
			success, _ := RunFixture("emitting spec progress", func() {
				Describe("a container", func() {
					It("A", func() {
						cl = types.NewCodeLocation(0)
						triggerProgressSignal()
					})
				})
			})
			Ω(success).Should(BeTrue())
		})

		It("emits progress when asked ", func() {
			Ω(reporter.ProgressReports).Should(HaveLen(1))
			pr := reporter.ProgressReports[0]

			Ω(pr.ContainerHierarchyTexts).Should(ConsistOf("a container"))
			Ω(pr.LeafNodeLocation).Should(Equal(clLine(-1)))
			Ω(pr.LeafNodeText).Should(Equal("A"))

			Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeIt))
			Ω(pr.CurrentNodeLocation).Should(Equal(clLine(-1)))

			Ω(pr.CurrentStepText).Should(Equal(""))

			Ω(pr.SpecGoroutine().State).Should(Equal("running"))
			Ω(pr.SpecGoroutine().Stack).Should(HaveHighlightedStackLine(clLine(1)))
		})
	})

	Context("when progress is emitted from deep in recursion, so the runtime elides frames from the stack", func() {
		BeforeEach(func() {
			success, _ := RunFixture("emitting spec progress from deep in recursion", func() {
				It("A", func() {
					cl = types.NewCodeLocation(0)
					recurseThenRun(300, triggerProgressSignal)
				})
			})
			Ω(success).Should(BeTrue())
		})

		It("parses the stack and finds the spec goroutine", func() {
			Ω(reporter.ProgressReports).Should(HaveLen(1))
			pr := reporter.ProgressReports[0]
			Ω(pr.Goroutines).ShouldNot(BeEmpty())
			Ω(pr.SpecGoroutine().State).Should(Equal("running"))
			Ω(pr.SpecGoroutine().Stack).Should(HaveHighlightedStackLine(clLine(1)))
		})
	})

	Context("when progress is emitted in a setup node", func() {
		BeforeEach(func() {
			success, _ := RunFixture("emitting spec progress", func() {
				Describe("a container", func() {
					BeforeEach(func() {
						cl = types.NewCodeLocation(0)
						triggerProgressSignal()
					})

					It("A", func() {})
				})
			})
			Ω(success).Should(BeTrue())
		})

		It("emits progress when asked ", func() {
			Ω(reporter.ProgressReports).Should(HaveLen(1))
			pr := reporter.ProgressReports[0]

			Ω(pr.ContainerHierarchyTexts).Should(ConsistOf("a container"))
			Ω(pr.LeafNodeLocation).Should(Equal(clLine(4)))
			Ω(pr.LeafNodeText).Should(Equal("A"))

			Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeBeforeEach))
			Ω(pr.CurrentNodeLocation).Should(Equal(clLine(-1)))

			Ω(pr.CurrentStepText).Should(Equal(""))

			Ω(pr.SpecGoroutine().State).Should(Equal("running"))
			Ω(pr.SpecGoroutine().Stack).Should(HaveHighlightedStackLine(clLine(1)))
		})
	})

	Context("when progress is emitted in a By", func() {
		BeforeEach(func() {
			success, _ := RunFixture("emitting spec progress", func() {
				Describe("a container", func() {
					It("A", func() {
						cl = types.NewCodeLocation(0)
						By("B")
						By("C", func() {
							triggerProgressSignal()
						})
						By("D")
					})
				})
			})
			Ω(success).Should(BeTrue())
		})

		It("emits progress when asked and includes the By step", func() {
			Ω(reporter.ProgressReports).Should(HaveLen(1))
			pr := reporter.ProgressReports[0]

			Ω(pr.ContainerHierarchyTexts).Should(ConsistOf("a container"))
			Ω(pr.LeafNodeLocation).Should(Equal(clLine(-1)))
			Ω(pr.LeafNodeText).Should(Equal("A"))

			Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeIt))
			Ω(pr.CurrentNodeLocation).Should(Equal(clLine(-1)))

			Ω(pr.CurrentStepText).Should(Equal("C"))
			Ω(pr.CurrentStepLocation).Should(Equal(clLine(2)))

			Ω(pr.SpecGoroutine().State).Should(Equal("running"))
			Ω(pr.SpecGoroutine().Stack).Should(HaveHighlightedStackLine(clLine(3)))
		})
	})

	Context("when progress is emitted after a By", func() {
		BeforeEach(func() {
			success, _ := RunFixture("emitting spec progress", func() {
				Describe("a container", func() {
					It("A", func() {
						cl = types.NewCodeLocation(0)
						By("B")
						By("C")
						triggerProgressSignal()
						By("D")
					})
				})
			})
			Ω(success).Should(BeTrue())
		})

		It("emits progress when asked and includes the last run By step", func() {
			Ω(reporter.ProgressReports).Should(HaveLen(1))
			pr := reporter.ProgressReports[0]

			Ω(pr.ContainerHierarchyTexts).Should(ConsistOf("a container"))
			Ω(pr.LeafNodeLocation).Should(Equal(clLine(-1)))
			Ω(pr.LeafNodeText).Should(Equal("A"))

			Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeIt))
			Ω(pr.CurrentNodeLocation).Should(Equal(clLine(-1)))

			Ω(pr.CurrentStepText).Should(Equal("C"))
			Ω(pr.CurrentStepLocation).Should(Equal(clLine(2)))

			Ω(pr.SpecGoroutine().State).Should(Equal("running"))
			Ω(pr.SpecGoroutine().Stack).Should(HaveHighlightedStackLine(clLine(3)))
		})
	})

	Context("when progress is emitted in a node with no By", func() {
		BeforeEach(func() {
			success, _ := RunFixture("emitting spec progress", func() {
				Describe("a container", func() {
					BeforeEach(func() {
						By("B")
					})

					It("A", func() {
						cl = types.NewCodeLocation(0)
						triggerProgressSignal()
					})
				})
			})
			Ω(success).Should(BeTrue())
		})

		It("emits progress when asked and does not include the By step", func() {
			Ω(reporter.ProgressReports).Should(HaveLen(1))
			pr := reporter.ProgressReports[0]

			Ω(pr.ContainerHierarchyTexts).Should(ConsistOf("a container"))
			Ω(pr.LeafNodeLocation).Should(Equal(clLine(-1)))
			Ω(pr.LeafNodeText).Should(Equal("A"))

			Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeIt))
			Ω(pr.CurrentNodeLocation).Should(Equal(clLine(-1)))

			Ω(pr.CurrentStepText).Should(Equal(""))

			Ω(pr.SpecGoroutine().State).Should(Equal("running"))
			Ω(pr.SpecGoroutine().Stack).Should(HaveHighlightedStackLine(clLine(1)))
		})
	})

	Context("when a goroutine is launched by the spec", func() {
		BeforeEach(func() {
			success, _ := RunFixture("emitting spec progress", func() {
				Describe("a container", func() {
					It("A", func() {
						cl = types.NewCodeLocation(0)
						c := make(chan bool)
						go func() {
							c <- true
							<-c
						}()
						<-c
						triggerProgressSignal()
						c <- true
					})
				})
			})
			Ω(success).Should(BeTrue())
		})

		It("lists the goroutine as a line of interest", func() {
			Ω(reporter.ProgressReports).Should(HaveLen(1))
			pr := reporter.ProgressReports[0]

			Ω(pr.ContainerHierarchyTexts).Should(ConsistOf("a container"))
			Ω(pr.LeafNodeLocation).Should(Equal(clLine(-1)))
			Ω(pr.LeafNodeText).Should(Equal("A"))

			Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeIt))
			Ω(pr.CurrentNodeLocation).Should(Equal(clLine(-1)))

			Ω(pr.CurrentStepText).Should(Equal(""))

			Ω(pr.SpecGoroutine().State).Should(Equal("running"))
			Ω(pr.SpecGoroutine().Stack).Should(HaveHighlightedStackLine(clLine(7)))

			var waitingGoroutine types.Goroutine
			Ω(pr.HighlightedGoroutines()).Should(ContainElement(HaveField("State", "chan receive"), &waitingGoroutine))
			Ω(waitingGoroutine.Stack).Should(HaveHighlightedStackLine(clLine(2)), "the goroutine invocation")
			Ω(waitingGoroutine.Stack).Should(HaveHighlightedStackLine(clLine(4)), "the <-c line in the goroutine")
		})
	})

	Context("when a test takes longer then the configured PollProgressAfter", func() {
		var watcher *pollWatcher
		var start time.Time
		BeforeEach(func() {
			conf.PollProgressAfter = 300 * time.Millisecond
			conf.PollProgressInterval = 50 * time.Millisecond
			success, _ := RunFixture("emitting spec progress", func() {
				watcher = watchProgressPolls(2)
				Describe("a container", func() {
					It("A", func() {
						cl = types.NewCodeLocation(0)
						start = time.Now()
						watcher.Wait()
					})
				})
			})
			Ω(success).Should(BeTrue())
		})

		It("emits progress periodically", func() {
			Ω(len(reporter.ProgressReports)).Should(BeNumerically(">", 1))

			// the body goroutine is launched before the polling timer is created, so start can trail the timer by a
			// scheduling delay; the 50ms allowance covers it and still sits far above PollProgressInterval.
			// the interval timer only starts once the previous poll is done
			polls := watcher.Polls()
			Ω(polls[0].Sub(start)).Should(BeNumerically(">=", conf.PollProgressAfter-50*time.Millisecond))
			Ω(polls[1].Sub(polls[0])).Should(BeNumerically(">=", conf.PollProgressInterval))

			for _, pr := range reporter.ProgressReports {
				Ω(pr.Message).Should(Equal("{{bold}}Automatically polling progress:{{/}}"))
				Ω(pr.ContainerHierarchyTexts).Should(ConsistOf("a container"))
				Ω(pr.LeafNodeLocation).Should(Equal(clLine(-1)))
				Ω(pr.LeafNodeText).Should(Equal("A"))

				Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeIt))
				Ω(pr.CurrentNodeLocation).Should(Equal(clLine(-1)))
			}
		})
	})

	Context("when a test takes longer then the overridden PollProgressAfter", func() {
		var watcher *pollWatcher
		BeforeEach(func() {
			// only the decorators can produce a poll in time: if they were ignored the node would wait out the watcher's cap
			conf.PollProgressAfter = time.Hour
			conf.PollProgressInterval = time.Hour
			success, _ := RunFixture("emitting spec progress", func() {
				watcher = watchProgressPolls(2)
				Describe("a container", func() {
					It("A", func() {
						cl = types.NewCodeLocation(0)
						watcher.Wait()
					}, PollProgressAfter(20*time.Millisecond), PollProgressInterval(10*time.Millisecond))
				})
			})
			Ω(success).Should(BeTrue())
		})

		It("emits progress periodically", func() {
			Ω(len(reporter.ProgressReports)).Should(BeNumerically(">", 1))

			polls := watcher.Polls()
			Ω(polls[1].Sub(polls[0])).Should(BeNumerically(">=", 10*time.Millisecond))

			for _, pr := range reporter.ProgressReports {
				Ω(pr.ContainerHierarchyTexts).Should(ConsistOf("a container"))
				Ω(pr.LeafNodeLocation).Should(Equal(clLine(-1)))
				Ω(pr.LeafNodeText).Should(Equal("A"))

				Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeIt))
				Ω(pr.CurrentNodeLocation).Should(Equal(clLine(-1)))
			}
		})
	})

	Context("SynchronizedBeforeSuite can also be decorated", func() {
		BeforeEach(func() {
			conf.PollProgressAfter = time.Hour
			conf.PollProgressInterval = time.Hour
			success, _ := RunFixture("emitting spec progress", func() {
				watcher := watchProgressPolls(2)
				SynchronizedBeforeSuite(func() []byte {
					cl = types.NewCodeLocation(0)
					return []byte("hello")
				}, func(_ []byte) {
					watcher.Wait()
				}, PollProgressAfter(20*time.Millisecond), PollProgressInterval(10*time.Millisecond))
				Describe("a container", func() {
					It("A", func() {})
				})
			})
			Ω(success).Should(BeTrue())
		})

		It("emits progress periodically", func() {
			Ω(len(reporter.ProgressReports)).Should(BeNumerically(">", 1))

			for _, pr := range reporter.ProgressReports {
				Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeSynchronizedBeforeSuite))
				Ω(pr.CurrentNodeLocation).Should(Equal(clLine(-1)))
			}
		})
	})

	Context("DeferCleanup can also be decorated", func() {
		BeforeEach(func() {
			conf.PollProgressAfter = time.Hour
			conf.PollProgressInterval = time.Hour
			success, _ := RunFixture("emitting spec progress", func() {
				watcher := watchProgressPolls(2)
				Describe("a container", func() {
					It("A", func() {
						cl = types.NewCodeLocation(0)
						DeferCleanup(func() {
							watcher.Wait()
						}, PollProgressAfter(20*time.Millisecond), PollProgressInterval(10*time.Millisecond))
					})
				})
			})
			Ω(success).Should(BeTrue())
		})

		It("emits progress periodically", func() {
			Ω(len(reporter.ProgressReports)).Should(BeNumerically(">", 1))

			for _, pr := range reporter.ProgressReports {
				Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeCleanupAfterEach))
				Ω(pr.CurrentNodeLocation).Should(Equal(clLine(1)))
			}
		})
	})

	Context("when an additional progress report provider has been registered with the current context", func() {
		BeforeEach(func() {
			success, _ := RunFixture("emitting spec progress", func() {
				Describe("a container", func() {
					It("A", func(ctx SpecContext) {
						cancel := ctx.AttachProgressReporter(func() string { return "Some Additional Information" })
						cl = types.NewCodeLocation(0)
						triggerProgressSignal()
						cancel()
						ctx.AttachProgressReporter(func() string { return "Some Different Information (never cancelled)" })
						triggerProgressSignal()
						cancel = ctx.AttachProgressReporter(func() string { return "Yet More Information" })
						triggerProgressSignal()
						cancel()
						triggerProgressSignal()
					})

					AfterEach(func() {
						triggerProgressSignal()
					})
				})
			})
			Ω(success).Should(BeTrue())
		})

		It("includes information from that progress report provider", func() {
			Ω(reporter.ProgressReports).Should(HaveLen(5))
			pr := reporter.ProgressReports[0]

			Ω(pr.ContainerHierarchyTexts).Should(ConsistOf("a container"))
			Ω(pr.LeafNodeLocation).Should(Equal(clLine(-2)))
			Ω(pr.LeafNodeText).Should(Equal("A"))

			Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeIt))
			Ω(pr.CurrentNodeLocation).Should(Equal(clLine(-2)))

			Ω(pr.CurrentStepText).Should(Equal(""))

			Ω(pr.SpecGoroutine().State).Should(Equal("running"))
			Ω(pr.SpecGoroutine().Stack).Should(HaveHighlightedStackLine(clLine(1)))
			Ω(pr.AdditionalReports).Should(Equal([]string{"Some Additional Information"}))

			pr = reporter.ProgressReports[1]
			Ω(pr.AdditionalReports).Should(Equal([]string{"Some Different Information (never cancelled)"}))

			pr = reporter.ProgressReports[2]
			Ω(pr.AdditionalReports).Should(Equal([]string{"Some Different Information (never cancelled)", "Yet More Information"}))

			pr = reporter.ProgressReports[3]
			Ω(pr.AdditionalReports).Should(Equal([]string{"Some Different Information (never cancelled)"}))

			pr = reporter.ProgressReports[4]
			Ω(pr.CurrentNodeType).Should(Equal(types.NodeTypeAfterEach))
			Ω(pr.AdditionalReports).Should(BeEmpty())
		})
	})

	Context("when a global progress report provider has been registered", func() {
		BeforeEach(func() {
			success, _ := RunFixture("emitting spec progress", func() {
				Describe("a container", func() {
					It("A", func(ctx SpecContext) {
						cancelGlobal := AttachProgressReporter(func() string { return "Some Global Information" })
						AttachProgressReporter(func() string { return "Some More (Never Cancelled) Global Information" })
						ctx.AttachProgressReporter(func() string { return "Some Additional Information" })
						cl = types.NewCodeLocation(0)
						triggerProgressSignal()
						cancelGlobal()
						triggerProgressSignal()
					})

					It("B", func() {
						triggerProgressSignal()
					})
				})
			})
			Ω(success).Should(BeTrue())
		})

		It("includes information from that progress report provider", func() {
			Ω(reporter.ProgressReports).Should(HaveLen(3))
			pr := reporter.ProgressReports[0]

			Ω(pr.LeafNodeText).Should(Equal("A"))
			Ω(pr.AdditionalReports).Should(Equal([]string{"Some Additional Information", "Some Global Information", "Some More (Never Cancelled) Global Information"}))

			pr = reporter.ProgressReports[1]
			Ω(pr.LeafNodeText).Should(Equal("A"))
			Ω(pr.AdditionalReports).Should(Equal([]string{"Some Additional Information", "Some More (Never Cancelled) Global Information"}))

			pr = reporter.ProgressReports[2]
			Ω(pr.LeafNodeText).Should(Equal("B"))
			Ω(pr.AdditionalReports).Should(Equal([]string{"Some More (Never Cancelled) Global Information"}))
		})
	})

	Context("when a progress reporter calls back into Ginkgo", func() {
		var elapsed time.Duration
		BeforeEach(func() {
			success, _ := RunFixture("emitting spec progress", func() {
				Describe("a container", func() {
					It("A", func(ctx SpecContext) {
						AttachProgressReporter(func() string {
							return "global reporter sees " + CurrentSpecReport().LeafNodeText
						})
						ctx.AttachProgressReporter(func() string {
							return "context reporter sees " + CurrentSpecReport().LeafNodeText
						})
						t := time.Now()
						triggerProgressSignal()
						elapsed = time.Since(t)
					})
				})
			})
			Ω(success).Should(BeTrue())
		})

		It("does not deadlock: the reporters can call CurrentSpecReport()", func() {
			Ω(elapsed).Should(BeNumerically("<", internal.ProgressReporterDeadline/2))
			Ω(reporter.ProgressReports).Should(HaveLen(1))
			Ω(reporter.ProgressReports[0].AdditionalReports).Should(Equal([]string{"context reporter sees A", "global reporter sees A"}))
		})
	})

	Context("when a global progress reporter fails", func() {
		BeforeEach(func() {
			success, _ := RunFixture("emitting spec progress", func() {
				Describe("a container", func() {
					It("A", func(ctx SpecContext) {
						AttachProgressReporter(func() string {
							F("bam")
							return "Some Global Information"
						})
						triggerProgressSignal()
					})
				})
			})
			Ω(success).Should(BeFalse())
		})

		It("marks the spec as failed", func() {
			Ω(reporter.Did.Find("A")).Should(HaveFailed("bam"))
		})
	})

})
