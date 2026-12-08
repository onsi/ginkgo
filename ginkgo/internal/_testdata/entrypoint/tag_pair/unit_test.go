//go:build !e2e

package fixture_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
)

func TestUnit(t *testing.T) {
	RunSpecs(t, "Unit")
}
