package unfocus_fixture_test

import (
	. "github.com/onsi/ginkgo/v2"
)

var _ = Describe("DotImport", func() {
	It("focused", Focus, func() {

	})

	It("focused", func() {

	}, Focus)

	It("focused", func() {

	},
		Focus,
	)

	Describe("focused", func() {
		FIt("focused", func() {

		})
	}, Focus)

	FDescribeTableSubtree("focused",
		func() {
			It("focused", func() {

			})
		},
		Entry("focused"),
	)

	It("not focused", func() {

	})
})
