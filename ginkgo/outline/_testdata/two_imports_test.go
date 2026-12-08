package example_test

import (
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/ginkgo/v2"
)

var _ = Describe("TwoImports", func() {
	It("dot imported", func() {})
	ginkgo.It("qualified", func() {})
	ginkgo.PIt("qualified and pending")
	PIt("dot imported and pending")
})
