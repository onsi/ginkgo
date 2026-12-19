package mute_fixture_test

import (
	"fmt"
	"os"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestMuteFixture(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "MuteFixture Suite")
}

var _ = ReportAfterSuite("print a marker", func(report Report) {
	marker := fmt.Sprintf("reporting node: %d specs, suite succeeded: %t\n", len(report.SpecReports), report.SuiteSucceeded)
	fmt.Print(marker)
	Expect(os.WriteFile("reporting-node.out", []byte(marker), 0644)).To(Succeed())
})
