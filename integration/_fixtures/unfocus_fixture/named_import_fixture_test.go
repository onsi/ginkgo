package unfocus_fixture_test

import (
	"github.com/onsi/ginkgo/v2"
	deco "github.com/onsi/ginkgo/v2/dsl/decorators"
	"github.com/onsi/ginkgo/v2/dsl/table"
)

// A field and a method named Focus. Neither is the Focus decorator.
type options struct {
	Focus bool
}

type page struct{}

func (page) Focus(selector string) string { return selector }

var _ = ginkgo.Describe("NamedImport", func() {
	ginkgo.FDescribe("focused", func() {
		ginkgo.It("focused", func() {

		})
	})

	ginkgo.FIt("focused", func() {

	})

	ginkgo.It("focused", ginkgo.Focus, func() {

	})

	ginkgo.It("focused", deco.Focus, func() {

	})

	ginkgo.It("focused", func() {

	}, ginkgo.Focus)

	ginkgo.It("focused", func() {

	},
		ginkgo.Focus,
	)

	table.FDescribeTable("focused",
		func() {},
		table.Entry("focused"),
	)

	table.DescribeTable("focused",
		func() {},
		table.FEntry("focused"),
	)

	ginkgo.FDescribeTableSubtree("focused",
		func() {
			ginkgo.It("focused", func() {

			})
		},
		ginkgo.Entry("focused"),
	)

	ginkgo.It("not focused", deco.Label("labelled"), func() {
		o := options{Focus: true}
		if !o.Focus || (page{}).Focus("#name") != "#name" {
			ginkgo.Fail("the Focus field or method is broken")
		}
	})
})
