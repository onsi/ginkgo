package fixture_test

import (
	gotesting "testing"

	g "github.com/onsi/ginkgo/v2"
)

func TestPlain(t *gotesting.T) {}

func TestAliased(t *gotesting.T) {
	g.RunSpecs(t, "Aliased Suite")
}
