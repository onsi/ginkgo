package library_in_on_failure_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/integration/_fixtures/cleanup_in_container_fixture/fakelib"
	. "github.com/onsi/gomega"
)

func TestLibraryInOnFailure(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "LibraryInOnFailure Suite")
}

var _ = Describe("a library that registers a cleanup for GinkgoT() in a DeferOnFailure callback", func() {
	It("registers the callback, then fails", func() {
		DeferOnFailure(func() {
			fakelib.NewController(GinkgoT()) // reported
		})
		Fail("boom")
	})
})
