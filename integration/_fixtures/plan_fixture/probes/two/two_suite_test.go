package two_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/integration/_fixtures/plan_fixture/probes/probe"
	. "github.com/onsi/gomega"
)

var _ = probe.Define("two")

func TestTwo(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Two Suite")
}
