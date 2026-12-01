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

var _ = Describe("Go test entrypoint detection", func() {
	Describe("FindGoTestEntrypoint", func() {
		fixture := func(name string) string {
			return filepath.Join("_testdata", "entrypoint", name)
		}

		DescribeTable("scanning the source of a suite",
			func(dir string, config types.GoFlagsConfig, expected string) {
				Ω(internal.FindGoTestEntrypoint(fixture(dir), config)).Should(Equal(expected))
			},
			Entry("a single Test calling RunSpecs", "single", types.GoFlagsConfig{}, "TestSingle"),
			Entry("several Tests, one calling RunSpecs via a dot-import", "dot_import_several", types.GoFlagsConfig{}, "TestSuite"),
			Entry("several Tests, one calling ginkgo.RunSpecs", "qualified", types.GoFlagsConfig{}, "TestQualified"),
			Entry("aliased ginkgo and testing imports", "alias", types.GoFlagsConfig{}, "TestAliased"),
			Entry("a *T parameter where T is an alias of testing.T", "alias_type", types.GoFlagsConfig{}, "TestAliasedParam"),
			Entry("RunSpecs behind a helper in a Test taking an aliased *T, next to another Test", "alias_type_helper", types.GoFlagsConfig{}, ""),
			Entry("RunSpecs behind a helper with several Tests", "helper_several", types.GoFlagsConfig{}, ""),
			Entry("RunSpecs behind a helper with a single Test", "helper_single", types.GoFlagsConfig{}, "TestOnly"),
			Entry("RunSpecs behind a helper with a single Test and a TestMain", "helper_single_testmain", types.GoFlagsConfig{}, ""),
			Entry("two Tests calling RunSpecs", "two_runspecs", types.GoFlagsConfig{}, ""),
			Entry("a second RunSpecs Test excluded by a build tag", "tagged", types.GoFlagsConfig{}, "TestA"),
			Entry("a second RunSpecs Test included by a build tag", "tagged", types.GoFlagsConfig{Tags: "special"}, ""),
			Entry("a build tag among several, comma separated", "tagged", types.GoFlagsConfig{Tags: "foo,special"}, ""),
			Entry("a build tag among several, space separated", "tagged", types.GoFlagsConfig{Tags: "foo special"}, ""),
			Entry("a tag pair without the tag", "tag_pair", types.GoFlagsConfig{}, "TestUnit"),
			Entry("a tag pair with the tag", "tag_pair", types.GoFlagsConfig{Tags: "e2e"}, "TestE2E"),
			Entry("a second RunSpecs Test excluded by a GOOS filename suffix", "goos_suffix", types.GoFlagsConfig{}, "TestA"),
			Entry("lowercase Testfoo is not a test", "lowercase", types.GoFlagsConfig{}, "TestEntry"),
			Entry("methods and funcs with the wrong signature are not tests", "not_tests", types.GoFlagsConfig{}, "TestEntry"),
			Entry("no Test funcs", "no_tests", types.GoFlagsConfig{}, ""),
			Entry("a directory that does not exist", "nope", types.GoFlagsConfig{}, ""),
		)

		It("takes the build tags from GOFLAGS, as the go command does", func() {
			GinkgoT().Setenv("GOFLAGS", "-tags=e2e")
			Ω(internal.FindGoTestEntrypoint(fixture("tag_pair"), types.GoFlagsConfig{})).Should(Equal("TestE2E"))
		})

		It("takes the build tags from the go env file, as the go command does", func() {
			goEnvFile := filepath.Join(GinkgoT().TempDir(), "env")
			Ω(os.WriteFile(goEnvFile, []byte("GOFLAGS=-tags=e2e\n"), 0666)).Should(Succeed())
			GinkgoT().Setenv("GOENV", goEnvFile)
			GinkgoT().Setenv("GOFLAGS", "")
			Ω(internal.FindGoTestEntrypoint(fixture("tag_pair"), types.GoFlagsConfig{})).Should(Equal("TestE2E"))
		})

		It("follows whether cgo is enabled", func() {
			GinkgoT().Setenv("CGO_ENABLED", "0")
			Ω(internal.FindGoTestEntrypoint(fixture("cgo_pair"), types.GoFlagsConfig{})).Should(Equal("TestWithoutCgo"))
			GinkgoT().Setenv("CGO_ENABLED", "1")
			Ω(internal.FindGoTestEntrypoint(fixture("cgo_pair"), types.GoFlagsConfig{})).Should(Equal("TestWithCgo"))
		})

		It("returns unknown when a file does not parse", func() {
			dir := GinkgoT().TempDir()
			Ω(os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/x\n\ngo 1.20\n"), 0666)).Should(Succeed())
			Ω(os.WriteFile(filepath.Join(dir, "suite_test.go"), []byte("package x_test\n\nfunc TestX(t *testing.T) {\n\tRunSpecs(t, \"x\"\n}\n"), 0666)).Should(Succeed())
			Ω(internal.FindGoTestEntrypoint(dir, types.GoFlagsConfig{})).Should(Equal(""))
		})

		It("returns unknown when the go command cannot list the package", func() {
			dir := GinkgoT().TempDir()
			Ω(os.WriteFile(filepath.Join(dir, "suite_test.go"), []byte("package x_test\n\nfunc TestX(t *testing.T) {}\n"), 0666)).Should(Succeed())
			Ω(internal.FindGoTestEntrypoint(dir, types.GoFlagsConfig{})).Should(Equal(""))
		})
	})

	Describe("LDFlagsWithEntrypointStamp", func() {
		const stamp = "github.com/onsi/ginkgo/v2/internal.SuiteEntrypoint=ginkgo-suite-entrypoint[TestEntry]"
		noGoFlags := func() bool { return false }
		goFlagsWithLDFlags := func() bool { return true }

		It("appends the stamp to the default -w -s", func() {
			Ω(internal.LDFlagsWithEntrypointStamp(types.GoFlagsConfig{}, false, stamp, noGoFlags)).Should(Equal("-w -s -X " + stamp))
		})

		It("appends the stamp to user supplied flags", func() {
			Ω(internal.LDFlagsWithEntrypointStamp(types.GoFlagsConfig{LDFlags: "-X a=b"}, false, stamp, noGoFlags)).Should(Equal("-X a=b -X " + stamp))
		})

		It("is the stamp alone when symbols are needed or preserved", func() {
			Ω(internal.LDFlagsWithEntrypointStamp(types.GoFlagsConfig{}, true, stamp, noGoFlags)).Should(Equal("-X " + stamp))
			Ω(internal.LDFlagsWithEntrypointStamp(types.GoFlagsConfig{CPUProfile: "cpu.out"}, false, stamp, noGoFlags)).Should(Equal("-X " + stamp))
		})

		It("leaves the pattern=args form untouched", func() {
			Ω(internal.LDFlagsWithEntrypointStamp(types.GoFlagsConfig{LDFlags: "all=-X a=b"}, false, stamp, noGoFlags)).Should(Equal("all=-X a=b"))
		})

		It("adds no flags of its own when GOFLAGS sets -ldflags and nothing else would be passed", func() {
			Ω(internal.LDFlagsWithEntrypointStamp(types.GoFlagsConfig{}, true, stamp, goFlagsWithLDFlags)).Should(Equal(""))
			Ω(internal.LDFlagsWithEntrypointStamp(types.GoFlagsConfig{CPUProfile: "cpu.out"}, false, stamp, goFlagsWithLDFlags)).Should(Equal(""))
		})

		It("still stamps when -ldflags is passed anyway", func() {
			Ω(internal.LDFlagsWithEntrypointStamp(types.GoFlagsConfig{}, false, stamp, goFlagsWithLDFlags)).Should(Equal("-w -s -X " + stamp))
			Ω(internal.LDFlagsWithEntrypointStamp(types.GoFlagsConfig{LDFlags: "-X a=b"}, true, stamp, goFlagsWithLDFlags)).Should(Equal("-X a=b -X " + stamp))
		})

		DescribeTable("agrees with GenerateGoTestCompileArgs about the default -w -s",
			func(config types.GoFlagsConfig, preserveSymbols bool) {
				ldflags := func(config types.GoFlagsConfig) string {
					args, err := types.GenerateGoTestCompileArgs(config, "./", "..", preserveSymbols)
					Ω(err).ShouldNot(HaveOccurred())
					for _, arg := range args {
						if strings.HasPrefix(arg, "--ldflags=") {
							return strings.TrimPrefix(arg, "--ldflags=")
						}
					}
					return ""
				}
				merged := config
				merged.LDFlags = internal.LDFlagsWithEntrypointStamp(config, preserveSymbols, stamp, noGoFlags)
				Ω(strings.TrimSpace(strings.Replace(ldflags(merged), "-X "+stamp, "", 1))).Should(Equal(ldflags(config)))
			},
			Entry("no symbols needed", types.GoFlagsConfig{}, false),
			Entry("symbols preserved", types.GoFlagsConfig{}, true),
			Entry("a profile needs symbols", types.GoFlagsConfig{CPUProfile: "cpu.out"}, false),
			Entry("user ldflags", types.GoFlagsConfig{LDFlags: "-X a=b"}, false),
			Entry("user ldflags with symbols preserved", types.GoFlagsConfig{LDFlags: "-X a=b"}, true),
			Entry("user pattern ldflags", types.GoFlagsConfig{LDFlags: "all=-X a=b"}, false),
		)

		It("does not consult GOFLAGS unless it matters", func() {
			consulted := false
			Ω(internal.LDFlagsWithEntrypointStamp(types.GoFlagsConfig{}, false, stamp, func() bool { consulted = true; return true })).ShouldNot(BeEmpty())
			Ω(consulted).Should(BeFalse())
		})
	})

	Describe("FindGoTestEntrypointInBinary", func() {
		var dir string
		write := func(content string) string {
			path := filepath.Join(dir, "suite.test")
			Ω(os.WriteFile(path, []byte(content), 0777)).Should(Succeed())
			return path
		}

		BeforeEach(func() {
			dir = GinkgoT().TempDir()
		})

		It("finds a single stamp", func() {
			Ω(internal.FindGoTestEntrypointInBinary(write("\x00\x01junk" + "ginkgo-suite-entrypoint[TestEntry]" + "\x00more junk"))).Should(Equal("TestEntry"))
		})

		It("accepts the same stamp appearing more than once", func() {
			Ω(internal.FindGoTestEntrypointInBinary(write("ginkgo-suite-entrypoint[TestEntry]\x00ginkgo-suite-entrypoint[TestEntry]"))).Should(Equal("TestEntry"))
		})

		It("returns unknown when there is no stamp", func() {
			Ω(internal.FindGoTestEntrypointInBinary(write("just some bytes ginkgo-suite-entrypoint"))).Should(Equal(""))
		})

		It("returns unknown when there are several distinct stamps", func() {
			Ω(internal.FindGoTestEntrypointInBinary(write("ginkgo-suite-entrypoint[TestA]\x00ginkgo-suite-entrypoint[TestB]"))).Should(Equal(""))
		})

		It("returns unknown when any stamp is malformed", func() {
			Ω(internal.FindGoTestEntrypointInBinary(write("ginkgo-suite-entrypoint[]"))).Should(Equal(""))
			Ω(internal.FindGoTestEntrypointInBinary(write("ginkgo-suite-entrypoint[TestEntry"))).Should(Equal(""))
			Ω(internal.FindGoTestEntrypointInBinary(write("ginkgo-suite-entrypoint[Test Entry]"))).Should(Equal(""))
			Ω(internal.FindGoTestEntrypointInBinary(write("ginkgo-suite-entrypoint[Testfoo]"))).Should(Equal(""))
			Ω(internal.FindGoTestEntrypointInBinary(write("ginkgo-suite-entrypoint[NotATest]"))).Should(Equal(""))
			Ω(internal.FindGoTestEntrypointInBinary(write("ginkgo-suite-entrypoint[TestMain]"))).Should(Equal(""))
			Ω(internal.FindGoTestEntrypointInBinary(write("ginkgo-suite-entrypoint[TestEntry]ginkgo-suite-entrypoint[Test-Bad]"))).Should(Equal(""))
		})

		It("returns unknown when the file cannot be read", func() {
			Ω(internal.FindGoTestEntrypointInBinary(filepath.Join(dir, "missing.test"))).Should(Equal(""))
		})
	})

	Describe("EntrypointLinkerStamp", func() {
		It("produces a -X definition the binary scan understands", func() {
			Ω(internal.EntrypointLinkerStamp("TestEntry")).Should(Equal("github.com/onsi/ginkgo/v2/internal.SuiteEntrypoint=ginkgo-suite-entrypoint[TestEntry]"))
		})
	})

	Describe("GoTestFilterArgs", func() {
		It("filters to the entrypoint", func() {
			Ω(internal.GoTestFilterArgs("TestEntry", nil)).Should(Equal([]string{"--test.run=^TestEntry$"}))
			Ω(internal.GoTestFilterArgs("TestEntry", []string{"--ginkgo.v", "-test.v"})).Should(Equal([]string{"--test.run=^TestEntry$"}))
		})

		It("does not filter when the entrypoint is unknown", func() {
			Ω(internal.GoTestFilterArgs("", nil)).Should(BeEmpty())
		})

		DescribeTable("does not filter when the user is selecting Go tests themselves",
			func(args ...string) {
				Ω(internal.GoTestFilterArgs("TestEntry", args)).Should(BeEmpty())
			},
			Entry("-test.run=", "-test.run=Foo"),
			Entry("--test.run=", "--test.run=Foo"),
			Entry("-test.run value", "-test.run", "Foo"),
			Entry("--test.skip=", "--test.skip=Foo"),
			Entry("-test.skip value", "-test.skip", "Foo"),
			Entry("--test.bench=", "--test.bench=."),
			Entry("-test.bench value", "-test.bench", "."),
			Entry("--test.fuzz=", "--test.fuzz=FuzzFoo"),
			Entry("-test.fuzz value", "-test.fuzz", "FuzzFoo"),
			Entry("among other args", "--ginkgo.v", "--test.run=Foo", "--other"),
		)

		It("does not filter when the escape hatch is set", func() {
			GinkgoT().Setenv("GINKGO_RUN_GO_TESTS_ON_ALL_PROCS", "1")
			Ω(internal.GoTestFilterArgs("TestEntry", nil)).Should(BeEmpty())
		})

		It("filters when the escape hatch is set to the empty string", func() {
			GinkgoT().Setenv("GINKGO_RUN_GO_TESTS_ON_ALL_PROCS", "")
			Ω(internal.GoTestFilterArgs("TestEntry", nil)).Should(Equal([]string{"--test.run=^TestEntry$"}))
		})
	})
})
