package parallel_proc_dies_test

import (
	"fmt"
	"os"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestParallelProcDies(t *testing.T) {
	// written before RunSpecs so that it is not intercepted: it ends up in the CLI's capture of this process's output
	fmt.Printf("boot-of-proc-%d\n", GinkgoParallelProcess())
	RegisterFailHandler(Fail)
	RunSpecs(t, "Parallel Proc Dies Suite")
}

var _ = Describe("The Ginkgo specs", func() {
	for i := 0; i < 4; i++ {
		It("passes", func() {
			Ω(true).Should(BeTrue())
		})
	}

	Context("when a library calls os.Exit", func() {
		It("creates a cluster", func() {
			os.Exit(3)
		})
	})
})
