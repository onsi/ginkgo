package fixture_test

import (
	"testing"

	"github.com/onsi/ginkgo/v2"
)

type thing struct{}

func (thing) TestMethod(t *testing.T) {}

func runSuite(t *testing.T) {
	ginkgo.RunSpecs(t, "Suite")
}

func TestEntry(t *testing.T) {
	runSuite(t)
}

func TestBench(b *testing.B) {}

func TestWithResult(t *testing.T) error { return nil }

func TestTwoArgs(t *testing.T, other int) {}
