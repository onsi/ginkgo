package fixture_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
)

func TestPlain(t *testing.T) {
	t.Log("plain")
}

func TestSuite(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Suite")
}

func ExampleThing() {}
