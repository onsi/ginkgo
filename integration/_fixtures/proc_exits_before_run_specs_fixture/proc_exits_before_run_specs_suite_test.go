package proc_exits_before_run_specs_test

import (
	"os"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestProcExitsBeforeRunSpecs(t *testing.T) {
	if GinkgoParallelProcess() == 2 {
		os.Exit(4)
	}
	RegisterFailHandler(Fail)
	RunSpecs(t, "Proc Exits Before RunSpecs Suite")
}

var _ = Describe("The Ginkgo specs", func() {
	for i := 0; i < 4; i++ {
		It("passes", func() {
			Ω(true).Should(BeTrue())
		})
	}
})
