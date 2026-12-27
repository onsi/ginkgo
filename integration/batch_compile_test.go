package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"
)

var _ = Describe("Compiling suites in batches", Label("build"), func() {
	runWithBatching := func(batch string, dir string, args ...string) *gexec.Session {
		cmd := ginkgoCommand(dir, args...)
		cmd.Env = append(cmd.Env, "GINKGO_COMPILE_BATCH="+batch)
		session := startFixture(cmd)
		// a batch compiles several suites at once, which can take more than the default 30s on a loaded machine
		Eventually(session).WithTimeout(2 * time.Minute).Should(gexec.Exit())
		return session
	}
	run := func(dir string, args ...string) *gexec.Session {
		return runWithBatching("", dir, args...)
	}
	failedToCompile := func(output string, pkg string) string {
		header := "Failed to compile " + pkg + ":\n\n"
		start := strings.Index(output, header)
		Ω(start).ShouldNot(Equal(-1), output)
		end := strings.Index(output[start+len(header):], "\n\n")
		Ω(end).ShouldNot(Equal(-1), output)
		return output[start : start+len(header)+end+1]
	}
	stamps := regexp.MustCompile(`ginkgo-suite-entrypoint\[([A-Za-z0-9_]+)\]`)
	distinctStamps := func(path string) []string {
		content, err := os.ReadFile(path)
		Ω(err).ShouldNot(HaveOccurred())
		found := map[string]bool{}
		for _, match := range stamps.FindAllSubmatch(content, -1) {
			found[string(match[1])] = true
		}
		names := []string{}
		for name := range found {
			names = append(names, name)
		}
		return names
	}
	BeforeEach(func() {
		fm.MountFixture("batch_compile")
	})

	It("compiles and runs every suite, including those whose test binaries share a name", func() {
		session := run(fm.PathTo("batch_compile"), "-r", "--no-color", "--compilers=2")
		Ω(session).Should(gexec.Exit(0))
		output := string(session.Out.Contents())
		for _, suite := range []string{"Alpha Suite", "Beta Suite", "OneInternal Suite", "TwoInternal Suite", "UpperKappa Suite", "LowerKappa Suite"} {
			Ω(output).Should(ContainSubstring(suite))
		}
		Ω(output).Should(ContainSubstring("Ginkgo ran 7 suites"))
		Ω(output).Should(ContainSubstring("Test Suite Passed"))
		Ω(fm.ListDir("batch_compile", "one", "internal")).ShouldNot(ContainElement("internal.test"))
	})

	It("compiles the first suite alone and the rest in one go test -c per collision-free batch, and compiles each suite alone with GINKGO_COMPILE_BATCH=0", func() {
		invocations := useGoOnPath("batch_compile")

		Ω(run(fm.PathTo("batch_compile"), "-r", "--compilers=2")).Should(gexec.Exit(0))
		lines := compilations(invocations)
		Ω(lines).Should(HaveLen(3))
		Ω(lines[0]).Should(HavePrefix("test -c ./ "))
		pkg := func(name string) string {
			return "./" + filepath.ToSlash(filepath.Join("integration", fm.PathTo("batch_compile", name)))
		}
		Ω(lines[1:]).Should(ConsistOf(
			HaveSuffix(" "+strings.Join([]string{pkg("beta"), pkg("cases/Kappa"), pkg("one/internal"), pkg("plain")}, " ")),
			HaveSuffix(" "+pkg("cases/more/kappa")+" "+pkg("two/internal")),
		))
		Ω(os.Remove(invocations)).Should(Succeed())

		Ω(runWithBatching("0", fm.PathTo("batch_compile"), "-r", "--compilers=2")).Should(gexec.Exit(0))
		lines = compilations(invocations)
		Ω(lines).Should(HaveLen(7))
		for _, line := range lines {
			Ω(line).Should(MatchRegexp(`^test -c \./ .*--o=\S+\.test$`))
		}
	})

	It("reports a suite that fails to compile exactly as when it is compiled alone, and runs the others with --keep-going", func() {
		fm.WriteFile("batch_compile", "beta/zz_broken_test.go", "package beta_test\n\nvar x int = \"nope\"\n")
		expected := "Failed to compile beta:\n\n" +
			"# " + fm.PackageNameFor("batch_compile/beta_test") + " [" + fm.PackageNameFor("batch_compile/beta.test") + "]\n" +
			"./zz_broken_test.go:3:13: cannot use \"nope\" (untyped string constant) as int value in variable declaration\n"

		batched := run(fm.PathTo("batch_compile"), "-r", "--keep-going", "--no-color", "--compilers=2")
		Ω(batched).Should(gexec.Exit(1))
		output := string(batched.Out.Contents())
		Ω(failedToCompile(output, "beta")).Should(Equal(expected))
		Ω(strings.Count(output, "Failed to compile")).Should(Equal(1))
		Ω(output).Should(ContainSubstring("Alpha Suite"))
		Ω(output).Should(ContainSubstring("TwoInternal Suite"))
		Ω(output).Should(MatchRegexp(`There were failures detected in the following suites:\n\s+beta \./beta \[Compilation failure\]\n\nTest Suite Failed`))

		alone := runWithBatching("0", fm.PathTo("batch_compile"), "-r", "--keep-going", "--no-color", "--compilers=2")
		Ω(alone).Should(gexec.Exit(1))
		Ω(failedToCompile(string(alone.Out.Contents()), "beta")).Should(Equal(expected))
	})

	It("reports a broken shared dependency once for every suite that imports it, as when each is compiled alone", func() {
		fm.WriteFile("batch_compile", "lib/zz_broken.go", "package lib\n\nvar x int = \"nope\"\n")

		batched := run(fm.PathTo("batch_compile"), "-r", "--keep-going", "--no-color", "--compilers=2")
		Ω(batched).Should(gexec.Exit(1))
		alone := runWithBatching("0", fm.PathTo("batch_compile"), "-r", "--keep-going", "--no-color", "--compilers=2")
		Ω(alone).Should(gexec.Exit(1))

		batchedOutput, aloneOutput := string(batched.Out.Contents()), string(alone.Out.Contents())
		Ω(strings.Count(batchedOutput, "Failed to compile")).Should(Equal(2))
		Ω(strings.Count(aloneOutput, "Failed to compile")).Should(Equal(2))
		for _, pkg := range []string{"alpha", "beta"} {
			Ω(failedToCompile(batchedOutput, pkg)).Should(Equal(failedToCompile(aloneOutput, pkg)))
			Ω(failedToCompile(batchedOutput, pkg)).Should(ContainSubstring("../lib/zz_broken.go:3:13: cannot use"))
		}
	})

	It("applies every --gcflags to the packages its pattern matches, the last match winning", func() {
		pkg := func(name string) string { return fm.PackageNameFor("batch_compile/" + name) }
		decisions := func(args ...string) string {
			session := run(fm.PathTo("batch_compile"), append(append([]string{"build"}, args...), "./alpha", "./beta")...)
			Ω(session).Should(gexec.Exit(0))
			return string(session.Out.Contents()) + string(session.Err.Contents())
		}
		const inLib, inBeta = "lib.go:3:6: can inline Answer", "beta_suite_test.go:10:15: leaking param: t"

		output := decisions("--gcflags="+pkg("lib")+"=-m", "--gcflags="+pkg("beta")+"=-m")
		Ω(output).Should(ContainSubstring(inLib))
		Ω(output).Should(ContainSubstring(inBeta))

		output = decisions("--gcflags="+pkg("...")+"=-m", "--gcflags="+pkg("lib")+"=")
		Ω(output).ShouldNot(ContainSubstring(inLib))
		Ω(output).Should(ContainSubstring(inBeta))
	})

	It("builds binaries with exactly one entrypoint stamp each, which run precompiled", func() {
		session := run(fm.PathTo("batch_compile"), "build", "-r", "--compilers=2")
		Ω(session).Should(gexec.Exit(0))
		binaries := map[string]string{
			"alpha/alpha.test":            "TestAlpha",
			"beta/beta.test":              "TestBeta",
			"one/internal/internal.test":  "TestOneInternal",
			"two/internal/internal.test":  "TestTwoInternal",
			"cases/Kappa/Kappa.test":      "TestUpperKappa",
			"cases/more/kappa/kappa.test": "TestLowerKappa",
		}
		for binary, entrypoint := range binaries {
			Ω(session.Out).Should(gbytes.Say("Compiled"))
			Ω(distinctStamps(fm.PathTo("batch_compile", binary))).Should(Equal([]string{entrypoint}), binary)
		}
		Ω(fm.PathTo("batch_compile", "plain", "plain.test")).Should(BeAnExistingFile())

		precompiled := run(fm.PathTo("batch_compile"), "--procs=2", "--no-color", "./one/internal/internal.test", "./two/internal/internal.test", "./alpha/alpha.test")
		Ω(precompiled).Should(gexec.Exit(0))
		Ω(precompiled.Out).Should(gbytes.Say("OneInternal Suite"))
		Ω(precompiled.Out).Should(gbytes.Say("TwoInternal Suite"))
		Ω(precompiled.Out).Should(gbytes.Say("Alpha Suite"))
		Ω(precompiled.Out).Should(gbytes.Say("Ginkgo ran 3 suites"))
	})

	It("runs precompiled test binaries alongside packages it compiles", func() {
		Ω(run(fm.PathTo("batch_compile"), "build", "./alpha")).Should(gexec.Exit(0))
		session := run(fm.PathTo("batch_compile"), "--no-color", "--compilers=2", "./alpha/alpha.test", "./beta", "./one/internal", "./two/internal", "./plain")
		Ω(session).Should(gexec.Exit(0))
		output := string(session.Out.Contents())
		for _, suite := range []string{"Alpha Suite", "Beta Suite", "OneInternal Suite", "TwoInternal Suite"} {
			Ω(output).Should(ContainSubstring(suite))
		}
		Ω(output).Should(ContainSubstring("Ginkgo ran 5 suites"))
		Ω(fm.PathTo("batch_compile", "alpha", "alpha.test")).Should(BeAnExistingFile())
		Ω(fm.PathTo("batch_compile", "beta", "beta.test")).ShouldNot(BeAnExistingFile())
	})

	It("compiles each suite alone with ginkgo build -o", func() {
		invocations := useGoOnPath("batch_compile")
		Ω(os.Mkdir(fm.PathTo("batch_compile", "out"), 0o777)).Should(Succeed())
		session := run(fm.PathTo("batch_compile"), "build", "-o", "out", "./alpha", "./beta", "./plain")
		Ω(session).Should(gexec.Exit(0))
		Ω(session.Out).Should(gbytes.Say("Compiled out/alpha.test"))
		Ω(session.Out).Should(gbytes.Say("Compiled out/beta.test"))
		Ω(session.Out).Should(gbytes.Say("Compiled out/plain.test"))
		Ω(fm.ListDir("batch_compile", "out")).Should(ConsistOf("alpha.test", "beta.test", "plain.test"))
		Ω(compilations(invocations)).Should(And(HaveLen(3), HaveEach(HavePrefix("test -c ./ "))))
	})

	It("compiles each suite alone with GINKGO_GOBINARY, which may only handle one package", func() {
		wrapper, invocations := buildCustomGo("batch_compile", "custom-go")
		GinkgoT().Setenv("GINKGO_GOBINARY", wrapper)
		Ω(run(fm.PathTo("batch_compile"), "-r", "--compilers=2")).Should(gexec.Exit(0))
		lines := compilations(invocations)
		Ω(lines).Should(HaveLen(7))
		for _, line := range lines {
			Ω(line).Should(HavePrefix("test -c ./ "))
			Ω(packagesNamed(line)).Should(Equal(1), line)
		}
	})

	DescribeTable("computes the same coverage as when each suite is compiled alone", func(coverPkg func() string) {
		fm.MountFixture("combined_coverage")
		coverage := regexp.MustCompile(`(?m)^.*coverage: .*$`)
		lines := func(batch string) []string {
			session := runWithBatching(batch, fm.PathTo("combined_coverage"), "-r", "--no-color", "--cover", "--coverpkg="+coverPkg(), "--compilers=2")
			Ω(session).Should(gexec.Exit(0))
			return coverage.FindAllString(string(session.Out.Contents()), -1)
		}
		batched := lines("")
		Ω(batched).Should(HaveLen(4))
		Ω(batched[3]).Should(Equal("composite coverage: 83.3% of statements"))
		Ω(batched).Should(Equal(lines("0")))
	},
		Entry("with an import path pattern", func() string { return fm.PackageNameFor("combined_coverage/...") }),
		Entry("with a relative pattern", func() string { return "./..." }),
	)

	It("leaves a file that is not a test binary where the binary would go, as go test -c does", func() {
		fm.WriteFile("batch_compile", "beta/beta.test", "keep me\n")
		batched := run(fm.PathTo("batch_compile"), "-r", "--keep-going", "--no-color", "--compilers=2")
		Ω(batched).Should(gexec.Exit(1))
		Ω(fm.ContentOf("batch_compile", "beta/beta.test")).Should(Equal("keep me\n"))
		alone := runWithBatching("0", fm.PathTo("batch_compile"), "-r", "--keep-going", "--no-color", "--compilers=2")
		Ω(alone).Should(gexec.Exit(1))
		Ω(fm.ContentOf("batch_compile", "beta/beta.test")).Should(Equal("keep me\n"))

		message := failedToCompile(string(batched.Out.Contents()), "beta")
		Ω(message).Should(ContainSubstring("already exists and is not an object file"))
		Ω(message).Should(Equal(failedToCompile(string(alone.Out.Contents()), "beta")))
		Ω(strings.Count(string(batched.Out.Contents()), "Failed to compile")).Should(Equal(1))
	})

	It("applies a relative -ldflags pattern to the suite it names in its own directory", func() {
		GinkgoT().Setenv("BATCH_FIXTURE_VALUE", "set")
		ldflags := "--ldflags=.=-X " + fm.PackageNameFor("batch_compile/beta") + ".Value=set"
		Ω(run(fm.PathTo("batch_compile"), "-r", "--no-color", "--compilers=2", ldflags)).Should(gexec.Exit(0))
		Ω(runWithBatching("0", fm.PathTo("batch_compile"), "-r", "--no-color", "--compilers=2", ldflags)).Should(gexec.Exit(0))
	})

	DescribeTable("compiles a suite alone when it sees a different go.work than its module root", func(goWork string) {
		fm.MountFixture("batch_nested_work")
		GinkgoT().Setenv("GOWORK", goWork)
		invocations := useGoOnPath("batch_nested_work")
		session := run(fm.PathTo("batch_nested_work"), "-r", "--no-color", "--compilers=2")
		Ω(session).Should(gexec.Exit(0))
		Ω(session.Out).Should(gbytes.Say("Ginkgo ran 5 suites"))
		lines := compilations(invocations)
		Ω(lines).Should(HaveLen(4))
		Ω(lines).Should(ContainElement(HaveSuffix(" ./b ./c")))
		Ω(lines).Should(HaveEach(Or(HavePrefix("test -c ./ "), HaveSuffix(" ./b ./c"))))
	},
		Entry("with GOWORK unset", ""),
		Entry("with GOWORK=auto", "auto"),
	)

	It("compiles each suite alone with an -overlay, even an absolute one, since go resolves its replacements in the directory it runs in", func() {
		fm.WriteFile("batch_compile", "value.replacement", "package beta\n\nvar Value = \"overlaid\"\n")
		fm.WriteFile("batch_compile", "overlay.json", `{"Replace": {"../beta/value.go": "`+fm.AbsPathTo("batch_compile", "value.replacement")+`"}}`)
		GinkgoT().Setenv("GOFLAGS", goFlags()+" '-overlay="+fm.AbsPathTo("batch_compile", "overlay.json")+"'")
		GinkgoT().Setenv("BATCH_FIXTURE_VALUE", "overlaid")
		invocations := useGoOnPath("batch_compile")
		session := run(fm.PathTo("batch_compile"), "--no-color", "--compilers=2", "./alpha", "./beta", "./plain")
		Ω(session).Should(gexec.Exit(0))
		Ω(session.Out).Should(gbytes.Say("Ginkgo ran 3 suites"))
		Ω(compilations(invocations)).Should(And(HaveLen(3), HaveEach(HavePrefix("test -c ./ "))))
	})

	It("compiles the suites of a go.work workspace in each module's root", func() {
		fm.MountFixture("batch_workspace")
		invocations := useGoOnPath("batch_workspace")
		session := run(fm.PathTo("batch_workspace"), "-r", "--no-color", "--compilers=2")
		Ω(session).Should(gexec.Exit(0))
		Ω(session.Out).Should(gbytes.Say("Ginkgo ran 4 suites"))
		Ω(compilations(invocations)).Should(ContainElement(HaveSuffix(" ./b ./c")))
		Ω(filepath.Join(fm.PathTo("batch_workspace"), "moda", "b", "b.test")).ShouldNot(BeAnExistingFile())
	})
})

func buildCustomGo(pkg string, name string) (string, string) {
	wrapper := fm.AbsPathTo(pkg, "bin", name)
	output, err := exec.Command("go", "build", "-o", wrapper, "./_fixtures/custom_go_fixture").CombinedOutput()
	Ω(err).ShouldNot(HaveOccurred(), string(output))
	invocations := fm.AbsPathTo(pkg, "invocations")
	GinkgoT().Setenv("CUSTOM_GO_INVOCATIONS", invocations)
	return wrapper, invocations
}
func useGoOnPath(pkg string) string {
	realGo, err := exec.LookPath("go")
	Ω(err).ShouldNot(HaveOccurred())
	name := "go"
	if runtime.GOOS == "windows" {
		name = "go.exe"
	}
	wrapper, invocations := buildCustomGo(pkg, name)
	GinkgoT().Setenv("CUSTOM_GO_REAL", realGo)
	GinkgoT().Setenv("PATH", filepath.Dir(wrapper)+string(os.PathListSeparator)+os.Getenv("PATH"))
	return invocations
}
func compilations(invocations string) []string {
	content, err := os.ReadFile(invocations)
	Ω(err).ShouldNot(HaveOccurred())
	lines := []string{}
	for _, line := range strings.Split(string(content), "\n") {
		if strings.HasPrefix(line, "test -c ") {
			lines = append(lines, line)
		}
	}
	return lines
}
func packagesNamed(line string) int {
	n := 0
	for _, arg := range strings.Fields(line) {
		if strings.HasPrefix(arg, "./") {
			n++
		}
	}
	return n
}
