package integration_test

import (
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"
)

var _ = Describe("Tags", func() {
	BeforeEach(func() {
		fm.MountFixture("tags")
	})

	It("should honor the passed in -tags flag", func() {
		session := startGinkgo(fm.PathTo("tags"), "--no-color")
		Eventually(session).Should(gexec.Exit(0))
		output := string(session.Out.Contents())
		Ω(output).Should(ContainSubstring("Ran 1 of 1 Specs"))

		session = startGinkgo(fm.PathTo("tags"), "--no-color", "-tags=complex_tests")
		Eventually(session).Should(gexec.Exit(0))
		output = string(session.Out.Contents())
		Ω(output).Should(ContainSubstring("Ran 3 of 3 Specs"))
	})
})

var _ = Describe("Tags and the suites found by recursing", func() {
	BeforeEach(func() {
		fm.MountFixture("tag_excluded")
	})

	It("skips the packages that the tags exclude, as go test ./... does", func() {
		session := startGinkgo(fm.PathTo("tag_excluded"), "--no-color", "-r", "--tags=my_tag")
		Eventually(session).Should(gexec.Exit(0))
		Expect(session).To(gbytes.Say("Ginkgo ran 2 suites"))
		output := string(session.Out.Contents())
		Expect(output).To(ContainSubstring("Tagged Suite"))
		Expect(output).To(ContainSubstring("Plain Suite"))
		Expect(output).NotTo(ContainSubstring("Other Suite"))
		Expect(output).NotTo(ContainSubstring("build constraints exclude"))
	})

	It("takes the tags from GOFLAGS", func() {
		GinkgoT().Setenv("GOFLAGS", "-tags=my_tag")
		session := startGinkgo(fm.PathTo("tag_excluded"), "--no-color", "-r")
		Eventually(session).Should(gexec.Exit(0))
		Expect(session).To(gbytes.Say("Ginkgo ran 2 suites"))
		output := string(session.Out.Contents())
		Expect(output).To(ContainSubstring("Tagged Suite"))
		Expect(output).To(ContainSubstring("Plain Suite"))
		Expect(output).NotTo(ContainSubstring("Other Suite"))
	})

	It("skips every tagged package when there are no tags", func() {
		GinkgoT().Setenv("GOFLAGS", "")
		session := startGinkgo(fm.PathTo("tag_excluded"), "--no-color", "-r")
		Eventually(session).Should(gexec.Exit(0))
		Expect(session).To(gbytes.Say("Ginkgo ran 1 suite"))
		output := string(session.Out.Contents())
		Expect(output).To(ContainSubstring("Plain Suite"))
		Expect(output).NotTo(ContainSubstring("Tagged Suite"))
		Expect(output).NotTo(ContainSubstring("Other Suite"))
	})

	It("still fails to compile a package that is named explicitly", func() {
		session := startGinkgo(fm.PathTo("tag_excluded"), "--no-color", "--tags=my_tag", "./other")
		Eventually(session).Should(gexec.Exit(1))
		Expect(session.Out).To(gbytes.Say("build constraints exclude all Go files"))
		Expect(session.Out).To(gbytes.Say("Test Suite Failed"))
	})

	It("skips the packages that the tags exclude when building", func() {
		session := startGinkgo(fm.PathTo("tag_excluded"), "build", "-r", "--tags=my_tag")
		Eventually(session).Should(gexec.Exit(0))
		output := string(session.Out.Contents())
		Expect(output).To(ContainSubstring("Compiled tagged/tagged.test"))
		Expect(output).To(ContainSubstring("Compiled plain/plain.test"))
		Expect(strings.Count(output, "Compiled ")).To(Equal(2))
		Expect(output).NotTo(ContainSubstring("other.test"))
		Expect(fm.PathTo("tag_excluded", "other", "other.test")).NotTo(BeAnExistingFile())
	})

	It("lists the labels of a package that the tags exclude, since labels compiles nothing", func() {
		GinkgoT().Setenv("GOFLAGS", "")
		session := startGinkgo(fm.PathTo("tag_excluded"), "labels", "-r")
		Eventually(session).Should(gexec.Exit(0))
		Expect(session).To(gbytes.Say(`other: \["excluded"\]`))
	})
})
