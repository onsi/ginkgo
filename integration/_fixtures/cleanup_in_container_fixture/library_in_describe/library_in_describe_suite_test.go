package library_in_describe_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/integration/_fixtures/cleanup_in_container_fixture/fakelib"
	. "github.com/onsi/gomega"
)

func TestLibraryInDescribe(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "LibraryInDescribe Suite")
}

var _ = Describe("a library that registers a cleanup for GinkgoT()", func() {
	fakelib.NewController(GinkgoT()) // reported

	It("never runs", func() {})
})
