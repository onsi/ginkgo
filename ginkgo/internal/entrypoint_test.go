package internal_test

import (
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/ginkgo/internal"
	. "github.com/onsi/gomega"
)

var _ = Describe("Go test entrypoint detection", func() {
	Describe("FindGoTestEntrypoint", func() {
		fixture := func(name string) string {
			return filepath.Join("_testdata", "entrypoint", name)
		}

		DescribeTable("scanning the source of a suite",
			func(dir string, tags string, expected string) {
				Ω(internal.FindGoTestEntrypoint(fixture(dir), tags)).Should(Equal(expected))
			},
			Entry("a single Test calling RunSpecs", "single", "", "TestSingle"),
			Entry("several Tests, one calling RunSpecs via a dot-import", "dot_import_several", "", "TestSuite"),
			Entry("several Tests, one calling ginkgo.RunSpecs", "qualified", "", "TestQualified"),
			Entry("aliased ginkgo and testing imports", "alias", "", "TestAliased"),
			Entry("RunSpecs behind a helper with several Tests", "helper_several", "", ""),
			Entry("RunSpecs behind a helper with a single Test", "helper_single", "", "TestOnly"),
			Entry("RunSpecs behind a helper with a single Test and a TestMain", "helper_single_testmain", "", ""),
			Entry("two Tests calling RunSpecs", "two_runspecs", "", ""),
			Entry("a second RunSpecs Test excluded by a build tag", "tagged", "", "TestA"),
			Entry("a second RunSpecs Test included by a build tag", "tagged", "special", ""),
			Entry("a build tag among several, comma separated", "tagged", "foo,special", ""),
			Entry("a build tag among several, space separated", "tagged", "foo special", ""),
			Entry("a second RunSpecs Test excluded by a GOOS filename suffix", "goos_suffix", "", "TestA"),
			Entry("lowercase Testfoo is not a test", "lowercase", "", "TestEntry"),
			Entry("methods and funcs with the wrong signature are not tests", "not_tests", "", "TestEntry"),
			Entry("no Test funcs", "no_tests", "", ""),
			Entry("a directory that does not exist", "nope", "", ""),
		)

		It("returns unknown when a file does not parse", func() {
			dir := GinkgoT().TempDir()
			Ω(os.WriteFile(filepath.Join(dir, "suite_test.go"), []byte("package x_test\n\nfunc TestX(t *testing.T) {\n\tRunSpecs(t, \"x\"\n}\n"), 0666)).Should(Succeed())
			Ω(internal.FindGoTestEntrypoint(dir, "")).Should(Equal(""))
		})

		It("returns unknown when GOFLAGS may be supplying build tags", func() {
			GinkgoT().Setenv("GOFLAGS", "-tags=special")
			Ω(internal.FindGoTestEntrypoint(fixture("single"), "")).Should(Equal(""))
		})

		It("ignores GOFLAGS that have nothing to do with tags", func() {
			GinkgoT().Setenv("GOFLAGS", "-mod=mod")
			Ω(internal.FindGoTestEntrypoint(fixture("single"), "")).Should(Equal("TestSingle"))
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
