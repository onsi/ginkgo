package integration_test

import (
	"fmt"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"
)

var _ = Describe("Listing pending specs", func() {
	BeforeEach(func() {
		fm.MountFixture("list_pending")
	})

	It("lists source locations and descriptions without compiling the suite", func() {
		session := startGinkgo(fm.PathTo("list_pending"), "list-pending", "./...")
		Eventually(session).Should(gexec.Exit(0))
		subFile := filepath.Join("sub", "pending_test.go")
		mappedFile := filepath.Join("sub", "line_test.go")
		subtreeFile := filepath.Join("sub", "subtree_test.go")
		Expect(string(session.Out.Contents())).To(Equal(strings.Join([]string{
			"pending_test.go:6: checkout pay later",
			"pending_test.go:7: checkout pay €12",
			"pending_test.go:11: checkout without a payment provider show a message",
			fmt.Sprintf("%s:6: uses the physical source position", mappedFile),
			fmt.Sprintf("%s:10: shipping uses the imported decorator", subFile),
			fmt.Sprintf("%s:12: shipping rates weekend price", subFile),
			fmt.Sprintf("%s:6: tax disabled account calculates", subtreeFile),
			fmt.Sprintf("%s:7: tax disabled account has no filing", subtreeFile),
			fmt.Sprintf("%s:7: tax active account has no filing", subtreeFile),
			"",
		}, "\n")))
	})

	It("honors the current package and recursive package exclusions", func() {
		for _, args := range [][]string{{"list-pending"}, {"list-pending", "-r", "--skip-package=sub"}} {
			session := startGinkgo(fm.PathTo("list_pending"), args...)
			Eventually(session).Should(gexec.Exit(0))
			Expect(session.Out).To(gbytes.Say("checkout pay later"))
			Expect(session.Out).NotTo(gbytes.Say("shipping"))
		}
	})

	It("describes its static analysis limitation in help", func() {
		session := startGinkgo(fm.PathTo("list_pending"), "help", "list-pending")
		Eventually(session).Should(gexec.Exit(0))
		Expect(session.Out).To(gbytes.Say(`can miss\s+dynamically generated specs`))
	})
})
