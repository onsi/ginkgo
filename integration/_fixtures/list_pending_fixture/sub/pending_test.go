package sub_test

import (
	. "github.com/onsi/ginkgo/v2/dsl/core"
	d "github.com/onsi/ginkgo/v2/dsl/decorators"
	"github.com/onsi/ginkgo/v2/dsl/table"
)

var _ = Describe("shipping", func() {
	It("uses the imported decorator", d.Pending)
	table.DescribeTable("rates", func(amount int) {},
		table.PEntry("weekend price", 90),
		table.Entry("weekday price", 100),
	)
})
