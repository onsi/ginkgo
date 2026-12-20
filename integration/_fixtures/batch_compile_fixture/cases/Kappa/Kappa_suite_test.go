package Kappa_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestUpperKappa(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "UpperKappa Suite")
}
