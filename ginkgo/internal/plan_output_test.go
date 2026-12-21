package internal_test

import (
	"bytes"
	"fmt"
	"math/rand"
	"os"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/ginkgo/v2/ginkgo/internal"
	. "github.com/onsi/gomega"
)

var _ = Describe("PlanOutput", func() {
	var terminal *bytes.Buffer
	var plan *PlanOutput
	var clock time.Time

	BeforeEach(func() {
		terminal = &bytes.Buffer{}
		clock = time.Unix(1700000000, 0)
		plan = NewPlanOutput(terminal, terminal, func() time.Time { return clock })
	})

	advance := func(d time.Duration) { clock = clock.Add(d) }

	say := func(out *PlanSuiteOutput, format string, args ...any) {
		GinkgoHelper()
		_, err := fmt.Fprintf(out.SuiteOutput().Stdout, format, args...)
		Ω(err).ShouldNot(HaveOccurred())
	}

	var seen int
	BeforeEach(func() { seen = 0 })
	printed := func() string {
		out := terminal.String()[seen:]
		seen = terminal.Len()
		return out
	}

	begin := func(suites ...*PlanSuiteOutput) {
		for _, s := range suites {
			s.Begin()
		}
		plan.Reconcile()
	}
	finish := func(s *PlanSuiteOutput, result string) {
		s.Finish(result)
		plan.Reconcile()
	}

	Describe("while one suite runs", func() {
		It("streams it as it prints, under a [plan] line from its first byte, and ends with a done line", func() {
			a := plan.NewSuiteOutput("./a")
			begin(a)
			Ω(printed()).Should(BeEmpty(), "the [plan] line waits for the suite's first byte, and so for its name")
			say(a, "[1700000000] A Suite - 1/1 specs ")
			say(a, "•")
			Ω(printed()).Should(Equal("[plan] ./a · A Suite · streaming · 0.0s\n[1700000000] A Suite - 1/1 specs •"))
			advance(10 * time.Second)
			plan.Tick()
			say(a, " SUCCESS! PASS\n")
			Ω(printed()).Should(Equal(" SUCCESS! PASS\n"))
			finish(a, "passed")
			Ω(printed()).Should(Equal("[plan] ./a · A Suite · done · 10.0s · passed\n"))
		})

		It("waits for the line that names the suite when the suite's first write stops short of it, and prints the pieces in order", func() {
			a := plan.NewSuiteOutput("./a")
			begin(a)
			say(a, "[1700000000] \x1b[1mA Suite\x1b[0m ")
			Ω(printed()).Should(BeEmpty())
			_, err := fmt.Fprint(a.SuiteOutput().Stderr, "warning\n")
			Ω(err).ShouldNot(HaveOccurred())
			Ω(printed()).Should(BeEmpty())
			say(a, "- 1/1 specs •")
			Ω(printed()).Should(Equal("[plan] ./a · A Suite · streaming · 0.0s\n[1700000000] \x1b[1mA Suite\x1b[0m warning\n- 1/1 specs •"))
			say(a, "•")
			Ω(printed()).Should(Equal("•"))
		})

		It("waits for the verbose banner the same way, and prints a line that only looks like the start of one at the next tick", func() {
			a, b := plan.NewSuiteOutput("./a"), plan.NewSuiteOutput("./b")
			begin(a)
			say(a, "Running Suite")
			Ω(printed()).Should(BeEmpty())
			say(a, ": A Suite - /src/a\n")
			Ω(printed()).Should(Equal("[plan] ./a · A Suite · streaming · 0.0s\nRunning Suite: A Suite - /src/a\n"))
			a.Finish("passed")
			plan.Reconcile()
			printed()
			begin(b)
			say(b, "[1234] connecting")
			Ω(printed()).Should(BeEmpty())
			advance(time.Second)
			plan.Tick()
			Ω(printed()).Should(Equal("[plan] ./b · streaming · 1.0s\n[1234] connecting"))
			say(b, "...\n")
			Ω(printed()).Should(Equal("...\n"), "the line has been printed under its [plan] line")
			finish(b, "passed")
			Ω(printed()).Should(Equal("[plan] ./b · done · 1.0s · passed\n"))
		})

		It("prints what a streaming suite withheld when it finishes", func() {
			a := plan.NewSuiteOutput("./a")
			begin(a)
			say(a, "[1700000000] A Suite ")
			a.Finish("FAILED")
			Ω(printed()).Should(Equal("[plan] ./a · streaming · 0.0s\n[1700000000] A Suite \n[plan] ./a (cont.) · done · 0.0s · FAILED\n"))
		})

		It("prints what a suite held before it began under a [plan] line", func() {
			a := plan.NewSuiteOutput("./a")
			say(a, "held before it began ")
			begin(a)
			Ω(printed()).Should(Equal("[plan] ./a · streaming · 0.0s\nheld before it began "))
		})

		It("heads a suite that runs alone the same way in every iteration, however many ran side by side before", func() {
			a, b := plan.NewSuiteOutput("./a"), plan.NewSuiteOutput("./b")
			begin(a, b)
			finish(a, "passed")
			finish(b, "passed")
			printed()
			again := plan.NewSuiteOutput("./a")
			begin(again)
			Ω(printed()).Should(BeEmpty())
			say(again, "[1700000000] A Suite - 1/1 specs •\n")
			Ω(printed()).Should(Equal("[plan] ./a · A Suite · streaming · 0.0s\n[1700000000] A Suite - 1/1 specs •\n"))
		})

		It("heads every suite, those that run one at a time and those that never begin included", func() {
			a, b, c, d := plan.NewSuiteOutput("./a"), plan.NewSuiteOutput("./b"), plan.NewSuiteOutput("./c"), plan.NewSuiteOutput("./d")
			begin(a)
			say(a, "[1] A Suite - 1/1 specs •")
			advance(10 * time.Second)
			plan.Tick()
			say(a, " SUCCESS!\n")
			finish(a, "passed")
			say(b, "Skipping ./b (no test files)\n")
			finish(b, "no test files")
			begin(c)
			say(c, "=== RUN   TestC\n")
			plan.Tick()
			say(c, "PASS\n")
			finish(c, "passed")
			say(d, "compile error\n")
			finish(d, "FAILED TO COMPILE")
			plan.Flush()
			Ω(terminal.String()).Should(Equal("[plan] ./a · A Suite · streaming · 0.0s\n[1] A Suite - 1/1 specs • SUCCESS!\n[plan] ./a · A Suite · done · 10.0s · passed\n" +
				"[plan] ./b · 0.0s\nSkipping ./b (no test files)\n[plan] ./b · done · 0.0s · no test files\n" +
				"[plan] ./c · streaming · 0.0s\n=== RUN   TestC\nPASS\n[plan] ./c · done · 0.0s · passed\n" +
				"[plan] ./d · 0.0s\ncompile error\n[plan] ./d · done · 0.0s · FAILED TO COMPILE\n"))
		})
	})

	DescribeTable("the elapsed time of a [plan] line",
		func(elapsed time.Duration, expected string) {
			a := plan.NewSuiteOutput("./a")
			begin(a)
			advance(elapsed)
			finish(a, "passed")
			Ω(printed()).Should(Equal("[plan] ./a · done · " + expected + " · passed\n"))
		},
		Entry("is tenths of a second under a minute, cut rather than rounded", 450*time.Millisecond, "0.4s"),
		Entry("is a whole number of seconds with its tenth", 12300*time.Millisecond, "12.3s"),
		Entry("does not round up to a minute", 59990*time.Millisecond, "59.9s"),
		Entry("is minutes and seconds from a minute on", 65*time.Second, "1:05"),
		Entry("goes on in minutes over an hour", 75*time.Minute+3*time.Second, "75:03"),
	)

	Describe("the line that ends the last suite's output", func() {
		It("is a [plan] summary line once any [plan] line was printed, with no colour in it", func() {
			a := plan.NewSuiteOutput("./a")
			Ω(plan.SummaryMarker()).Should(BeEmpty(), "nothing has printed a [plan] line yet")
			begin(a)
			say(a, "[1] A Suite - 1/1 specs • SUCCESS!\n")
			finish(a, "passed")
			Ω(plan.SummaryMarker()).Should(Equal("[plan] summary\n"))
		})

		It("is empty for a plan whose suites never run at once", func() {
			direct := NewDirectPlanOutput()
			Ω(direct.SummaryMarker()).Should(BeEmpty())
		})
	})

	Describe("while two or more suites run", func() {
		var a, b, c *PlanSuiteOutput

		BeforeEach(func() {
			a, b, c = plan.NewSuiteOutput("./a"), plan.NewSuiteOutput("./b"), plan.NewSuiteOutput("./c")
			begin(a, b, c)
		})

		It("holds every suite's output and prints what is new at each tick, one chunk per suite in queue order, skipping a suite with nothing new", func() {
			say(c, "[1700000000] C Suite - 2/2 specs •")
			say(a, "[1700000000] A Suite - 1/1 specs •\n")
			Ω(printed()).Should(BeEmpty())
			advance(10 * time.Second)
			plan.Tick()
			Ω(printed()).Should(Equal("[plan] ./a · A Suite · 10.0s\n[1700000000] A Suite - 1/1 specs •\n[plan] ./c · C Suite · 10.0s\n[1700000000] C Suite - 2/2 specs •\n"))
			advance(10 * time.Second)
			plan.Tick()
			Ω(printed()).Should(BeEmpty())
			say(b, "=== RUN   TestB\n")
			advance(65 * time.Second)
			plan.Tick()
			Ω(printed()).Should(Equal("[plan] ./b · 1:25\n=== RUN   TestB\n"))
		})

		It("prints a finishing suite's remainder at once, before a done line with its time and result", func() {
			say(b, "[1700000000] B Suite - 1/1 specs • SUCCESS!\n")
			advance(14 * time.Second)
			b.Finish("passed")
			Ω(printed()).Should(Equal("[plan] ./b · B Suite · 14.0s\n[1700000000] B Suite - 1/1 specs • SUCCESS!\n[plan] ./b · B Suite · done · 14.0s · passed\n"))
			advance(time.Second)
			c.Finish("FAILED")
			Ω(printed()).Should(Equal("[plan] ./c · done · 15.0s · FAILED\n"), "a suite with nothing left still says it is done")
		})

		It("ends a chunk that stops mid-line with a newline, and marks the suite's next [plan] line (cont.) after its name", func() {
			say(a, "[1700000000] A Suite - 2/2 specs •")
			advance(10 * time.Second)
			plan.Tick()
			Ω(printed()).Should(Equal("[plan] ./a · A Suite · 10.0s\n[1700000000] A Suite - 2/2 specs •\n"))
			say(a, "•")
			advance(10 * time.Second)
			plan.Tick()
			Ω(printed()).Should(Equal("[plan] ./a · A Suite (cont.) · 20.0s\n•\n"))
			say(a, " SUCCESS!\n")
			a.Finish("passed")
			Ω(printed()).Should(Equal("[plan] ./a · A Suite (cont.) · 20.0s\n SUCCESS!\n[plan] ./a · A Suite · done · 20.0s · passed\n"))
		})

		It("prints the CLI's own lines between chunks, never inside one", func() {
			say(a, "[1700000000] A Suite - 1/1 specs •")
			_, err := plan.Stdout().Write([]byte("ld: warning\n"))
			Ω(err).ShouldNot(HaveOccurred())
			Ω(printed()).Should(Equal("ld: warning\n"))
			advance(10 * time.Second)
			plan.Tick()
			_, err = plan.Stdout().Write([]byte("ld: another warning\n"))
			Ω(err).ShouldNot(HaveOccurred())
			Ω(printed()).Should(Equal("[plan] ./a · A Suite · 10.0s\n[1700000000] A Suite - 1/1 specs •\nld: another warning\n"))
		})

		It("prints every suite's held output at an interrupt, and keeps printing what each suite holds at every tick", func() {
			say(a, "a: interrupted\n")
			say(b, "b: interrupted")
			advance(3 * time.Second)
			plan.Interrupt()
			Ω(printed()).Should(Equal("[plan] ./a · 3.0s\na: interrupted\n[plan] ./b · 3.0s\nb: interrupted\n"))
			plan.Interrupt()
			Ω(printed()).Should(BeEmpty())
			say(a, "a: cleaning up\n")
			advance(10 * time.Second)
			plan.Tick()
			Ω(printed()).Should(Equal("[plan] ./a · 13.0s\na: cleaning up\n"))
			say(b, "b: still cleaning\n")
			advance(10 * time.Second)
			plan.Tick()
			Ω(printed()).Should(Equal("[plan] ./b (cont.) · 23.0s\nb: still cleaning\n"))
			b.Finish("INTERRUPTED")
			Ω(printed()).Should(Equal("[plan] ./b · done · 23.0s · INTERRUPTED\n"))
			a.Finish("INTERRUPTED")
			Ω(printed()).Should(Equal("[plan] ./a · done · 23.0s · INTERRUPTED\n"))
		})

		It("starts a suite's next [plan] line after the CLI's own lines, and never gives the CLI a line of its own", func() {
			say(a, "[1700000000] A Suite - 1/1 specs •\n")
			advance(10 * time.Second)
			plan.Tick()
			_, err := plan.Stdout().Write([]byte("All tests passed...\n"))
			Ω(err).ShouldNot(HaveOccurred())
			Ω(printed()).Should(Equal("[plan] ./a · A Suite · 10.0s\n[1700000000] A Suite - 1/1 specs •\nAll tests passed...\n"))
			say(a, "more\n")
			a.Finish("passed")
			Ω(printed()).Should(Equal("[plan] ./a · A Suite · 10.0s\nmore\n[plan] ./a · A Suite · done · 10.0s · passed\n"))
		})
	})

	Describe("switching between streaming and chunks", func() {
		It("ends the streaming suite's line when a second suite begins, chunks both, and streams the one left once the other finishes", func() {
			a, b := plan.NewSuiteOutput("./a"), plan.NewSuiteOutput("./b")
			begin(a)
			say(a, "[1700000000] A Suite - 3/3 specs •")
			Ω(printed()).Should(Equal("[plan] ./a · A Suite · streaming · 0.0s\n[1700000000] A Suite - 3/3 specs •"))
			advance(5 * time.Second)
			begin(b)
			Ω(printed()).Should(Equal("\n"))
			say(a, "•")
			say(b, "[1700000000] B Suite - 1/1 specs • SUCCESS!\n")
			Ω(printed()).Should(BeEmpty())
			advance(5 * time.Second)
			plan.Tick()
			Ω(printed()).Should(Equal("[plan] ./a · A Suite (cont.) · 10.0s\n•\n[plan] ./b · B Suite · 5.0s\n[1700000000] B Suite - 1/1 specs • SUCCESS!\n"))
			say(a, "•")
			advance(2 * time.Second)
			finish(b, "passed")
			Ω(printed()).Should(Equal("[plan] ./b · B Suite · done · 7.0s · passed\n[plan] ./a · A Suite (cont.) · streaming · 12.0s\n•"))
			say(a, " SUCCESS!\n")
			Ω(printed()).Should(Equal(" SUCCESS!\n"))
			finish(a, "passed")
			Ω(printed()).Should(Equal("[plan] ./a · A Suite · done · 12.0s · passed\n"), "a streaming suite has a done line and nothing left to print")
		})

		It("says nothing about a suite left to stream until it prints", func() {
			a, b, c := plan.NewSuiteOutput("./a"), plan.NewSuiteOutput("./b"), plan.NewSuiteOutput("./c")
			begin(a, b)
			a.Finish("passed")
			finish(b, "passed")
			Ω(printed()).Should(Equal("[plan] ./a · done · 0.0s · passed\n[plan] ./b · done · 0.0s · passed\n"), "b streams for a moment and prints nothing")
			begin(c)
			Ω(printed()).Should(BeEmpty())
			say(c, "[1700000000] C Suite - 1/1 specs •\n")
			Ω(printed()).Should(Equal("[plan] ./c · C Suite · streaming · 0.0s\n[1700000000] C Suite - 1/1 specs •\n"))
		})

		It("does not stream a suite left alone for a moment, when another begins before Reconcile", func() {
			a, b, c := plan.NewSuiteOutput("./a"), plan.NewSuiteOutput("./b"), plan.NewSuiteOutput("./c")
			begin(a, b)
			say(b, "b\n")
			a.Finish("passed")
			c.Begin()
			plan.Reconcile()
			Ω(printed()).Should(Equal("[plan] ./a · done · 0.0s · passed\n"))
		})

		It("puts a streaming line before what the streaming suite prints after another suite's chunk or a CLI line that cut its line", func() {
			a, b := plan.NewSuiteOutput("./a"), plan.NewSuiteOutput("./b")
			begin(a)
			say(a, "[1700000000] A Suite - 2/2 specs •")
			_, err := plan.Stdout().Write([]byte("ld: warning\n"))
			Ω(err).ShouldNot(HaveOccurred())
			say(a, "•")
			Ω(printed()).Should(Equal("[plan] ./a · A Suite · streaming · 0.0s\n[1700000000] A Suite - 2/2 specs •\nld: warning\n[plan] ./a · A Suite (cont.) · streaming · 0.0s\n•"))
			say(b, "compile error\n")
			finish(b, "FAILED TO COMPILE")
			say(a, " SUCCESS!\n")
			Ω(printed()).Should(Equal("\n[plan] ./b · 0.0s\ncompile error\n[plan] ./b · done · 0.0s · FAILED TO COMPILE\n[plan] ./a · A Suite (cont.) · streaming · 0.0s\n SUCCESS!\n"))
		})

		It("puts a streaming line before what the streaming suite prints after a CLI line that ended a line", func() {
			a := plan.NewSuiteOutput("./a")
			begin(a)
			say(a, "[1700000000] A Suite - 2/2 specs •\n")
			_, err := plan.Stdout().Write([]byte("ld: warning\n"))
			Ω(err).ShouldNot(HaveOccurred())
			say(a, "next\n")
			Ω(printed()).Should(Equal("[plan] ./a · A Suite · streaming · 0.0s\n[1700000000] A Suite - 2/2 specs •\nld: warning\n[plan] ./a · A Suite · streaming · 0.0s\nnext\n"))
		})
	})

	Describe("the suite's name", func() {
		DescribeTable("is read from the first line the reporter prints",
			func(first string, name string) {
				a, b := plan.NewSuiteOutput("./a"), plan.NewSuiteOutput("./b")
				begin(a, b)
				for _, chunk := range strings.SplitAfter(first, " ") {
					say(a, "%s", chunk)
				}
				plan.Tick()
				Ω(strings.SplitN(printed(), "\n", 2)[0]).Should(Equal("[plan] ./a · " + name + " · 0.0s"))
			},
			Entry("succinct", "[1700000000] A Suite - 1/1 specs •", "A Suite"),
			Entry("succinct, with color, labels and a dash in the name", "[1700000000] \x1b[1mA - B Suite\x1b[0m \x1b[38;5;204m[fast, slow]\x1b[0m \x1b[38;5;204m[>= 1.0]\x1b[0m - 1/1 specs ", "A - B Suite"),
			Entry("verbose", "Running Suite: A Suite - /src/a\n==============\n", "A Suite"),
			Entry("verbose, with color", "\x1b[1mRunning Suite: A Suite - /src/a\x1b[0m\n", "A Suite"),
		)

		It("is left out until the suite has printed it", func() {
			a, b := plan.NewSuiteOutput("./a"), plan.NewSuiteOutput("./b")
			begin(a, b)
			say(a, "=== RUN   TestA\n")
			plan.Tick()
			Ω(printed()).Should(Equal("[plan] ./a · 0.0s\n=== RUN   TestA\n"))
		})
	})

	It("gives back each suite's output exactly once the [plan] lines, and the newlines a (cont.) line marks, are dropped", func() {
		for seed := int64(1); seed <= 200; seed++ {
			terminal.Reset()
			plan = NewPlanOutput(terminal, terminal, func() time.Time { return clock })
			r := rand.New(rand.NewSource(seed))
			paths := []string{"./a", "./b", "./c"}
			suites := map[string]*PlanSuiteOutput{}
			wrote := map[string]*strings.Builder{}
			for _, path := range paths {
				suites[path], wrote[path] = plan.NewSuiteOutput(path), &strings.Builder{}
			}
			pieces := []string{"•", "x", "\n", "\nline\n", "word ", "end\n", "[1] Name ", "- 1/1 specs ", "Running Suite: Name - /p\n"}
			write := func(path string) {
				piece := pieces[r.Intn(len(pieces))]
				stream := suites[path].SuiteOutput().Stdout
				if r.Intn(4) == 0 {
					stream = suites[path].SuiteOutput().Stderr
				}
				stream.Write([]byte(piece))
				wrote[path].WriteString(piece)
			}
			begin(suites["./a"])
			for range r.Intn(4) {
				write("./a")
			}
			begin(suites["./b"], suites["./c"])
			running := []string{"./a", "./b", "./c"}
			for len(running) > 0 {
				switch op := r.Intn(10); {
				case op < 6:
					write(running[r.Intn(len(running))])
				case op < 8:
					advance(time.Duration(r.Intn(20)) * time.Second)
					plan.Tick()
				default:
					i := r.Intn(len(running))
					path := running[i]
					suites[path].SuiteOutput().Stdout.Write([]byte("last\n"))
					wrote[path].WriteString("last\n")
					finish(suites[path], "passed")
					running = append(running[:i], running[i+1:]...)
				}
			}
			plan.Flush()

			rebuilt := map[string][]byte{}
			current := ""
			for _, line := range strings.SplitAfter(terminal.String(), "\n") {
				if header, ok := strings.CutPrefix(line, "[plan] "); ok {
					current, _, _ = strings.Cut(header, " · ")
					current = strings.TrimSuffix(current, " (cont.)")
					if strings.Contains(line, " (cont.) · ") {
						Ω(rebuilt[current]).Should(HaveSuffix("\n"), "seed %d in:\n%s", seed, terminal.String())
						rebuilt[current] = rebuilt[current][:len(rebuilt[current])-1]
					}
					continue
				}
				rebuilt[current] = append(rebuilt[current], line...)
			}
			Ω(rebuilt).ShouldNot(HaveKey(""), "seed %d: every byte a suite prints is under one of its [plan] lines, in:\n%s", seed, terminal.String())
			for _, path := range paths {
				Ω(string(rebuilt[path])).Should(Equal(wrote[path].String()), "seed %d, %s, in:\n%s", seed, path, terminal.String())
			}
		}
	})

	It("gives suites the CLI's own stdout and stderr, holding nothing, when no two suites can run at once", func() {
		direct := NewDirectPlanOutput()
		suite := direct.NewSuiteOutput("./a")
		Ω(suite.SuiteOutput()).Should(Equal(StandardSuiteOutput()))
		Ω(direct.Stdout()).Should(BeIdenticalTo(os.Stdout))
		suite.Begin()
		direct.Reconcile()
		direct.Tick()
		direct.Interrupt()
		suite.Finish("passed")
		direct.Flush()
	})
})
