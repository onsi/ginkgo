package example_test

import (
	"github.com/onsi/ginkgo/v2"
	d "github.com/onsi/ginkgo/v2/dsl/decorators"
	"github.com/onsi/ginkgo/v2/dsl/table"
)

func Label(labels ...string) any { return nil }

var _ = ginkgo.Describe("LabelSelector", ginkgo.Label("container"), func() {
	ginkgo.It("qualified Label", ginkgo.Label("a", "b"), func() {})
	ginkgo.It("aliased decorator package", d.Label("c"), func() {})
	ginkgo.It("another package's Label", Label("not-ginkgo"), func() {})
	ginkgo.It("separate decorators", ginkgo.Label("d"), ginkgo.Label("e"), func() {})
	table.DescribeTable("table", func() {},
		table.Entry("labeled entry", d.Label("f")),
	)
})
