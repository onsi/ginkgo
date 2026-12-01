//go:build e2e

package fixture_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
)

func TestE2E(t *testing.T) {
	RunSpecs(t, "E2E")
}
