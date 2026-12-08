package temp_dir_in_describe_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestTempDirInDescribe(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "TempDirInDescribe Suite")
}

var _ = Describe("GinkgoT().TempDir()", func() {
	GinkgoT().TempDir() // reported

	It("never runs", func() {})
})
