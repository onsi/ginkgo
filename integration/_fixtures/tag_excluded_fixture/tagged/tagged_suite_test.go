//go:build my_tag

package tagged_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"testing"
)

func TestTagged(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Tagged Suite")
}
