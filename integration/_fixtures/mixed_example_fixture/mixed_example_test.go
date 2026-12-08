package mixed_example_fixture

import (
	"fmt"
	"testing"

	. "github.com/onsi/ginkgo/v2"
)

func TestMixedExample(t *testing.T) {
	RunSpecs(t, "Mixed Example Suite")
}

var _ = It("passes", func() {})

func Example() {
	fmt.Println("actual example output")
	// Output: expected example output
}
