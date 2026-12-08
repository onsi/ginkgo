package example_test

import (
	. "github.com/onsi/ginkgo/v2"
)

func helper(It func(string)) {
	It("a parameter is not a spec")
}

var _ = Describe("ShadowedIdentifier", func() {
	It("before the shadowing declaration", func() {})

	Describe := func(string) {}
	Describe("a local function is not a container")

	Pending := "not a decorator"
	DescribeTable("table", func(s string) {},
		Entry("local variable", Pending),
		Entry("also not pending", Pending, func() {}),
	)

	for _, It := range []func(string){} {
		It("a loop variable is not a spec")
	}

	Context("scopes end with their block", func() {
		Context := func(string) {}
		Context("a local function is not a container")
		It("is still a spec", func() {})
	})

	Context("the right-hand side sees the outer name", func() {
		It := func() { It("a spec", func() {}) }
		It()
	})

	It("after the block", func() {})
})
