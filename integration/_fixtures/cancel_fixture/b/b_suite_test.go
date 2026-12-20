package b_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/integration/_fixtures/cancel_fixture/probe"
)

var _ = Describe("b", probe.Define("b"))

func TestB(t *testing.T) {
	probe.Run(t, "b")
}
