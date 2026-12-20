package beta_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/onsi/ginkgo/v2/integration/_fixtures/batch_compile_fixture/lib"
)

var _ = It("answers", func() {
	Ω(lib.Answer()).Should(Equal(42))
})
