package parallel_proc_exits_test

import (
	"os"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestParallelProcExits(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Parallel Proc Exits Suite")
}

var _ = BeforeSuite(func() {
	if GinkgoParallelProcess() == 2 {
		os.Exit(0)
	}
})

var _ = Describe("The Ginkgo specs", func() {
	for i := 0; i < 4; i++ {
		It("passes", func() {
			Ω(true).Should(BeTrue())
		})
	}
})
