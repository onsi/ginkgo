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
		It("streams it as it prints, with no [plan] line", func() {
			a := plan.NewSuiteOutput("./a")
			say(a, "held before it began ")
			begin(a)
			Ω(printed()).Should(Equal("held before it began "))
			say(a, "[1700000000] A Suite - 1/1 specs ")
			say(a, "•")
			Ω(printed()).Should(Equal("[1700000000] A Suite - 1/1 specs •"))
			advance(10 * time.Second)
			plan.Tick()
			say(a, " SUCCESS! PASS\n")
			finish(a, "passed")
			Ω(printed()).Should(Equal(" SUCCESS! PASS\n"))
		})

		It("prints no [plan] line in a plan whose suites never run at once, settled suites included", func() {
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
			Ω(terminal.String()).Should(Equal("[1] A Suite - 1/1 specs • SUCCESS!\nSkipping ./b (no test files)\n=== RUN   TestC\nPASS\ncompile error\n"))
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
			Ω(printed()).Should(Equal("[plan] ./a · A Suite · 0:10\n[1700000000] A Suite - 1/1 specs •\n[plan] ./c · C Suite · 0:10\n[1700000000] C Suite - 2/2 specs •\n"))
			advance(10 * time.Second)
			plan.Tick()
			Ω(printed()).Should(BeEmpty())
			say(b, "=== RUN   TestB\n")
			advance(65 * time.Second)
			plan.Tick()
			Ω(printed()).Should(Equal("[plan] ./b · 1:25\n=== RUN   TestB\n"))
		})

		It("prints a finishing suite's remainder at once, under a done line with its time and result", func() {
			say(b, "[1700000000] B Suite - 1/1 specs • SUCCESS!\n")
			advance(14 * time.Second)
			b.Finish("passed")
			Ω(printed()).Should(Equal("[plan] ./b · B Suite · done · 0:14 · passed\n[1700000000] B Suite - 1/1 specs • SUCCESS!\n"))
			advance(time.Second)
			c.Finish("FAILED")
			Ω(printed()).Should(Equal("[plan] ./c · done · 0:15 · FAILED\n"), "a suite with nothing left still says it is done")
		})

		It("ends a chunk that stops mid-line with a newline, and marks the suite's next [plan] line (cont.)", func() {
			say(a, "[1700000000] A Suite - 2/2 specs •")
			advance(10 * time.Second)
			plan.Tick()
			Ω(printed()).Should(Equal("[plan] ./a · A Suite · 0:10\n[1700000000] A Suite - 2/2 specs •\n"))
			say(a, "•")
			advance(10 * time.Second)
			plan.Tick()
			Ω(printed()).Should(Equal("[plan] ./a · A Suite · 0:20 (cont.)\n•\n"))
			say(a, " SUCCESS!\n")
			a.Finish("passed")
			Ω(printed()).Should(Equal("[plan] ./a · A Suite · done · 0:20 · passed (cont.)\n SUCCESS!\n"))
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
			Ω(printed()).Should(Equal("[plan] ./a · A Suite · 0:10\n[1700000000] A Suite - 1/1 specs •\nld: another warning\n"))
		})

		It("prints every suite's held output at an interrupt, and then each suite's output only when it finishes", func() {
			say(a, "a: interrupted\n")
			say(b, "b: interrupted")
			advance(3 * time.Second)
			plan.Interrupt()
			Ω(printed()).Should(Equal("[plan] ./a · 0:03\na: interrupted\n[plan] ./b · 0:03\nb: interrupted\n"))
			plan.Interrupt()
			say(a, "a: cleaning up\n")
			advance(10 * time.Second)
			plan.Tick()
			Ω(printed()).Should(BeEmpty())
			b.Finish("INTERRUPTED")
			Ω(printed()).Should(Equal("[plan] ./b · done · 0:13 · INTERRUPTED (cont.)\n"))
			a.Finish("INTERRUPTED")
			Ω(printed()).Should(Equal("[plan] ./a · done · 0:13 · INTERRUPTED\na: cleaning up\n"))
		})
	})

	Describe("switching between streaming and chunks", func() {
		It("ends the streaming suite's line when a second suite begins, chunks both, and streams the one left once the other finishes", func() {
			a, b := plan.NewSuiteOutput("./a"), plan.NewSuiteOutput("./b")
			begin(a)
			say(a, "[1700000000] A Suite - 3/3 specs •")
			Ω(printed()).Should(Equal("[1700000000] A Suite - 3/3 specs •"))
			advance(5 * time.Second)
			begin(b)
			Ω(printed()).Should(Equal("\n"))
			say(a, "•")
			say(b, "[1700000000] B Suite - 1/1 specs • SUCCESS!\n")
			Ω(printed()).Should(BeEmpty())
			advance(5 * time.Second)
			plan.Tick()
			Ω(printed()).Should(Equal("[plan] ./a · A Suite · 0:10 (cont.)\n•\n[plan] ./b · B Suite · 0:05\n[1700000000] B Suite - 1/1 specs • SUCCESS!\n"))
			say(a, "•")
			advance(2 * time.Second)
			finish(b, "passed")
			Ω(printed()).Should(Equal("[plan] ./b · B Suite · done · 0:07 · passed\n[plan] ./a · A Suite · 0:12 (cont.)\n•\n[plan] ./a · A Suite · streaming · 0:12 (cont.)\n"))
			say(a, " SUCCESS!\n")
			Ω(printed()).Should(Equal(" SUCCESS!\n"))
			finish(a, "passed")
			Ω(printed()).Should(BeEmpty(), "a streaming suite has nothing left when it finishes")
		})

		It("streams a suite that runs alone after suites ran side by side, under a streaming line", func() {
			a, b, c := plan.NewSuiteOutput("./a"), plan.NewSuiteOutput("./b"), plan.NewSuiteOutput("./c")
			begin(a, b)
			a.Finish("passed")
			finish(b, "passed")
			printed()
			begin(c)
			Ω(printed()).Should(Equal("[plan] ./c · streaming · 0:00\n"))
			say(c, "[1700000000] C Suite - 1/1 specs •\n")
			Ω(printed()).Should(Equal("[1700000000] C Suite - 1/1 specs •\n"))
		})

		It("does not stream a suite left alone for a moment, when another begins before Reconcile", func() {
			a, b, c := plan.NewSuiteOutput("./a"), plan.NewSuiteOutput("./b"), plan.NewSuiteOutput("./c")
			begin(a, b)
			say(b, "b\n")
			a.Finish("passed")
			c.Begin()
			plan.Reconcile()
			Ω(printed()).Should(Equal("[plan] ./a · done · 0:00 · passed\n"))
		})

		It("puts a streaming line before what the streaming suite prints after another suite's chunk or a CLI line that cut its line", func() {
			a, b := plan.NewSuiteOutput("./a"), plan.NewSuiteOutput("./b")
			begin(a)
			say(a, "[1700000000] A Suite - 2/2 specs •")
			_, err := plan.Stdout().Write([]byte("ld: warning\n"))
			Ω(err).ShouldNot(HaveOccurred())
			say(a, "•")
			Ω(printed()).Should(Equal("[1700000000] A Suite - 2/2 specs •\nld: warning\n[plan] ./a · A Suite · streaming · 0:00 (cont.)\n•"))
			say(b, "compile error\n")
			finish(b, "FAILED TO COMPILE")
			say(a, " SUCCESS!\n")
			Ω(printed()).Should(Equal("\n[plan] ./b · done · 0:00 · FAILED TO COMPILE\ncompile error\n[plan] ./a · A Suite · streaming · 0:00 (cont.)\n SUCCESS!\n"))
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
				Ω(strings.SplitN(printed(), "\n", 2)[0]).Should(Equal("[plan] ./a · " + name + " · 0:00"))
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
			Ω(printed()).Should(Equal("[plan] ./a · 0:00\n=== RUN   TestA\n"))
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
			pieces := []string{"•", "x", "\n", "\nline\n", "word ", "end\n"}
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
			current := "./a"
			for _, line := range strings.SplitAfter(terminal.String(), "\n") {
				if header, ok := strings.CutPrefix(line, "[plan] "); ok {
					current, _, _ = strings.Cut(header, " · ")
					if strings.HasSuffix(line, " (cont.)\n") {
						Ω(rebuilt[current]).Should(HaveSuffix("\n"), "seed %d", seed)
						rebuilt[current] = rebuilt[current][:len(rebuilt[current])-1]
					}
					continue
				}
				rebuilt[current] = append(rebuilt[current], line...)
			}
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
