package internal_test

import (
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/ginkgo/v2/ginkgo/internal"
	"github.com/onsi/ginkgo/v2/reporters"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
)

var _ = Describe("ReadFailedSpecs", func() {
	It("returns the suite's description and the specs of its report that failed", func() {
		path := filepath.Join(GinkgoT().TempDir(), "report.json")
		Ω(reporters.GenerateJSONReport(types.Report{SuiteDescription: "Billing Suite", SpecReports: types.SpecReports{
			{LeafNodeText: "passes", State: types.SpecStatePassed},
			{LeafNodeText: "fails", State: types.SpecStateFailed},
			{LeafNodeText: "panics", State: types.SpecStatePanicked},
			{LeafNodeText: "waits", State: types.SpecStateSkipped},
		}}, path)).Should(Succeed())

		description, failed, err := ReadFailedSpecs(path)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(description).Should(Equal("Billing Suite"))
		Ω(failed).Should(HaveLen(2))
		Ω(failed[0].LeafNodeText).Should(Equal("fails"))
		Ω(failed[1].LeafNodeText).Should(Equal("panics"))
	})

	It("fails when there is no report, or it does not decode", func() {
		dir := GinkgoT().TempDir()
		_, _, err := ReadFailedSpecs(filepath.Join(dir, "missing.json"))
		Ω(err).Should(HaveOccurred())
		Ω(os.WriteFile(filepath.Join(dir, "bad.json"), []byte("not json"), 0o644)).Should(Succeed())
		_, _, err = ReadFailedSpecs(filepath.Join(dir, "bad.json"))
		Ω(err).Should(HaveOccurred())
	})
})
