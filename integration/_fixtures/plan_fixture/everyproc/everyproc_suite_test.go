package everyproc_test

import (
	"fmt"
	"os"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestEveryproc(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Everyproc Suite")
}

// every process of the suite records the environment it was started with
var _ = BeforeSuite(func() {
	Expect(os.WriteFile(fmt.Sprintf("proc-%d.txt", GinkgoParallelProcess()), []byte(os.Getenv("PLAN_FIXTURE_COLOR")), 0o666)).To(Succeed())
})

var _ = It("passes", func() {})
