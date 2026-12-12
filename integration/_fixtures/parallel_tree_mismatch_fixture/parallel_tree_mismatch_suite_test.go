package parallel_tree_mismatch_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestParallelTreeMismatch(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Parallel Tree Mismatch Suite")
}

var _ = Describe("The Ginkgo specs", func() {
	for i := 0; i < 6; i++ {
		text := fmt.Sprintf("passes %d", i)
		if os.Getenv("TREE_MISMATCH_DIFFER") != "" && i == 3 {
			text = fmt.Sprintf("passes on proc %d", GinkgoParallelProcess())
		}
		It(text, func() {
			// leaves a marker that proves the body ran
			Ω(os.WriteFile(filepath.Join(os.Getenv("TREE_MISMATCH_RECORD_DIR"), text), nil, 0666)).Should(Succeed())
		})
	}
})
