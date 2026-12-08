package direct_in_helper_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestDirectInHelper(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "DirectInHelper Suite")
}

func registerCleanup() {
	DeferCleanup(func() {}) // reported
}

var _ = Describe("a DeferCleanup in a helper", func() {
	registerCleanup()

	It("never runs", func() {})
})
