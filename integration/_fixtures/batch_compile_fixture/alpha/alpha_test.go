package alpha_test

import (
	"os"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/onsi/ginkgo/v2/integration/_fixtures/batch_compile_fixture/lib"
)

var _ = It("answers", func(ctx SpecContext) {
	if os.Getenv("BATCH_FIXTURE_HANG") != "" {
		<-ctx.Done()
	}
	Ω(lib.Answer()).Should(Equal(42))
})
