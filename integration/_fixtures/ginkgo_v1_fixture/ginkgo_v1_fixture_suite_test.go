package ginkgo_v1_fixture_test

import (
	"testing"

	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"
)

func TestGinkgoV1Fixture(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "GinkgoV1Fixture Suite")
}

var _ = It("imports Ginkgo V1", func() {

})
