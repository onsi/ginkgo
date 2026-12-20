package integration_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// GINKGO_GOLDEN_REF names a commit whose CLI these specs compare the default path with.  They are skipped without it,
// since the default path's output may rightly change from one commit to the next.
var _ = Describe("The default path, against an earlier commit's CLI", Label("golden"), func() {
	var referenceGinkgo string

	BeforeEach(func() {
		ref := os.Getenv("GINKGO_GOLDEN_REF")
		if ref == "" {
			Skip("set GINKGO_GOLDEN_REF to a commit to compare a run without -plan with that commit's CLI")
		}
		referenceGinkgo = buildReferenceGinkgo(ref)
		fm.MountFixture("plan")
	})

	masked := func(output []byte) string {
		out := string(output)
		for _, pattern := range []string{`\d+(\.\d+)? seconds`, `Random Seed: \d+`, `\[\d{10}\]`, `@ \d\d/\d\d/\d\d \d\d:\d\d:\d\d\.\d+`, `[\d.hm]*[\d.]+(µs|ms|s)\b`} {
			out = regexp.MustCompile(pattern).ReplaceAllString(out, "<>")
		}
		return out
	}

	type result struct {
		Stdout, Stderr string
		ExitCode       int
	}
	runWith := func(binary string, env []string, args ...string) result {
		GinkgoHelper()
		cmd := ginkgoCommand(fm.PathTo("plan"), args...)
		cmd.Path, cmd.Args[0] = binary, binary
		cmd.Env = append(cmd.Env, env...)
		session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
		Ω(err).ShouldNot(HaveOccurred())
		Eventually(session, 5*time.Minute).Should(gexec.Exit())
		return result{Stdout: masked(session.Out.Contents()), Stderr: masked(session.Err.Contents()), ExitCode: session.ExitCode()}
	}

	DescribeTable("prints exactly what the earlier CLI printed, and exits with the same code",
		func(brokenPackage string, env []string, args ...string) {
			if brokenPackage != "" {
				fm.WriteFile("plan", filepath.Join(brokenPackage, "broken_test.go"), "package broken_test\n\nthis does not compile\n")
			}
			args = append([]string{"--seed=1"}, args...)
			reference := runWith(referenceGinkgo, env, args...)
			current := runWith(pathToGinkgo, env, args...)
			Ω(current).Should(Equal(reference))
			Ω(current.Stdout).ShouldNot(BeEmpty())
		},
		Entry("a serial suite", "", nil, "./alpha"),
		Entry("a verbose serial suite", "", nil, "-v", "./alpha"),
		Entry("a parallel suite", "", nil, "-p", "./alpha"),
		Entry("a failing suite", "", []string{"PROBE_ONE_FAIL=1"}, "./probes/one"),
		Entry("a failing parallel suite", "", []string{"PROBE_ONE_FAIL=1"}, "--procs=2", "./probes/one"),
		Entry("a compile failure", "probes/two", nil, "./probes/one", "./probes/two", "./probes/three"),
		Entry("--keep-going past failures", "probes/two", []string{"PROBE_ONE_FAIL=1"}, "--keep-going", "./probes/one", "./probes/two", "./probes/three"),
		Entry("several suites with -r", "", nil, "-r", "--skip-package=everyproc"),
		Entry("several parallel suites with -r and a failure", "", []string{"PROBE_THREE_FAIL=1"}, "-r", "-p", "--skip-package=everyproc"),
		Entry("several suites with -r and --keep-going", "", []string{"PROBE_THREE_FAIL=1"}, "-r", "--keep-going", "--skip-package=everyproc"),
	)
})

// buildReferenceGinkgo builds the CLI of ref once, into a directory named for the commit, and returns its path
func buildReferenceGinkgo(ref string) string {
	GinkgoHelper()
	sha, err := exec.Command("git", "rev-parse", "--verify", ref+"^{commit}").Output()
	Ω(err).ShouldNot(HaveOccurred(), "cannot find %s", ref)
	dir := filepath.Join(os.TempDir(), "ginkgo-golden-"+strings.TrimSpace(string(sha)))
	binary := filepath.Join(dir, "ginkgo")
	if _, err := os.Stat(binary); err == nil {
		return binary
	}
	src, err := os.MkdirTemp("", "ginkgo-golden-src-")
	Ω(err).ShouldNot(HaveOccurred())
	defer os.RemoveAll(src)
	archive := exec.Command("sh", "-c", `cd "$(git rev-parse --show-toplevel)" && git archive --format=tar "$1" | tar -x -C "$2"`, "sh", strings.TrimSpace(string(sha)), src)
	output, err := archive.CombinedOutput()
	Ω(err).ShouldNot(HaveOccurred(), string(output))
	Ω(os.MkdirAll(dir, 0o755)).Should(Succeed())
	partial := fmt.Sprintf("%s.%d", binary, GinkgoParallelProcess())
	build := exec.Command("go", "build", "-o", partial, "./ginkgo")
	build.Dir = src
	output, err = build.CombinedOutput()
	Ω(err).ShouldNot(HaveOccurred(), string(output))
	Ω(os.Rename(partial, binary)).Should(Succeed())
	return binary
}
