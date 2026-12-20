package kappa_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestLowerKappa(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "LowerKappa Suite")
}
