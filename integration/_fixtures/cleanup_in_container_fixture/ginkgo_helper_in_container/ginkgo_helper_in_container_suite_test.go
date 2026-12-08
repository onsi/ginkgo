package ginkgo_helper_in_container_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestGinkgoHelperInContainer(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "GinkgoHelperInContainer Suite")
}

func registerCleanup() {
	GinkgoHelper()
	DeferCleanup(func() {})
}

var _ = Describe("a DeferCleanup in a GinkgoHelper", func() {
	registerCleanup() // reported

	It("never runs", func() {})
})
