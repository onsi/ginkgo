package a_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/integration/_fixtures/cancel_fixture/probe"
)

var _ = Describe("a", probe.Define("a"))

func TestA(t *testing.T) {
	probe.Run(t, "a")
}
