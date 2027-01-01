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

	write := func(path string, modified time.Time) {
		GinkgoHelper()
		Ω(os.WriteFile(path, []byte("package pkg\n"), 0666)).Should(Succeed())
		Ω(os.Chtimes(path, modified, modified)).Should(Succeed())
	}

	BeforeEach(func() {
		root := GinkgoT().TempDir()
		dir, elsewhere = filepath.Join(root, "pkg"), filepath.Join(root, "elsewhere")
		Ω(os.Mkdir(dir, 0777)).Should(Succeed())
		write(filepath.Join(dir, "pkg.go"), time.Now().Add(-time.Hour))
		write(filepath.Join(dir, "other.go"), time.Now().Add(-2*time.Hour))
		packageHash = NewPackageHash(dir, regexp.MustCompile(`\.go$`))
	})

	It("reports a removal once", func() {
		Ω(os.Rename(dir, elsewhere)).Should(Succeed())
		Ω(packageHash.CheckForChanges()).Should(BeTrue())
		Ω(packageHash.CheckForChanges()).Should(BeFalse())
		Ω(packageHash.Deleted).Should(BeTrue())
	})

	DescribeTable("counts a return as a modification made now, even when its files are unchanged", func(watchRegExp string) {
		packageHash = NewPackageHash(dir, regexp.MustCompile(watchRegExp))
		Ω(os.Rename(dir, elsewhere)).Should(Succeed())
		packageHash.CheckForChanges()

		returnedAt := time.Now()
		Ω(os.Rename(elsewhere, dir)).Should(Succeed())
		Ω(packageHash.CheckForChanges()).Should(BeTrue())
		Ω(packageHash.CodeModifiedTime).Should(BeTemporally(">=", returnedAt))
		Ω(packageHash.CheckForChanges()).Should(BeFalse())
	},
		Entry("when Go files are watched", `\.go$`),
		Entry("when Go files are not watched", `\.json$`),
	)

	It("does not count a directory with no code in it as a return", func() {
		Ω(os.Rename(dir, elsewhere)).Should(Succeed())
		packageHash.CheckForChanges()

		Ω(os.Mkdir(dir, 0777)).Should(Succeed())
		Ω(packageHash.CheckForChanges()).Should(BeFalse())
	})

	It("counts a file that is added with an old time as a modification made now", func() {
		addedAt := time.Now()
		write(filepath.Join(dir, "added.go"), addedAt.Add(-time.Minute))
		Ω(packageHash.CheckForChanges()).Should(BeTrue())
		Ω(packageHash.CodeModifiedTime).Should(BeTemporally(">=", addedAt))
		Ω(packageHash.TestModifiedTime).Should(BeTemporally(">=", addedAt))
	})

	It("counts the removal of one file as a modification made now", func() {
		removedAt := time.Now()
		Ω(os.Remove(filepath.Join(dir, "other.go"))).Should(Succeed())
		Ω(packageHash.CheckForChanges()).Should(BeTrue())
		Ω(packageHash.CodeModifiedTime).Should(BeTemporally(">=", removedAt))
		Ω(packageHash.CheckForChanges()).Should(BeFalse())
	})

	It("does not count a test file that is added with an old time as a modification of the code", func() {
		addedAt := time.Now()
		write(filepath.Join(dir, "pkg_test.go"), addedAt.Add(-time.Minute))
		Ω(packageHash.CheckForChanges()).Should(BeTrue())
		Ω(packageHash.TestModifiedTime).Should(BeTemporally(">=", addedAt))
		Ω(packageHash.CodeModifiedTime).Should(BeZero())
	})

	It("trusts the time of a file edited since the last check", func() {
		editedAt := time.Now()
		write(filepath.Join(dir, "pkg.go"), editedAt)
		Ω(packageHash.CheckForChanges()).Should(BeTrue())
		Ω(packageHash.CodeModifiedTime).Should(BeTemporally("==", editedAt))
		Ω(packageHash.TestModifiedTime).Should(BeTemporally("==", editedAt))
	})

	It("does not trust a time in the future", func() {
		write(filepath.Join(dir, "pkg.go"), time.Now().Add(time.Hour))
		Ω(packageHash.CheckForChanges()).Should(BeTrue())
		Ω(packageHash.CodeModifiedTime).Should(BeTemporally("<=", time.Now()))
	})
})
