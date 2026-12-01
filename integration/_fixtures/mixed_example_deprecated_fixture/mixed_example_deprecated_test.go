package mixed_example_deprecated_fixture

import (
	"fmt"
	"testing"

	. "github.com/onsi/ginkgo/v2"
)

func TestMixedExampleDeprecated(t *testing.T) {
	RunSpecs(t, "Mixed Example Deprecated Suite")
}

var _ = It("passes using a deprecated Done channel", func(done Done) {
	close(done)
})

func Example() {
	fmt.Println("actual example output")
	// Output: expected example output
}
