package example_test

import (
	other "github.com/onsi/ginkgo/v2extras"

	. "github.com/onsi/ginkgo/v2"
)

var _ = Describe("LookalikeImport", func() {
	It("belongs to Ginkgo", func() {})
	other.It("belongs to a package whose path only starts like Ginkgo's", func() {})
	other.PIt("so does this")
})
