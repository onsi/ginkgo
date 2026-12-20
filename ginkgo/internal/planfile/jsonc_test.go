package planfile_test

import (
	"github.com/onsi/ginkgo/v2/ginkgo/internal/planfile"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Strip", func() {
	strip := func(src string) string {
		GinkgoHelper()
		out, err := planfile.Strip([]byte(src))
		Ω(err).ShouldNot(HaveOccurred())
		Ω(out).Should(HaveLen(len(src)), "stripping preserves length")
		return string(out)
	}

	It("leaves plain JSON alone", func() {
		Ω(strip(`{"a": [1, 2, {"b": null}]}`)).Should(Equal(`{"a": [1, 2, {"b": null}]}`))
	})

	It("blanks line comments up to the newline", func() {
		Ω(strip("{\"a\": 1, // note\n\"b\": 2}")).Should(Equal("{\"a\": 1,        \n\"b\": 2}"))
	})

	It("blanks block comments, keeping their newlines", func() {
		Ω(strip("{/* one\ntwo */\"a\": 1}")).Should(Equal("{      \n      \"a\": 1}"))
	})

	It("leaves comment markers inside strings untouched", func() {
		src := `{"url": "http://x/*not a comment*/", "b": "a // b", "c": "esc \" // still a string"}`
		Ω(strip(src)).Should(Equal(src))
	})

	It("blanks trailing commas in objects and arrays, including before comments", func() {
		Ω(strip(`{"a": [1, 2,], "b": 3, }`)).Should(Equal(`{"a": [1, 2 ], "b": 3  }`))
		Ω(strip("{\"a\": 1, // last\n}")).Should(Equal("{\"a\": 1         \n}"))
		Ω(strip("[1, /* x */ ]")).Should(Equal("[1          ]"))
	})

	It("keeps commas that separate values, and commas inside strings", func() {
		Ω(strip(`{"a": "x,]", "b": [1,2]}`)).Should(Equal(`{"a": "x,]", "b": [1,2]}`))
	})

	It("keeps multi-byte characters in strings and replaces those in comments byte for byte", func() {
		Ω(strip("{\"a\": \"é\"} // é")).Should(Equal("{\"a\": \"é\"}      "))
	})

	It("blanks a leading byte order mark", func() {
		Ω(strip("\xEF\xBB\xBF{}")).Should(Equal("   {}"))
	})

	It("rejects a comma that follows an opening bracket or another comma", func() {
		for _, src := range []string{"{,}", "[,]", "[1,,]", `{"a": [ /* x */ , 1]}`} {
			_, err := planfile.Strip([]byte(src))
			Ω(err).Should(HaveOccurred(), src)
		}
	})

	It("rejects an unterminated block comment, at its start", func() {
		_, err := planfile.Strip([]byte("{\n  /* never ends\n}"))
		Ω(err).Should(HaveOccurred())
		line, col := planfile.LineCol([]byte("{\n  /* never ends\n}"), err.(*planfile.SyntaxError).Offset)
		Ω([]int{line, col}).Should(Equal([]int{2, 3}))
	})
})

var _ = Describe("LineCol", func() {
	It("converts offsets to 1-based lines and columns", func() {
		src := []byte("ab\ncd\n\nef")
		for offset, want := range map[int][2]int{0: {1, 1}, 1: {1, 2}, 2: {1, 3}, 3: {2, 1}, 4: {2, 2}, 6: {3, 1}, 7: {4, 1}, 9: {4, 3}} {
			line, col := planfile.LineCol(src, offset)
			Ω([2]int{line, col}).Should(Equal(want), "offset %d", offset)
		}
	})

	It("does not count a byte order mark", func() {
		line, col := planfile.LineCol([]byte("\xEF\xBB\xBFab"), 4)
		Ω([]int{line, col}).Should(Equal([]int{1, 2}))
	})

	It("counts columns in characters", func() {
		_, col := planfile.LineCol([]byte("é€x"), len("é€"))
		Ω(col).Should(Equal(3))
	})
})
