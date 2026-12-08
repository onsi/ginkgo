package toplevel_var_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/integration/_fixtures/cleanup_in_container_fixture/fakelib"
	. "github.com/onsi/gomega"
)

func TestToplevelVar(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "ToplevelVar Suite")
}

var _ = fakelib.NewController(GinkgoT()) // reported

var _ = Describe("a library that registers a cleanup for GinkgoT() at the top level", func() {
	It("never runs", func() {})
})
