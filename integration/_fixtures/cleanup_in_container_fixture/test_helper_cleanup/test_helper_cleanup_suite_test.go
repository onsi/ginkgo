package test_helper_cleanup_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestTestHelperCleanup(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "TestHelperCleanup Suite")
}

func registerCleanup() {
	GinkgoT().Cleanup(func() {})
}

var _ = Describe("GinkgoT().Cleanup in a helper", func() {
	registerCleanup() // reported

	It("never runs", func() {})
})
