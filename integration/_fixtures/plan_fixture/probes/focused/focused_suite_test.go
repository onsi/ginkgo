package focused_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestFocused(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Focused Suite")
}

var _ = FIt("is focused", func() {})

var _ = It("is not", func() {})
