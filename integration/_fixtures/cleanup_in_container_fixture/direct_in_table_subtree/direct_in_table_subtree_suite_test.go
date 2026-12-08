package direct_in_table_subtree_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestDirectInTableSubtree(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "DirectInTableSubtree Suite")
}

var _ = DescribeTableSubtree("a direct DeferCleanup", func(n int) {
	DeferCleanup(func() {}) // reported

	It("never runs", func() {})
}, Entry("one", 1))
