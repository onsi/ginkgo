package fixture_test

import (
	"testing"

	"github.com/onsi/ginkgo/v2"
)

func runSuite(t *testing.T) {
	ginkgo.RunSpecs(t, "Suite")
}

func TestEntry(t *testing.T) {
	runSuite(t)
}

func Testfoo(t *testing.T) {}
