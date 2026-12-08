package library_in_cleanup_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/integration/_fixtures/cleanup_in_container_fixture/fakelib"
	. "github.com/onsi/gomega"
)

func TestLibraryInCleanup(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "LibraryInCleanup Suite")
}

var _ = Describe("a library that registers a cleanup for GinkgoT() in a DeferCleanup callback", func() {
	It("registers the callback", func() {
		DeferCleanup(func() {
			fakelib.NewController(GinkgoT()) // reported
		})
	})
})
