package parallel_ordered_map_test

import (
	"os"
	"path/filepath"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestParallelOrderedMap(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Parallel Ordered Map Suite")
}

// leaves a marker that proves the body ran, and fails if it ever runs twice
func recordRun(name string) {
	f, err := os.OpenFile(filepath.Join(os.Getenv("ORDERED_MAP_RECORD_DIR"), name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0666)
	Ω(err).ShouldNot(HaveOccurred())
	Ω(f.Close()).Should(Succeed())
}

var _ = Describe("An ordered container over a map", Ordered, func() {
	for key := range map[string]int{"a": 1, "b": 2, "c": 3, "d": 4, "e": 5, "f": 6, "g": 7, "h": 8} {
		It(key, func() {
			recordRun("ordered-" + key)
		})
	}
})

var _ = Describe("A container over a map", func() {
	for key := range map[string]int{"i": 1, "j": 2, "k": 3, "l": 4, "m": 5, "n": 6} {
		It(key, func() {
			recordRun("unordered-" + key)
		})
	}
})

var _ = Describe("Plain specs", func() {
	It("x", func() {
		recordRun("plain-x")
	})

	It("y", func() {
		recordRun("plain-y")
	})
})
