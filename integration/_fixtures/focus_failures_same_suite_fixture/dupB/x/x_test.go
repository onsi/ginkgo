package x_test

import (
	. "github.com/onsi/ginkgo/v2"
)

var _ = Describe("Same", func() {
	It("flakes", func() {
		Fail("flaked in dupB")
	})
})
