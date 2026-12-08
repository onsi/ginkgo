package example_test

import (
	. "github.com/onsi/ginkgo/v2"
)

var _ = Describe("TableSubtreeEntries", func() {
	DescribeTableSubtree("Subtree", func() {
		It("Spec", func() {})
		Context("Nested", func() {
			It("Inner", func() {})
		})
	},
		PEntry("PendingEntry"),
		Entry("RegularEntry"),
		FEntry("FocusedEntry"),
		Entry("DecoratedEntry", Pending),
		Entry("LastEntry"),
	)
})
