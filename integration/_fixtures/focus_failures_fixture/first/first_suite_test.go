package first_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestFirst(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "First Suite")
}
