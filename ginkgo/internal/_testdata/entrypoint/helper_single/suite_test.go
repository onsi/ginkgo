package fixture_test

import (
	"testing"

	"github.com/onsi/ginkgo/v2"
)

func runSuite(t *testing.T) {
	ginkgo.RunSpecs(t, "Helper Suite")
}

func TestOnly(t *testing.T) {
	runSuite(t)
}
