package library_in_report_after_each_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/integration/_fixtures/cleanup_in_container_fixture/fakelib"
	. "github.com/onsi/gomega"
)

func TestLibraryInReportAfterEach(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "LibraryInReportAfterEach Suite")
}

var _ = Describe("a library that registers a cleanup for GinkgoT() in a ReportAfterEach", func() {
	ReportAfterEach(func(report SpecReport) {
		fakelib.NewController(GinkgoT()) // reported
	})

	It("runs", func() {})
})
