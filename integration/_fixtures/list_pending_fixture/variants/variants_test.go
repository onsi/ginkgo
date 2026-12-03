package variants_test

import (
	ginkgo "example.com/not/ginkgo"
	other "example.com/other"
	. "github.com/onsi/ginkgo/v2"
)

var _ = XDescribe("disabled container", func() {
	It("is inside", func() {})
})

var _ = Describe("variants", func() {
	XIt("x spec")
	XSpecify("x specify")
	PSpecify("p specify")
	XWhen("x when", func() {
		It("is nested", func() {})
	})
	PDescribeTable("p table", func(n int) {},
		Entry("first", 1),
		Entry("second", 2),
	)
	XDescribeTable("x table", func(n int) {},
		Entry("only", 1),
	)
	DescribeTable("mixed table", func(n int) {},
		XEntry("x entry", 1),
		Entry("live entry", 2),
	)
	ginkgo.PIt("belongs to another package that is named ginkgo")
	other.PIt("belongs to another package")
})
