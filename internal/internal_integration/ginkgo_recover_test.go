package internal_integration_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/ginkgo/v2/internal/test_helpers"
	. "github.com/onsi/gomega"
)

var _ = Describe("GinkgoRecover", func() {
	Context("when a goroutine's Fail is recovered after the node that launched it has ended", func() {
		BeforeEach(func() {
			recorded, bStarted, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
			success, _ := RunFixture("late GinkgoRecover", func() {
				It("A", func() {
					go func() {
						defer close(finished)
						defer GinkgoRecover()
						defer func() {
							// runs after Fail has recorded its outcome and before GinkgoRecover
							close(recorded)
							<-bStarted
						}()
						Fail("A's goroutine failure")
					}()
					<-recorded
				})
				It("B", func() {
					close(bStarted)
					<-finished
				})
			})
			Ω(success).Should(BeFalse())
		})

		It("reports the failure on the spec that launched the goroutine and does not report a panic on the later spec", func() {
			Ω(reporter.Did.Find("A")).Should(HaveFailed("A's goroutine failure"))
			Ω(reporter.Did.Find("B")).Should(HavePassed())
		})
	})
})
