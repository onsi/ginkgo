package fixture_test

import (
	"testing"

	"github.com/onsi/ginkgo/v2"
)

func TestPlain(t *testing.T) {}

func TestQualified(t *testing.T) {
	ginkgo.RunSpecs(t, "Qualified Suite")
}
