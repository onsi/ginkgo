package tagged_test

import (
	"fmt"
	"os"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestTagged(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Tagged Suite")
}

var _ = It("reports its GOFLAGS", func() {
	fmt.Fprintf(GinkgoWriter, "GOFLAGS=%q\n", os.Getenv("GOFLAGS"))
})

var _ = It("reports whether PWD is its working directory", func() {
	wd, err := os.Getwd()
	Expect(err).NotTo(HaveOccurred())
	fmt.Fprintf(GinkgoWriter, "pwd-is-working-directory=%t\n", os.Getenv("PWD") == wd)
})
