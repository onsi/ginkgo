package interceptor_crash_fixture_test

import (
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestInterceptorCrashFixture(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "InterceptorCrashFixture Suite")
}

var _ = Describe("specs", func() {
	It("passes A", func() {
		Ω(1 + 1).Should(Equal(2))
	})

	It("passes B", func() {
		Ω("a").Should(Equal("a"))
	})

	It("crashes the process from a background goroutine", func() {
		go func() { panic("boom from a background goroutine") }()
		time.Sleep(time.Second)
	})

	It("passes C", func() {
		Ω(true).Should(BeTrue())
	})
})
