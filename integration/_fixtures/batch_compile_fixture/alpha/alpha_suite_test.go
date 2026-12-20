package alpha_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestAlpha(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Alpha Suite")
}
