//go:build cgo

package fixture_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
)

func TestWithCgo(t *testing.T) {
	RunSpecs(t, "With cgo")
}
