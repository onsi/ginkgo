package second_test

import (
	. "github.com/onsi/ginkgo/v2"
)

var _ = Describe("Second", func() {
	It("passes", func() {})
	It("fails", func() {
		Fail("second failure")
	})
})
