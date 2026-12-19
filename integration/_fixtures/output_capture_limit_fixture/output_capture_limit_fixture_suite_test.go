package output_capture_limit_fixture_test

import (
	"fmt"
	"strings"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestOutputCaptureLimitFixture(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "OutputCaptureLimitFixture Suite")
}

var _ = It("prints 2MB to stdout", func() {
	fmt.Println("FIRST STDOUT LINE")
	line := strings.Repeat("o", 1023) + "\n"
	for range 2048 {
		fmt.Print(line)
	}
	fmt.Println("LAST STDOUT LINE")
})

var _ = It("prints 2MB to GinkgoWriter", func() {
	GinkgoWriter.Println("FIRST GINKGOWRITER LINE")
	line := strings.Repeat("g", 1023) + "\n"
	for range 1024 {
		GinkgoWriter.Print(line)
	}
	By("in the middle")
	for range 1024 {
		GinkgoWriter.Print(line)
	}
	GinkgoWriter.Println("LAST GINKGOWRITER LINE")
})
