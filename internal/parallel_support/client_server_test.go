package parallel_support_test

import (
	"fmt"
	"os"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	. "github.com/onsi/gomega/gstruct"

	"github.com/onsi/ginkgo/v2/internal"
	"github.com/onsi/ginkgo/v2/internal/parallel_support"
	. "github.com/onsi/ginkgo/v2/internal/test_helpers"
	"github.com/onsi/ginkgo/v2/types"
)

func endReportForProc(proc int) types.Report {
	return reportForProc(types.Report{}, proc)
}

func reportForProc(report types.Report, proc int) types.Report {
	report.SuiteConfig.ParallelProcess = proc
	return report
}

func findSpec(reports types.SpecReports, text string) *types.SpecReport {
	for i := range reports {
		if reports[i].LeafNodeText == text {
			return &reports[i]
		}
	}
	return nil
}

type ColorableStringerStruct struct {
	Label string
	Count int
}

func (s ColorableStringerStruct) String() string {
	return fmt.Sprintf("%s %d", s.Label, s.Count)
}

func (s ColorableStringerStruct) ColorableString() string {
	return fmt.Sprintf("{{red}}%s {{green}}%d{{/}}", s.Label, s.Count)
}

type countingReporter struct {
	*FakeReporter
	numEnds atomic.Int32
}

func (r *countingReporter) SuiteDidEnd(report types.Report) {
	r.numEnds.Add(1)
	r.FakeReporter.SuiteDidEnd(report)
}

var _ = Describe("The Parallel Support Client & Server", func() {
	for _, protocol := range []string{"RPC", "HTTP"} {
		Describe(fmt.Sprintf("The %s protocol", protocol), Label(protocol), func() {
			var (
				server   parallel_support.Server
				client   parallel_support.Client
				reporter *countingReporter
				buffer   *gbytes.Buffer
			)

			BeforeEach(func() {
				GinkgoT().Setenv("GINKGO_PARALLEL_PROTOCOL", protocol)

				var err error
				reporter = &countingReporter{FakeReporter: NewFakeReporter()}
				server, err = parallel_support.NewServer(3, reporter)
				Ω(err).ShouldNot(HaveOccurred())
				server.Start()

				buffer = gbytes.NewBuffer()
				server.SetOutputDestination(buffer)

				client = parallel_support.NewClient(server.Address())
				Eventually(client.Connect).Should(BeTrue())

				originalDrainTimeout := parallel_support.CONNECTION_DRAIN_TIMEOUT
				parallel_support.CONNECTION_DRAIN_TIMEOUT = 100 * time.Millisecond
				DeferCleanup(func() { parallel_support.CONNECTION_DRAIN_TIMEOUT = originalDrainTimeout })

				DeferCleanup(server.Close)
				DeferCleanup(client.Close)
			})

			Describe("ServerGone", func() {
				It("is false while the server listens at its address, and true once it has closed", func() {
					Ω(parallel_support.ServerGone(server.Address())).Should(BeFalse())
					server.Close()
					Ω(parallel_support.ServerGone(server.Address())).Should(BeTrue())
				})
			})

			Describe("FinishWithMissingProcs", func() {
				var specReportA, specReportB types.SpecReport

				BeforeEach(func() {
					specReportA = types.SpecReport{LeafNodeText: "A"}
					specReportB = types.SpecReport{LeafNodeText: "B"}
				})

				Context("when no process ever began the suite", func() {
					It("does nothing", func() {
						server.ProcExited(1, "", nil)
						server.ProcExited(2, "", nil)
						server.ProcExited(3, "", nil)
						Ω(server.FinishWithMissingProcs()).Should(BeEmpty())
						Ω(reporter.numEnds.Load()).Should(BeZero())
						Ω(server.GetSuiteDone()).ShouldNot(BeClosed())
					})
				})

				Context("when a process began but never ended", func() {
					BeforeEach(func() {
						Ω(client.PostSuiteWillBegin(reportForProc(types.Report{SuiteDescription: "my suite"}, 1), nil)).Should(Succeed())
						Ω(client.PostSuiteWillBegin(reportForProc(types.Report{SuiteDescription: "my suite"}, 2), nil)).Should(Succeed())
						Ω(client.PostSuiteWillBegin(reportForProc(types.Report{SuiteDescription: "my suite"}, 3), nil)).Should(Succeed())
						Ω(client.PostDidRun(specReportA)).Should(Succeed())
						Ω(client.PostSuiteDidEnd(reportForProc(types.Report{SuiteSucceeded: true, SpecReports: types.SpecReports{specReportA}}, 1))).Should(Succeed())
						Ω(client.PostSuiteDidEnd(reportForProc(types.Report{SuiteSucceeded: true, SpecReports: types.SpecReports{specReportB}}, 2))).Should(Succeed())
						server.ProcExited(1, "", nil)
						server.ProcExited(2, "", nil)
						server.ProcExited(3, "", nil)
					})

					It("reports the suite once, as failed, with a reason for the missing process", func() {
						Ω(server.FinishWithMissingProcs()).Should(Equal([]parallel_support.MissingProc{{Proc: 3, Began: true}}))
						Ω(reporter.numEnds.Load()).Should(Equal(int32(1)))
						Ω(reporter.End.SuiteSucceeded).Should(BeFalse())
						Ω(reporter.End.SpecialSuiteFailureReasons).Should(ConsistOf("Parallel process 3 exited before reporting its results"))
						Ω(reporter.End.SpecReports).Should(ConsistOf(specReportA, specReportB))
						Ω(server.GetSuiteDone()).Should(BeClosed())
					})

					It("counts the specs the missing process finished, without keeping their output", func() {
						passed := types.SpecReport{ParallelProcess: 3, LeafNodeType: types.NodeTypeIt, LeafNodeText: "passed", State: types.SpecStatePassed, CapturedStdOutErr: "bulky"}
						failed := types.SpecReport{
							ParallelProcess: 3, LeafNodeType: types.NodeTypeIt, LeafNodeText: "failed", LeafNodeLocation: types.CodeLocation{FileName: "a_test.go", LineNumber: 7},
							ContainerHierarchyTexts: []string{"container"}, State: types.SpecStateFailed, CapturedStdOutErr: "bulky",
							Failure: types.Failure{Message: "boom", Location: types.CodeLocation{FileName: "a_test.go", LineNumber: 9}, FailureNodeContext: types.FailureNodeIsLeafNode, FailureNodeType: types.NodeTypeIt},
						}
						Ω(client.PostDidRun(passed)).Should(Succeed())
						Ω(client.PostDidRun(failed)).Should(Succeed())

						server.FinishWithMissingProcs()
						reports := types.SpecReports(reporter.End.SpecReports)
						Ω(reports.WithLeafNodeType(types.NodeTypeIt).CountWithState(types.SpecStatePassed)).Should(Equal(1))
						Ω(reports.WithState(types.SpecStateFailed)).Should(HaveLen(1))
						summarized := reports.WithState(types.SpecStateFailed)[0]
						Ω(summarized.ContainerHierarchyTexts).Should(Equal([]string{"container"}))
						Ω(summarized.LeafNodeText).Should(Equal("failed"))
						Ω(summarized.LeafNodeLocation).Should(Equal(failed.LeafNodeLocation))
						Ω(summarized.Failure.Location).Should(Equal(failed.Failure.Location))
						Ω(summarized.Failure.FailureNodeContext).Should(Equal(types.FailureNodeIsLeafNode))
						Ω(summarized.Failure.Message).Should(Equal("boom"))
						for _, report := range reports {
							Ω(report.CapturedStdOutErr).Should(BeEmpty())
						}
					})

					It("rebuilds each spec the missing process finished with its identity and outcome, but none of its bulk", func() {
						entry, err := internal.NewReportEntry("an entry", types.NewCodeLocation(0), "value")
						Ω(err).ShouldNot(HaveOccurred())
						start := time.Now().Add(-time.Minute).Round(0)
						location := types.CodeLocation{FileName: "a_test.go", LineNumber: 7}
						failed := types.SpecReport{
							ContainerHierarchyTexts:     []string{"outer", "inner"},
							ContainerHierarchyLocations: []types.CodeLocation{{FileName: "a_test.go", LineNumber: 3}, {FileName: "a_test.go", LineNumber: 5}},
							ContainerHierarchyLabels:    [][]string{{"outer-label"}, {"inner-label"}},
							LeafNodeType:                types.NodeTypeIt, LeafNodeText: "fails", LeafNodeLocation: location, LeafNodeLabels: []string{"leaf-label"},
							State: types.SpecStateFailed, IsSerial: true, IsInOrderedContainer: true, SpecPriority: 3,
							StartTime: start, EndTime: start.Add(time.Second), RunTime: time.Second, ParallelProcess: 3, RunningInParallel: true,
							NumAttempts: 3, MaxFlakeAttempts: 3, MaxMustPassRepeatedly: 1,
							Failure: types.Failure{
								Message: "boom", Location: types.CodeLocation{FileName: "a_test.go", LineNumber: 9, FullStackTrace: "stack"}, ForwardedPanic: "panic",
								AdditionalFailure:  &types.AdditionalFailure{State: types.SpecStateTimedout, Failure: types.Failure{Message: "stuck", Location: types.CodeLocation{FileName: "a_test.go", LineNumber: 10, FullStackTrace: "stack"}, ProgressReport: types.ProgressReport{Message: "progress"}}},
								FailureNodeContext: types.FailureNodeInContainer, FailureNodeType: types.NodeTypeBeforeEach, FailureNodeLocation: types.CodeLocation{FileName: "a_test.go", LineNumber: 4}, FailureNodeContainerIndex: 1,
							},
							CapturedGinkgoWriterOutput: "writer", CapturedStdOutErr: "stdout", ReportEntries: types.ReportEntries{entry},
							ProgressReports: []types.ProgressReport{{Message: "progress"}}, SpecEvents: types.SpecEvents{{Message: "event"}},
							AdditionalFailures: []types.AdditionalFailure{{State: types.SpecStateFailed}},
						}
						passed := types.SpecReport{
							ContainerHierarchyTexts: []string{"outer"}, LeafNodeType: types.NodeTypeIt, LeafNodeText: "passes", LeafNodeLocation: types.CodeLocation{FileName: "a_test.go", LineNumber: 11},
							State: types.SpecStatePassed, StartTime: start, EndTime: start.Add(time.Second), RunTime: time.Second, ParallelProcess: 3, NumAttempts: 1, CapturedStdOutErr: "stdout",
						}
						Ω(client.PostDidRun(failed)).Should(Succeed())
						Ω(client.PostDidRun(passed)).Should(Succeed())

						server.FinishWithMissingProcs()
						rebuilt := reporter.End.SpecReports

						Ω(findSpec(rebuilt, "fails")).Should(PointTo(MatchFields(IgnoreExtras, Fields{
							"ContainerHierarchyTexts":     Equal(failed.ContainerHierarchyTexts),
							"ContainerHierarchyLocations": Equal(failed.ContainerHierarchyLocations),
							"ContainerHierarchyLabels":    Equal(failed.ContainerHierarchyLabels),
							"LeafNodeType":                Equal(types.NodeTypeIt),
							"LeafNodeLocation":            Equal(location),
							"LeafNodeLabels":              Equal([]string{"leaf-label"}),
							"State":                       Equal(types.SpecStateFailed),
							"IsSerial":                    BeTrue(),
							"IsInOrderedContainer":        BeTrue(),
							"SpecPriority":                Equal(3),
							"ParallelProcess":             Equal(3),
							"RunningInParallel":           BeTrue(),
							"NumAttempts":                 Equal(3),
							"MaxFlakeAttempts":            Equal(3),
							"MaxMustPassRepeatedly":       Equal(1),
							"RunTime":                     Equal(time.Second),
							"StartTime":                   BeTemporally("==", start),
							"EndTime":                     BeTemporally("==", start.Add(time.Second)),
							"Failure": Equal(types.Failure{
								Message: "boom", ForwardedPanic: "panic",
								AdditionalFailure:  &types.AdditionalFailure{State: types.SpecStateTimedout, Failure: types.Failure{Message: "stuck", Location: types.CodeLocation{FileName: "a_test.go", LineNumber: 10}}},
								Location:           types.CodeLocation{FileName: "a_test.go", LineNumber: 9},
								FailureNodeContext: types.FailureNodeInContainer, FailureNodeType: types.NodeTypeBeforeEach, FailureNodeLocation: types.CodeLocation{FileName: "a_test.go", LineNumber: 4}, FailureNodeContainerIndex: 1,
							}),
							"CapturedGinkgoWriterOutput": BeEmpty(),
							"CapturedStdOutErr":          BeEmpty(),
							"ReportEntries":              BeEmpty(),
							"ProgressReports":            BeEmpty(),
							"SpecEvents":                 BeEmpty(),
							"AdditionalFailures":         BeEmpty(),
						})))
						Ω(findSpec(rebuilt, "passes")).Should(PointTo(MatchFields(IgnoreExtras, Fields{
							"ContainerHierarchyTexts": Equal([]string{"outer"}),
							"LeafNodeLocation":        Equal(types.CodeLocation{FileName: "a_test.go", LineNumber: 11}),
							"State":                   Equal(types.SpecStatePassed),
							"RunTime":                 Equal(time.Second),
							"NumAttempts":             Equal(1),
							"CapturedStdOutErr":       BeEmpty(),
						})))
					})

					It("reports the spec each missing process was running as failed, with the process's exit and output, and names it in the reason", func() {
						running := parallel_support.SpecWillRun{
							Proc: 3, Seq: 1, ContainerHierarchyTexts: []string{"clusters"}, LeafNodeType: types.NodeTypeIt, LeafNodeText: "creates a cluster",
							LeafNodeLocation: types.CodeLocation{FileName: "cluster_test.go", LineNumber: 93},
						}
						client.PostSpecWillRun(running)
						Eventually(func() *parallel_support.SpecWillRun { return parallel_support.HandlerForServer(server).RunningOn(3) }).ShouldNot(BeNil())
						server.ProcExited(3, "exit status 2", func() string { return "panic: boom\n" })

						server.FinishWithMissingProcs()
						Ω(reporter.End.SpecialSuiteFailureReasons).Should(ConsistOf("Parallel process 3 exited before reporting its results (exit status 2), while running [It] clusters creates a cluster (cluster_test.go:93)"))
						spec := findSpec(reporter.End.SpecReports, "creates a cluster")
						Ω(spec).ShouldNot(BeNil())
						Ω(spec.State).Should(Equal(types.SpecStateFailed))
						Ω(spec.Failure.Message).Should(Equal("Parallel process 3 exited before this spec finished (exit status 2)"))
						Ω(spec.CapturedStdOutErr).Should(Equal("panic: boom"))
						Ω(reporter.End.SpecReports.WithState(types.SpecStateFailed)).Should(HaveLen(1))
					})

					It("does nothing the second time", func() {
						Ω(server.FinishWithMissingProcs()).ShouldNot(BeEmpty())
						Ω(server.FinishWithMissingProcs()).Should(BeEmpty())
						Ω(reporter.numEnds.Load()).Should(Equal(int32(1)))
					})
				})

				Context("when processes died before beginning, with other processes' reports on hold", func() {
					BeforeEach(func() {
						Ω(client.PostSuiteWillBegin(reportForProc(types.Report{SuiteDescription: "my suite"}, 1), nil)).Should(Succeed())
						Ω(client.PostDidRun(specReportA)).Should(Succeed())
						Ω(client.PostDidRun(specReportB)).Should(Succeed())
						Ω(reporter.Did).Should(BeEmpty())
					})

					It("flushes the held reports exactly once, then ends the suite as failed", func() {
						missing := server.FinishWithMissingProcs()
						Ω(missing).Should(Equal([]parallel_support.MissingProc{{Proc: 1, Began: true}, {Proc: 2}, {Proc: 3}}))
						Ω(reporter.Begin.SuiteDescription).Should(Equal("my suite"))
						Ω(reporter.Will.Names()).Should(Equal([]string{"A", "B"}))
						Ω(reporter.Did.Names()).Should(Equal([]string{"A", "B"}))
						Ω(reporter.numEnds.Load()).Should(Equal(int32(1)))
						Ω(reporter.End.SuiteSucceeded).Should(BeFalse())
						Ω(reporter.End.SuiteDescription).Should(Equal("my suite"))
						Ω(reporter.End.SpecialSuiteFailureReasons).Should(HaveLen(3))
						Ω(server.GetSuiteDone()).Should(BeClosed())
					})

					It("forwards reports that arrive afterwards immediately", func() {
						server.FinishWithMissingProcs()
						Ω(client.PostDidRun(types.SpecReport{LeafNodeText: "C"})).Should(Succeed())
						Ω(reporter.Did.Names()).Should(Equal([]string{"A", "B", "C"}))
					})
				})

				Context("when every process ended", func() {
					It("does nothing", func() {
						for proc := 1; proc <= 3; proc++ {
							Ω(client.PostSuiteWillBegin(endReportForProc(proc), nil)).Should(Succeed())
							Ω(client.PostSuiteDidEnd(endReportForProc(proc))).Should(Succeed())
						}
						Ω(server.FinishWithMissingProcs()).Should(BeEmpty())
						Ω(reporter.numEnds.Load()).Should(Equal(int32(1)))
					})
				})
			})

			Describe("Naming the spec each process is running", func() {
				var msg parallel_support.SpecWillRun
				var handler *parallel_support.ServerHandler

				BeforeEach(func() {
					handler = parallel_support.HandlerForServer(server)
					msg = parallel_support.SpecWillRun{
						Proc: 2, Seq: 1,
						ContainerHierarchyTexts: []string{"clusters"},
						LeafNodeType:            types.NodeTypeIt, LeafNodeText: "creates a cluster",
						LeafNodeLocation: types.CodeLocation{FileName: "cluster_test.go", LineNumber: 93},
						LeafNodeLabels:   []string{"slow"},
					}
				})

				It("learns what a process is running without the process waiting for it, and forgets once the process reports the spec done", func() {
					client.PostSpecWillRun(msg)
					Eventually(func() *parallel_support.SpecWillRun { return handler.RunningOn(2) }).Should(Equal(&msg))
					Ω(handler.RunningOn(1)).Should(BeNil())

					Ω(client.PostDidRun(parallel_support.DidRunReport(2))).Should(Succeed())
					Ω(handler.RunningOn(2)).Should(BeNil())
				})

				It("reports what each missing process was running when the suite is finished", func() {
					Ω(client.PostSuiteWillBegin(endReportForProc(1), nil)).Should(Succeed())
					Ω(client.PostSuiteWillBegin(endReportForProc(2), nil)).Should(Succeed())
					Ω(client.PostDidRun(parallel_support.DidRunReport(2))).Should(Succeed())
					msg.Seq = 2
					client.PostSpecWillRun(msg)
					Eventually(func() *parallel_support.SpecWillRun { return handler.RunningOn(2) }).ShouldNot(BeNil())
					server.ProcExited(1, "", nil)
					server.ProcExited(2, "", nil)
					server.ProcExited(3, "", nil)

					missing := server.FinishWithMissingProcs()
					Ω(missing).Should(Equal([]parallel_support.MissingProc{
						{Proc: 1, Began: true},
						{Proc: 2, Began: true, SpecsDone: 1, Running: &msg},
						{Proc: 3},
					}))
				})

				if protocol == "RPC" {
					It("has everything a process said before it died by the time the suite is finished", func() {
						parallel_support.CONNECTION_DRAIN_TIMEOUT = 10 * time.Second
						soloServer, err := parallel_support.NewServer(3, reporter)
						Ω(err).ShouldNot(HaveOccurred())
						soloServer.Start()
						DeferCleanup(soloServer.Close)

						dying := parallel_support.NewClient(soloServer.Address())
						Ω(dying.Connect()).Should(BeTrue())
						Ω(dying.PostSuiteWillBegin(endReportForProc(2), nil)).Should(Succeed())
						dying.PostSpecWillRun(msg)
						Ω(dying.Close()).Should(Succeed())
						soloServer.ProcExited(2, "", nil)

						missing := soloServer.FinishWithMissingProcs()
						Ω(missing).Should(ContainElement(parallel_support.MissingProc{Proc: 2, Began: true, Running: &msg}))
					})
				}
			})

			Describe("Reporting endpoints", func() {
				var beginReport, thirdBeginReport types.Report
				var endReport1, endReport2, endReport3 types.Report
				var specReportA, specReportB, specReportC types.SpecReport

				var t time.Time

				BeforeEach(func() {
					beginReport = types.Report{SuiteDescription: "my sweet suite"}
					thirdBeginReport = types.Report{SuiteDescription: "last one in gets forwarded"}

					specReportA = types.SpecReport{LeafNodeText: "A"}
					specReportB = types.SpecReport{LeafNodeText: "B"}
					specReportC = types.SpecReport{LeafNodeText: "C"}

					t = time.Now()

					endReport1 = reportForProc(types.Report{StartTime: t.Add(-time.Second), EndTime: t.Add(time.Second), SuiteSucceeded: true, SpecReports: types.SpecReports{specReportA}}, 1)
					endReport2 = reportForProc(types.Report{StartTime: t.Add(-2 * time.Second), EndTime: t.Add(time.Second), SuiteSucceeded: true, SpecReports: types.SpecReports{specReportB}}, 2)
					endReport3 = reportForProc(types.Report{StartTime: t.Add(-time.Second), EndTime: t.Add(2 * time.Second), SuiteSucceeded: false, SpecReports: types.SpecReports{specReportC}}, 3)
				})

				Context("before all procs have reported SuiteWillBegin", func() {
					BeforeEach(func() {
						Ω(client.PostSuiteWillBegin(reportForProc(beginReport, 1), nil)).Should(Succeed())
						Ω(client.PostDidRun(specReportA)).Should(Succeed())
						Ω(client.PostSuiteWillBegin(reportForProc(beginReport, 2), nil)).Should(Succeed())
						Ω(client.PostDidRun(specReportB)).Should(Succeed())
					})

					It("should not forward anything to the attached reporter", func() {
						Ω(reporter.Begin).Should(BeZero())
						Ω(reporter.Will).Should(BeEmpty())
						Ω(reporter.Did).Should(BeEmpty())
					})

					Context("when the final proc reports SuiteWillBegin", func() {
						BeforeEach(func() {
							Ω(client.PostSuiteWillBegin(reportForProc(thirdBeginReport, 3), nil)).Should(Succeed())
						})

						It("forwards to SuiteWillBegin and catches up on any received summaries", func() {
							Ω(reporter.Begin).Should(Equal(reportForProc(thirdBeginReport, 3)))
							Ω(reporter.Will.Names()).Should(ConsistOf("A", "B"))
							Ω(reporter.Did.Names()).Should(ConsistOf("A", "B"))
						})

						Context("any subsequent summaries", func() {
							BeforeEach(func() {
								Ω(client.PostDidRun(specReportC)).Should(Succeed())
							})

							It("are forwarded immediately", func() {
								Ω(reporter.Will.Names()).Should(ConsistOf("A", "B", "C"))
								Ω(reporter.Did.Names()).Should(ConsistOf("A", "B", "C"))
							})
						})

						Context("when SuiteDidEnd start arriving", func() {
							BeforeEach(func() {
								Ω(client.PostSuiteDidEnd(endReport1)).Should(Succeed())
								Ω(client.PostSuiteDidEnd(endReport2)).Should(Succeed())
							})

							It("does not forward them yet...", func() {
								Ω(reporter.End).Should(BeZero())
							})

							It("doesn't signal it's done", func() {
								Ω(server.GetSuiteDone()).ShouldNot(BeClosed())
							})

							Context("when the final SuiteDidEnd arrive", func() {
								BeforeEach(func() {
									Ω(client.PostSuiteDidEnd(endReport3)).Should(Succeed())
								})

								It("forwards the aggregation of all received end summaries", func() {
									Ω(reporter.End.StartTime.Unix()).Should(BeNumerically("~", t.Add(-2*time.Second).Unix()))
									Ω(reporter.End.EndTime.Unix()).Should(BeNumerically("~", t.Add(2*time.Second).Unix()))
									Ω(reporter.End.RunTime).Should(BeNumerically("~", 4*time.Second))
									Ω(reporter.End.SuiteSucceeded).Should(BeFalse())
									Ω(reporter.End.SpecReports).Should(ConsistOf(specReportA, specReportB, specReportC))
								})

								It("should signal it's done", func() {
									Ω(server.GetSuiteDone()).Should(BeClosed())
								})
							})
						})
					})
				})
			})

			Describe("supporting ReportEntries (which RPC struggled with when I first implemented it)", func() {
				BeforeEach(func() {
					Ω(client.PostSuiteWillBegin(reportForProc(types.Report{SuiteDescription: "my sweet suite"}, 1), nil)).Should(Succeed())
					Ω(client.PostSuiteWillBegin(reportForProc(types.Report{SuiteDescription: "my sweet suite"}, 2), nil)).Should(Succeed())
					Ω(client.PostSuiteWillBegin(reportForProc(types.Report{SuiteDescription: "my sweet suite"}, 3), nil)).Should(Succeed())
				})
				It("can pass in ReportEntries that include custom types", func() {
					cl := types.NewCodeLocation(0)
					entry, err := internal.NewReportEntry("No Value Entry", cl)
					Ω(err).ShouldNot(HaveOccurred())
					Ω(client.PostDidRun(types.SpecReport{
						LeafNodeText:  "no-value",
						ReportEntries: types.ReportEntries{entry},
					})).Should(Succeed())

					entry, err = internal.NewReportEntry("String Value Entry", cl, "The String")
					Ω(err).ShouldNot(HaveOccurred())
					Ω(client.PostDidRun(types.SpecReport{
						LeafNodeText:  "string-value",
						ReportEntries: types.ReportEntries{entry},
					})).Should(Succeed())

					entry, err = internal.NewReportEntry("Custom Type Value Entry", cl, ColorableStringerStruct{Label: "apples", Count: 17})
					Ω(err).ShouldNot(HaveOccurred())
					Ω(client.PostDidRun(types.SpecReport{
						LeafNodeText:  "custom-value",
						ReportEntries: types.ReportEntries{entry},
					})).Should(Succeed())

					Ω(reporter.Did.Find("no-value").ReportEntries[0].Name).Should(Equal("No Value Entry"))
					Ω(reporter.Did.Find("no-value").ReportEntries[0].StringRepresentation()).Should(Equal(""))

					Ω(reporter.Did.Find("string-value").ReportEntries[0].Name).Should(Equal("String Value Entry"))
					Ω(reporter.Did.Find("string-value").ReportEntries[0].StringRepresentation()).Should(Equal("The String"))

					Ω(reporter.Did.Find("custom-value").ReportEntries[0].Name).Should(Equal("Custom Type Value Entry"))
					Ω(reporter.Did.Find("custom-value").ReportEntries[0].StringRepresentation()).Should(Equal("{{red}}apples {{green}}17{{/}}"))
				})
			})

			Describe("Streaming output", func() {
				if protocol == "HTTP" {
					It("returns an error rather than panicking when the server is unreachable", func() {
						unreachable := parallel_support.NewClient("http://127.0.0.1:1")
						n, err := unreachable.Write([]byte("hello"))
						Ω(err).Should(HaveOccurred())
						Ω(n).Should(BeZero())
					})
				}

				It("is configured to stream to stdout", func() {
					server, err := parallel_support.NewServer(3, reporter)
					Ω(err).ShouldNot(HaveOccurred())
					Ω(server.GetOutputDestination().(*os.File).Fd()).Should(Equal(uintptr(1)))
				})

				It("streams output to the provided buffer", func() {
					n, err := client.Write([]byte("hello"))
					Ω(n).Should(Equal(5))
					Ω(err).ShouldNot(HaveOccurred())
					Ω(buffer).Should(gbytes.Say("hello"))
				})
			})

			Describe("progress reports", func() {
				It("can emit progress reports", func() {
					pr := types.ProgressReport{LeafNodeText: "hola"}
					Ω(client.PostEmitProgressReport(pr)).Should(Succeed())
					Ω(reporter.ProgressReports).Should(ConsistOf(pr))
				})
			})

			Describe("Synchronization endpoints", func() {
				Describe("Managing ReportBeforeSuite synchronization", func() {
					Context("when proc 1 succeeds", func() {
						It("passes that success along to other procs", func() {
							Ω(client.PostReportBeforeSuiteCompleted(types.SpecStatePassed)).Should(Succeed())
							state, err := client.BlockUntilReportBeforeSuiteCompleted()
							Ω(state).Should(Equal(types.SpecStatePassed))
							Ω(err).ShouldNot(HaveOccurred())
						})
					})

					Context("when proc 1 fails", func() {
						It("passes that state information along to the other procs", func() {
							Ω(client.PostReportBeforeSuiteCompleted(types.SpecStateFailed)).Should(Succeed())
							state, err := client.BlockUntilReportBeforeSuiteCompleted()
							Ω(state).Should(Equal(types.SpecStateFailed))
							Ω(err).ShouldNot(HaveOccurred())
						})
					})

					Context("when proc 1 disappears before reporting back", func() {
						It("returns a meaningful error", func() {
							server.ProcExited(1, "", nil)
							state, err := client.BlockUntilReportBeforeSuiteCompleted()
							Ω(state).Should(Equal(types.SpecStateFailed))
							Ω(err).ShouldNot(HaveOccurred())
						})
					})

					Context("when proc 1 hasn't responded yet", func() {
						It("blocks until it does", func() {
							done := make(chan any)
							go func() {
								defer GinkgoRecover()
								state, err := client.BlockUntilReportBeforeSuiteCompleted()
								Ω(state).Should(Equal(types.SpecStatePassed))
								Ω(err).ShouldNot(HaveOccurred())
								close(done)
							}()
							Consistently(done).ShouldNot(BeClosed())
							Ω(client.PostReportBeforeSuiteCompleted(types.SpecStatePassed)).Should(Succeed())
							Eventually(done).Should(BeClosed())
						})
					})
				})

				Describe("Managing SynchronizedBeforeSuite synchronization", func() {
					Context("when proc 1 reports back and then exits", func() {
						It("still passes along what it reported", func() {
							Ω(client.PostSynchronizedBeforeSuiteCompleted(types.SpecStatePassed, []byte("hello there"))).Should(Succeed())
							server.ProcExited(1, "", nil)
							state, data, err := client.BlockUntilSynchronizedBeforeSuiteData()
							Ω(state).Should(Equal(types.SpecStatePassed))
							Ω(data).Should(Equal([]byte("hello there")))
							Ω(err).ShouldNot(HaveOccurred())
						})
					})

					Context("when proc 1 succeeds and returns data", func() {
						It("passes that data along to other procs", func() {
							Ω(client.PostSynchronizedBeforeSuiteCompleted(types.SpecStatePassed, []byte("hello there"))).Should(Succeed())
							state, data, err := client.BlockUntilSynchronizedBeforeSuiteData()
							Ω(state).Should(Equal(types.SpecStatePassed))
							Ω(data).Should(Equal([]byte("hello there")))
							Ω(err).ShouldNot(HaveOccurred())
						})
					})

					Context("when proc 1 succeeds and the data happens to be nil", func() {
						It("passes reports success and returns nil", func() {
							Ω(client.PostSynchronizedBeforeSuiteCompleted(types.SpecStatePassed, nil)).Should(Succeed())
							state, data, err := client.BlockUntilSynchronizedBeforeSuiteData()
							Ω(state).Should(Equal(types.SpecStatePassed))
							Ω(data).Should(BeNil())
							Ω(err).ShouldNot(HaveOccurred())
						})
					})

					Context("when proc 1 is skipped", func() {
						It("passes that state information along to the other procs", func() {
							Ω(client.PostSynchronizedBeforeSuiteCompleted(types.SpecStateSkipped, nil)).Should(Succeed())
							state, data, err := client.BlockUntilSynchronizedBeforeSuiteData()
							Ω(state).Should(Equal(types.SpecStateSkipped))
							Ω(data).Should(BeNil())
							Ω(err).ShouldNot(HaveOccurred())
						})
					})

					Context("when proc 1 fails", func() {
						It("passes that state information along to the other procs", func() {
							Ω(client.PostSynchronizedBeforeSuiteCompleted(types.SpecStateFailed, nil)).Should(Succeed())
							state, data, err := client.BlockUntilSynchronizedBeforeSuiteData()
							Ω(state).Should(Equal(types.SpecStateFailed))
							Ω(data).Should(BeNil())
							Ω(err).ShouldNot(HaveOccurred())
						})
					})

					Context("when proc 1 disappears before reporting back", func() {
						It("returns a meaningful error", func() {
							server.ProcExited(1, "", nil)
							state, data, err := client.BlockUntilSynchronizedBeforeSuiteData()
							Ω(state).Should(Equal(types.SpecStateInvalid))
							Ω(data).Should(BeNil())
							Ω(err).Should(MatchError(types.GinkgoErrors.SynchronizedBeforeSuiteDisappearedOnProc1()))
						})
					})

					Context("when proc 1 hasn't responded yet", func() {
						It("blocks until it does", func() {
							done := make(chan any)
							go func() {
								defer GinkgoRecover()
								state, data, err := client.BlockUntilSynchronizedBeforeSuiteData()
								Ω(state).Should(Equal(types.SpecStatePassed))
								Ω(data).Should(Equal([]byte("hello there")))
								Ω(err).ShouldNot(HaveOccurred())
								close(done)
							}()
							Consistently(done).ShouldNot(BeClosed())
							Ω(client.PostSynchronizedBeforeSuiteCompleted(types.SpecStatePassed, []byte("hello there"))).Should(Succeed())
							Eventually(done).Should(BeClosed())
						})
					})
				})

				Describe("BlockUntilNonprimaryProcsHaveFinished", func() {
					It("blocks until non-primary procs exit", func() {
						done := make(chan any)
						go func() {
							defer GinkgoRecover()
							Ω(client.BlockUntilNonprimaryProcsHaveFinished()).Should(Succeed())
							close(done)
						}()
						Consistently(done).ShouldNot(BeClosed())
						server.ProcExited(2, "", nil)
						Consistently(done).ShouldNot(BeClosed())
						server.ProcExited(3, "", nil)
						Eventually(done).Should(BeClosed())
					})

					It("does not wait for procs that have reported the end of their suite to exit", func() {
						done := make(chan any)
						go func() {
							defer GinkgoRecover()
							Ω(client.BlockUntilNonprimaryProcsHaveFinished()).Should(Succeed())
							close(done)
						}()
						Consistently(done).ShouldNot(BeClosed())
						Ω(client.PostSuiteDidEnd(endReportForProc(2))).Should(Succeed())
						Consistently(done).ShouldNot(BeClosed())
						Ω(client.PostSuiteDidEnd(endReportForProc(3))).Should(Succeed())
						Eventually(done).Should(BeClosed())
					})
				})

				Describe("BlockUntilAggregatedNonprimaryProcsReport", func() {
					var specReportA, specReportB types.SpecReport
					var endReport2, endReport3 types.Report

					BeforeEach(func() {
						specReportA = types.SpecReport{LeafNodeText: "A"}
						specReportB = types.SpecReport{LeafNodeText: "B"}
						endReport2 = reportForProc(types.Report{SpecReports: types.SpecReports{specReportA}}, 2)
						endReport3 = reportForProc(types.Report{SpecReports: types.SpecReports{specReportB}}, 3)
					})

					It("blocks until all non-primary procs exit, then returns the aggregated report", func() {
						done := make(chan any)
						go func() {
							defer GinkgoRecover()
							report, err := client.BlockUntilAggregatedNonprimaryProcsReport()
							Ω(err).ShouldNot(HaveOccurred())
							Ω(report.SpecReports).Should(ConsistOf(specReportA, specReportB))
							close(done)
						}()
						Consistently(done).ShouldNot(BeClosed())

						Ω(client.PostSuiteDidEnd(endReport2)).Should(Succeed())
						server.ProcExited(2, "", nil)
						Consistently(done).ShouldNot(BeClosed())

						Ω(client.PostSuiteDidEnd(endReport3)).Should(Succeed())
						server.ProcExited(3, "", nil)
						Eventually(done).Should(BeClosed())
					})

					It("does not wait for procs that have reported back to exit", func() {
						done := make(chan any)
						go func() {
							defer GinkgoRecover()
							report, err := client.BlockUntilAggregatedNonprimaryProcsReport()
							Ω(err).ShouldNot(HaveOccurred())
							Ω(report.SpecReports).Should(ConsistOf(specReportA, specReportB))
							close(done)
						}()
						Consistently(done).ShouldNot(BeClosed())

						Ω(client.PostSuiteDidEnd(endReport2)).Should(Succeed())
						Consistently(done).ShouldNot(BeClosed())

						Ω(client.PostSuiteDidEnd(endReport3)).Should(Succeed())
						Eventually(done).Should(BeClosed())
					})

					Context("when a non-primary proc disappears without reporting back", func() {
						var running parallel_support.SpecWillRun
						var finished types.SpecReport

						BeforeEach(func() {
							running = parallel_support.SpecWillRun{
								Proc: 3, Seq: 2,
								ContainerHierarchyTexts: []string{"clusters"},
								LeafNodeType:            types.NodeTypeIt, LeafNodeText: "creates a cluster",
								LeafNodeLocation: types.CodeLocation{FileName: "cluster_test.go", LineNumber: 93},
								LeafNodeLabels:   []string{"slow"},
							}
							finished = types.SpecReport{
								ParallelProcess: 3, ContainerHierarchyTexts: []string{"clusters"}, LeafNodeType: types.NodeTypeIt, LeafNodeText: "deletes a cluster", State: types.SpecStatePassed,
							}
						})

						vanish := func(proc int, exit, output string, specs ...any) {
							GinkgoHelper()
							Ω(client.PostSuiteWillBegin(endReportForProc(proc), nil)).Should(Succeed())
							for _, spec := range specs {
								switch spec := spec.(type) {
								case parallel_support.SpecWillRun:
									client.PostSpecWillRun(spec)
								case types.SpecReport:
									Ω(client.PostDidRun(spec)).Should(Succeed())
								}
							}
							server.ProcExited(proc, exit, func() string { return output })
						}

						It("returns a partial report, once every non-primary proc has ended or exited", func() {
							done := make(chan types.Report, 1)
							go func() {
								defer GinkgoRecover()
								report, err := client.BlockUntilAggregatedNonprimaryProcsReport()
								Ω(err).ShouldNot(HaveOccurred())
								done <- report
							}()
							Consistently(done).ShouldNot(Receive())

							Ω(client.PostSuiteDidEnd(reportForProc(types.Report{SuiteSucceeded: true, SpecReports: types.SpecReports{specReportA}}, 2))).Should(Succeed())
							server.ProcExited(2, "exit status 0", nil)
							Consistently(done).ShouldNot(Receive())

							finished.ParallelProcess = 3
							vanish(3, "exit status 2", "panic: boom\n\ngoroutine 7 [running]:\n", finished, running)
							var report types.Report
							Eventually(done).Should(Receive(&report))

							Ω(report.SuiteSucceeded).Should(BeFalse())
							Ω(report.SpecialSuiteFailureReasons).Should(ConsistOf("Parallel process 3 exited before reporting its results (exit status 2), while running [It] clusters creates a cluster (cluster_test.go:93)"))
							Ω(report.SpecReports).Should(HaveLen(3))
							Ω(report.SpecReports).Should(ContainElement(specReportA))
							Ω(findSpec(report.SpecReports, "deletes a cluster")).ShouldNot(BeNil())
						})

						It("includes a failed spec for what the vanished proc was running, with everything the proc printed", func() {
							Ω(client.PostSuiteDidEnd(endReport2)).Should(Succeed())
							vanish(3, "exit status 2", "panic: boom\n\ngoroutine 7 [running]:\n", running)
							report, err := client.BlockUntilAggregatedNonprimaryProcsReport()
							Ω(err).ShouldNot(HaveOccurred())

							spec := findSpec(report.SpecReports, "creates a cluster")
							Ω(spec).ShouldNot(BeNil())
							Ω(spec.State).Should(Equal(types.SpecStateFailed))
							Ω(spec.ContainerHierarchyTexts).Should(Equal([]string{"clusters"}))
							Ω(spec.ContainerHierarchyLocations).Should(Equal([]types.CodeLocation{{}}))
							Ω(spec.ContainerHierarchyLabels).Should(HaveLen(1))
							Ω(spec.ContainerHierarchySemVerConstraints).Should(HaveLen(1))
							Ω(spec.ContainerHierarchyComponentSemVerConstraints).Should(HaveLen(1))
							Ω(spec.LeafNodeType).Should(Equal(types.NodeTypeIt))
							Ω(spec.LeafNodeLocation).Should(Equal(running.LeafNodeLocation))
							Ω(spec.LeafNodeLabels).Should(Equal([]string{"slow"}))
							Ω(spec.ParallelProcess).Should(Equal(3))
							Ω(spec.Failure.Message).Should(Equal("Parallel process 3 exited before this spec finished (exit status 2)"))
							Ω(spec.Failure.Location).Should(Equal(running.LeafNodeLocation))
							Ω(spec.Failure.FailureNodeContext).Should(Equal(types.FailureNodeIsLeafNode))
							Ω(spec.Failure.FailureNodeType).Should(Equal(types.NodeTypeIt))
							Ω(spec.CapturedStdOutErr).Should(Equal("panic: boom\n\ngoroutine 7 [running]:"))
							Ω(spec.StartTime).ShouldNot(BeZero())
							Ω(spec.EndTime).ShouldNot(BeZero())
						})

						It("synthesizes no spec for a proc that was between specs, and says so in its reason", func() {
							Ω(client.PostSuiteDidEnd(endReport2)).Should(Succeed())
							vanish(3, "exit status 7", "", finished)
							report, err := client.BlockUntilAggregatedNonprimaryProcsReport()
							Ω(err).ShouldNot(HaveOccurred())

							Ω(report.SpecReports.WithState(types.SpecStateFailed)).Should(BeEmpty())
							Ω(report.SpecialSuiteFailureReasons).Should(ConsistOf("Parallel process 3 exited before reporting its results (exit status 7)"))
						})

						It("says when a proc never began the suite", func() {
							Ω(client.PostSuiteDidEnd(endReport2)).Should(Succeed())
							server.ProcExited(3, "exit status 4", nil)
							report, err := client.BlockUntilAggregatedNonprimaryProcsReport()
							Ω(err).ShouldNot(HaveOccurred())
							Ω(report.SuiteSucceeded).Should(BeFalse())
							Ω(report.SpecialSuiteFailureReasons).Should(ConsistOf("Parallel process 3 exited before it began the suite (exit status 4)"))
							Ω(report.SpecReports).Should(ConsistOf(specReportA))
						})

						It("builds the report from what began when no other proc ended", func() {
							begin := types.Report{SuiteDescription: "my suite", StartTime: time.Now().Add(-time.Minute)}
							Ω(client.PostSuiteWillBegin(reportForProc(begin, 1), nil)).Should(Succeed())
							Ω(client.PostSuiteWillBegin(reportForProc(begin, 3), nil)).Should(Succeed())
							client.PostSpecWillRun(running)
							server.ProcExited(2, "exit status 4", nil)
							server.ProcExited(3, "exit status 2", nil)
							report, err := client.BlockUntilAggregatedNonprimaryProcsReport()
							Ω(err).ShouldNot(HaveOccurred())
							Ω(report.SuiteDescription).Should(Equal("my suite"))
							Ω(report.SuiteSucceeded).Should(BeFalse())
							Ω(report.StartTime).ShouldNot(BeZero())
							Ω(report.RunTime).Should(BeNumerically(">=", 59*time.Second))
							Ω(report.SpecialSuiteFailureReasons).Should(HaveLen(2))
						})

						It("does not change what the suite finally reports, so nothing is counted twice", func() {
							Ω(client.PostSuiteWillBegin(endReportForProc(1), nil)).Should(Succeed())
							Ω(client.PostSuiteDidEnd(endReport2)).Should(Succeed())
							vanish(3, "exit status 2", "boom", finished, running)
							partial, err := client.BlockUntilAggregatedNonprimaryProcsReport()
							Ω(err).ShouldNot(HaveOccurred())
							again, err := client.BlockUntilAggregatedNonprimaryProcsReport()
							Ω(err).ShouldNot(HaveOccurred())
							Ω(again.SpecReports).Should(Equal(partial.SpecReports))

							Ω(client.PostSuiteDidEnd(reportForProc(types.Report{SuiteSucceeded: true, SpecReports: types.SpecReports{specReportB}}, 1))).Should(Succeed())
							server.FinishWithMissingProcs()

							Ω(reporter.End.SpecReports).Should(HaveLen(4))
							Ω(reporter.End.SpecReports.WithState(types.SpecStateFailed)).Should(HaveLen(1))
							Ω(reporter.End.SpecialSuiteFailureReasons).Should(HaveLen(1))
							Ω(reporter.End.SpecialSuiteFailureReasons[0]).Should(HavePrefix("Parallel process 3 exited before reporting its results (exit status 2), while running"))
						})

						It("gives up waiting for the vanished proc's connection after the drain timeout", func() {
							dying := parallel_support.NewClient(server.Address())
							Ω(dying.Connect()).Should(BeTrue())
							Ω(dying.PostSuiteWillBegin(endReportForProc(3), nil)).Should(Succeed())
							Ω(client.PostSuiteDidEnd(endReport2)).Should(Succeed())
							server.ProcExited(3, "exit status 2", nil)

							start := time.Now()
							report, err := client.BlockUntilAggregatedNonprimaryProcsReport()
							Ω(err).ShouldNot(HaveOccurred())
							Ω(time.Since(start)).Should(BeNumerically(">=", parallel_support.CONNECTION_DRAIN_TIMEOUT))
							Ω(report.SpecialSuiteFailureReasons).Should(HaveLen(1))
						})

						if protocol == "RPC" {
							It("waits until the vanished proc's connection has been read to its end, so a SpecWillRun it left behind is not missed", func() {
								parallel_support.CONNECTION_DRAIN_TIMEOUT = 10 * time.Second
								dying := parallel_support.NewClient(server.Address())
								Ω(dying.Connect()).Should(BeTrue())
								Ω(dying.PostSuiteWillBegin(endReportForProc(3), nil)).Should(Succeed())
								Ω(client.PostSuiteDidEnd(endReport2)).Should(Succeed())
								server.ProcExited(3, "exit status 2", nil)

								done := make(chan types.Report, 1)
								go func() {
									defer GinkgoRecover()
									report, err := client.BlockUntilAggregatedNonprimaryProcsReport()
									Ω(err).ShouldNot(HaveOccurred())
									done <- report
								}()
								Consistently(done, "300ms").ShouldNot(Receive())

								dying.PostSpecWillRun(running)
								Ω(dying.Close()).Should(Succeed())
								var report types.Report
								Eventually(done).Should(Receive(&report))
								Ω(report.SpecReports.WithState(types.SpecStateFailed)).Should(HaveLen(1))
								Ω(report.SpecialSuiteFailureReasons[0]).Should(ContainSubstring("while running [It] clusters creates a cluster"))
							})
						}
					})
				})

				Describe("Fetching counters", func() {
					var tree []string

					begin := func(proc int, identities []string) {
						GinkgoHelper()
						Ω(client.PostSuiteWillBegin(endReportForProc(proc), identities)).Should(Succeed())
					}

					fetchNextCounterInBackground := func() chan error {
						errs := make(chan error, 1)
						go func() {
							defer GinkgoRecover()
							_, err := client.FetchNextCounter()
							errs <- err
						}()
						return errs
					}

					BeforeEach(func() {
						tree = []string{"A  (a_test.go:1)", "B  (a_test.go:2)"}
					})

					Context("when every process has built the same tree", func() {
						BeforeEach(func() {
							for proc := 1; proc <= 3; proc++ {
								begin(proc, tree)
							}
						})

						It("returns ascending counters", func() {
							Ω(client.FetchNextCounter()).Should(Equal(0))
							Ω(client.FetchNextCounter()).Should(Equal(1))
							Ω(client.FetchNextCounter()).Should(Equal(2))
							Ω(client.FetchNextCounter()).Should(Equal(3))
							Ω(server.TreeMismatch()).Should(BeEmpty())
						})
					})

					Context("before every process has begun", func() {
						It("blocks until every process has begun", func() {
							begin(1, tree)
							errs := fetchNextCounterInBackground()
							Consistently(errs).ShouldNot(Receive())
							begin(2, tree)
							Consistently(errs).ShouldNot(Receive())
							begin(3, tree)
							Eventually(errs).Should(Receive(BeNil()))
						})

						It("blocks until every process has either begun or exited", func() {
							begin(1, tree)
							begin(2, tree)
							errs := fetchNextCounterInBackground()
							Consistently(errs).ShouldNot(Receive())
							server.ProcExited(3, "", nil)
							Eventually(errs).Should(Receive(BeNil()))
						})

						It("does not wait for, or compare, a process that exited without beginning", func() {
							begin(1, tree)
							begin(3, tree)
							server.ProcExited(2, "", nil)
							Ω(client.FetchNextCounter()).Should(Equal(0))
							Ω(server.TreeMismatch()).Should(BeEmpty())
						})
					})

					Context("when a process has built a different tree", func() {
						It("tells every process, and describes the first difference once", func() {
							begin(1, tree)
							begin(2, tree)
							begin(3, []string{"A  (a_test.go:1)", "B changed  (a_test.go:2)"})

							_, err := client.FetchNextCounter()
							Ω(err).Should(MatchError(parallel_support.ErrorTreeMismatch))
							_, err = client.FetchNextCounter()
							Ω(err).Should(MatchError(parallel_support.ErrorTreeMismatch))

							diagnostic := server.TreeMismatch()
							Ω(diagnostic).Should(HavePrefix("Ginkgo's parallel processes built different spec trees"))
							Ω(diagnostic).Should(ContainSubstring("The first difference, comparing specs sorted by text and location, is at spec 2 of 2:"))
							Ω(diagnostic).Should(ContainSubstring("proc 1:  B  (a_test.go:2)"))
							Ω(diagnostic).Should(ContainSubstring("proc 3:  B changed  (a_test.go:2)"))
							Ω(diagnostic).Should(ContainSubstring("GinkgoParallelProcess()"))
						})

						It("compares against the lowest numbered process that began", func() {
							begin(2, tree)
							begin(3, []string{"A  (a_test.go:1)"})
							server.ProcExited(1, "", nil)

							_, err := client.FetchNextCounter()
							Ω(err).Should(MatchError(parallel_support.ErrorTreeMismatch))
							Ω(server.TreeMismatch()).Should(ContainSubstring("proc 2:  B  (a_test.go:2)"))
						})

						It("handles a process that has extra specs", func() {
							begin(1, tree)
							begin(2, append([]string{}, tree...))
							begin(3, append(append([]string{}, tree...), "C  (a_test.go:3)"))

							_, err := client.FetchNextCounter()
							Ω(err).Should(MatchError(parallel_support.ErrorTreeMismatch))
							diagnostic := server.TreeMismatch()
							Ω(diagnostic).Should(ContainSubstring("The first difference, comparing specs sorted by text and location, is at spec 3 of 3:"))
							Ω(diagnostic).Should(ContainSubstring("proc 1:  (no spec: this process's tree ends after 2 specs)"))
							Ω(diagnostic).Should(ContainSubstring("proc 3:  C  (a_test.go:3)"))
						})
					})
				})

				Describe("Aborting", func() {
					It("should not abort by default", func() {
						Ω(client.ShouldAbort()).Should(BeFalse())
					})

					Context("when told to abort", func() {
						BeforeEach(func() {
							Ω(client.PostAbort()).Should(Succeed())
						})

						It("should abort", func() {
							Ω(client.ShouldAbort()).Should(BeTrue())
						})
					})
				})

			})
		})
	}
})

var _ = Describe("The Parallel Support Server's handling of messages that can arrive out of order", func() {
	var handler *parallel_support.ServerHandler

	willRun := func(proc, seq int) parallel_support.SpecWillRun {
		return parallel_support.SpecWillRun{Proc: proc, Seq: seq, LeafNodeType: types.NodeTypeIt, LeafNodeText: fmt.Sprintf("spec %d", seq)}
	}

	BeforeEach(func() {
		handler = parallel_support.NewServerHandler(3, NewFakeReporter())
	})

	It("ignores a SpecWillRun that is handled after the DidRun that finishes the spec", func() {
		Ω(handler.SpecWillRun(willRun(2, 1), nil)).Should(Succeed())
		Ω(handler.DidRun(parallel_support.DidRunReport(2), nil)).Should(Succeed())
		Ω(handler.RunningOn(2)).Should(BeNil())

		Ω(handler.SpecWillRun(willRun(2, 1), nil)).Should(Succeed())
		Ω(handler.RunningOn(2)).Should(BeNil())
	})

	It("ignores a SpecWillRun that is handled before its own DidRun but only after a later spec has begun", func() {
		Ω(handler.SpecWillRun(willRun(2, 2), nil)).Should(Succeed())
		Ω(handler.SpecWillRun(willRun(2, 1), nil)).Should(Succeed())
		Ω(handler.RunningOn(2).Seq).Should(Equal(2))

		Ω(handler.DidRun(parallel_support.DidRunReport(2), nil)).Should(Succeed())
		Ω(handler.RunningOn(2).Seq).Should(Equal(2))
		Ω(handler.DidRun(parallel_support.DidRunReport(2), nil)).Should(Succeed())
		Ω(handler.RunningOn(2)).Should(BeNil())
	})

	It("tracks each process separately", func() {
		Ω(handler.SpecWillRun(willRun(1, 1), nil)).Should(Succeed())
		Ω(handler.SpecWillRun(willRun(3, 1), nil)).Should(Succeed())
		Ω(handler.DidRun(parallel_support.DidRunReport(1), nil)).Should(Succeed())
		Ω(handler.RunningOn(1)).Should(BeNil())
		Ω(handler.RunningOn(3)).ShouldNot(BeNil())
	})

	It("rejects a process that does not exist", func() {
		Ω(handler.SpecWillRun(willRun(4, 1), nil)).ShouldNot(Succeed())
	})
})
