package alpha_test

import (
	"fmt"
	"os"

	. "github.com/onsi/ginkgo/v2"
)

var _ = Describe("Alpha", func() {
	It("reports its environment", func() {
		fmt.Fprintf(GinkgoWriter, "environment: color=%q shape=%q\n", os.Getenv("PLAN_FIXTURE_COLOR"), os.Getenv("PLAN_FIXTURE_SHAPE"))
	})

	It("passes", func() {})

	It("also passes", func() {})
})
