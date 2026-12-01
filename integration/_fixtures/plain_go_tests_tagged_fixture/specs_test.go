package plain_go_tests_tagged_test

import (
	"os"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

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
