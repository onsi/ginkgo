package alpha_test

import (
	"os"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/onsi/ginkgo/v2/integration/_fixtures/batch_compile_fixture/lib"
)

var _ = It("answers", func(ctx SpecContext) {
	if os.Getenv("BATCH_FIXTURE_HANG") != "" {
		<-ctx.Done()
	}
	if file := os.Getenv("BATCH_FIXTURE_PASS_ONCE_EXISTS"); file != "" {
		Eventually(file).WithTimeout(time.Minute).Should(BeAnExistingFile())
	}
	if file := os.Getenv("BATCH_FIXTURE_FAIL_ONCE_EXISTS"); file != "" {
		Eventually(file).WithTimeout(time.Minute).Should(BeAnExistingFile())
		Fail("failing as asked")
	}
	Ω(lib.Answer()).Should(Equal(42))
})
