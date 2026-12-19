package unfocus_scope_fixture_test

import (
	. "github.com/onsi/ginkgo/v2"
)

var _ = Describe("RepeatedFocus", func() {
	It("twolast", func() {}, Focus, Focus)

	It("threelast", func() {}, Focus, Focus, Focus)

	It("twofirst", Focus, Focus, func() {})

	It("split", Focus, Label("a"), Focus, func() {})

	It("multiline", func() {
	},
		Focus,
		Focus,
	)

	It("ownlines",
		Focus,
		Focus,
		func() {},
	)

	It("not focused", func() {})
})
