package internal_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/onsi/ginkgo/v2/internal"
)

type namedT struct{ name string }

func (n namedT) Name() string { return n.name }
func (n namedT) Fail()        {}

type unnamedT struct{}

func (unnamedT) Fail() {}

var _ = Describe("SuiteEntrypointWarning", func() {
	const stamp = "ginkgo-suite-entrypoint[TestEntry]"

	It("is empty when the binary was not stamped", func() {
		Ω(internal.SuiteEntrypointWarning("", namedT{"TestAnything"})).Should(BeEmpty())
	})

	It("is empty when the stamp matches the calling test", func() {
		Ω(internal.SuiteEntrypointWarning(stamp, namedT{"TestEntry"})).Should(BeEmpty())
	})

	It("is empty when RunSpecs is called from a subtest of the stamped test", func() {
		Ω(internal.SuiteEntrypointWarning(stamp, namedT{"TestEntry/sub"})).Should(BeEmpty())
	})

	It("is empty when the testing value has no Name()", func() {
		Ω(internal.SuiteEntrypointWarning(stamp, unnamedT{})).Should(BeEmpty())
	})

	It("is empty when the stamp is malformed", func() {
		Ω(internal.SuiteEntrypointWarning("ginkgo-suite-entrypoint", namedT{"TestOther"})).Should(BeEmpty())
		Ω(internal.SuiteEntrypointWarning("ginkgo-suite-entrypoint[]", namedT{"TestOther"})).Should(BeEmpty())
	})

	It("explains the mismatch and the escape hatch", func() {
		warning := internal.SuiteEntrypointWarning(stamp, namedT{"TestOther"})
		Ω(warning).Should(ContainSubstring("TestEntry"))
		Ω(warning).Should(ContainSubstring("TestOther"))
		Ω(warning).Should(ContainSubstring("GINKGO_RUN_GO_TESTS_ON_ALL_PROCS"))
	})
})
