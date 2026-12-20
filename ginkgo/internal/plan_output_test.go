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

		It("ends the streaming suite's line before the finished suite's block, and attributes the rest of the line to the suite", func() {
			say(one, "[1700000000] One Suite ")
			say(one, "- 1/1 specs ")
			say(one, "•")
			say(two, "[1700000000] Two Suite - 1/1 specs • SUCCESS! 1s PASS\n")
			two.Stream()
			say(one, "••")
			say(one, " SUCCESS! 2s PASS\n")
			Ω(terminal.String()).Should(Equal("[1700000000] One Suite - 1/1 specs •\n" +
				"[1700000000] Two Suite - 1/1 specs • SUCCESS! 1s PASS\n" +
				"[1700000000] One Suite - •• SUCCESS! 2s PASS\n"))
		})

		It("repeats the prefix each time another writer's output has come between the suite's writes, even after a whole line", func() {
			say(one, "[1700000000] One Suite - 1/1 specs •\n")
			say(two, "two\n")
			two.Stream()
			say(one, "•")
			say(two, "again\n")
			three := plan.NewSuiteOutput()
			say(three, "three\n")
			three.Stream()
			say(one, "•\n")
			Ω(terminal.String()).Should(Equal("[1700000000] One Suite - 1/1 specs •\n" +
				"two\n" +
				"[1700000000] One Suite - •\n" +
				"again\n" +
				"three\n" +
				"[1700000000] One Suite - •\n"))
		})

		It("keeps the whole of the prefix, colors and labels included, up to the first dash", func() {
			say(one, "[1700000000] \x1b[1mOne Suite\x1b[0m ")
			say(one, "\x1b[38;5;9m[Label]\x1b[0m ")
			say(one, "- 1/1 specs ")
			say(two, "two\n")
			two.Stream()
			say(one, "•\n")
			Ω(terminal.String()).Should(HaveSuffix("two\n[1700000000] \x1b[1mOne Suite\x1b[0m \x1b[38;5;9m[Label]\x1b[0m - •\n"))
		})

		It("only ends the line, when the suite's output did not begin with a prefix", func() {
			say(one, "Running Suite: One - /tmp/one\n")
			say(one, "partial")
			say(two, "two\n")
			two.Stream()
			say(one, " rest\n")
			Ω(terminal.String()).Should(Equal("Running Suite: One - /tmp/one\npartial\ntwo\n rest\n"))
		})

		It("attributes a continuation that follows the CLI's own output the same way", func() {
			say(one, "[1700000000] One Suite - 1/1 specs ")
			_, err := plan.Stdout().Write([]byte("compiling\n"))
			Ω(err).ShouldNot(HaveOccurred())
			say(one, "•\n")
			Ω(terminal.String()).Should(Equal("[1700000000] One Suite - 1/1 specs \ncompiling\n[1700000000] One Suite - •\n"))
		})
	})
})
