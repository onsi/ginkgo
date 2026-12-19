package first_test

import (
	. "github.com/onsi/ginkgo/v2"
)

var _ = Describe("First", func() {
	It("passes", func() {})
	It("fails", func() {
		Fail("first failure")
	})
	Context("when nested", Label("nested"), func() {
		It("passes", func() {})
		It("panics", func() {
			panic("first panic")
		})
	})
	It("skips", func() {
		Skip("not today")
	})
	It("is pending", Pending, func() {})
	It("passes again", func() {})
})
