package planreport_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestPlanReport(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Plan Report Suite")
}
