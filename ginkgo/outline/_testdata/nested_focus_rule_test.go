package example_test

import (
	. "github.com/onsi/ginkgo/v2"
)

var _ = Describe("NestedFocusFixture", func() {
	FDescribe("focused container around a focused container", func() {
		Context("inner focused container", Focus, func() {
			It("runs", func() {})
		})

		It("is skipped", func() {})
	})

	Describe("focused container around a focused spec", Focus, func() {
		FIt("runs", func() {})

		It("is skipped and has a step", func() {
			By("a step")
		})
	})

	FDescribeTableSubtree("focused subtree table with a focused spec",
		func() {
			It("runs", Focus, func() {})

			It("is skipped", func() {})
		},
		Entry("first entry"),
		Entry("second entry"),
	)

	DescribeTableSubtree("subtree table with a focused entry and a focused spec",
		func() {
			FIt("runs", func() {})

			It("is skipped", func() {})
		},
		FEntry("focused entry"),
		Entry("decorated entry", Focus),
		Entry("unfocused entry"),
	)

	FContext("focused container around a pending container", func() {
		PDescribe("pending container", func() {
			It("is pending", Focus, func() {})

			FDescribe("focused container", func() {
				It("is also pending", func() {})
			})
		})

		It("runs", func() {})
	})
})
