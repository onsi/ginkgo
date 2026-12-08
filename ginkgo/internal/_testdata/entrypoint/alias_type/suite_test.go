package fixture_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
)

type T = testing.T

func TestPlain(t *testing.T) {}

func TestAliasedParam(t *T) {
	RunSpecs(t, "Suite")
}
