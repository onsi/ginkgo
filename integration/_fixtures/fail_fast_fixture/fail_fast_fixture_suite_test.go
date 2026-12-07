package fail_fast_fixture_test

import (
	"fmt"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestFailFastFixture(t *testing.T) {
	RegisterFailHandler(Fail)
	suiteConfig, reporterConfig := GinkgoConfiguration()
	fmt.Printf("FAILFAST-BEFORE-RUNSPECS: %t\n", suiteConfig.FailFast)
	RunSpecs(t, "FailFastFixture Suite", suiteConfig, reporterConfig)
}

var _ = Describe("Two failures then a pass", Serial, func() {
	It("A fails", func() { Fail("A") })
	It("B fails", func() { Fail("B") })
	It("C passes", func() {
		suiteConfig, _ := GinkgoConfiguration()
		fmt.Printf("FAILFAST-IN-SPEC: %t\n", suiteConfig.FailFast)
	})
})

var _ = ReportAfterSuite("report", func(r Report) {
	fmt.Printf("FAILFAST-CONFIG: %t\n", r.SuiteConfig.FailFast)
})
