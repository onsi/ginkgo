package internal_test

import (
	"os"
	"path/filepath"
	"strings"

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
			described, undescribed := internal.DescribeSuites(root, []string{dir("single"), dir("two_runspecs"), dir("tagged")}, types.GoFlagsConfig{}, nil, false, false)
			Ω(undescribed).Should(BeEmpty())
			Ω(described).Should(Equal([]internal.DescribedSuite{
				{prefix + "single", "./ginkgo/internal/_testdata/entrypoint/single", "single.test", "-w -s -X github.com/onsi/ginkgo/v2/internal.SuiteEntrypoint=ginkgo-suite-entrypoint[TestSingle]", "TestSingle"},
				{prefix + "two_runspecs", "./ginkgo/internal/_testdata/entrypoint/two_runspecs", "two_runspecs.test", "", ""},
				{prefix + "tagged", "./ginkgo/internal/_testdata/entrypoint/tagged", "tagged.test", "-w -s -X github.com/onsi/ginkgo/v2/internal.SuiteEntrypoint=ginkgo-suite-entrypoint[TestA]", "TestA"},
			}))
		})

		It("selects the test files with the build flags", func() {
			described, _ := internal.DescribeSuites(root, []string{dir("tagged"), dir("tag_pair")}, types.GoFlagsConfig{Tags: "special,e2e"}, nil, false, false)
			Ω(described[0].Entrypoint).Should(Equal(""))
			Ω(described[1].Entrypoint).Should(Equal("TestE2E"))
		})

		It("selects the test files with a plan's build-env", func() {
			described, _ := internal.DescribeSuites(root, []string{dir("tagged"), dir("tag_pair")}, types.GoFlagsConfig{}, internal.BuildEnv{"GOFLAGS=-tags=special,e2e"}, false, false)
			Ω(described[0].Entrypoint).Should(Equal(""))
			Ω(described[1].Entrypoint).Should(Equal("TestE2E"))
		})

		It("does not stamp when GOFLAGS sets -ldflags and nothing else would be passed", func() {
			described, _ := internal.DescribeSuites(root, []string{dir("single"), dir("qualified")}, types.GoFlagsConfig{}, nil, true, true)
			Ω(described[0].LDFlags).Should(BeEmpty())
			Ω(described[0].Entrypoint).Should(Equal("TestSingle"))
		})

		It("leaves the pattern=args -ldflags form unstamped", func() {
			described, _ := internal.DescribeSuites(root, []string{dir("single"), dir("qualified")}, types.GoFlagsConfig{LDFlags: "all=-X a=b"}, nil, false, false)
			Ω(described[0].LDFlags).Should(BeEmpty())
		})

		It("returns the suites go list cannot describe", func() {
			described, undescribed := internal.DescribeSuites(root, []string{dir("single"), filepath.Join("..", "..", "..")}, types.GoFlagsConfig{}, nil, false, false)
			Ω(described).Should(HaveLen(1))
			Ω(undescribed).Should(Equal([]string{filepath.Join("..", "..", "..")}))
		})
	})

	DescribeTable("deciding whether the go flags allow a batch",
		func(config types.GoFlagsConfig, goFlags string, expected bool) {
			Ω(internal.BatchableGoFlags(config, goFlags)).Should(Equal(expected))
		},
		Entry("no flags", types.GoFlagsConfig{}, "", true),
		Entry("race, cover, tags and patterned gcflags", types.GoFlagsConfig{Race: true, Cover: true, CoverPkg: "example.com/m/...", Tags: "e2e", GCFlags: []string{"all=-N -l"}}, "-mod=mod", true),
		Entry("a relative coverpkg", types.GoFlagsConfig{Cover: true, CoverPkg: "example.com/m/a, ./..."}, "", false),
		Entry("a parent-relative coverpkg", types.GoFlagsConfig{Cover: true, CoverPkg: "../lib"}, "", false),
		Entry("a relative -coverpkg in GOFLAGS", types.GoFlagsConfig{}, "-coverpkg=./...", false),
		Entry("an absolute modfile", types.GoFlagsConfig{ModFile: absolute("x", "go.mod")}, "", true),
		Entry("a relative modfile", types.GoFlagsConfig{ModFile: "alt.mod"}, "", false),
		Entry("a relative pkgdir", types.GoFlagsConfig{PkgDir: "pkg"}, "", false),
		Entry("-n", types.GoFlagsConfig{N: true}, "", false),
		Entry("-x", types.GoFlagsConfig{X: true}, "", false),
		Entry("-work", types.GoFlagsConfig{Work: true}, "", false),
		Entry("-toolexec", types.GoFlagsConfig{ToolExec: "/bin/wrap"}, "", false),
		Entry("unpatterned gcflags", types.GoFlagsConfig{GCFlags: []string{"-N -l"}}, "", false),
		Entry("unpatterned asmflags", types.GoFlagsConfig{ASMFlags: []string{"-trimpath"}}, "", false),
		Entry("several patterned gcflags, asmflags and gccgoflags", types.GoFlagsConfig{GCFlags: []string{"regexp=-race=false", "image/...=-N -l"}, ASMFlags: []string{"a=-S", "b=-S"}, GCCGoFlags: []string{"a=-O2", "b=-O2"}}, "", true),
		Entry("an unpatterned value after a patterned one in gcflags", types.GoFlagsConfig{GCFlags: []string{"all=-N", "-l"}}, "", false),
		Entry("an unpatterned value before a patterned one in asmflags", types.GoFlagsConfig{ASMFlags: []string{"-S", "all=-S"}}, "", false),
		Entry("an empty value, which never reaches go", types.GoFlagsConfig{GCFlags: []string{"all=-N", ""}}, "", true),
		Entry("a blank value after a patterned one in gcflags", types.GoFlagsConfig{GCFlags: []string{"all=-N", " "}}, "", false),
		Entry("an empty -gcflags after a patterned one in GOFLAGS", types.GoFlagsConfig{}, "-gcflags=all=-N -gcflags=", false),
		Entry("blank ldflags, which need no pattern", types.GoFlagsConfig{LDFlags: " "}, "", true),
		Entry("a relative pattern among gccgoflags", types.GoFlagsConfig{GCCGoFlags: []string{"all=-O2", "./a=-O2"}}, "", false),
		Entry("-x in GOFLAGS", types.GoFlagsConfig{}, "-mod=mod -x", false),
		Entry("-x=false in GOFLAGS", types.GoFlagsConfig{}, "-x=false", true),
		Entry("-toolexec in GOFLAGS", types.GoFlagsConfig{}, "-toolexec=wrap", false),
		Entry("a relative -modfile in GOFLAGS", types.GoFlagsConfig{}, "-modfile=alt.mod", false),
		Entry("a relative -overlay in GOFLAGS", types.GoFlagsConfig{}, "-overlay=overlay.json", false),
		Entry("an absolute -overlay in GOFLAGS", types.GoFlagsConfig{}, "-mod=mod --overlay="+absolute("overlay.json"), false),
		Entry("a quoted absolute -overlay in GOFLAGS", types.GoFlagsConfig{}, `"-overlay=`+absolute("overlay.json")+`"`, false),
		Entry("a relative -pgo in GOFLAGS", types.GoFlagsConfig{}, "-pgo=cpu.pprof", false),
		Entry("-pgo=auto in GOFLAGS", types.GoFlagsConfig{}, "-pgo=auto", true),
		Entry("unpatterned -gcflags in GOFLAGS", types.GoFlagsConfig{}, "-gcflags=-N", false),
		Entry("patterned -gcflags in GOFLAGS", types.GoFlagsConfig{}, "--gcflags=all=-N", true),
		Entry("-ldflags in GOFLAGS", types.GoFlagsConfig{}, "-ldflags=-X=a=b", true),
		Entry("a quoted unpatterned -gcflags in GOFLAGS", types.GoFlagsConfig{}, `-mod=mod "-gcflags=-N -l"`, false),
		Entry("a quoted patterned -gcflags in GOFLAGS", types.GoFlagsConfig{}, `'-gcflags=all=-N -l' -x=false`, true),
		Entry("an unterminated quote in GOFLAGS", types.GoFlagsConfig{}, `"-gcflags=all=-N`, false),
		Entry("a . pattern in -ldflags", types.GoFlagsConfig{LDFlags: ".=-X main.a=b"}, "", false),
		Entry("a ./... pattern in -gcflags", types.GoFlagsConfig{GCFlags: []string{"./...=-N -l"}}, "", false),
		Entry("a ../x pattern in -asmflags", types.GoFlagsConfig{ASMFlags: []string{"../x=-trimpath"}}, "", false),
		Entry("a relative pattern in -gccgoflags", types.GoFlagsConfig{GCCGoFlags: []string{"./a=-O2"}}, "", false),
		Entry("a relative pattern in GOFLAGS -ldflags", types.GoFlagsConfig{}, "-ldflags=./=-s", false),
		Entry("an import path pattern in -ldflags", types.GoFlagsConfig{LDFlags: "example.com/m/...=-X main.a=./b"}, "", true),
		Entry("a relative path in -ldflags", types.GoFlagsConfig{LDFlags: "-w -s -cpuprofile=link.prof"}, "", false),
		Entry("a relative path in -ldflags given as the next word", types.GoFlagsConfig{LDFlags: "-cpuprofile link.prof"}, "", false),
		Entry("an absolute path in -ldflags", types.GoFlagsConfig{LDFlags: "-cpuprofile=" + absolute("link.prof")}, "", true),
		Entry("a relative -L in -extldflags", types.GoFlagsConfig{LDFlags: `-extldflags "-L./lib -lfoo"`}, "", false),
		Entry("a relative -L in -Wl, in -extldflags", types.GoFlagsConfig{LDFlags: "-linkmode=external -extldflags=-Wl,-L,lib,-lfoo"}, "", false),
		Entry("a relative -L in -Wl, in -extldflags in GOFLAGS", types.GoFlagsConfig{}, `"-ldflags=-linkmode=external -extldflags=-Wl,-Llib"`, false),
		Entry("a relative archive in -extldflags", types.GoFlagsConfig{LDFlags: "-extldflags=lib/foo.a"}, "", false),
		Entry("a relative -rpath in -extldflags", types.GoFlagsConfig{LDFlags: "-extldflags=-Wl,-rpath,lib"}, "", false),
		Entry("a relative -rpath-link= in -extldflags", types.GoFlagsConfig{LDFlags: "-extldflags=-Wl,-rpath-link=lib"}, "", false),
		Entry("a relative --version-script= in -Wl, in -extldflags", types.GoFlagsConfig{LDFlags: "-linkmode=external -extldflags=-Wl,--version-script=exports.map"}, "", false),
		Entry("a relative -T script in -Wl, in -extldflags", types.GoFlagsConfig{LDFlags: "-linkmode=external -extldflags=-Wl,-T,ld/script.ld"}, "", false),
		Entry("a relative --version-script= after -Xlinker in -extldflags", types.GoFlagsConfig{LDFlags: `-linkmode=external -extldflags "-Xlinker --version-script=exports.map"`}, "", false),
		Entry("an absolute --version-script= in -Wl, in -extldflags", types.GoFlagsConfig{LDFlags: "-linkmode=external -extldflags=-Wl,--version-script=" + absolute("exports.map")}, "", true),
		Entry("--hash-style=gnu in -Wl, in -extldflags", types.GoFlagsConfig{LDFlags: "-linkmode=external -extldflags=-Wl,--hash-style=gnu"}, "", true),
		Entry("absolute paths and keywords in -extldflags", types.GoFlagsConfig{LDFlags: `-linkmode=external -extldflags "-L ` + absolute("lib") + ` -Wl,-rpath,` + absolute("lib") + `,-z,relro -framework Foo -lfoo ` + absolute("foo.a") + `"`}, "", true),
		Entry("a ./ word in -gcflags", types.GoFlagsConfig{GCFlags: []string{"all=-trimpath ./src"}}, "", false),
		Entry("a relative -importcfg in -gcflags", types.GoFlagsConfig{GCFlags: []string{"all=-importcfg=cfg"}}, "", false),
		Entry("-X with a ./ value", types.GoFlagsConfig{LDFlags: "-X main.dir=./data"}, "", true),
	)

	DescribeTable("deciding whether to batch from the environment, which a plan's build-env overrides, and from Ginkgo's own switches, which it does not",
		func(inherited []string, buildEnv internal.BuildEnv, expected bool) {
			for _, name := range []string{"GOFLAGS", "GO111MODULE", "CGO_CFLAGS", "CGO_LDFLAGS", "GINKGO_COMPILE_BATCH", "GINKGO_GOBINARY"} {
				GinkgoT().Setenv(name, "")
			}
			for _, pair := range inherited {
				name, value, _ := strings.Cut(pair, "=")
				GinkgoT().Setenv(name, value)
			}
			Ω(internal.CompilesInBatches(types.GoFlagsConfig{}, buildEnv)).Should(Equal(expected))
		},
		Entry("neither sets anything", nil, nil, true),
		Entry("build-env sets a GOFLAGS that forbids a batch", nil, internal.BuildEnv{"GOFLAGS=-overlay=overlay.json"}, false),
		Entry("build-env blanks a GOFLAGS that forbids a batch", []string{"GOFLAGS=-overlay=overlay.json"}, internal.BuildEnv{"GOFLAGS="}, true),
		Entry("build-env leaves GOFLAGS alone", []string{"GOFLAGS=-overlay=overlay.json"}, internal.BuildEnv{"X=1"}, false),
		Entry("build-env sets a relative CGO_LDFLAGS", nil, internal.BuildEnv{"CGO_LDFLAGS=-L../lib"}, false),
		Entry("build-env replaces a relative CGO_CFLAGS", []string{"CGO_CFLAGS=-Iinclude"}, internal.BuildEnv{"CGO_CFLAGS=-O2"}, true),
		Entry("build-env sets GO111MODULE=off", nil, internal.BuildEnv{"GO111MODULE=off"}, false),
		Entry("build-env replaces GO111MODULE=off", []string{"GO111MODULE=off"}, internal.BuildEnv{"GO111MODULE=on"}, true),
		Entry("GINKGO_COMPILE_BATCH in build-env", nil, internal.BuildEnv{"GINKGO_COMPILE_BATCH=0"}, true),
		Entry("GINKGO_COMPILE_BATCH in the CLI's environment", []string{"GINKGO_COMPILE_BATCH=0"}, internal.BuildEnv{"GINKGO_COMPILE_BATCH=1"}, false),
		Entry("GINKGO_GOBINARY in build-env", nil, internal.BuildEnv{"GINKGO_GOBINARY=mygo"}, true),
	)

	DescribeTable("deciding whether the cgo flags allow a batch",
		func(name string, value string, expected bool) {
			getenv := func(key string) string {
				if key == name {
					return value
				}
				return ""
			}
			Ω(internal.BatchableGoEnv(types.GoFlagsConfig{}, getenv)).Should(Equal(expected))
		},
		Entry("the default CGO_CFLAGS", "CGO_CFLAGS", "-O2 -g", true),
		Entry("an absolute -I", "CGO_CFLAGS", "-I"+absolute("include"), true),
		Entry("a relative -I", "CGO_CPPFLAGS", "-Iinclude", false),
		Entry("a relative -I as the next word", "CGO_CXXFLAGS", "-I include", false),
		Entry("a relative -L", "CGO_LDFLAGS", "-L../lib -lfoo", false),
		Entry("a ./ path", "CGO_LDFLAGS", "./libfoo.a", false),
		Entry("a relative -L in -Wl,", "CGO_LDFLAGS", "-Wl,-L,lib -lfoo", false),
		Entry("a relative archive", "CGO_LDFLAGS", "lib/libfoo.a", false),
		Entry("a relative -rpath", "CGO_LDFLAGS", "-Wl,-rpath=lib", false),
		Entry("a relative -rpath-link as the next word", "CGO_LDFLAGS", "-Wl,-rpath-link lib", false),
		Entry("a relative --version-script= in -Wl,", "CGO_LDFLAGS", "-Wl,--version-script=exports.map", false),
		Entry("a relative -T script in -Wl,", "CGO_LDFLAGS", "-Wl,-T,ld/script.ld", false),
		Entry("a relative -T script after -Xlinker", "CGO_LDFLAGS", "-Xlinker -T -Xlinker ld/script.ld", false),
		Entry("a relative --version-script= after -Xlinker", "CGO_LDFLAGS", "-Xlinker --version-script=exports.map", false),
		Entry("a relative -opt= value", "CGO_LDFLAGS", "-fprofile-use=prof/default.profdata", false),
		Entry("--hash-style=gnu in -Wl,", "CGO_LDFLAGS", "-Wl,--hash-style=gnu", true),
		Entry("--hash-style=gnu after -Xlinker", "CGO_LDFLAGS", "-Xlinker --hash-style=gnu", true),
		Entry("absolute linker paths and keywords", "CGO_LDFLAGS", "-g -O2 -Wl,-z,relro,-z,now,-rpath,"+absolute("lib")+" -L"+absolute("lib")+" -lfoo", true),
		Entry("a bare word in CGO_CFLAGS", "CGO_CFLAGS", "-O2 -D NAME", true),
		Entry("GOFLAGS", "GOFLAGS", "-x", false),
	)

	DescribeTable("splitting GOFLAGS as the go command does",
		func(goFlags string, expected []string) {
			Ω(internal.SplitQuoted(goFlags)).Should(Equal(expected))
		},
		Entry("nothing", "", []string{}),
		Entry("white space", " -a\t-b\n -c ", []string{"-a", "-b", "-c"}),
		Entry("double quotes", `-mod=mod "-gcflags=-N -l"`, []string{"-mod=mod", "-gcflags=-N -l"}),
		Entry("single quotes", `'-ldflags=-X a=b' -x`, []string{"-ldflags=-X a=b", "-x"}),
		Entry("a quote inside a word", `-gcflags="-N -l"`, []string{`-gcflags="-N`, `-l"`}),
	)

	It("rejects an unterminated quote in GOFLAGS", func() {
		_, err := internal.SplitQuoted(`-x "-gcflags=-N`)
		Ω(err).Should(HaveOccurred())
	})

	It("splits a batch so that no command line exceeds the limit", func() {
		packages := []internal.BatchedPackage{
			{ImportPath: "m/a", PkgArg: "./a"},
			{ImportPath: "m/b", PkgArg: "./b", LDFlags: "-X s"},
			{ImportPath: "m/c", PkgArg: "./c"},
			{ImportPath: "m/d", PkgArg: "./d"},
		}
		Ω(internal.SplitForCommandLine(packages, 10, 1000)).Should(Equal([][]string{{"./a", "./b", "./c", "./d"}}))
		// ./a costs 4, ./b costs 4 plus 19 for -ldflags=m/b=-X s
		Ω(internal.SplitForCommandLine(packages, 10, 37)).Should(Equal([][]string{{"./a", "./b"}, {"./c", "./d"}}))
		Ω(internal.SplitForCommandLine(packages, 10, 20)).Should(Equal([][]string{{"./a"}, {"./b"}, {"./c", "./d"}}))
		Ω(internal.SplitForCommandLine(packages, 10, 1)).Should(Equal([][]string{{"./a"}, {"./b"}, {"./c"}, {"./d"}}))
	})

	Describe("installing a test binary where go test -c -o would put it", func() {
		var dir, built string
		BeforeEach(func() {
			dir = GinkgoT().TempDir()
			built = filepath.Join(dir, "built")
			Ω(os.WriteFile(built, []byte("\x7FELF binary"), 0o755)).Should(Succeed())
		})

		DescribeTable("replacing only what go would replace",
			func(setup func(target string), expected bool) {
				target := filepath.Join(dir, "pkg.test")
				setup(target)
				Ω(internal.Replaceable(target)).Should(Equal(expected))
			},
			Entry("a missing file", func(string) {}, true),
			Entry("an empty file", func(target string) { Ω(os.WriteFile(target, nil, 0o644)).Should(Succeed()) }, true),
			Entry("an ELF binary", func(target string) { Ω(os.WriteFile(target, []byte("\x7FELF old"), 0o755)).Should(Succeed()) }, true),
			Entry("a Mach-O binary", func(target string) {
				Ω(os.WriteFile(target, []byte{0xCF, 0xFA, 0xED, 0xFE, 1}, 0o755)).Should(Succeed())
			}, true),
			Entry("a PE binary", func(target string) {
				Ω(os.WriteFile(target, []byte{0x4d, 0x5a, 0x90, 0x00, 0x03, 0x00, 1}, 0o755)).Should(Succeed())
			}, true),
			Entry("a Go archive", func(target string) { Ω(os.WriteFile(target, []byte("!<arch>\nx"), 0o644)).Should(Succeed()) }, true),
			Entry("a text file", func(target string) { Ω(os.WriteFile(target, []byte("notes"), 0o644)).Should(Succeed()) }, false),
			Entry("a directory", func(target string) { Ω(os.Mkdir(target, 0o755)).Should(Succeed()) }, false),
			Entry("a symlink to a binary", func(target string) { Ω(os.Symlink(built, target)).Should(Succeed()) }, false),
		)

		It("leaves a file go would not replace untouched", func() {
			target := filepath.Join(dir, "pkg.test")
			Ω(os.WriteFile(target, []byte("notes"), 0o644)).Should(Succeed())
			Ω(internal.InstallBinary(built, target)).ShouldNot(Succeed())
			Ω(os.ReadFile(target)).Should(Equal([]byte("notes")))
			Ω(built).Should(BeAnExistingFile())
		})

		It("moves the binary into place", func() {
			target := filepath.Join(dir, "pkg.test")
			Ω(os.WriteFile(target, []byte("\x7FELF old"), 0o755)).Should(Succeed())
			Ω(internal.InstallBinary(built, target)).Should(Succeed())
			Ω(os.ReadFile(target)).Should(Equal([]byte("\x7FELF binary")))
		})
	})

	It("picks out the packages go test reports as having no test files", func() {
		packages, rest := internal.NoTestFilesPackages("?   \tm/a\t[no test files]\n# m/b\nwarning\n?   \tm/c\t[no test files]\n")
		Ω(packages).Should(Equal(map[string]bool{"m/a": true, "m/c": true}))
		Ω(rest).Should(Equal("# m/b\nwarning\n"))
	})
})

var _ = Describe("Compiling suites one at a time", func() {
	It("fails the suites an interrupt kept from compiling, as batched compilation does", func() {
		interrupted := make(chan any)
		close(interrupted)
		precompiled := internal.TestSuite{Path: "./c", PackageName: "c", PathToCompiledTest: "./c/c.test", Precompiled: true, State: internal.TestSuiteStateCompiled}
		suites := internal.TestSuites{{Path: "./a", PackageName: "a"}, {Path: "./b", PackageName: "b"}, precompiled}

		opc := internal.NewOrderedParallelCompiler(2)
		opc.StopOnClose(interrupted)
		opc.StartCompiling(suites, types.GoFlagsConfig{O: GinkgoT().TempDir()}, nil, false, GinkgoWriter)
		for range suites[:2] {
			_, suite := opc.Next()
			Ω(suite.State).Should(Equal(internal.TestSuiteStateFailedToCompile))
			Ω(suite.CompileInterrupted).Should(BeTrue())
			Ω(suite.CompilationError).Should(MatchError(ContainSubstring("interrupted")))
		}
		_, suite := opc.Next()
		Ω(suite).Should(Equal(precompiled))
	})
})

func absolute(elem ...string) string {
	path, _ := filepath.Abs(filepath.Join(elem...))
	return path
}
