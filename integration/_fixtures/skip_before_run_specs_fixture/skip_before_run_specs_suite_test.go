package skip_before_run_specs_test

import (
	"os"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestSkipBeforeRunSpecs(t *testing.T) {
	if os.Getenv("RUN_SKIP_BEFORE_RUN_SPECS") == "" {
		t.Skip("set RUN_SKIP_BEFORE_RUN_SPECS to run")
	}
	RegisterFailHandler(Fail)
	RunSpecs(t, "Skip Before RunSpecs Suite")
}

var _ = Describe("The Ginkgo specs", func() {
	It("passes", func() {
		Ω(true).Should(BeTrue())
	})
})
