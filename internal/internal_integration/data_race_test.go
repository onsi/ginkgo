package internal_integration_test

import (
	"sync"
	"sync/atomic"
	"time"
	_ "unsafe"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/internal/parallel_support"
	. "github.com/onsi/ginkgo/v2/internal/test_helpers"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
)

// A suite takes the counter when it builds its tree, so substituting it here never reaches the suite that runs these specs.
//
//go:linkname raceErrors github.com/onsi/ginkgo/v2/internal.raceErrors
var raceErrors func() int

type racingClient struct {
	parallel_support.Client
	onWillRun func()
	onDidRun  func()
}

func (c racingClient) PostSpecWillRun(spec parallel_support.SpecWillRun) {
	if c.onWillRun != nil {
		c.onWillRun()
	}
	c.Client.PostSpecWillRun(spec)
}

// lateProc1Client holds process 1 back at the start of its suite until another process has aborted
type lateProc1Client struct {
	parallel_support.Client
}

func (c lateProc1Client) PostSuiteWillBegin(report types.Report, specIdentities []string) error {
	err := c.Client.PostSuiteWillBegin(report, specIdentities)
	if report.SuiteConfig.ParallelProcess == 1 {
		waitForAbort(c.Client)
	}
	return err
}

func waitForAbort(client parallel_support.Client) bool {
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if client.ShouldAbort() {
			return true
		}
	}
	return false
}

func (c racingClient) PostDidRun(report types.SpecReport) error {
	if c.onDidRun != nil {
		c.onDidRun()
	}
	return c.Client.PostDidRun(report)
}

var _ = Describe("Data races", func() {
	const message = "Data race detected.  See the race detector's report for the goroutines involved."
	const suiteReason = "Data race detected"

	var races *atomic.Int64
	var race func()
	var success bool

	BeforeEach(func() {
		original := raceErrors
		DeferCleanup(func() { raceErrors = original })
		races = &atomic.Int64{}
		races.Store(3) // reported before the suite, by a plain Go test say
		raceErrors = func() int { return int(races.Load()) }
		race = func() { races.Add(1) }
	})

	run := func(fixture func()) {
		GinkgoHelper()
		success, _ = RunFixture("data races", fixture)
	}

	Describe("in a spec", func() {
		var afterEachReport, afterSuiteReport func() types.SpecReport

		BeforeEach(func() {
			var each Reports
			var suite types.Report
			afterEachReport = func() types.SpecReport { return each.Find("races") }
			afterSuiteReport = func() types.SpecReport { return Reports(suite.SpecReports).Find("races") }
			run(func() {
				Describe("container", func() {
					BeforeEach(rt.T("bef"))
					It("races", cl, rt.T("races", race))
					It("does not race", rt.T("does not race"))
					It("races twice", rt.T("races twice", func() {
						race()
						race()
					}))
					ReportAfterEach(func(report SpecReport) { each = append(each, report) })
				})
				ReportAfterSuite("report", func(report Report) { suite = report })
			})
		})

		It("fails that spec at its leaf node, and no other", func() {
			Ω(success).Should(BeFalse())
			Ω(reporter.End).Should(BeASuiteSummary(false, NSpecs(3), NPassed(1), NFailed(2)))
			Ω(reporter.End.SpecialSuiteFailureReasons).Should(BeEmpty())
			raced := reporter.Did.Find("races")
			Ω(raced).Should(HaveFailed(Equal(message), cl, types.FailureNodeIsLeafNode, FailureNodeType(types.NodeTypeIt)))
			Ω(raced.AdditionalFailures).Should(BeEmpty())
			Ω(reporter.Did.Find("does not race")).Should(HavePassed())
		})

		It("adds one failure however many races the spec has", func() {
			Ω(reporter.Did.Find("races twice")).Should(HaveFailed(message))
			Ω(reporter.Did.Find("races twice").AdditionalFailures).Should(BeEmpty())
		})

		It("shows the failure to reporters as it happens, and to ReportAfterEach and ReportAfterSuite", func() {
			Ω(reporter.Failures).Should(ConsistOf(HaveField("Failure.Message", Equal(message)), HaveField("Failure.Message", Equal(message))))
			Ω(afterEachReport()).Should(HaveFailed(message))
			Ω(afterSuiteReport()).Should(HaveFailed(message))
		})
	})

	It("places the failure in the timeline after what the spec wrote, and before what its ReportAfterEach writes", func() {
		run(func() {
			ReportAfterEach(func(_ SpecReport) { writer.Print("987654321") })
			It("A", func() {
				writer.Print("0123456789")
				race()
			})
		})
		Ω(reporter.Did.Find("A")).Should(HaveFailed(message, TLWithOffset(10), CapturedGinkgoWriterOutput("0123456789987654321")))
	})

	It("ignores the races counted before the suite", func() {
		run(func() { It("A", rt.T("A")) })
		Ω(success).Should(BeTrue())
		Ω(reporter.End.SpecialSuiteFailureReasons).Should(BeEmpty())
	})

	It("keeps a spec's own failure as the primary one", func() {
		run(func() {
			It("A", func() {
				race()
				F("boom", cl)
			})
		})
		Ω(reporter.Did.Find("A")).Should(HaveFailed("boom", cl))
		Ω(reporter.Did.Find("A").AdditionalFailures).Should(ConsistOf(And(
			HaveField("State", types.SpecStateFailed),
			HaveField("Failure.Message", Equal(message)),
		)))
	})

	It("fails a spec that skipped, and keeps why it skipped", func() {
		run(func() {
			It("A", func() {
				race()
				FixtureSkip("not today")
			})
		})
		Ω(success).Should(BeFalse())
		Ω(reporter.Did.Find("A")).Should(HaveFailed(message))
		Ω(reporter.Did.Find("A")).Should(HaveKeptSkipReason("not today"))
	})

	DescribeTable("reaches its verdict without racing with a goroutine that asks for the current spec's report", func(expected string, body func(), reportAfterEach ...func()) {
		var report types.SpecReport
		var stopAsking func()
		specDone := false
		raceErrors = func() int {
			if stopAsking != nil {
				// the second look, once the verdict is in
				stopAsking()
			} else if specDone {
				// the first look after the spec ran: the verdict follows it
				stop, stopped := make(chan struct{}), make(chan struct{})
				go func() {
					defer close(stopped)
					for {
						report = CurrentSpecReport()
						select {
						case <-stop:
							return
						default:
						}
					}
				}()
				stopAsking = sync.OnceFunc(func() {
					// the runner holds no lock here, so without one around the verdict nothing orders it before these reads
					time.Sleep(50 * time.Millisecond)
					close(stop)
					<-stopped
				})
			}
			return int(races.Load())
		}
		run(func() {
			It("A", func() {
				specDone = true
				race()
				body()
			})
			for _, body := range reportAfterEach {
				ReportAfterEach(func(_ SpecReport) { body() })
			}
		})
		Ω(stopAsking).ShouldNot(BeNil())
		Ω(report).Should(HaveFailed(expected))
		Ω(reporter.Did.Find("A")).Should(HaveFailed(expected))
	},
		Entry("when the race is the spec's only failure", message, func() {}),
		Entry("when the spec failed too", "boom", func() { F("boom") }),
		Entry("when a ReportAfterEach then fails", "reporter failed", func() {}, func() { F("reporter failed") }),
	)

	Describe("with several attempts", func() {
		It("does not retry a spec because it raced", func() {
			run(func() { It("A", FlakeAttempts(3), rt.T("A", race)) })
			Ω(rt).Should(HaveTracked("A"))
			Ω(reporter.Did.Find("A")).Should(HaveFailed(message, NumAttempts(1)))
		})

		It("fails a spec that raced in an early attempt and passed in a later one", func() {
			run(func() {
				attempt := 0
				It("A", FlakeAttempts(3), rt.T("A", func() {
					attempt++
					if attempt == 1 {
						race()
						F("flaked")
					}
				}))
			})
			Ω(rt).Should(HaveTracked("A", "A"))
			Ω(success).Should(BeFalse())
			Ω(reporter.Did.Find("A")).Should(HaveFailed(message, NumAttempts(2)))
			Ω(reporter.Did.Find("A").AdditionalFailures).Should(ConsistOf(HaveField("Failure.Message", ContainSubstring("flaked"))))
		})

		It("runs every repetition of a MustPassRepeatedly spec", func() {
			run(func() { It("A", MustPassRepeatedly(3), rt.T("A", race)) })
			Ω(rt).Should(HaveTracked("A", "A", "A"))
			Ω(reporter.Did.Find("A")).Should(HaveFailed(message, NumAttempts(3)))
			Ω(reporter.Did.Find("A").AdditionalFailures).Should(BeEmpty())
		})

		It("reaches its verdict after AfterEach and DeferOnFailure have had their chance to run", func() {
			var failedInAfterEach bool
			run(func() {
				BeforeEach(func() { DeferOnFailure(rt.T("on-failure")) })
				It("A", rt.T("A", race))
				AfterEach(rt.T("aft", func() { failedInAfterEach = CurrentSpecReport().Failed() }))
			})
			Ω(rt).Should(HaveTracked("A", "aft"))
			Ω(failedInAfterEach).Should(BeFalse())
			Ω(reporter.Did.Find("A")).Should(HaveFailed(message))
		})
	})

	Describe("in a reporting node of a spec", func() {
		It("fails the spec for a race in ReportBeforeEach", func() {
			run(func() {
				ReportBeforeEach(func(_ SpecReport) { race() })
				It("A", rt.T("A"))
			})
			Ω(rt).Should(HaveTracked("A"))
			Ω(reporter.Did.Find("A")).Should(HaveFailed(message))
			Ω(reporter.End.SpecialSuiteFailureReasons).Should(BeEmpty())
		})

		It("fails the spec for a race in ReportAfterEach", func() {
			run(func() {
				ReportAfterEach(func(_ SpecReport) { race() })
				It("A", rt.T("A"))
			})
			Ω(reporter.Did.Find("A")).Should(HaveFailed(message))
			Ω(reporter.End.SpecialSuiteFailureReasons).Should(BeEmpty())
		})

		It("adds one failure when the spec and its ReportAfterEach both race", func() {
			run(func() {
				ReportAfterEach(func(_ SpecReport) { race() })
				It("A", rt.T("A", race))
			})
			Ω(reporter.Did.Find("A")).Should(HaveFailed(message))
			Ω(reporter.Did.Find("A").AdditionalFailures).Should(BeEmpty())
		})

		It("still reports a ReportAfterEach that fails after a race, and skips the rest of the Ordered container for it", func() {
			run(func() {
				Describe("container", Ordered, func() {
					It("A", rt.T("A", race))
					It("B", rt.T("B"))
					ReportAfterEach(func(report SpecReport) {
						if report.LeafNodeText == "A" {
							F("reporter failed")
						}
					})
				})
			})
			Ω(rt).Should(HaveTracked("A"))
			Ω(reporter.Did.Find("A")).Should(HaveFailed("reporter failed"))
			Ω(reporter.Did.Find("A").AdditionalFailures).Should(ConsistOf(HaveField("Failure.Message", Equal(message))))
		})
	})

	Describe("in an Ordered container", func() {
		fixture := func(decorators ...any) func() {
			return func() {
				Describe("container", append(decorators, Ordered, func() {
					BeforeAll(rt.T("BA", race))
					It("A", rt.T("A"))
					It("B", rt.T("B"))
					It("C", rt.T("C", race))
					AfterAll(rt.T("AA"))
				})...)
				AfterSuite(rt.T("AS"))
			}
		}

		DescribeTable("runs the later specs and the teardown as if there had been no race", func(continueOnFailure bool) {
			decorators := []any{}
			if continueOnFailure {
				decorators = append(decorators, ContinueOnFailure)
			}
			run(fixture(decorators...))
			Ω(rt).Should(HaveTracked("BA", "A", "B", "C", "AA", "AS"))
			Ω(success).Should(BeFalse())
			Ω(reporter.Did.Find("A")).Should(HaveFailed(message))
			Ω(reporter.Did.Find("B")).Should(HavePassed())
			Ω(reporter.Did.Find("C")).Should(HaveFailed(message))
		},
			Entry("by default", false),
			Entry("with ContinueOnFailure", true),
		)

		It("stops at the raced spec with --fail-fast, and still tears the container down", func() {
			SetUpForParallel(2)
			conf.FailFast = true
			run(fixture())
			Ω(rt).Should(HaveTracked("BA", "A", "AA", "AS"))
			Ω(reporter.Did.Find("A")).Should(HaveFailed(message))
			Ω(reporter.Did.WithState(types.SpecStateSkipped).Names()).Should(Equal([]string{"B", "C"}))
			Ω(client.ShouldAbort()).Should(BeTrue())
		})
	})

	Describe("in a suite node", func() {
		DescribeTable("fails that node and runs everything else", func(nodeType types.NodeType) {
			raceIn := func(t types.NodeType) func() {
				return rt.T(t.String(), func() {
					if t == nodeType {
						race()
					}
				})
			}
			run(func() {
				ReportBeforeSuite(func(_ Report) { raceIn(types.NodeTypeReportBeforeSuite)() })
				BeforeSuite(func() {
					raceIn(types.NodeTypeBeforeSuite)()
					DeferCleanup(raceIn(types.NodeTypeCleanupAfterSuite))
				})
				It("A", rt.T("A"))
				AfterSuite(raceIn(types.NodeTypeAfterSuite))
				ReportAfterSuite("report", func(_ Report) { raceIn(types.NodeTypeReportAfterSuite)() })
			})
			Ω(rt).Should(HaveTracked("ReportBeforeSuite", "BeforeSuite", "A", "AfterSuite", "DeferCleanup (Suite)", "ReportAfterSuite"))
			Ω(success).Should(BeFalse())
			Ω(reporter.Did.Find("A")).Should(HavePassed())
			Ω(reporter.Did.FindByLeafNodeType(nodeType)).Should(HaveFailed(Equal(message), FailureNodeType(nodeType)))
			Ω(reporter.Did.WithState(types.SpecStateFailed)).Should(HaveLen(1))
			Ω(reporter.End).Should(BeASuiteSummary(false, NSpecs(1), NPassed(1)))
			Ω(reporter.End.SpecialSuiteFailureReasons).Should(BeEmpty())
		},
			Entry(nil, types.NodeTypeReportBeforeSuite),
			Entry(nil, types.NodeTypeBeforeSuite),
			Entry(nil, types.NodeTypeAfterSuite),
			Entry(nil, types.NodeTypeCleanupAfterSuite),
			Entry(nil, types.NodeTypeReportAfterSuite),
		)

		Context("with --fail-fast", func() {
			BeforeEach(func() {
				conf.FailFast = true
			})

			It("runs neither the specs nor the suite's setup and teardown after a race in ReportBeforeSuite, as for any other failure", func() {
				run(func() {
					ReportBeforeSuite(func(_ Report) { rt.T("RBS", race)() })
					BeforeSuite(rt.T("BS"))
					It("A", rt.T("A"))
					AfterSuite(rt.T("AS"))
				})
				Ω(rt).Should(HaveTracked("RBS"))
				Ω(success).Should(BeFalse())
				Ω(reporter.Did).Should(ConsistOf(HaveFailed(message, types.NodeTypeReportBeforeSuite)))
				Ω(reporter.End.SpecialSuiteFailureReasons).Should(BeEmpty())
			})

			It("skips the specs after a race in BeforeSuite, and still runs the teardown", func() {
				run(func() {
					BeforeSuite(rt.T("BS", race))
					It("A", rt.T("A"))
					AfterSuite(rt.T("AS"))
				})
				Ω(rt).Should(HaveTracked("BS", "AS"))
				Ω(success).Should(BeFalse())
				Ω(reporter.Did.FindByLeafNodeType(types.NodeTypeBeforeSuite)).Should(HaveFailed(message))
				Ω(reporter.Did.Find("A")).Should(HaveBeenSkipped())
			})
		})

		It("still keeps the specs from running when BeforeSuite fails as well", func() {
			run(func() {
				BeforeSuite(rt.T("BS", func() {
					race()
					F("boom")
				}))
				It("A", rt.T("A"))
			})
			Ω(rt).Should(HaveTracked("BS"))
			Ω(reporter.Did.FindByLeafNodeType(types.NodeTypeBeforeSuite)).Should(HaveFailed("boom"))
			Ω(reporter.Did.FindByLeafNodeType(types.NodeTypeBeforeSuite).AdditionalFailures).Should(HaveLen(1))
		})
	})

	Describe("when there is nothing to blame", func() {
		It("fails the suite for a race during tree construction, and runs its specs", func() {
			run(func() {
				Describe("container", func() {
					race()
					It("A", rt.T("A"))
				})
				BeforeSuite(rt.T("BS"))
			})
			Ω(rt).Should(HaveTracked("BS", "A"))
			Ω(success).Should(BeFalse())
			Ω(reporter.Did.WithState(types.SpecStateFailed)).Should(BeEmpty())
			Ω(reporter.End.SuiteSucceeded).Should(BeFalse())
			Ω(reporter.End.SpecialSuiteFailureReasons).Should(Equal([]string{suiteReason}))
		})

		It("gives the reason once for races between specs", func() {
			SetUpForParallel(2)
			conf.ParallelProcess = 2
			client = racingClient{Client: client, onDidRun: race}
			run(func() {
				It("A", rt.T("A"))
				It("B", rt.T("B"))
			})
			Ω(rt.TrackedRuns()).Should(ConsistOf("A", "B"))
			Ω(success).Should(BeFalse())
			Ω(reporter.Did.WithState(types.SpecStatePassed)).Should(HaveLen(2))
			Ω(reporter.End.SpecialSuiteFailureReasons).Should(Equal([]string{suiteReason}))
		})

		It("does not blame a pending or filtered-out spec for which nothing ran", func() {
			SetUpForParallel(2)
			conf.ParallelProcess = 2
			conf.SkipStrings = []string{"filtered out"}
			client = racingClient{Client: client, onWillRun: race}
			run(func() {
				PIt("pending", rt.T("pending"))
				It("filtered out", rt.T("filtered out"))
			})
			Ω(success).Should(BeFalse())
			Ω(reporter.Did.Find("pending")).Should(BePending())
			Ω(reporter.Did.Find("filtered out")).Should(HaveBeenSkipped())
			Ω(reporter.End.SpecialSuiteFailureReasons).Should(Equal([]string{suiteReason}))
		})

		It("blames a pending spec whose reporting node raced", func() {
			run(func() {
				ReportAfterEach(func(_ SpecReport) { race() })
				PIt("pending", rt.T("pending"))
			})
			Ω(reporter.Did.Find("pending")).Should(HaveFailed(message))
			Ω(reporter.End.SpecialSuiteFailureReasons).Should(BeEmpty())
		})

		Context("with --fail-fast", func() {
			BeforeEach(func() {
				conf.FailFast = true
			})

			It("runs nothing but the suite's reports after a race during tree construction", func() {
				run(func() {
					Describe("container", func() {
						race()
						It("A", rt.T("A"))
					})
					BeforeSuite(rt.T("BS"))
					AfterSuite(rt.T("AS"))
					ReportAfterSuite("report", func(_ Report) { rt.Run("RAS") })
				})
				Ω(rt).Should(HaveTracked("RAS"))
				Ω(success).Should(BeFalse())
				Ω(reporter.End.SpecialSuiteFailureReasons).Should(Equal([]string{suiteReason}))
			})

			It("skips the specs that follow a race between specs, and tells the other processes to abort", func() {
				SetUpForParallel(2)
				conf.ParallelProcess = 2
				client = racingClient{Client: client, onDidRun: race}
				run(func() {
					Describe("container", Ordered, func() {
						It("A", rt.T("A"))
						It("B", rt.T("B"))
						AfterAll(rt.T("AA", func() { F("teardown failed") }))
					})
					AfterSuite(rt.T("AS"))
				})
				Ω(rt).Should(HaveTracked("A", "AA", "AS"))
				Ω(client.ShouldAbort()).Should(BeTrue())
				Ω(reporter.Did.Find("A")).Should(HavePassed())
				Ω(reporter.Did.Find("B")).Should(HaveFailed("teardown failed"))
				Ω(reporter.Did.Find("B")).Should(HaveKeptSkipReason("Spec skipped because a data race was detected and --fail-fast is set"))
				Ω(reporter.End.SpecialSuiteFailureReasons).Should(Equal([]string{suiteReason}))
			})
		})

		It("fails the suite for a race after the last spec", func() {
			SetUpForParallel(2)
			conf.ParallelProcess = 2
			client = racingClient{Client: client, onDidRun: race}
			run(func() { It("A", rt.T("A")) })
			Ω(success).Should(BeFalse())
			Ω(reporter.Did.Find("A")).Should(HavePassed())
			Ω(reporter.End.SpecialSuiteFailureReasons).Should(Equal([]string{suiteReason}))
		})
	})

	Describe("in parallel", func() {
		var aggregated types.Report

		// each process has a race count of its own, as real ones do
		runInParallel := func(fixture func(proc int, race func()), wrapClient ...func(parallel_support.Client) parallel_support.Client) {
			SetUpForParallelWithAllProcs(2)
			for _, wrap := range wrapClient {
				client = wrap(client)
			}
			aggregated = types.Report{}
			success = RunFixtureInParallel("data races", func(proc int) {
				count := &atomic.Int64{}
				raceErrors = func() int { return int(count.Load()) }
				fixture(proc, func() { count.Add(1) })
				ReportAfterSuite("report", func(report Report) { aggregated = report })
			})
		}

		It("fails the spec that raced on another process in the aggregated report", func() {
			started := map[string]chan struct{}{"A": make(chan struct{}), "B": make(chan struct{})}
			runInParallel(func(proc int, race func()) {
				// each spec holds its process until the other has started, so each process runs one
				spec := func(name, other string) {
					It(name, func() {
						close(started[name])
						select {
						case <-started[other]:
						case <-time.After(10 * time.Second):
						}
						if proc == 2 {
							race()
						}
					})
				}
				spec("A", "B")
				spec("B", "A")
			})
			Ω(success).Should(BeFalse())
			Ω(aggregated).Should(BeASuiteSummary(false, NSpecs(2), NPassed(1), NFailed(1)))
			Ω(Reports(aggregated.SpecReports).WithState(types.SpecStateFailed)).Should(ConsistOf(And(
				HaveFailed(message),
				HaveField("ParallelProcess", 2),
			)))
			Ω(aggregated.SpecialSuiteFailureReasons).Should(BeEmpty())
		})

		It("gives the reason once when every process has a race to report and nothing to blame", func() {
			runInParallel(func(_ int, race func()) {
				Describe("container", func() {
					race()
					It("A", rt.T("A"))
				})
			})
			Ω(rt).Should(HaveTracked("A"))
			Ω(aggregated.SuiteSucceeded).Should(BeFalse())
			Ω(aggregated.SpecialSuiteFailureReasons).Should(Equal([]string{suiteReason}))
		})

		It("tells the other processes not to run BeforeSuite after a race in ReportBeforeSuite with --fail-fast", func() {
			conf.FailFast = true
			runInParallel(func(_ int, race func()) {
				ReportBeforeSuite(func(_ Report) { rt.T("RBS", race)() })
				BeforeSuite(rt.T("BS"))
				It("A", rt.T("A"))
				AfterSuite(rt.T("AS"))
			})
			Ω(rt).Should(HaveTracked("RBS"))
			Ω(success).Should(BeFalse())
			Ω(aggregated.SpecialSuiteFailureReasons).ShouldNot(ContainElement("Suite skipped in BeforeSuite"))
		})

		It("runs nothing, and leaves no process waiting for SynchronizedBeforeSuite, after a race in process 1's tree with --fail-fast", func() {
			conf.FailFast = true
			runInParallel(func(proc int, race func()) {
				Describe("container", func() {
					if proc == 1 {
						race()
					}
					It("A", rt.T("A"))
				})
				SynchronizedBeforeSuite(func() []byte {
					rt.Run("proc-1")
					return nil
				}, func(_ []byte) {
					rt.Run("all-procs")
				})
			})
			Ω(rt).Should(HaveTrackedNothing())
			Ω(success).Should(BeFalse())
			Ω(aggregated.SpecialSuiteFailureReasons).Should(ConsistOf(suiteReason, "Interrupted by Other Ginkgo Process"))
		})

		Context("when process 2 races in its tree with --fail-fast", func() {
			var reportBeforeSuite func()

			fixture := func(proc int, race func()) {
				Describe("container", func() {
					if proc == 2 {
						race()
					}
					It("A", rt.T("A"))
				})
				ReportBeforeSuite(func(_ Report) { rt.T("RBS", reportBeforeSuite)() })
				BeforeSuite(rt.T("BS"))
			}

			BeforeEach(func() {
				conf.FailFast = true
			})

			It("aborts while process 1's ReportBeforeSuite is still running, so that nothing follows it but reports", func() {
				aborted := false
				reportBeforeSuite = func() { aborted = waitForAbort(client) }
				runInParallel(fixture)
				Ω(aborted).Should(BeTrue())
				Ω(rt).Should(HaveTracked("RBS"))
				Ω(success).Should(BeFalse())
				Ω(Reports(aggregated.SpecReports).FindByLeafNodeType(types.NodeTypeReportBeforeSuite)).Should(HavePassed())
				Ω(aggregated.SpecialSuiteFailureReasons).Should(ConsistOf(suiteReason, "Interrupted by Other Ginkgo Process"))
			})

			It("lets a ReportBeforeSuite that starts after the abort run for longer than the grace period", func() {
				conf.GracePeriod = 500 * time.Millisecond
				abortedFirst := false
				reportBeforeSuite = func() {
					abortedFirst = client.ShouldAbort()
					time.Sleep(time.Second)
				}
				runInParallel(fixture, func(c parallel_support.Client) parallel_support.Client { return lateProc1Client{c} })
				Ω(abortedFirst).Should(BeTrue())
				Ω(rt).Should(HaveTracked("RBS"))
				Ω(success).Should(BeFalse())
				Ω(Reports(aggregated.SpecReports).FindByLeafNodeType(types.NodeTypeReportBeforeSuite)).Should(HavePassed())
			})
		})

		It("does not tell the other processes that ReportBeforeSuite or SynchronizedBeforeSuite failed", func() {
			runInParallel(func(_ int, race func()) {
				ReportBeforeSuite(func(_ Report) { race() })
				SynchronizedBeforeSuite(func() []byte {
					rt.Run("proc-1")
					race()
					return nil
				}, func(_ []byte) {
					rt.Run("all-procs")
				})
				It("A", rt.T("A"))
			})
			Ω(rt.TrackedRuns()).Should(ConsistOf("proc-1", "all-procs", "all-procs", "A"))
			Ω(success).Should(BeFalse())
			Ω(Reports(aggregated.SpecReports).WithState(types.SpecStateFailed)).Should(ConsistOf(
				And(HaveFailed(message, types.NodeTypeReportBeforeSuite), HaveField("ParallelProcess", 1)),
				And(HaveFailed(message, types.NodeTypeSynchronizedBeforeSuite), HaveField("ParallelProcess", 1)),
			))
		})
	})
})
