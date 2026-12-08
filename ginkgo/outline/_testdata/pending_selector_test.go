package example_test

import (
	"github.com/onsi/ginkgo/v2"
	d "github.com/onsi/ginkgo/v2/dsl/decorators"
	"github.com/onsi/ginkgo/v2/dsl/table"
)

var _ = ginkgo.Describe("PendingSelector", func() {
	ginkgo.It("qualified Pending", ginkgo.Pending, func() {})
	ginkgo.It("qualified Pending called", ginkgo.Pending(), func() {})
	ginkgo.It("aliased decorator package", d.Pending, func() {})
	ginkgo.It("not pending", ginkgo.Label("a"), func() {})
	ginkgo.Describe("pending container", ginkgo.Label("b"), ginkgo.Pending, func() {
		ginkgo.It("inherits", func() {})
	})
	table.DescribeTable("table", func() {},
		table.Entry("pending entry", d.Pending),
		table.Entry("regular entry"),
	)
})
