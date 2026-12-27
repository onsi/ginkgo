package planfile_test

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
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
      "max-procs": 4, /* the most procs at once */
      "flags": ["--randomize-all"],
      "env": {"GOMAXPROCS": "2",},
      "run": [{"packages": ["./..."], "procs": 4, "alone": true,},],
    },
  },
}`)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(file.Names()).Should(Equal([]string{"test"}))
	})

	It("suggests a list that keeps a quoted value whole, and names the user's own flag in the hint", func() {
		_, err := parse(`{"plans": {"a": {"flags": "--label-filter '!a && !b'"}}}`)
		Ω(err).Should(MatchError(ContainSubstring(`write "flags": ["--label-filter", "!a && !b"] (a value with spaces is one element: "--label-filter=!a && !b")`)))
		_, err = parse(`{"plans": {"a": {"flags": "--exec='sudo -E' --race"}}}`)
		Ω(err).Should(MatchError(ContainSubstring(`write "flags": ["--exec=sudo -E", "--race"] (a value with spaces is one element: "--exec=sudo -E")`)))
		_, err = parse(`{"plans": {"a": {"flags": "--focus=\"a b\""}}}`)
		Ω(err).Should(MatchError(ContainSubstring(`write "flags": ["--focus=a b"] (a value with spaces is one element: "--focus=a b")`)))
		_, err = parse(`{"plans": {"a": {"flags": "--randomize-all --label-filter='!slow && !flaky'"}}}`)
		Ω(err).Should(MatchError(ContainSubstring(`write "flags": ["--randomize-all", "--label-filter=!slow && !flaky"] (a value with spaces is one element: "--label-filter=!slow && !flaky")`)))
	})

	It("does not mention a value with spaces when the string holds none", func() {
		_, err := parse(`{"plans": {"a": {"flags": "--race"}}}`)
		Ω(err).Should(MatchError(Not(ContainSubstring("one element:"))))
		_, err = parse(`{"plans": {"a": {"flags": "--focus='a' \"b\""}}}`)
		Ω(err).Should(MatchError(And(ContainSubstring(`write "flags": ["--focus=a", "b"]`), Not(ContainSubstring("one element:")))))
	})

	It("reports every string of flags in one error, naming each one's plan and run entry and where it is written", func() {
		src := "{\"plans\": {\n" +
			"  \"ci\": {\"flags\": \"--race --trace\", \"run\": [{\"packages\": [\"./x\"], \"procs\": 1}]},\n" +
			"  \"test\": {\"run\": [\n" +
			"    {\"packages\": [\"./x\"], \"procs\": 1, \"flags\": [\"-v\"]},\n" +
			"    {\"packages\": [\"./y\"], \"procs\": 1, \"flags\": \"--label-filter '!a && !b'\"}\n" +
			"  ]},\n" +
			"  \"good\": {\"run\": [{\"packages\": [\"./x\"], \"procs\": 1}]}\n" +
			"}}"
		_, err := parse(src)
		Ω(err).Should(HaveOccurred())
		lines := strings.Split(err.Error(), "\n")
		Ω(lines).Should(HaveLen(3))
		Ω(lines[0]).Should(Equal(path + `:2:19: plan "ci": flags must be a list of strings, one argument each, but found a string; write "flags": ["--race", "--trace"]`))
		Ω(lines[1]).Should(Equal(path + `:5:48: plan "test" run entry 2: flags must be a list of strings, one argument each, but found a string; write "flags": ["--label-filter", "!a && !b"] (a value with spaces is one element: "--label-filter=!a && !b")`))
		Ω(lines[2]).Should(Equal("The file's other plans are fine, but no plan can run until this is fixed."))
	})

	It("says no plan can run, and not that the other plans are fine, when every plan has a string of flags", func() {
		src := "{\"plans\": {\n" +
			"  \"ci\": {\"flags\": \"--race --trace\"},\n" +
			"  \"test\": {\"run\": [{\"packages\": [\"./y\"], \"procs\": 1, \"flags\": \"-v\"}]}\n" +
			"}}"
		_, err := parse(src)
		Ω(err).Should(HaveOccurred())
		lines := strings.Split(err.Error(), "\n")
		Ω(lines).Should(HaveLen(3))
		Ω(lines[2]).Should(Equal("No plan can run until this is fixed."))
		Ω(err).Should(MatchError(Not(ContainSubstring("other plans are fine"))))

		_, err = parse(`{"plans": {"only": {"flags": "--race"}}}`)
		Ω(err).Should(MatchError(HaveSuffix("\nNo plan can run until this is fixed.")))
	})

	It("reports a string of flags once, with the note, and keeps checking the rest of the file", func() {
		_, err := parse(`{"plans": {"a": {"flags": "--race", "max-procs": "four"}}}`)
		Ω(err).Should(MatchError(ContainSubstring(`plan "a": flags must be a list of strings`)))
		Ω(err).Should(MatchError(ContainSubstring("max-procs must be an integer")))
		Ω(err).Should(MatchError(Not(ContainSubstring("other plans are fine"))))
	})

	It("suggests the words an unterminated quote leaves", func() {
		_, err := parse(`{"plans": {"a": {"flags": "--race --focus='a b"}}}`)
		Ω(err).Should(MatchError(ContainSubstring(`write "flags": ["--race", "--focus=a b"]`)))
	})

	It("accepts plan names with letters beyond ASCII", func() {
		file, err := parse(`{"plans": {"nächtlich": {}, "夜間": {}}}`)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(file.Names()).Should(Equal([]string{"nächtlich", "夜間"}))
	})

	It("lets env set other GINKGO_LIFELINE_ variables", func() {
		_, err := parse(`{"plans": {"a": {"env": {"GINKGO_LIFELINE_MODE": "x"}, "run": [{"packages": ["./x"], "procs": 1, "env": {"GINKGO_LIFELINE_FDS": "y"}}]}}}`)
		Ω(err).ShouldNot(HaveOccurred())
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
		Entry("a syntax error", "{\n  \"plans\": {\n    \"a\": {\"max-procs\": }\n  }\n}", "}\n  }", "invalid JSON: "),
		Entry("a missing colon", `{"plans": {"a" 1}}`, "1}}", "invalid JSON: "),
		Entry("a misspelled literal", `{"plans": {"a": {"flags": tru}}}`, "tru}", "invalid JSON: "),
		Entry("a value that cannot start here", `{"plans": {"a": {"run": [}}}}`, "}}}}", "invalid JSON: "),
		Entry("a second colon", `{"plans":: {}}`, ": {}}", "invalid JSON: "),
		Entry("a comma after the document", "{\"plans\":{}},\n", ",\n", "after the top-level value"),
		Entry("content after the document", "{\"plans\": {}}\n{\"extra\": 1}", `{"extra"`, "after the top-level value"),
		Entry("a missing plans key", "{}", "{}", `no "plans" key`),
		Entry("an unterminated comment", "{\n/* oops\n\"plans\": {}}", "/*", "unterminated"),
		Entry("a wrong type", `{"plans": {"a": {"max-procs": "4"}}}`, `"4"`, "max-procs must be an integer from 1 to 1048576"),
		Entry("zero procs", `{"plans": {"a": {"max-procs": 0}}}`, "0", "from 1 to 1048576"),
		Entry("fractional procs", `{"plans": {"a": {"max-procs": 1.5}}}`, "1.5", "from 1 to 1048576"),
		Entry("flags of the wrong type", `{"plans": {"a": {"flags": 4}}}`, "4", "flags must be a list of strings, one argument each, found a number"),
		Entry("a list of flags that holds a number", `{"plans": {"a": {"flags": ["--race", 4]}}}`, "4", "but the list holds a number"),
		Entry("a string of flags", `{"plans": {"a": {"flags": "--race --trace"}}}`, `"--race --trace"`, `flags must be a list of strings, one argument each, but found a string; write "flags": ["--race", "--trace"]`),
		Entry("a string of flags in an entry", `{"plans": {"a": {"run": [{"packages": ["./x"], "procs": 1, "flags": "-v --focus=a"}]}}}`, `"-v --focus=a"`, `write "flags": ["-v", "--focus=a"]`),
		Entry("an empty string of flags", `{"plans": {"a": {"flags": ""}}}`, `""`, `write "flags": []`),
		Entry("env of the wrong type", `{"plans": {"a": {"env": {"X": 4}}}}`, "4", `env "X" must be a string`),
		Entry("env with an = in a name", `{"plans": {"a": {"env": {"X=Y": "1"}}}}`, `"X=Y"`, `env cannot set "X=Y": it is not a valid environment variable name`),
		Entry("build-env that is not an object", `{"plans": {"a": {"build-env": ["X=4"]}}}`, `["X=4"]`, "build-env must be an object of strings, found an array"),
		Entry("build-env of the wrong type", `{"plans": {"a": {"build-env": {"X": 4}}}}`, "4", `build-env "X" must be a string, found a number`),
		Entry("build-env with an empty name", `{"plans": {"a": {"build-env": {"": "1"}}}}`, `""`, `build-env cannot set "": it is not a valid environment variable name`),
		Entry("a lifeline variable in build-env", `{"plans": {"a": {"build-env": {"GINKGO_LIFELINE_FD": "3"}}}}`, `"GINKGO_LIFELINE_FD"`, `build-env cannot set "GINKGO_LIFELINE_FD": Ginkgo sets`),
		Entry("build-env on an entry", "{\"plans\": {\"a\": {\"run\": [\n  {\"packages\": [\"./x\"], \"procs\": 1, \"build-env\": {\"X\": \"1\"}}\n]}}}", `"build-env"`, "build-env belongs on the plan, not on a run entry: a plan's suites are compiled together"),
		Entry("the keys a plan may have", `{"plans": {"a": {"buildenv": {}}}}`, `"buildenv"`, `unknown key "buildenv" in plan "a": expected extends, max-procs, flags, env, build-env, run or panel`),
		Entry("an empty run", `{"plans": {"a": {"run": []}}}`, "[]", "at least one entry"),
		Entry("an entry without packages", `{"plans": {"a": {"run": [{"procs": 1}]}}}`, `{"procs"`, "needs packages"),
		Entry("an entry without procs", `{"plans": {"a": {"run": [{"packages": ["./x"]}]}}}`, `{"packages"`, "needs procs"),
		Entry("empty packages", `{"plans": {"a": {"run": [{"packages": [], "procs": 1}]}}}`, "[]", "non-empty array"),
		Entry("a .test package", `{"plans": {"a": {"run": [{"packages": ["./x.test"], "procs": 1}]}}}`, `"./x.test"`, "precompiled"),
		Entry("a skip that is not an array", `{"plans": {"a": {"run": [{"packages": ["./x"], "skip": "./y", "procs": 1}]}}}`, `"./y"`, "skip must be an array of package paths"),
		Entry("a skip that holds a number", "{\"plans\": {\"a\": {\"run\": [{\"packages\": [\"./x\"], \"procs\": 1, \"skip\": [\"./y\",\n  4]}]}}}", "4]", "skip must be an array of package paths"),
		Entry("an empty package in skip", `{"plans": {"a": {"run": [{"packages": ["./x"], "skip": [""], "procs": 1}]}}}`, `""`, "skip must be an array of package paths"),
		Entry("a .test package in skip", `{"plans": {"a": {"run": [{"packages": ["./x"], "skip": ["./y.test"], "procs": 1}]}}}`, `"./y.test"`, "precompiled"),
		Entry("the keys an entry may have", `{"plans": {"a": {"run": [{"packages": ["./x"], "procs": 1, "skips": []}]}}}`, `"skips"`, `unknown key "skips" in a run entry: expected packages, skip, procs, flags, env or alone`),
		Entry("a tab in a plan's name", `{"plans": {"night\tbuild": {}}}`, `"night\tbuild"`, `plan "night\tbuild" cannot have a control character`),
		Entry("a newline in a plan's name", `{"plans": {"night\nbuild": {}}}`, `"night\nbuild"`, `plan "night\nbuild" cannot have a control character`),
		Entry("an escape in a plan's name", `{"plans": {"night\u001b[2Jbuild": {}}}`, `"night\u001b[2Jbuild"`, `cannot have a control character`),
		Entry("a C1 control in a plan's name", `{"plans": {"night\u009bbuild": {}}}`, `"night\u009bbuild"`, `cannot have a control character`),
		Entry("a duplicate plan", `{"plans": {"a": {}, "a": {}}}`, `"a": {}}`, `duplicate key "a"`),
		Entry("a duplicate plans key", `{"plans": {}, "plans": {}}`, `"plans": {}}`, `duplicate key "plans"`),
		Entry("a duplicate plan key", `{"plans": {"a": {"max-procs": 1, "max-procs": 2}}}`, `"max-procs": 2`, `duplicate key "max-procs"`),
		Entry("a duplicate entry key", `{"plans": {"a": {"run": [{"packages": ["./x"], "procs": 1, "procs": 2}]}}}`, `"procs": 2`, `duplicate key "procs"`),
		Entry("a lifeline variable in env", `{"plans": {"a": {"run": [{"packages": ["./x"], "procs": 1, "env": {"GINKGO_LIFELINE_FD": "3"}}]}}}`, `"GINKGO_LIFELINE_FD"`, `env cannot set "GINKGO_LIFELINE_FD": Ginkgo sets GINKGO_LIFELINE_FD and GINKGO_LIFELINE_ID itself`),
		Entry("the lifeline's id in env", `{"plans": {"a": {"run": [{"packages": ["./x"], "procs": 1, "env": {"ginkgo_lifeline_id": "1:2"}}]}}}`, `"ginkgo_lifeline_id"`, `env cannot set "ginkgo_lifeline_id": Ginkgo sets GINKGO_LIFELINE_FD and GINKGO_LIFELINE_ID itself`),
		Entry("a duplicate env key", `{"plans": {"a": {"env": {"X": "1", "X": "2"}}}}`, `"X": "2"`, `duplicate key "X"`),
		Entry("a lone comma in an object", `{"plans": {,}}`, ",}", "unexpected ','"),
		Entry("a lone comma in an array", `{"plans": {"a": {"run": [,]}}}`, ",]", "unexpected ','"),
		Entry("a doubled comma", `{"plans": {"a": {"run": [1,,]}}}`, ",]", "unexpected ','"),
		Entry("procs beyond the limit", `{"plans": {"a": {"max-procs": 1048577}}}`, "1048577", "from 1 to 1048576"),
		Entry("a bad alone", `{"plans": {"a": {"run": [{"packages": ["./x"], "procs": 1, "alone": 1}]}}}`, "1}", "alone must be true or false"),
		Entry("a bad panel", `{"plans": {"a": {"panel": "off"}}}`, `"off"`, "panel must be true or false, found a string"),
		Entry("panel on an entry", `{"plans": {"a": {"run": [{"packages": ["./x"], "procs": 1, "panel": false}]}}}`, `"panel"`, `unknown key "panel" in a run entry`),
	)

	It("skips a leading byte order mark, without counting it in columns", func() {
		src := "\xEF\xBB\xBF{\"plans\": {\"a\": {\"nope\": 1}}}"
		_, err := parse(src)
		Ω(err).Should(MatchError(ContainSubstring(path + ":1:18: unknown key")))

		file, err := parse("\xEF\xBB\xBF{\"plans\": {}}")
		Ω(err).ShouldNot(HaveOccurred())
		Ω(file.Names()).Should(BeEmpty())
	})

	It("reports a syntax error after multi-byte text at its column in characters", func() {
		_, err := parse("{\"plans\": {\"é€\": }}")
		Ω(err).Should(MatchError(ContainSubstring(path + ":1:18: ")))
	})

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
	var root, gomod, gowork string
	var goEnvDirs []string

	BeforeEach(func() {
		root = GinkgoT().TempDir()
		Ω(os.MkdirAll(filepath.Join(root, "a", "b", "c"), 0o755)).Should(Succeed())
		gomod, gowork, goEnvDirs = filepath.Join(root, "go.mod"), "", nil
		original := *planfile.GoEnvRoots
		DeferCleanup(func() { *planfile.GoEnvRoots = original })
		*planfile.GoEnvRoots = func(dir string) (string, string, error) {
			goEnvDirs = append(goEnvDirs, dir)
			return gomod, gowork, nil
		}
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

	Describe("where the walk stops", func() {
		It("asks the go command from the directory it searches from", func() {
			start := filepath.Join(root, "a", "b")
			_, err := planfile.Find(start)
			Ω(err).Should(HaveOccurred())
			Ω(goEnvDirs).Should(Equal([]string{start}))
		})

		It("does not look above the module root", func() {
			module := filepath.Join(root, "a")
			write(root, `{"plans": {}}`)
			gomod = filepath.Join(module, "go.mod")

			_, err := planfile.Find(filepath.Join(module, "b", "c"))
			Ω(err).Should(MatchError("no .ginkgo/plans.jsonc found in " + filepath.Join(module, "b", "c") + " or its parent directories up to the module root " + module))
		})

		It("finds the file in the module root from a subdirectory", func() {
			module := filepath.Join(root, "a")
			path := write(module, `{"plans": {}}`)
			gomod = filepath.Join(module, "go.mod")

			Ω(planfile.Find(filepath.Join(module, "b", "c"))).Should(Equal(path))
			Ω(planfile.Find(module)).Should(Equal(path))
		})

		It("keeps walking to the go.work directory above the module when there is a workspace", func() {
			module := filepath.Join(root, "a", "b")
			path := write(filepath.Join(root, "a"), `{"plans": {}}`)
			gomod = filepath.Join(module, "go.mod")
			gowork = filepath.Join(root, "a", "go.work")

			Ω(planfile.Find(filepath.Join(module, "c"))).Should(Equal(path))
		})

		It("does not look above the go.work directory", func() {
			module := filepath.Join(root, "a", "b")
			write(root, `{"plans": {}}`)
			gomod = filepath.Join(module, "go.mod")
			gowork = filepath.Join(root, "a", "go.work")

			_, err := planfile.Find(filepath.Join(module, "c"))
			Ω(err).Should(MatchError(ContainSubstring("up to the workspace root " + filepath.Join(root, "a"))))
		})

		It("ignores a go.work of off, and a go.mod of the null device", func() {
			path := write(root, `{"plans": {}}`)
			gomod, gowork = filepath.Join(root, "a", "go.mod"), "off"
			_, err := planfile.Find(filepath.Join(root, "a", "b"))
			Ω(err).Should(MatchError(ContainSubstring("up to the module root " + filepath.Join(root, "a"))))

			gomod, gowork = os.DevNull, ""
			_, err = planfile.Find(filepath.Join(root, "a", "b"))
			Ω(err).Should(MatchError(ContainSubstring("which is not in a Go module")))
			Ω(planfile.Find(root)).Should(Equal(path))
		})

		It("searches only the starting directory when there is no module", func() {
			write(root, `{"plans": {}}`)
			gomod = ""
			start := filepath.Join(root, "a", "b")

			_, err := planfile.Find(start)
			Ω(err).Should(MatchError("no .ginkgo/plans.jsonc found in " + start + ", which is not in a Go module"))

			path := write(start, `{"plans": {}}`)
			Ω(planfile.Find(start)).Should(Equal(path))
		})

		It("searches only the starting directory when it is not under the root", func() {
			elsewhere := GinkgoT().TempDir()
			write(elsewhere, `{"plans": {}}`)
			start := filepath.Join(root, "a", "b")
			gomod = filepath.Join(elsewhere, "go.mod")

			_, err := planfile.Find(start)
			Ω(err).Should(MatchError("no .ginkgo/plans.jsonc found in " + start + ", which is outside the module root " + elsewhere))

			path := write(start, `{"plans": {}}`)
			Ω(planfile.Find(start)).Should(Equal(path))
		})

		It("compares the starting directory and the root with symlinks resolved", func() {
			if runtime.GOOS == "windows" {
				Skip("symlinks need privileges here")
			}
			link := filepath.Join(GinkgoT().TempDir(), "link")
			Ω(os.Symlink(root, link)).Should(Succeed())
			write(root, `{"plans": {}}`)

			Ω(planfile.Find(filepath.Join(link, "a", "b"))).Should(Equal(filepath.Join(link, ".ginkgo", "plans.jsonc")))
		})

		Describe("through a symlink inside the module", func() {
			var module string

			BeforeEach(func() {
				if runtime.GOOS == "windows" {
					Skip("symlinks need privileges here")
				}
				module = filepath.Join(root, "a")
				gomod = filepath.Join(module, "go.mod")
			})

			It("does not look above the module root when the symlink is closer to the root than where it points", func() {
				write(root, `{"plans": {}}`)
				Ω(os.MkdirAll(filepath.Join(module, "x", "y"), 0o755)).Should(Succeed())
				link := filepath.Join(module, "link")
				Ω(os.Symlink(filepath.Join(module, "x", "y"), link)).Should(Succeed())

				_, err := planfile.Find(link)
				Ω(err).Should(MatchError(ContainSubstring("up to the module root " + module)))
			})

			It("walks up to the module root when the symlink is further from the root than where it points", func() {
				path := write(module, `{"plans": {}}`)
				Ω(os.MkdirAll(filepath.Join(module, "x", "y", "z"), 0o755)).Should(Succeed())
				link := filepath.Join(module, "x", "y", "z", "link")
				Ω(os.Symlink(filepath.Join(module, "b"), link)).Should(Succeed())

				Ω(planfile.Find(link)).Should(Equal(path))
			})
		})

		It("reports a go command that fails", func() {
			*planfile.GoEnvRoots = func(string) (string, string, error) {
				return "", "", fmt.Errorf("exit status 1: go: unknown environment setting")
			}
			write(root, `{"plans": {}}`)

			_, err := planfile.Find(filepath.Join(root, "a"))
			Ω(err).Should(MatchError(ContainSubstring("go env GOMOD GOWORK")))
			Ω(err).Should(MatchError(ContainSubstring("unknown environment setting")))
		})
	})

	It("reports a directory it cannot look into, rather than walking past it", func() {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			Skip("directory permissions do not guard anything here")
		}
		write(filepath.Join(root, "a"), `{"plans": {}}`)
		guarded := filepath.Join(root, "a", "b", ".ginkgo")
		Ω(os.MkdirAll(guarded, 0o755)).Should(Succeed())
		Ω(os.Chmod(guarded, 0o000)).Should(Succeed())
		DeferCleanup(os.Chmod, guarded, os.FileMode(0o755))

		_, err := planfile.Find(filepath.Join(root, "a", "b", "c"))
		Ω(err).Should(MatchError(ContainSubstring(filepath.Join(guarded, "plans.jsonc"))))
		Ω(err).Should(MatchError(ContainSubstring("permission denied")))
	})

	It("keeps walking up past an ancestor holding a regular file named .ginkgo", func() {
		path := write(root, `{"plans": {}}`)
		Ω(os.WriteFile(filepath.Join(root, "a", "b", ".ginkgo"), []byte("not a directory"), 0o644)).Should(Succeed())
		Ω(planfile.Find(filepath.Join(root, "a", "b", "c"))).Should(Equal(path))
		Ω(planfile.Find(filepath.Join(root, "a", "b"))).Should(Equal(path))
	})

	It("loads a file, whose directory is the one holding .ginkgo", func() {
		path := write(filepath.Join(root, "a"), `{"plans": {"x": {}}}`)
		file, err := planfile.Load(path)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(file.Dir).Should(Equal(filepath.Join(root, "a")))
		Ω(file.Path).Should(Equal(path))
	})
})
