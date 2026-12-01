//go:build !cgo

package fixture_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
)

func TestWithoutCgo(t *testing.T) {
	RunSpecs(t, "Without cgo")
}
