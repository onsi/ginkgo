//go:build other_tag

package other_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"testing"
)

func TestOther(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Other Suite")
}
