package three_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/integration/_fixtures/plan_fixture/probes/probe"
	. "github.com/onsi/gomega"
)

var _ = probe.Define("three")

func TestThree(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Three Suite")
}
