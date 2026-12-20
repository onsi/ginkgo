package internal_test

import (
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/ginkgo/internal"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
)

var _ = Describe("Batched compilation", func() {
	DescribeTable("naming test binaries as go test -c -o DIR/ does",
		func(importPath string, expected string) {
			Ω(internal.TestBinaryName(importPath)).Should(Equal(expected))
		},
		Entry("the last element", "example.com/a/b", "b.test"),
		Entry("a single element", "b", "b.test"),
		Entry("a major version suffix", "example.com/a/b/v2", "b.test"),
		Entry("a two-digit major version", "example.com/a/b/v10", "b.test"),
		Entry("v1 is not a version suffix", "example.com/a/v1", "v1.test"),
		Entry("v0 is not a version suffix", "example.com/a/v0", "v0.test"),
		Entry("a leading zero is not a version suffix", "example.com/a/v02", "v02.test"),
		Entry("v alone is not a version suffix", "example.com/a/v", "v.test"),
		Entry("a lone version element", "v2", "v2.test"),
		Entry("a version with letters is not a suffix", "example.com/a/v2beta", "v2beta.test"),
		Entry("an external test package keeps its suffix", "example.com/a/b_test", "b_test.test"),
	)

	Describe("grouping suites into batches", func() {
		It("puts suites with distinct binary names in one batch", func() {
			Ω(internal.CollisionFreeBatches("m/a", "m/b", "m/c")).Should(Equal([][]string{{"m/a", "m/b", "m/c"}}))
		})

		It("separates suites whose binaries share a name, in as few batches as possible", func() {
			Ω(internal.CollisionFreeBatches("m/x/internal", "m/a", "m/internal", "m/y/internal", "m/b", "m/z/a")).Should(Equal([][]string{
				{"m/x/internal", "m/a", "m/b"},
				{"m/internal", "m/z/a"},
				{"m/y/internal"},
			}))
		})

		It("treats names that differ only in case as colliding", func() {
			Ω(internal.CollisionFreeBatches("m/Foo", "m/x/foo", "m/bar")).Should(Equal([][]string{{"m/Foo", "m/bar"}, {"m/x/foo"}}))
		})

		It("treats a major version suffix as the element before it", func() {
			Ω(internal.CollisionFreeBatches("m/cmd/v2", "m/other/cmd")).Should(Equal([][]string{{"m/cmd/v2"}, {"m/other/cmd"}}))
		})
	})

	Describe("the go test -c arguments of a batch", func() {
		const stampA = "-w -s -X github.com/onsi/ginkgo/v2/internal.SuiteEntrypoint=ginkgo-suite-entrypoint[TestA]"
		const stampB = "-w -s -X github.com/onsi/ginkgo/v2/internal.SuiteEntrypoint=ginkgo-suite-entrypoint[TestB]"
		out := filepath.Join("tmp", "out")

		It("stamps each package with its own -ldflags pattern and ends with one that matches no package", func() {
			args, err := internal.BatchCompileArgs([]internal.BatchedPackage{
				{ImportPath: "m/a", PkgArg: "./a", LDFlags: stampA},
				{ImportPath: "m/b", PkgArg: "./b", LDFlags: stampB},
				{ImportPath: "m/c", PkgArg: "./c"},
			}, types.GoFlagsConfig{}, false, ".", out)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(args).Should(Equal([]string{
				"test", "-c", "--ldflags=-w -s", "--o=" + out + string(filepath.Separator),
				"-ldflags=m/a=" + stampA,
				"-ldflags=m/b=" + stampB,
				"-ldflags=ginkgo.invalid/no-such-package=-w -s",
				"./a", "./b", "./c",
			}))
		})

		It("ends with the user's -ldflags, or none, when it does not default to -w -s", func() {
			args, err := internal.BatchCompileArgs([]internal.BatchedPackage{{ImportPath: "m/a", PkgArg: "./a", LDFlags: "-X a=b -X s"}, {ImportPath: "m/b", PkgArg: "./b"}}, types.GoFlagsConfig{LDFlags: "-X a=b"}, false, ".", out)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(args).Should(ContainElement("-ldflags=ginkgo.invalid/no-such-package=-X a=b"))
			Ω(args[len(args)-3]).Should(Equal("-ldflags=ginkgo.invalid/no-such-package=-X a=b"))

			args, err = internal.BatchCompileArgs([]internal.BatchedPackage{{ImportPath: "m/a", PkgArg: "./a", LDFlags: "-X s"}, {ImportPath: "m/b", PkgArg: "./b"}}, types.GoFlagsConfig{}, true, ".", out)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(args[len(args)-3]).Should(Equal("-ldflags=ginkgo.invalid/no-such-package="))
		})

		It("adds no -ldflags patterns when no package is stamped", func() {
			args, err := internal.BatchCompileArgs([]internal.BatchedPackage{{ImportPath: "m/a", PkgArg: "./a"}, {ImportPath: "m/b", PkgArg: "./b"}}, types.GoFlagsConfig{}, false, ".", out)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(args).Should(Equal([]string{"test", "-c", "--ldflags=-w -s", "--o=" + out + string(filepath.Separator), "./a", "./b"}))
		})
	})

	Describe("describing a module's suites with one go list", func() {
		root, _ := filepath.Abs(filepath.Join("..", ".."))
		dir := func(name string) string { return filepath.Join("_testdata", "entrypoint", name) }
		const prefix = "github.com/onsi/ginkgo/v2/ginkgo/internal/_testdata/entrypoint/"

		It("finds each suite's import path, binary name and entrypoint stamp", func() {
			described, undescribed := internal.DescribeSuites(root, []string{dir("single"), dir("two_runspecs"), dir("tagged")}, types.GoFlagsConfig{}, false, false)
			Ω(undescribed).Should(BeEmpty())
			Ω(described).Should(Equal([]internal.DescribedSuite{
				{prefix + "single", "./ginkgo/internal/_testdata/entrypoint/single", "single.test", "-w -s -X github.com/onsi/ginkgo/v2/internal.SuiteEntrypoint=ginkgo-suite-entrypoint[TestSingle]", "TestSingle"},
				{prefix + "two_runspecs", "./ginkgo/internal/_testdata/entrypoint/two_runspecs", "two_runspecs.test", "", ""},
				{prefix + "tagged", "./ginkgo/internal/_testdata/entrypoint/tagged", "tagged.test", "-w -s -X github.com/onsi/ginkgo/v2/internal.SuiteEntrypoint=ginkgo-suite-entrypoint[TestA]", "TestA"},
			}))
		})

		It("selects the test files with the build flags", func() {
			described, _ := internal.DescribeSuites(root, []string{dir("tagged"), dir("tag_pair")}, types.GoFlagsConfig{Tags: "special,e2e"}, false, false)
			Ω(described[0].Entrypoint).Should(Equal(""))
			Ω(described[1].Entrypoint).Should(Equal("TestE2E"))
		})

		It("does not stamp when GOFLAGS sets -ldflags and nothing else would be passed", func() {
			described, _ := internal.DescribeSuites(root, []string{dir("single"), dir("qualified")}, types.GoFlagsConfig{}, true, true)
			Ω(described[0].LDFlags).Should(BeEmpty())
			Ω(described[0].Entrypoint).Should(Equal("TestSingle"))
		})

		It("leaves the pattern=args -ldflags form unstamped", func() {
			described, _ := internal.DescribeSuites(root, []string{dir("single"), dir("qualified")}, types.GoFlagsConfig{LDFlags: "all=-X a=b"}, false, false)
			Ω(described[0].LDFlags).Should(BeEmpty())
		})

		It("returns the suites go list cannot describe", func() {
			described, undescribed := internal.DescribeSuites(root, []string{dir("single"), filepath.Join("..", "..", "..")}, types.GoFlagsConfig{}, false, false)
			Ω(described).Should(HaveLen(1))
			Ω(undescribed).Should(Equal([]string{filepath.Join("..", "..", "..")}))
		})
	})

	DescribeTable("deciding whether the go flags allow a batch",
		func(config types.GoFlagsConfig, goFlags string, expected bool) {
			Ω(internal.BatchableGoFlags(config, goFlags)).Should(Equal(expected))
		},
		Entry("no flags", types.GoFlagsConfig{}, "", true),
		Entry("race, cover, tags and patterned gcflags", types.GoFlagsConfig{Race: true, Cover: true, CoverPkg: "example.com/m/...", Tags: "e2e", GCFlags: "all=-N -l"}, "-mod=mod", true),
		Entry("a relative coverpkg", types.GoFlagsConfig{Cover: true, CoverPkg: "example.com/m/a, ./..."}, "", false),
		Entry("a parent-relative coverpkg", types.GoFlagsConfig{Cover: true, CoverPkg: "../lib"}, "", false),
		Entry("a relative -coverpkg in GOFLAGS", types.GoFlagsConfig{}, "-coverpkg=./...", false),
		Entry("an absolute modfile", types.GoFlagsConfig{ModFile: filepath.Join(string(filepath.Separator), "x", "go.mod")}, "", true),
		Entry("a relative modfile", types.GoFlagsConfig{ModFile: "alt.mod"}, "", false),
		Entry("a relative pkgdir", types.GoFlagsConfig{PkgDir: "pkg"}, "", false),
		Entry("-n", types.GoFlagsConfig{N: true}, "", false),
		Entry("-x", types.GoFlagsConfig{X: true}, "", false),
		Entry("-work", types.GoFlagsConfig{Work: true}, "", false),
		Entry("-toolexec", types.GoFlagsConfig{ToolExec: "/bin/wrap"}, "", false),
		Entry("unpatterned gcflags", types.GoFlagsConfig{GCFlags: "-N -l"}, "", false),
		Entry("unpatterned asmflags", types.GoFlagsConfig{ASMFlags: "-trimpath"}, "", false),
		Entry("-x in GOFLAGS", types.GoFlagsConfig{}, "-mod=mod -x", false),
		Entry("-x=false in GOFLAGS", types.GoFlagsConfig{}, "-x=false", true),
		Entry("-toolexec in GOFLAGS", types.GoFlagsConfig{}, "-toolexec=wrap", false),
		Entry("a relative -modfile in GOFLAGS", types.GoFlagsConfig{}, "-modfile=alt.mod", false),
		Entry("a relative -overlay in GOFLAGS", types.GoFlagsConfig{}, "-overlay=overlay.json", false),
		Entry("a relative -pgo in GOFLAGS", types.GoFlagsConfig{}, "-pgo=cpu.pprof", false),
		Entry("-pgo=auto in GOFLAGS", types.GoFlagsConfig{}, "-pgo=auto", true),
		Entry("unpatterned -gcflags in GOFLAGS", types.GoFlagsConfig{}, "-gcflags=-N", false),
		Entry("patterned -gcflags in GOFLAGS", types.GoFlagsConfig{}, "--gcflags=all=-N", true),
		Entry("-ldflags in GOFLAGS", types.GoFlagsConfig{}, "-ldflags=-X=a=b", true),
	)

	It("picks out the packages go test reports as having no test files", func() {
		packages, rest := internal.NoTestFilesPackages("?   \tm/a\t[no test files]\n# m/b\nwarning\n?   \tm/c\t[no test files]\n")
		Ω(packages).Should(Equal(map[string]bool{"m/a": true, "m/c": true}))
		Ω(rest).Should(Equal("# m/b\nwarning\n"))
	})
})
