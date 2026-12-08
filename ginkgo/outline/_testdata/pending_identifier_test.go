package example_test

import (
	"github.com/onsi/ginkgo/v2"
)

var Pending = "not a decorator"

var _ = ginkgo.Describe("PendingIdentifier", func() {
	ginkgo.DescribeTable("table", func(s string) {},
		ginkgo.Entry("package-level variable", Pending),
		ginkgo.Entry("pending decorator", ginkgo.Pending),
	)
	ginkgo.It("package-level variable", Pending, func() {})
})
