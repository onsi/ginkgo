package mute_fixture_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("MuteFixture", func() {
	It("passes", func() {
		Expect(true).To(BeTrue())
	})

	It("fails", func() {
		GinkgoWriter.Println("a failing spec writes to the GinkgoWriter")
		Expect(true).To(BeFalse())
	})
})
