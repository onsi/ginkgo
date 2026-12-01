package fixture_test

import (
	"os"
	"testing"

	"github.com/onsi/ginkgo/v2"
)

func runSuite(t *testing.T) {
	ginkgo.RunSpecs(t, "Helper Suite")
}

func TestMain(m *testing.M) {
	os.Exit(m.Run())
}

func TestOnly(t *testing.T) {
	runSuite(t)
}
