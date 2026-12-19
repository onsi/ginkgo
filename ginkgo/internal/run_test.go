package internal_test

import (
	"bytes"
	"io"
	"os"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/ginkgo/internal"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
)

var _ = Describe("Run", func() {
	Describe("ChatterWriter", func() {
		It("writes to stdout, or nowhere when the run is muted", func() {
			Ω(internal.ChatterWriter(types.ReporterConfig{})).Should(BeIdenticalTo(os.Stdout))
			Ω(internal.ChatterWriter(types.ReporterConfig{Mute: true})).Should(BeIdenticalTo(io.Discard))
		})
	})

	Describe("the go test trailer filter", func() {
		var out *bytes.Buffer
		var filter *internal.GoTestFramingFilter

		BeforeEach(func() {
			out = &bytes.Buffer{}
			filter = internal.NewGoTestFramingFilter(out)
		})

		It("drops the lines the testing package prints around results and keeps everything else", func() {
			filter.Write([]byte("some output\nPASS\n--- FAIL: TestFoo (0.00s)\nFAIL\n--- SKIP: TestBar (1.5s)\n"))
			filter.Write([]byte("  --- FAIL: TestFoo/sub (0.00s)\nPASS | FOCUSED\nPASSED\n{\"json\": true}\n"))
			Ω(out.String()).Should(Equal("some output\n  --- FAIL: TestFoo/sub (0.00s)\nPASS | FOCUSED\nPASSED\n{\"json\": true}\n"))
		})

		It("drops the lines the testing package prints around each test and for coverage", func() {
			filter.Write([]byte("=== RUN   TestFoo\n=== RUN   TestFoo/sub\n=== PAUSE TestFoo\n=== CONT  TestFoo\n=== NAME  TestFoo\n"))
			filter.Write([]byte("coverage: 12.5% of statements\ncoverage: 80.0% of statements in ./..., ./other\ncoverage: [no statements]\nPASS\n"))
			Ω(out.String()).Should(BeEmpty())
		})

		It("keeps lines that only resemble the testing package's", func() {
			lines := []string{
				"  === RUN   TestFoo\n",
				"=== RUN TestFoo\n",
				"=== RUN   not a test\n",
				"=== RUN   \n",
				"=== ATTR  TestFoo key value\n",
				"coverage: lots\n",
				"coverage: 12.5% of statements but not really\n  coverage: [no statements]\n",
				"  PASS\n",
				"PASS and more\n",
				"--- PASS: TestFoo (0.00s) extra\n",
			}
			filter.Write([]byte(strings.Join(lines, "")))
			Ω(out.String()).Should(Equal(strings.Join(lines, "")))
		})

		It("reassembles lines that arrive in pieces", func() {
			filter.Write([]byte("PA"))
			filter.Write([]byte("SS\nkeep "))
			filter.Write([]byte("this\r\nFAIL\r\n"))
			Ω(out.String()).Should(Equal("keep this\r\n"))
		})

		It("writes out a final line that has no newline when flushed", func() {
			filter.Write([]byte("PASS\nno newline"))
			Ω(out.String()).Should(BeEmpty())
			filter.Flush()
			Ω(out.String()).Should(Equal("no newline"))
		})
	})
})
