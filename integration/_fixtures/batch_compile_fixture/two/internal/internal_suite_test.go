package internal_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestTwoInternal(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "TwoInternal Suite")
}
