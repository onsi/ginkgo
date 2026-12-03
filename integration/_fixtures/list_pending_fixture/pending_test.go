package list_pending_test

import ginkgo "github.com/onsi/ginkgo/v2"

var _ = ginkgo.Describe("checkout", func() {
	ginkgo.PIt("pay later")
	ginkgo.It("pay €12", ginkgo.Pending)
	ginkgo.It("can pay immediately", func() {})
	ginkgo.It("is skipped at runtime", func() { ginkgo.Skip("not available") })
	ginkgo.XContext("without a payment provider", func() {
		ginkgo.It("show a message", func() {})
	})
})
