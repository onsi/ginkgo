package beta_test

import (
	"os"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/onsi/ginkgo/v2/integration/_fixtures/batch_compile_fixture/beta"
	"github.com/onsi/ginkgo/v2/integration/_fixtures/batch_compile_fixture/lib"
)

var _ = It("has the value it was linked with", func() {
	if expected := os.Getenv("BATCH_FIXTURE_VALUE"); expected != "" {
		Ω(beta.Value).Should(Equal(expected))
	}
})

var _ = It("answers", func() {
	Ω(lib.Answer()).Should(Equal(42))
})
