package library_in_table_subtree_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/integration/_fixtures/cleanup_in_container_fixture/fakelib"
	. "github.com/onsi/gomega"
)

func TestLibraryInTableSubtree(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "LibraryInTableSubtree Suite")
}

var _ = DescribeTableSubtree("a library that registers a cleanup for GinkgoT()", func(n int) {
	fakelib.NewController(GinkgoT()) // reported

	It("never runs", func() {})
}, Entry("one", 1))
