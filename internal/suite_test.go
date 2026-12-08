package internal_test

import (
	"io"
	"runtime"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/internal"
	"github.com/onsi/ginkgo/v2/internal/interrupt_handler"
	"github.com/onsi/ginkgo/v2/internal/parallel_support"
	. "github.com/onsi/ginkgo/v2/internal/test_helpers"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
)

var _ = Describe("Suite", func() {
	It("is heavily integration tested over in internal_integration", func() {
	})

	var suite *internal.Suite
	var failer *internal.Failer
	var reporter *FakeReporter
	var writer *internal.Writer
	var outputInterceptor *FakeOutputInterceptor
	var interruptHandler *interrupt_handler.InterruptHandler
	var conf types.SuiteConfig
	var rt *RunTracker
	var client parallel_support.Client

	BeforeEach(func() {
		failer = internal.NewFailer()
		reporter = NewFakeReporter()
		writer = internal.NewWriter(io.Discard)
		outputInterceptor = NewFakeOutputInterceptor()
		client = nil
		interruptHandler = interrupt_handler.NewInterruptHandler(client)
		DeferCleanup(interruptHandler.Stop)
		conf = types.SuiteConfig{
			ParallelTotal:   1,
			ParallelProcess: 1,
		}
		rt = NewRunTracker()
		suite = internal.NewSuite()
	})

	Describe("Constructing Trees", func() {
		Describe("PhaseBuildTopLevel vs PhaseBuildTree", func() {
			var err1, err2, err3 error
			BeforeEach(func() {
				err1 = suite.PushNode(N(ntCon, "a top-level container", func() {
					rt.Run("traversing outer")
					err2 = suite.PushNode(N(ntCon, "a nested container", func() {
						rt.Run("traversing nested")
						err3 = suite.PushNode(N(ntIt, "an it", rt.T("running it")))
					}))
				}))
			})

			It("only traverses top-level containers when told to BuildTree", func() {
				Ω(rt).Should(HaveTrackedNothing())
				Ω(suite.BuildTree()).Should(Succeed())
				Ω(rt).Should(HaveTracked("traversing outer", "traversing nested"))

				rt.Reset()
				suite.Run("suite", Labels{}, SemVerConstraints{}, ComponentSemVerConstraints{}, nil, "/path/to/suite", failer, reporter, writer, outputInterceptor, interruptHandler, client, internal.RegisterForProgressSignal, conf)
				Ω(rt).Should(HaveTracked("running it"))

				Ω(err1).ShouldNot(HaveOccurred())
				Ω(err2).ShouldNot(HaveOccurred())
				Ω(err3).ShouldNot(HaveOccurred())
			})
		})

		Describe("cloning a suite", func() {
			var err1, err2, err3 error
			BeforeEach(func() {
				suite.PushNode(N(types.NodeTypeBeforeSuite, "before suite", func() {
					rt.Run("before-suite")
				}))
				err1 = suite.PushNode(N(ntCon, "a top-level container", func() {
					rt.Run("traversing outer")
					err2 = suite.PushNode(N(ntCon, "a nested container", func() {
						rt.Run("traversing nested")
						err3 = suite.PushNode(N(ntIt, "an it", rt.T("running it")))
					}))
				}))
			})

			It("fails if the tree has already been built", func() {
				Ω(suite.BuildTree()).Should(Succeed())
				_, err := suite.Clone()
				Ω(err).Should(MatchError("cannot clone suite after tree has been built"))
			})

			It("generates the same tree as the original", func() {
				clone, err := suite.Clone()
				Ω(err).ShouldNot(HaveOccurred())

				Ω(suite.BuildTree()).Should(Succeed())
				Ω(rt).Should(HaveTracked("traversing outer", "traversing nested"))
				rt.Reset()
				suite.Run("suite", Labels{}, SemVerConstraints{}, ComponentSemVerConstraints{}, nil, "/path/to/suite", failer, reporter, writer, outputInterceptor, interruptHandler, client, internal.RegisterForProgressSignal, conf)
				Ω(rt).Should(HaveTracked("before-suite", "running it"))

				Ω(err1).ShouldNot(HaveOccurred())
				Ω(err2).ShouldNot(HaveOccurred())
				Ω(err3).ShouldNot(HaveOccurred())

				suite = clone // this is what the swapping of globals looks in reality

				rt.Reset()
				Ω(clone.BuildTree()).Should(Succeed())
				Ω(rt).Should(HaveTracked("traversing outer", "traversing nested"))
				rt.Reset()
				clone.Run("suite", Labels{}, SemVerConstraints{}, ComponentSemVerConstraints{}, nil, "/path/to/suite", failer, reporter, writer, outputInterceptor, interruptHandler, client, internal.RegisterForProgressSignal, conf)
				Ω(rt).Should(HaveTracked("before-suite", "running it"))

				Ω(err1).ShouldNot(HaveOccurred())
				Ω(err2).ShouldNot(HaveOccurred())
				Ω(err3).ShouldNot(HaveOccurred())
			})

		})

		Describe("InRunPhase", func() {
			It("returns true when in the run phase and false when not in the run phase", func() {
				falsey := true
				truey := false

				err := suite.PushNode(N(ntCon, "a top-level container", func() {
					falsey = suite.InRunPhase()
					suite.PushNode(N(ntIt, "an it", func() {
						truey = suite.InRunPhase()
					}))
				}))

				Ω(suite.BuildTree()).Should(Succeed())
				suite.Run("suite", Labels{}, SemVerConstraints{}, ComponentSemVerConstraints{}, nil, "/path/to/suite", failer, reporter, writer, outputInterceptor, interruptHandler, client, internal.RegisterForProgressSignal, conf)

				Ω(err).ShouldNot(HaveOccurred())
				Ω(truey).Should(BeTrue())
				Ω(falsey).Should(BeFalse())
			})
		})

		Context("when pushing nodes during PhaseRun", func() {
			var pushNodeErrDuringRun error

			BeforeEach(func() {
				err := suite.PushNode(N(ntCon, "a top-level container", func() {
					suite.PushNode(N(ntIt, "an it", func() {
						rt.Run("in it")
						pushNodeErrDuringRun = suite.PushNode(N(ntIt, "oops - illegal operation", cl, rt.T("illegal")))
					}))
				}))

				Ω(err).ShouldNot(HaveOccurred())
				Ω(suite.BuildTree()).Should(Succeed())
			})

			It("errors", func() {
				suite.Run("suite", Labels{}, SemVerConstraints{}, ComponentSemVerConstraints{}, nil, "/path/to/suite", failer, reporter, writer, outputInterceptor, interruptHandler, client, internal.RegisterForProgressSignal, conf)
				Ω(pushNodeErrDuringRun).Should(HaveOccurred())
				Ω(rt).Should(HaveTracked("in it"))
			})

		})

		Context("when the user attempts to fail during PhaseBuildTree", func() {
			BeforeEach(func() {
				suite.PushNode(N(ntCon, "a top-level container", func() {
					failer.Fail("boom", cl)
					panic("simulate ginkgo panic")
				}))
			})

			It("errors", func() {
				err := suite.BuildTree()
				Ω(err.Error()).Should(ContainSubstring(cl.String()))
				Ω(err.Error()).Should(ContainSubstring("simulate ginkgo panic"))
			})
		})

		Context("when the user panics during PhaseBuildTree", func() {
			BeforeEach(func() {
				suite.PushNode(N(ntCon, "a top-level container", func() {
					panic("boom")
				}))
			})

			It("errors", func() {
				err := suite.BuildTree()
				Ω(err).Should(HaveOccurred())
				Ω(err.Error()).Should(ContainSubstring("boom"))
			})
		})

		Describe("Suite Nodes", func() {
			Context("when pushing suite nodes at the top level", func() {
				BeforeEach(func() {
					err := suite.PushNode(N(types.NodeTypeBeforeSuite))
					Ω(err).ShouldNot(HaveOccurred())

					err = suite.PushNode(N(types.NodeTypeAfterSuite))
					Ω(err).ShouldNot(HaveOccurred())
				})

				Context("when pushing more than one BeforeSuite node", func() {
					It("errors", func() {
						err := suite.PushNode(N(types.NodeTypeBeforeSuite))
						Ω(err).Should(HaveOccurred())

						err = suite.PushNode(N(types.NodeTypeSynchronizedBeforeSuite, func() []byte { return nil }, func([]byte) {}))
						Ω(err).Should(HaveOccurred())
					})
				})

				Context("when pushing more than one AfterSuite node", func() {
					It("errors", func() {
						err := suite.PushNode(N(types.NodeTypeAfterSuite))
						Ω(err).Should(HaveOccurred())

						err = suite.PushNode(N(types.NodeTypeSynchronizedAfterSuite, func() {}, func() {}))
						Ω(err).Should(HaveOccurred())
					})
				})
			})

			Context("when pushing a serial node in an ordered container", func() {
				Context("when the outer-most ordered container is marked serial", func() {
					It("succeeds", func() {
						var errors = make([]error, 3)
						errors[0] = suite.PushNode(N(ntCon, "top-level-container", Ordered, Serial, func() {
							errors[1] = suite.PushNode(N(ntCon, "inner-container", func() {
								errors[2] = suite.PushNode(N(ntIt, "it", Serial, func() {}))
							}))
						}))
						Ω(errors[0]).ShouldNot(HaveOccurred())
						Ω(suite.BuildTree()).Should(Succeed())
						Ω(errors[1]).ShouldNot(HaveOccurred())
						Ω(errors[2]).ShouldNot(HaveOccurred())
					})
				})

				Context("when the outer-most ordered container is not marked serial", func() {
					It("errors", func() {
						var errors = make([]error, 3)
						errors[0] = suite.PushNode(N(ntCon, "top-level-container", Ordered, func() {
							errors[1] = suite.PushNode(N(ntCon, "inner-container", func() {
								errors[2] = suite.PushNode(N(ntIt, "it", Serial, cl, func() {}))
							}))
						}))
						Ω(errors[0]).ShouldNot(HaveOccurred())
						Ω(suite.BuildTree()).Should(Succeed())
						Ω(errors[1]).ShouldNot(HaveOccurred())
						Ω(errors[2]).Should(MatchError(types.GinkgoErrors.InvalidSerialNodeInNonSerialOrderedContainer(cl, ntIt)))
					})
				})
			})

			Context("when pushing BeforeAll and AfterAll nodes", func() {
				Context("in an ordered container", func() {
					It("succeeds", func() {
						var errors = make([]error, 3)
						errors[0] = suite.PushNode(N(ntCon, "top-level-container", Ordered, func() {
							errors[1] = suite.PushNode(N(types.NodeTypeBeforeAll, func() {}))
							errors[2] = suite.PushNode(N(types.NodeTypeAfterAll, func() {}))
						}))
						Ω(errors[0]).ShouldNot(HaveOccurred())
						Ω(suite.BuildTree()).Should(Succeed())
						Ω(errors[1]).ShouldNot(HaveOccurred())
						Ω(errors[2]).ShouldNot(HaveOccurred())
					})
				})

				Context("anywhere else", func() {
					It("errors", func() {
						var errors = make([]error, 3)
						errors[0] = suite.PushNode(N(ntCon, "top-level-container", func() {
							errors[1] = suite.PushNode(N(types.NodeTypeBeforeAll, cl, func() {}))
							errors[2] = suite.PushNode(N(types.NodeTypeAfterAll, cl, func() {}))
						}))
						Ω(errors[0]).ShouldNot(HaveOccurred())
						Ω(suite.BuildTree()).Should(Succeed())
						Ω(errors[1]).Should(MatchError(types.GinkgoErrors.SetupNodeNotInOrderedContainer(cl, types.NodeTypeBeforeAll)))
						Ω(errors[2]).Should(MatchError(types.GinkgoErrors.SetupNodeNotInOrderedContainer(cl, types.NodeTypeAfterAll)))
					})
				})
			})

			Context("when pushing a ContinueOnFailure Ordered container", func() {
				Context("that is the top-level Ordered container", func() {
					It("succeeds", func() {
						var errors = make([]error, 3)
						errors[0] = suite.PushNode(N(ntCon, "top-level-container", func() {
							errors[1] = suite.PushNode(N(ntCon, "ordered-container", Ordered, ContinueOnFailure, func() {
								errors[2] = suite.PushNode(N(types.NodeTypeIt, "spec", func() {}))
							}))
						}))
						Ω(errors[0]).ShouldNot(HaveOccurred())
						Ω(suite.BuildTree()).Should(Succeed())
						Ω(errors[1]).ShouldNot(HaveOccurred())
						Ω(errors[2]).ShouldNot(HaveOccurred())
					})
				})

				Context("that is nested in another Ordered container", func() {
					It("errors", func() {
						var errors = make([]error, 3)

						errors[0] = suite.PushNode(N(ntCon, "top-level-container", Ordered, func() {
							errors[1] = suite.PushNode(N(ntCon, "ordered-container", cl, Ordered, ContinueOnFailure, func() {
								errors[2] = suite.PushNode(N(types.NodeTypeIt, "spec", func() {}))
							}))
						}))
						Ω(errors[0]).ShouldNot(HaveOccurred())
						Ω(suite.BuildTree()).Should(Succeed())
						Ω(errors[1]).Should(MatchError(types.GinkgoErrors.InvalidContinueOnFailureDecoration(cl)))
						Ω(errors[2]).ShouldNot(HaveOccurred())
					})
				})
			})

			Context("when pushing a suite node during PhaseBuildTree", func() {
				It("errors", func() {
					var pushSuiteNodeErr error
					err := suite.PushNode(N(ntCon, "top-level-container", func() {
						pushSuiteNodeErr = suite.PushNode(N(types.NodeTypeBeforeSuite, cl))
					}))

					Ω(err).ShouldNot(HaveOccurred())
					Ω(suite.BuildTree()).Should(Succeed())
					Ω(pushSuiteNodeErr).Should(HaveOccurred())
				})
			})

			Context("when pushing a suite node during PhaseRun", func() {
				It("errors", func() {
					var pushSuiteNodeErr error
					err := suite.PushNode(N(ntIt, "top-level it", func() {
						pushSuiteNodeErr = suite.PushNode(N(types.NodeTypeBeforeSuite, cl))
					}))

					Ω(err).ShouldNot(HaveOccurred())
					Ω(suite.BuildTree()).Should(Succeed())
					suite.Run("suite", Labels{}, SemVerConstraints{}, ComponentSemVerConstraints{}, nil, "/path/to/suite", failer, reporter, writer, outputInterceptor, interruptHandler, client, internal.RegisterForProgressSignal, conf)
					Ω(pushSuiteNodeErr).Should(HaveOccurred())
				})
			})
		})

		Describe("Cleanup Nodes", func() {
			Context("when pushing a cleanup node during PhaseTopLevel", func() {
				It("errors", func() {
					err := suite.PushNode(N(types.NodeTypeCleanupInvalid, cl))
					Ω(err).Should(MatchError(types.GinkgoErrors.PushingCleanupNodeDuringTreeConstruction(cl)))
				})
			})

			Context("when pushing a cleanup node during PhaseBuildTree", func() {
				It("errors", func() {
					var errors = make([]error, 2)
					errors[0] = suite.PushNode(N(ntCon, "container", func() {
						errors[1] = suite.PushNode(N(types.NodeTypeCleanupInvalid, cl))
					}))
					Ω(errors[0]).ShouldNot(HaveOccurred())
					Ω(suite.BuildTree()).Should(Succeed())
					Ω(errors[1]).Should(MatchError(types.GinkgoErrors.PushingCleanupNodeDuringTreeConstruction(cl)))
				})
			})

			Context("when pushing a cleanup node in a ReportBeforeEach node", func() {
				It("errors", func() {
					var errors = make([]error, 4)
					reportBeforeEachNode := N(types.NodeTypeReportBeforeEach, func(_ types.SpecReport) {
						errors[3] = suite.PushNode(N(types.NodeTypeCleanupInvalid, cl))
					}, types.NewCodeLocation(0))

					errors[0] = suite.PushNode(N(ntCon, "container", func() {
						errors[1] = suite.PushNode(reportBeforeEachNode)
						errors[2] = suite.PushNode(N(ntIt, "test"))
					}))
					Ω(errors[0]).ShouldNot(HaveOccurred())

					Ω(suite.BuildTree()).Should(Succeed())
					Ω(errors[1]).ShouldNot(HaveOccurred())
					Ω(errors[2]).ShouldNot(HaveOccurred())

					suite.Run("suite", Labels{}, SemVerConstraints{}, ComponentSemVerConstraints{}, nil, "/path/to/suite", failer, reporter, writer, outputInterceptor, interruptHandler, client, internal.RegisterForProgressSignal, conf)
					Ω(errors[3]).Should(MatchError(types.GinkgoErrors.PushingCleanupInReportingNode(cl, types.NodeTypeReportBeforeEach)))
				})
			})

			Context("when pushing a cleanup node in a ReportAfterEach node", func() {
				It("errors", func() {
					var errors = make([]error, 4)
					reportAfterEachNode := N(types.NodeTypeReportAfterEach, func(_ types.SpecReport) {
						errors[3] = suite.PushNode(N(types.NodeTypeCleanupInvalid, cl))
					}, types.NewCodeLocation(0))

					errors[0] = suite.PushNode(N(ntCon, "container", func() {
						errors[1] = suite.PushNode(N(ntIt, "test"))
						errors[2] = suite.PushNode(reportAfterEachNode)
					}))
					Ω(errors[0]).ShouldNot(HaveOccurred())

					Ω(suite.BuildTree()).Should(Succeed())
					Ω(errors[1]).ShouldNot(HaveOccurred())
					Ω(errors[2]).ShouldNot(HaveOccurred())

					suite.Run("suite", Labels{}, SemVerConstraints{}, ComponentSemVerConstraints{}, nil, "/path/to/suite", failer, reporter, writer, outputInterceptor, interruptHandler, client, internal.RegisterForProgressSignal, conf)
					Ω(errors[3]).Should(MatchError(types.GinkgoErrors.PushingCleanupInReportingNode(cl, types.NodeTypeReportAfterEach)))
				})
			})

			Context("when pushing a cleanup node in a ReportBeforeSuite node", func() {
				It("errors", func() {
					var errors = make([]error, 4)
					reportBeforeSuiteNode := N(types.NodeTypeReportBeforeSuite, "", func(_ types.Report) {
						errors[3] = suite.PushNode(N(types.NodeTypeCleanupInvalid, cl))
					}, types.NewCodeLocation(0))

					errors[0] = suite.PushNode(N(ntCon, "container", func() {
						errors[2] = suite.PushNode(N(ntIt, "test"))
					}))
					errors[1] = suite.PushNode(reportBeforeSuiteNode)
					Ω(errors[0]).ShouldNot(HaveOccurred())
					Ω(errors[1]).ShouldNot(HaveOccurred())

					Ω(suite.BuildTree()).Should(Succeed())
					Ω(errors[2]).ShouldNot(HaveOccurred())

					suite.Run("suite", Labels{}, SemVerConstraints{}, ComponentSemVerConstraints{}, nil, "/path/to/suite", failer, reporter, writer, outputInterceptor, interruptHandler, client, internal.RegisterForProgressSignal, conf)
					Ω(errors[3]).Should(MatchError(types.GinkgoErrors.PushingCleanupInReportingNode(cl, types.NodeTypeReportBeforeSuite)))
				})
			})

			Context("when pushing a cleanup node in a ReportAfterSuite node", func() {
				It("errors", func() {
					var errors = make([]error, 4)
					reportAfterSuiteNode := N(types.NodeTypeReportAfterSuite, "report", func(_ types.Report) {
						errors[3] = suite.PushNode(N(types.NodeTypeCleanupInvalid, cl))
					}, types.NewCodeLocation(0))

					errors[0] = suite.PushNode(N(ntCon, "container", func() {
						errors[2] = suite.PushNode(N(ntIt, "test"))
					}))
					errors[1] = suite.PushNode(reportAfterSuiteNode)
					Ω(errors[0]).ShouldNot(HaveOccurred())
					Ω(errors[1]).ShouldNot(HaveOccurred())

					Ω(suite.BuildTree()).Should(Succeed())
					Ω(errors[2]).ShouldNot(HaveOccurred())

					suite.Run("suite", Labels{}, SemVerConstraints{}, ComponentSemVerConstraints{}, nil, "/path/to/suite", failer, reporter, writer, outputInterceptor, interruptHandler, client, internal.RegisterForProgressSignal, conf)
					Ω(errors[3]).Should(MatchError(types.GinkgoErrors.PushingCleanupInReportingNode(cl, types.NodeTypeReportAfterSuite)))
				})
			})

			Context("when pushing a cleanup node within a cleanup node", func() {
				It("errors", func() {
					var errors = make([]error, 3)
					errors[0] = suite.PushNode(N(ntIt, "It", func() {
						cleanupNode, _ := internal.NewCleanupNode(&types.DeprecationTracker{}, nil, types.NewCustomCodeLocation("outerCleanup"), func() {
							innerCleanupNode, _ := internal.NewCleanupNode(&types.DeprecationTracker{}, nil, cl, func() {})
							errors[2] = suite.PushNode(innerCleanupNode)
						})
						errors[1] = suite.PushNode(cleanupNode)
					}))
					Ω(errors[0]).ShouldNot(HaveOccurred())
					Ω(suite.BuildTree()).Should(Succeed())
					suite.Run("suite", Labels{}, SemVerConstraints{}, ComponentSemVerConstraints{}, nil, "/path/to/suite", failer, reporter, writer, outputInterceptor, interruptHandler, client, internal.RegisterForProgressSignal, conf)
					Ω(errors[1]).ShouldNot(HaveOccurred())
					Ω(errors[2]).Should(MatchError(types.GinkgoErrors.PushingCleanupInCleanupNode(cl)))
				})
			})
		})

		Describe("DeferOnFailure Nodes", func() {
			OF := func(cl types.CodeLocation, body ...func()) Node {
				b := func() {}
				if len(body) > 0 {
					b = body[0]
				}
				node, errs := internal.NewOnFailureNode(&types.DeprecationTracker{}, nil, cl, b)
				Ω(errs).Should(BeEmpty())
				return node
			}
			run := func() {
				suite.Run("suite", Labels{}, SemVerConstraints{}, ComponentSemVerConstraints{}, nil, "/path/to/suite", failer, reporter, writer, outputInterceptor, interruptHandler, client, internal.RegisterForProgressSignal, conf)
			}

			Context("when pushing a DeferOnFailure node during PhaseTopLevel", func() {
				It("errors", func() {
					err := suite.PushNode(OF(cl))
					Ω(err).Should(MatchError(types.GinkgoErrors.PushingOnFailureNodeDuringTreeConstruction(cl)))
				})
			})

			Context("when pushing a DeferOnFailure node during PhaseBuildTree", func() {
				It("errors", func() {
					var errors = make([]error, 2)
					errors[0] = suite.PushNode(N(ntCon, "container", func() {
						errors[1] = suite.PushNode(OF(cl))
					}))
					Ω(errors[0]).ShouldNot(HaveOccurred())
					Ω(suite.BuildTree()).Should(Succeed())
					Ω(errors[1]).Should(MatchError(types.GinkgoErrors.PushingOnFailureNodeDuringTreeConstruction(cl)))
				})
			})

			DescribeTable("when pushing a DeferOnFailure node in a node that can't register one",
				func(nodeType types.NodeType) {
					var pushErr error
					var args []any
					if nodeType.Is(types.NodeTypeReportAfterEach) {
						args = append(args, func(_ types.SpecReport) { pushErr = suite.PushNode(OF(cl)) })
					} else {
						args = append(args, func() { pushErr = suite.PushNode(OF(cl)) })
					}
					Ω(suite.PushNode(N(ntCon, "container", func() {
						Ω(suite.PushNode(N(append([]any{nodeType}, args...)...))).Should(Succeed())
						Ω(suite.PushNode(N(ntIt, "test"))).Should(Succeed())
					}))).Should(Succeed())
					Ω(suite.BuildTree()).Should(Succeed())
					run()
					Ω(pushErr).Should(MatchError(types.GinkgoErrors.PushingOnFailureNodeInInvalidNode(cl, nodeType)))
				},
				Entry("AfterEach", types.NodeTypeAfterEach),
				Entry("JustAfterEach", types.NodeTypeJustAfterEach),
				Entry("ReportAfterEach", types.NodeTypeReportAfterEach),
			)

			Context("when pushing a DeferOnFailure node from within a DeferOnFailure callback", func() {
				It("errors", func() {
					var pushErr error
					Ω(suite.PushNode(N(ntIt, "test", func() {
						Ω(suite.PushNode(OF(types.NewCustomCodeLocation("outer"), func() {
							pushErr = suite.PushNode(OF(cl))
						}))).Should(Succeed())
						failer.Fail("boom", cl)
					}))).Should(Succeed())
					Ω(suite.BuildTree()).Should(Succeed())
					run()
					Ω(pushErr).Should(MatchError(types.GinkgoErrors.PushingOnFailureNodeInInvalidNode(cl, types.NodeTypeOnFailureEach)))
				})
			})

			Context("when pushing a cleanup node from within a DeferOnFailure callback", func() {
				It("errors", func() {
					var pushErr error
					Ω(suite.PushNode(N(ntIt, "test", func() {
						Ω(suite.PushNode(OF(types.NewCustomCodeLocation("outer"), func() {
							cleanupNode, _ := internal.NewCleanupNode(&types.DeprecationTracker{}, nil, cl, func() {})
							pushErr = suite.PushNode(cleanupNode)
						}))).Should(Succeed())
						failer.Fail("boom", cl)
					}))).Should(Succeed())
					Ω(suite.BuildTree()).Should(Succeed())
					run()
					Ω(pushErr).Should(MatchError(types.GinkgoErrors.PushingCleanupInOnFailureNode(cl)))
				})
			})

			Context("when pushing a DeferOnFailure node in a SynchronizedBeforeSuite", func() {
				It("errors in the proc-1-only function, but not in the all-procs function", func() {
					var proc1Err, allProcsErr error
					Ω(suite.PushNode(N(types.NodeTypeSynchronizedBeforeSuite, func() []byte {
						proc1Err = suite.PushNode(OF(cl))
						return nil
					}, func(_ []byte) {
						allProcsErr = suite.PushNode(OF(cl))
					}))).Should(Succeed())
					Ω(suite.PushNode(N(ntIt, "test"))).Should(Succeed())
					Ω(suite.BuildTree()).Should(Succeed())
					run()
					Ω(proc1Err).Should(MatchError(types.GinkgoErrors.PushingOnFailureNodeInSynchronizedBeforeSuiteProc1(cl)))
					Ω(allProcsErr).ShouldNot(HaveOccurred())
				})
			})
		})

		Describe("ReportEntries", func() {
			Context("when adding a report entry outside of the run phase", func() {
				It("errors", func() {
					entry, err := internal.NewReportEntry("name", cl)
					Ω(err).ShouldNot(HaveOccurred())
					err = suite.AddReportEntry(entry)
					Ω(err).Should(MatchError(types.GinkgoErrors.AddReportEntryNotDuringRunPhase(cl)))
					suite.BuildTree()
					err = suite.AddReportEntry(entry)
					Ω(err).Should(MatchError(types.GinkgoErrors.AddReportEntryNotDuringRunPhase(cl)))
				})
			})
		})

		Describe("InterceptSpecState", func() {
			Context("when called outside of the run phase", func() {
				It("errors and does not call the function", func() {
					called := false
					state, failure, err := suite.InterceptSpecState(cl, func() { called = true })
					Ω(err).Should(MatchError(types.GinkgoErrors.InterceptSpecStateNotDuringRunPhase(cl)))
					Ω(state).Should(Equal(types.SpecStatePassed))
					Ω(failure).Should(BeZero())

					Ω(suite.BuildTree()).Should(Succeed())
					_, _, err = suite.InterceptSpecState(cl, func() { called = true })
					Ω(err).Should(MatchError(types.GinkgoErrors.InterceptSpecStateNotDuringRunPhase(cl)))
					Ω(called).Should(BeFalse())
				})
			})
		})

		When("using when", func() {
			It("prepends 'when' to the test name", func() {
				Ω(CurrentSpecReport().FullText()).Should(ContainSubstring(" when using when prepends"))
			})
		})
	})

	Describe("findCodeLocationOfUsersCode", func() {
		frame := func(function string, file string, line int) runtime.Frame {
			return runtime.Frame{Function: function, File: file, Line: line}
		}

		It("skips the library that called into Ginkgo and lands on the container that Ginkgo invoked", func() {
			cl, ok := internal.FindCodeLocationOfUsersCodeInStack([]runtime.Frame{
				frame("github.com/onsi/ginkgo/v2.DeferCleanup", "core_dsl.go", 1),
				frame("github.com/onsi/ginkgo/v2/internal/testingtproxy.(*ginkgoTestingTProxy).Cleanup", "testing_t_proxy.go", 2),
				frame("go.uber.org/mock/gomock.NewController", "controller.go", 97),
				frame("example.com/app_test.init.func1", "app_test.go", 13),
				frame("github.com/onsi/ginkgo/v2/internal.(*Suite).PushNode", "suite.go", 3),
			})
			Ω(ok).Should(BeTrue())
			Ω(cl).Should(Equal(types.CodeLocation{FileName: "app_test.go", LineNumber: 13}))
		})

		It("lands on a package initializer when the runtime ran the user's code", func() {
			cl, ok := internal.FindCodeLocationOfUsersCodeInStack([]runtime.Frame{
				frame("github.com/onsi/ginkgo/v2.DeferCleanup", "core_dsl.go", 1),
				frame("go.uber.org/mock/gomock.NewController", "controller.go", 97),
				frame("example.com/app_test.init", "app_test.go", 8),
				frame("runtime.doInit1", "proc.go", 4),
			})
			Ω(ok).Should(BeTrue())
			Ω(cl).Should(Equal(types.CodeLocation{FileName: "app_test.go", LineNumber: 8}))
		})

		It("lands on a Test function when testing ran the user's code", func() {
			cl, ok := internal.FindCodeLocationOfUsersCodeInStack([]runtime.Frame{
				frame("github.com/onsi/ginkgo/v2.DeferCleanup", "core_dsl.go", 1),
				frame("example.com/app_test.TestApp", "app_test.go", 5),
				frame("testing.tRunner", "testing.go", 6),
			})
			Ω(ok).Should(BeTrue())
			Ω(cl).Should(Equal(types.CodeLocation{FileName: "app_test.go", LineNumber: 5}))
		})

		It("finds nothing when every frame is Ginkgo's", func() {
			_, ok := internal.FindCodeLocationOfUsersCodeInStack([]runtime.Frame{
				frame("github.com/onsi/ginkgo/v2.DeferCleanup", "core_dsl.go", 1),
				frame("github.com/onsi/ginkgo/v2/internal_test.init.func1", "suite_test.go", 2),
				frame("runtime.goexit", "asm.s", 3),
			})
			Ω(ok).Should(BeFalse())
		})

		It("finds nothing when the stack is cut off inside the user's code", func() {
			_, ok := internal.FindCodeLocationOfUsersCodeInStack([]runtime.Frame{
				frame("github.com/onsi/ginkgo/v2.DeferCleanup", "core_dsl.go", 1),
				frame("example.com/app_test.deep", "app_test.go", 7),
			})
			Ω(ok).Should(BeFalse())
		})
	})
})
