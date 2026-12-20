package internal_test

import (
	"bytes"
	"fmt"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/ginkgo/v2/ginkgo/internal"
	. "github.com/onsi/gomega"
)

var _ = Describe("PlanOutput", func() {
	var terminal *bytes.Buffer
	var plan *PlanOutput

	BeforeEach(func() {
		terminal = &bytes.Buffer{}
		plan = NewPlanOutput(terminal, &bytes.Buffer{})
	})

	say := func(out *PlanSuiteOutput, format string, args ...any) {
		GinkgoHelper()
		_, err := fmt.Fprintf(out.SuiteOutput().Stdout, format, args...)
		Ω(err).ShouldNot(HaveOccurred())
	}

	Describe("a suite that streams while another suite finishes", func() {
		var one, two *PlanSuiteOutput

		BeforeEach(func() {
			one, two = plan.NewSuiteOutput(), plan.NewSuiteOutput()
			one.Stream()
		})

		It("passes everything the only suite prints straight through", func() {
			say(one, "[1700000000] One Suite ")
			say(one, "- 1/1 specs ")
			say(one, "•")
			say(one, " SUCCESS! 1s PASS\n")
			Ω(terminal.String()).Should(Equal("[1700000000] One Suite - 1/1 specs • SUCCESS! 1s PASS\n"))
		})

		It("ends the streaming suite's line before the finished suite's block", func() {
			say(one, "[1700000000] One Suite - 1/1 specs •")
			say(two, "[1700000000] Two Suite - 1/1 specs • SUCCESS! 1s PASS\n")
			two.Stream()
			say(one, "••\n")
			Ω(terminal.String()).Should(Equal("[1700000000] One Suite - 1/1 specs •\n" +
				"[1700000000] Two Suite - 1/1 specs • SUCCESS! 1s PASS\n" +
				"••\n"))
		})

		It("ends the streaming suite's line before the CLI's own output", func() {
			say(one, "[1700000000] One Suite - 1/1 specs ")
			_, err := plan.Stdout().Write([]byte("compiling\n"))
			Ω(err).ShouldNot(HaveOccurred())
			say(one, "•\n")
			Ω(terminal.String()).Should(Equal("[1700000000] One Suite - 1/1 specs \ncompiling\n•\n"))
		})
	})
})
