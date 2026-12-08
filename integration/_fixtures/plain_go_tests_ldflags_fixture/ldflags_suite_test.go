package plain_go_tests_ldflags

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestLDFlags(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "LDFlags Suite")
}

var _ = It("reports the linked version", func() {
	GinkgoWriter.Println("VERSION=" + Version)
})
