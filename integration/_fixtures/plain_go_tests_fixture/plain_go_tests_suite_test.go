package plain_go_tests_test

import (
	"os"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestPlainGoTests(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Plain Go Tests Suite")
}

func TestPlain(t *testing.T) {
	dir := os.Getenv("PLAIN_GO_TESTS_RECORD_DIR")
	if dir == "" {
		return
	}
	f, err := os.CreateTemp(dir, "ran-*")
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
}

var _ = Describe("The Ginkgo specs", func() {
	for i := 0; i < 6; i++ {
		It("passes", func() {
			Ω(true).Should(BeTrue())
		})
	}
})
