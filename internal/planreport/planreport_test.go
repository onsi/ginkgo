package planreport_test

import (
	"strings"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/internal/planreport"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
)

var _ = Describe("FailedSpecs", func() {
	big := strings.Repeat("x", 4096)
	failing := func(text string, state types.SpecState) types.SpecReport {
		return types.SpecReport{
			ContainerHierarchyTexts:    []string{"A", "B"},
			ContainerHierarchyLabels:   [][]string{{"l"}, {}},
			LeafNodeType:               types.NodeTypeIt,
			LeafNodeText:               text,
			LeafNodeLocation:           types.CodeLocation{FileName: "a_test.go", LineNumber: 3},
			State:                      state,
			CapturedGinkgoWriterOutput: big,
			CapturedStdOutErr:          big,
			Failure: types.Failure{
				Message:                   big,
				Location:                  types.CodeLocation{FileName: "a_test.go", LineNumber: 5, FullStackTrace: big},
				FailureNodeContext:        types.FailureNodeIsLeafNode,
				FailureNodeType:           types.NodeTypeIt,
				FailureNodeContainerIndex: 2,
				ProgressReport:            types.ProgressReport{Message: big},
			},
			ReportEntries: types.ReportEntries{{Name: "e"}},
			SpecEvents:    types.SpecEvents{{Message: big}},
		}
	}

	It("holds only what the plan's summary shows of the specs that failed, in a report of the suite", func() {
		report := types.Report{
			SuiteDescription: "Suite",
			SuitePath:        "/a",
			SuiteSucceeded:   false,
			SpecReports: types.SpecReports{
				failing("passes", types.SpecStatePassed),
				failing("fails", types.SpecStateFailed),
				failing("panics", types.SpecStatePanicked),
				failing("skips", types.SpecStateSkipped),
			},
		}
		failed, any := planreport.FailedSpecs(report)
		Ω(any).Should(BeTrue())
		Ω(failed.SuiteDescription).Should(Equal("Suite"))
		Ω(failed.SpecReports).Should(HaveLen(2))
		Ω(failed.SpecReports[0]).Should(Equal(types.SpecReport{
			ContainerHierarchyTexts: []string{"A", "B"},
			LeafNodeType:            types.NodeTypeIt,
			LeafNodeText:            "fails",
			LeafNodeLocation:        types.CodeLocation{FileName: "a_test.go", LineNumber: 3},
			State:                   types.SpecStateFailed,
			Failure: types.Failure{
				Location:                  types.CodeLocation{FileName: "a_test.go", LineNumber: 5},
				FailureNodeContext:        types.FailureNodeIsLeafNode,
				FailureNodeType:           types.NodeTypeIt,
				FailureNodeContainerIndex: 2,
			},
		}))
		Ω(failed.SpecReports[1].State).Should(Equal(types.SpecStatePanicked))
	})

	It("reports that nothing failed when every spec passed or was skipped", func() {
		_, any := planreport.FailedSpecs(types.Report{SpecReports: types.SpecReports{failing("passes", types.SpecStatePassed), failing("skips", types.SpecStateSkipped)}})
		Ω(any).Should(BeFalse())
	})
})
