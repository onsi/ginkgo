package planfile_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/onsi/ginkgo/v2/ginkgo/internal/planfile"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Parse", func() {
	const path = "/proj/.ginkgo/plans.jsonc"

	parse := func(src string) (*planfile.File, error) {
		return planfile.Parse(path, []byte(src))
	}

	It("reads a file with comments and trailing commas", func() {
		file, err := parse(`// plans
{
  "$schema": "https://example.com/schema.json",
  "plans": {
    "test": {
      "max-procs": 4, /* ceiling */
      "flags": "--randomize-all",
      "env": {"GOMAXPROCS": "2",},
      "run": [{"packages": ["./..."], "procs": 4, "alone": true,},],
    },
  },
}`)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(file.Names()).Should(Equal([]string{"test"}))
	})

	DescribeTable("reports errors at the line and column of the offending text",
		func(src string, at string, message string) {
			_, err := parse(src)
			line, col := planfile.LineCol([]byte(src), strings.Index(src, at))
			Ω(err).Should(MatchError(HavePrefix(fmt.Sprintf("%s:%d:%d: ", path, line, col))))
			Ω(err).Should(MatchError(ContainSubstring(message)))
		},
		Entry("an unknown top-level key", "{\n  \"plans\": {},\n  \"nope\": 1\n}", `"nope"`, `unknown key "nope"`),
		Entry("an unknown plan key", "{\"plans\": {\n  \"a\": {\"proc\": 2}\n}}", `"proc"`, `unknown key "proc"`),
		Entry("an unknown entry key", "{\"plans\": {\"a\": {\"run\": [\n    {\"packages\": [\"./x\"], \"procs\": 1, \"lane\": 1}\n]}}}", `"lane"`, `unknown key "lane"`),
		Entry("a syntax error", "{\n  \"plans\": {\n    \"a\": {\"max-procs\": }\n  }\n}", "}\n  }", "missing value"),
		Entry("content after the document", "{\"plans\": {}}\n{\"extra\": 1}", `{"extra"`, "after the top-level value"),
		Entry("a missing plans key", "{}", "{}", `no "plans" key`),
		Entry("an unterminated comment", "{\n/* oops\n\"plans\": {}}", "/*", "unterminated"),
		Entry("a wrong type", `{"plans": {"a": {"max-procs": "4"}}}`, `"4"`, "max-procs must be an integer of at least 1"),
		Entry("zero procs", `{"plans": {"a": {"max-procs": 0}}}`, "0", "at least 1"),
		Entry("fractional procs", `{"plans": {"a": {"max-procs": 1.5}}}`, "1.5", "at least 1"),
		Entry("flags of the wrong type", `{"plans": {"a": {"flags": 4}}}`, "4", "flags must be a string or an array of strings"),
		Entry("env of the wrong type", `{"plans": {"a": {"env": {"X": 4}}}}`, "4", `env "X" must be a string`),
		Entry("an empty run", `{"plans": {"a": {"run": []}}}`, "[]", "at least one entry"),
		Entry("an entry without packages", `{"plans": {"a": {"run": [{"procs": 1}]}}}`, `{"procs"`, "needs packages"),
		Entry("an entry without procs", `{"plans": {"a": {"run": [{"packages": ["./x"]}]}}}`, `{"packages"`, "needs procs"),
		Entry("empty packages", `{"plans": {"a": {"run": [{"packages": [], "procs": 1}]}}}`, "[]", "non-empty array"),
		Entry("a .test package", `{"plans": {"a": {"run": [{"packages": ["./x.test"], "procs": 1}]}}}`, `"./x.test"`, "precompiled"),
		Entry("a duplicate plan", `{"plans": {"a": {}, "a": {}}}`, `"a": {}}`, "defined twice"),
		Entry("a bad alone", `{"plans": {"a": {"run": [{"packages": ["./x"], "procs": 1, "alone": 1}]}}}`, "1}", "alone must be true or false"),
	)

	It("reports the end of an unfinished file", func() {
		_, err := parse("{\"plans\": {")
		Ω(err).Should(MatchError(path + ":1:12: unexpected end of file"))
	})

	It("reports the line and column in characters, after multi-byte text", func() {
		_, err := parse("{\"plans\": {\"é\": {\"nope\": 1}}}")
		Ω(err).Should(MatchError(ContainSubstring(path + ":1:18")))
	})
})

var _ = Describe("Find and Load", func() {
	var root string

	BeforeEach(func() {
		root = GinkgoT().TempDir()
		Ω(os.MkdirAll(filepath.Join(root, "a", "b", "c"), 0o755)).Should(Succeed())
	})

	write := func(dir string, content string) string {
		GinkgoHelper()
		Ω(os.MkdirAll(filepath.Join(dir, ".ginkgo"), 0o755)).Should(Succeed())
		path := filepath.Join(dir, ".ginkgo", "plans.jsonc")
		Ω(os.WriteFile(path, []byte(content), 0o644)).Should(Succeed())
		return path
	}

	It("finds the closest file walking up from the working directory", func() {
		outer := write(root, `{"plans": {}}`)
		inner := write(filepath.Join(root, "a"), `{"plans": {}}`)
		Ω(planfile.Find(filepath.Join(root, "a", "b", "c"))).Should(Equal(inner))
		Ω(planfile.Find(root)).Should(Equal(outer))
	})

	It("errors when there is no file", func() {
		_, err := planfile.Find(filepath.Join(root, "a"))
		Ω(err).Should(MatchError(ContainSubstring(filepath.Join(".ginkgo", "plans.jsonc") + " found in")))
	})

	It("loads a file, whose directory is the one holding .ginkgo", func() {
		path := write(filepath.Join(root, "a"), `{"plans": {"x": {}}}`)
		file, err := planfile.Load(path)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(file.Dir).Should(Equal(filepath.Join(root, "a")))
		Ω(file.Path).Should(Equal(path))
	})
})
