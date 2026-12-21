//go:build !windows

package integration_test

import (
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

var _ = Describe("The progress report of an interrupted spec", func() {
	It("leaves out the goroutines that only Ginkgo's own code runs, and lists the ones that run the spec's code", func() {
		fm.MountFixture("interrupted_goroutines")
		session := startGinkgo(fm.PathTo("interrupted_goroutines"), "--no-color", "--procs=2", "--json-report=report.json")
		Eventually(fm.PathTo("interrupted_goroutines", "blocking"), time.Minute).Should(BeAnExistingFile())
		session.Interrupt()
		Eventually(session, time.Minute).Should(gexec.Exit(130))

		functions := []string{}
		for _, report := range fm.LoadJSONReports("interrupted_goroutines", "report.json") {
			for _, spec := range report.SpecReports.WithState(types.SpecStateInterrupted) {
				for _, goroutine := range spec.Failure.ProgressReport.Goroutines {
					for _, frame := range goroutine.Stack {
						functions = append(functions, frame.Function)
					}
				}
			}
		}
		all := strings.Join(functions, "\n")
		Ω(all).Should(ContainSubstring("interrupted_goroutines_test.waitForever"), "the spec's own goroutine is listed")
		Ω(all).ShouldNot(ContainSubstring("(*Lifeline).follow"))
		Ω(all).ShouldNot(ContainSubstring("registerForInterrupts"))
		Ω(string(session.Out.Contents())).ShouldNot(ContainSubstring("(*Lifeline).follow"))
	})
})
