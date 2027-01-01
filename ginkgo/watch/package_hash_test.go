package watch

import (
	"os"
	"path/filepath"
	"regexp"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("PackageHash", func() {
	var dir, elsewhere string
	var packageHash *PackageHash

	BeforeEach(func() {
		root := GinkgoT().TempDir()
		dir, elsewhere = filepath.Join(root, "pkg"), filepath.Join(root, "elsewhere")
		Ω(os.Mkdir(dir, 0777)).Should(Succeed())
		Ω(os.WriteFile(filepath.Join(dir, "pkg.go"), []byte("package pkg\n"), 0666)).Should(Succeed())
		packageHash = NewPackageHash(dir, regexp.MustCompile(`\.go$`))
		Ω(os.Rename(dir, elsewhere)).Should(Succeed())
	})

	It("reports a removal once", func() {
		Ω(packageHash.CheckForChanges()).Should(BeTrue())
		Ω(packageHash.CheckForChanges()).Should(BeFalse())
		Ω(packageHash.Deleted).Should(BeTrue())
	})

	It("counts a return as a modification made now, even when its files are unchanged", func() {
		packageHash.CheckForChanges()

		returnedAt := time.Now()
		Ω(os.Rename(elsewhere, dir)).Should(Succeed())
		Ω(packageHash.CheckForChanges()).Should(BeTrue())
		Ω(packageHash.CodeModifiedTime).Should(BeTemporally(">=", returnedAt))
		Ω(packageHash.TestModifiedTime).Should(BeTemporally(">=", returnedAt))
		Ω(packageHash.CheckForChanges()).Should(BeFalse())
	})
})
