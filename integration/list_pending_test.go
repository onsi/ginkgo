package integration_test

import (
	"os"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"
)

var _ = Describe("Listing pending specs", func() {
	var (
		rootSpecs = []string{
			"pending_test.go:6: checkout pay later",
			"pending_test.go:7: checkout pay €12",
			"pending_test.go:11: checkout without a payment provider show a message",
		}
		nestSpecs = []string{
			"nest/top_test.go:5: is directly in nest",
			"nest/deeper/deeper_test.go:5: is below nest",
		}
		sharedSpecs = []string{
			"shared/graceful.go:7: graceful shutdown drains connections",
			"shared/graceful.go:10: graceful shutdown signals SIGUSR1",
		}
		subSpecs = []string{
			"sub/line_test.go:6: uses the physical source position",
			"sub/pending_test.go:10: shipping uses the imported decorator",
			"sub/pending_test.go:12: shipping rates weekend price",
			"sub/subtree_test.go:6: tax disabled account calculates",
			"sub/subtree_test.go:7: tax disabled account has no filing",
			"sub/subtree_test.go:7: tax active account has no filing",
		}
		variantSpecs = []string{
			"variants/variants_test.go:10: disabled container is inside",
			"variants/variants_test.go:14: variants x spec",
			"variants/variants_test.go:15: variants x specify",
			"variants/variants_test.go:16: variants p specify",
			"variants/variants_test.go:18: variants x when is nested",
			"variants/variants_test.go:21: variants p table first",
			"variants/variants_test.go:22: variants p table second",
			"variants/variants_test.go:25: variants x table only",
			"variants/variants_test.go:28: variants mixed table x entry",
		}
	)

	// lines expects the listing of the given specs, in order, with platform-specific path separators.
	lines := func(specs ...[]string) string {
		var out []string
		for _, group := range specs {
			out = append(out, group...)
		}
		return filepath.FromSlash(strings.Join(out, "\n") + "\n")
	}

	BeforeEach(func() {
		fm.MountFixture("list_pending")
	})

	It("lists source locations and descriptions without compiling the suite", func() {
		session := startGinkgo(fm.PathTo("list_pending"), "list-pending", "./...")
		Eventually(session).Should(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(Equal(lines(rootSpecs, nestSpecs, sharedSpecs, subSpecs, variantSpecs)))
	})

	It("lists specs declared in plain Go files of packages that are not test suites", func() {
		session := startGinkgo(fm.PathTo("list_pending"), "list-pending", "shared")
		Eventually(session).Should(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(Equal(lines(sharedSpecs)))
	})

	It("recognizes the pending variants and ignores look-alike packages", func() {
		session := startGinkgo(fm.PathTo("list_pending"), "list-pending", "variants")
		Eventually(session).Should(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(Equal(lines(variantSpecs)))
		Expect(session.Out).NotTo(gbytes.Say("another package"))
	})

	It("scans only the given directories unless asked to recurse", func() {
		session := startGinkgo(fm.PathTo("list_pending"), "list-pending")
		Eventually(session).Should(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(Equal(lines(rootSpecs)))

		session = startGinkgo(fm.PathTo("list_pending"), "list-pending", "sub", "shared", "sub")
		Eventually(session).Should(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(Equal(lines(subSpecs, sharedSpecs)))
	})

	It("lists each file once however a directory is reached", func() {
		for args, expected := range map[string]string{
			"nest nest/...":  lines(nestSpecs),
			"nest/... nest":  lines(nestSpecs),
			"nest ./... sub": lines(nestSpecs[:1], rootSpecs, nestSpecs[1:], sharedSpecs, subSpecs, variantSpecs),
		} {
			session := startGinkgo(fm.PathTo("list_pending"), append([]string{"list-pending"}, strings.Fields(args)...)...)
			Eventually(session).Should(gexec.Exit(0))
			Expect(string(session.Out.Contents())).To(Equal(expected), args)
		}
	})

	It("honors --skip-package when recursing", func() {
		session := startGinkgo(fm.PathTo("list_pending"), "list-pending", "-r", "--skip-package=sub,variants")
		Eventually(session).Should(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(Equal(lines(rootSpecs, nestSpecs, sharedSpecs)))
	})

	It("trims --skip-package entries and ignores empty ones", func() {
		session := startGinkgo(fm.PathTo("list_pending"), "list-pending", "-r", "--skip-package= sub, variants,")
		Eventually(session).Should(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(Equal(lines(rootSpecs, nestSpecs, sharedSpecs)))
	})

	It("skips vendor, testdata and directories the go tool ignores when recursing", func() {
		session := startGinkgo(fm.PathTo("list_pending"), "list-pending", "-r")
		Eventually(session).Should(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(Equal(lines(rootSpecs, nestSpecs, sharedSpecs, subSpecs, variantSpecs)))
	})

	It("honors --tags", func() {
		session := startGinkgo(fm.PathTo("list_pending"), "list-pending")
		Eventually(session).Should(gexec.Exit(0))
		Expect(session.Out).NotTo(gbytes.Say("needs a cluster"))

		session = startGinkgo(fm.PathTo("list_pending"), "list-pending", "--tags=e2e")
		Eventually(session).Should(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(Equal(lines(rootSpecs, []string{"tagged_test.go:8: end to end needs a cluster"})))
	})

	It("honors -tags in GOFLAGS unless --tags is given", func() {
		command := func(args ...string) *gexec.Session {
			cmd := ginkgoCommand(fm.PathTo("list_pending"), append([]string{"list-pending"}, args...)...)
			cmd.Env = append(os.Environ(), "GOFLAGS=-tags=e2e")
			session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
			Expect(err).NotTo(HaveOccurred())
			return session
		}
		session := command()
		Eventually(session).Should(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(Equal(lines(rootSpecs, []string{"tagged_test.go:8: end to end needs a cluster"})))

		session = command("--tags=other")
		Eventually(session).Should(gexec.Exit(0))
		Expect(string(session.Out.Contents())).To(Equal(lines(rootSpecs)))
	})

	It("succeeds with no output for a package without pending specs", func() {
		session := startGinkgo(fm.PathTo("list_pending"), "list-pending", "plain")
		Eventually(session).Should(gexec.Exit(0))
		Expect(session.Out.Contents()).To(BeEmpty())
	})

	It("fails when there are no Go files to scan", func() {
		session := startGinkgo(fm.PathTo("list_pending"), "list-pending", "nogo")
		Eventually(session).Should(gexec.Exit(1))
		Expect(session.Err).To(gbytes.Say("Found no Go files"))
	})

	It("says when --skip-package excluded everything", func() {
		session := startGinkgo(fm.PathTo("list_pending"), "list-pending", "-r", "--skip-package=.")
		Eventually(session).Should(gexec.Exit(1))
		Expect(session.Err).To(gbytes.Say("excluded by --skip-package"))
	})

	It("fails when a directory cannot be read", func() {
		session := startGinkgo(fm.PathTo("list_pending"), "list-pending", "missing")
		Eventually(session).Should(gexec.Exit(1))
		Expect(session.Err).To(gbytes.Say("Failed to scan missing"))
	})

	It("describes its static analysis limitations in help", func() {
		session := startGinkgo(fm.PathTo("list_pending"), "help", "list-pending")
		Eventually(session).Should(gexec.Exit(0))
		Expect(session.Out).To(gbytes.Say(`dynamically\s+generated\s+specs`))
		Expect(session.Out).To(gbytes.Say(`Skip\(\)\s+made\s+at\s+runtime`))
		Expect(session.Out).To(gbytes.Say(`not\s+a\s+string\s+literal\s+as\s+"undefined"`))
		Expect(session.Out).To(gbytes.Say(`--tags`))
		Expect(session.Out).To(gbytes.Say(`GOFLAGS`))
	})

	Context("when a file cannot be parsed", func() {
		BeforeEach(func() {
			fm.MountFixture("list_pending_broken")
		})

		It("reports the file, lists everything else, and exits non-zero", func() {
			session := startGinkgo(fm.PathTo("list_pending_broken"), "list-pending")
			Eventually(session).Should(gexec.Exit(1))
			Expect(string(session.Out.Contents())).To(Equal("ok_test.go:5: is listed despite its neighbors\n"))
			Expect(session.Err).To(gbytes.Say("Failed to scan broken_test.go"))
			Expect(session.Err).NotTo(gbytes.Say("unrelated.go"))
		})
	})
})
