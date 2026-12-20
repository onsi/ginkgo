package c_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/integration/_fixtures/cancel_fixture/probe"
)

var _ = Describe("c", probe.Define("c"))

func TestC(t *testing.T) {
	probe.Run(t, "c")
}
