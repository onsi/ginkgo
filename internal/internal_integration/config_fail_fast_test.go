package internal_integration_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/ginkgo/v2/internal/test_helpers"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
)

var _ = Describe("when config.FailFast is enabled", func() {
	BeforeEach(func() {
		SetUpForParallel(2)
		conf.FailFast = true

		Ω(client.ShouldAbort()).Should(BeFalse())
		RunFixture("fail fast", func() {
			Describe("a container", func() {
				BeforeEach(rt.T("bef"))
				It("A", rt.T("A"))
				It("B", rt.T("B", func() { F() }))
				It("C", rt.T("C", func() { F() }))
				It("D", rt.T("D"))
				AfterEach(rt.T("aft"))
			})
			AfterSuite(rt.T("after-suite"))
		})
	})

	It("does not run any tests after the failure occurs, but does run the failed tests's after each and the after suite", func() {
		Ω(rt).Should(HaveTracked(
			"bef", "A", "aft",
			"bef", "B", "aft",
			"after-suite",
		))
	})

	It("reports that the tests were skipped", func() {
		Ω(reporter.Did.Find("A")).Should(HavePassed())
		Ω(reporter.Did.Find("B")).Should(HaveFailed())
		Ω(reporter.Did.Find("C")).Should(HaveBeenSkipped())
		Ω(reporter.Did.Find("D")).Should(HaveBeenSkipped())
	})

	It("reports the correct statistics", func() {
		Ω(reporter.End).Should(BeASuiteSummary(NSpecs(4), NPassed(1), NFailed(1), NSkipped(2)))
	})

	It("tells the server to abort", func() {
		Ω(client.ShouldAbort()).Should(BeTrue())
	})
})

var _ = Describe("when config.FailFast is enabled and a spec fails in an Ordered container with ContinueOnFailure", func() {
	BeforeEach(func() {
		conf.FailFast = true

		success, _ := RunFixture("fail fast in an ordered container", func() {
			Describe("container", Ordered, ContinueOnFailure, func() {
				BeforeAll(rt.T("BA-O", DC("DC-O")))
				Describe("inner", func() {
					BeforeAll(rt.T("BA-I", DC("DC-I")))
					It("A", rt.T("A", func() { F() }))
					It("B", rt.T("B"))
					AfterAll(rt.T("AA-I"))
				})
				It("C", rt.T("C"))
				AfterAll(rt.T("AA-O"))
			})
		})
		Ω(success).Should(BeFalse())
	})

	It("skips the remaining specs but runs the teardown of every scope whose setup ran", func() {
		Ω(rt).Should(HaveTracked("BA-O", "BA-I", "A", "AA-I", "DC-I", "AA-O", "DC-O"))
		Ω(reporter.Did.Find("A")).Should(HaveFailed())
		Ω(reporter.Did.Find("B")).Should(HaveBeenSkipped())
		Ω(reporter.Did.Find("C")).Should(HaveBeenSkipped())
	})
})

var _ = Describe("when config.FailFast is enabled and a ReportAfterEach fails a spec in an Ordered container with ContinueOnFailure", func() {
	BeforeEach(func() {
		conf.FailFast = true

		success, _ := RunFixture("fail fast from a ReportAfterEach", func() {
			Describe("container", Ordered, ContinueOnFailure, func() {
				BeforeAll(rt.T("BA", DC("DC-BA")))
				It("A", rt.T("A"))
				It("B", rt.T("B"))
				AfterAll(rt.T("AA"))
			})
			ReportAfterEach(func(report types.SpecReport) {
				if report.LeafNodeText == "A" {
					F("report-fail")
				}
			})
		})
		Ω(success).Should(BeFalse())
	})

	It("skips the remaining specs but runs the teardown with the first skipped spec", func() {
		Ω(rt).Should(HaveTracked("BA", "A", "AA", "DC-BA"))
		Ω(reporter.Did.Find("A")).Should(HaveFailed("report-fail"))
		Ω(reporter.Did.Find("B")).Should(HaveBeenSkipped())
	})
})

var _ = Describe("when config.FailFast is enabled and the skipped spec that runs an Ordered container's teardown fails in it", func() {
	BeforeEach(func() {
		conf.FailFast = true

		success, _ := RunFixture("fail fast and a failing AfterAll", func() {
			Describe("container", Ordered, ContinueOnFailure, func() {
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
		})
		Ω(success).Should(BeFalse())
	})

	It("reports the failure on that spec and keeps why it was skipped", func() {
		Ω(rt).Should(HaveTracked("BA", "A", "AA", "DC-BA"))
		Ω(reporter.Did.Find("A")).Should(HaveFailed("report-fail"))
		Ω(reporter.Did.Find("B")).Should(HaveFailed("aa-fail", FailureNodeType(types.NodeTypeAfterAll)))
		Ω(reporter.Did.Find("B")).Should(HaveKeptSkipReason("Spec skipped because an earlier spec failed and --fail-fast is set"))
		Ω(reporter.Did.Find("C")).Should(HaveBeenSkipped())
	})
})

var _ = Describe("when config.FailFast is enabled and a ReportAfterEach aborts the suite before an Ordered container's teardown fails", func() {
	BeforeEach(func() {
		conf.FailFast = true

		success, _ := RunFixture("fail fast and an abort", func() {
			Describe("container", Ordered, func() {
				BeforeAll(rt.T("BA"))
				It("A", rt.T("A"))
				It("B", rt.T("B"))
				AfterAll(rt.T("AA", func() { F("aa-fail") }))
			})
			ReportAfterEach(func(report types.SpecReport) {
				if report.LeafNodeText == "A" {
					AbortSuite("report-abort")
				}
			})
		})
		Ω(success).Should(BeFalse())
	})

	It("keeps that the suite was aborted as why the spec that ran the teardown was skipped", func() {
		Ω(rt).Should(HaveTracked("BA", "A", "AA"))
		Ω(reporter.Did.Find("A")).Should(HaveAborted("report-abort"))
		Ω(reporter.Did.Find("B")).Should(HaveFailed("aa-fail", FailureNodeType(types.NodeTypeAfterAll)))
		Ω(reporter.Did.Find("B")).Should(HaveKeptSkipReason("Spec skipped because the suite was aborted"))
	})
})
