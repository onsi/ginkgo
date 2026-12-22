package example_test

import (
	. "github.com/onsi/ginkgo/v2"
)

var _ = Describe("NormalFixture", func() {
	Describe("focused container", Label("normal"), Focus, func() {
		It("inherits focus", func() {
			By("step 1")
		})

		It("stays pending", Pending, func() {

		})
	})

	Context("unfocused by its focused spec", Focus, func() {
		It("focused", func() {

		}, Focus)

		It("normal", func() {

		})
	})

	It("focused with parentheses", (Focus), func() {

	})

	It("normal", Label("Focus"), func() {

	})

	DescribeTable("focused table", Focus,
		func() {},
		Entry("normal"),
	)

	DescribeTable("normal",
		func() {},
		Entry("focused entry", Focus),
		Entry("normal"),
	)
})
