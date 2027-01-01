package watch

import (
	"go/build"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Dependencies", func() {
	It("keeps the earlier dependencies that can no longer be found, at their old depth, and drops the rest", func() {
		root := GinkgoT().TempDir()
		unimported, emptied, removed := filepath.Join(root, "unimported"), filepath.Join(root, "emptied"), filepath.Join(root, "removed")
		Ω(os.Mkdir(unimported, 0777)).Should(Succeed())
		Ω(os.WriteFile(filepath.Join(unimported, "unimported.go"), []byte("package unimported\n"), 0666)).Should(Succeed())
		Ω(os.Mkdir(emptied, 0777)).Should(Succeed())

		previous := Dependencies{deps: map[string]int{unimported: 1, emptied: 2, removed: 3}}
		recomputed := Dependencies{deps: map[string]int{}, buildConfig: &build.Default}
		recomputed.keepMissing(previous)

		Ω(recomputed.Dependencies()).Should(Equal(map[string]int{emptied: 2, removed: 3}))
	})
})
