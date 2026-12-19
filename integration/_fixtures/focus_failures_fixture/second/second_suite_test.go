package second_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestSecond(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Second Suite")
}
