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
