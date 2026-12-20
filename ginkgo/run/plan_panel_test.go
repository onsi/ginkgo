package run

import (
	"bytes"
	"math/rand"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/onsi/ginkgo/v2/formatter"
	"github.com/onsi/ginkgo/v2/reporters"
	"github.com/onsi/ginkgo/v2/types"
)

// virtualScreen is a terminal that keeps every line it was given and understands the escapes the panel uses, so specs can look at what a
// person would see
type virtualScreen struct {
	lines    [][]rune
	row, col int
	pending  string
}

var screenEscape = regexp.MustCompile(`^\x1b\[([0-9;]*)([A-Za-z])`)

func (s *virtualScreen) Write(data []byte) (int, error) {
	text := s.pending + string(data)
	s.pending = ""
	for len(text) > 0 {
		if text[0] == 0x1b {
			match := screenEscape.FindStringSubmatch(text)
			if match == nil {
				s.pending = text
				break
			}
			text = text[len(match[0]):]
			n, err := strconv.Atoi(match[1])
			if err != nil {
				n = 1
			}
			switch match[2] {
			case "A":
				s.row = max(0, s.row-n)
			case "K":
				s.ensure()
				s.lines[s.row] = s.lines[s.row][:min(s.col, len(s.lines[s.row]))]
			case "J":
				s.ensure()
				s.lines[s.row] = s.lines[s.row][:min(s.col, len(s.lines[s.row]))]
				s.lines = s.lines[:s.row+1]
			}
			continue
		}
		r, size := utf8.DecodeRuneInString(text)
		text = text[size:]
		switch r {
		case '\r':
			s.col = 0
		case '\n':
			s.row, s.col = s.row+1, 0
		default:
			s.ensure()
			for len(s.lines[s.row]) < s.col {
				s.lines[s.row] = append(s.lines[s.row], ' ')
			}
			if s.col < len(s.lines[s.row]) {
				s.lines[s.row][s.col] = r
			} else {
				s.lines[s.row] = append(s.lines[s.row], r)
			}
			s.col += 1
		}
	}
	return len(data), nil
}

func (s *virtualScreen) ensure() {
	for len(s.lines) <= s.row {
		s.lines = append(s.lines, []rune{})
	}
}

// Screen is every line on the screen, the panel's last
func (s *virtualScreen) Screen() string {
	lines := []string{}
	for _, line := range s.lines {
		lines = append(lines, string(line))
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

var _ = Describe("The plan panel", func() {
	BeforeEach(func() {
		// the panel only ever runs in colour, and these specs read what a reporter prints in colour
		if value, set := os.LookupEnv("GINKGO_NO_COLOR"); set {
			os.Unsetenv("GINKGO_NO_COLOR")
			DeferCleanup(os.Setenv, "GINKGO_NO_COLOR", value)
		}
	})

	colored := func(color, text string) string {
		return formatter.New(formatter.ColorModeTerminal).F("{{"+color+"}}%s{{/}}", text)
	}

	Describe("following a suite's progress from what it prints", func() {
		var progress specProgress
		// feed gives progress the chunks a byte at a time, as the worst a pipe could split them
		feed := func(chunks ...string) {
			for _, chunk := range chunks {
				for i := 0; i < len(chunk); i++ {
					progress.feed([]byte{chunk[i]})
				}
			}
		}

		BeforeEach(func() {
			progress = newSpecProgress()
		})

		Describe("what the reporter prints at each verbosity", func() {
			at := func(seconds float64) time.Duration { return time.Duration(seconds * float64(time.Second)) }
			location := types.CodeLocation{FileName: "/proj/alpha_test.go", LineNumber: 12}
			// lookalikes is spec output that looks like a denoter or a header to a reader who goes by the characters alone
			lookalikes := strings.Join([]string{
				"• F P S",
				"•",
				"S",
				"P",
				"F",
				"• [FAILED] [0.001 seconds]",
				"[FAILED] in [It] - boom",
				"P [PENDING]",
				"S [SKIPPED] [0.004 seconds]",
				"\x1b[1m\x1b[38;5;10m•\x1b[0m",
				colored("red", "S"),
				colored("green", "• [FAILED] [0.001 seconds]"),
				colored("green", "• passed"),
				"[BeforeSuite] [FAILED] [0.001 seconds]",
			}, "\n") + "\n"
			specs := []types.SpecReport{
				{LeafNodeType: types.NodeTypeIt, LeafNodeText: "passes • S", LeafNodeLocation: location, State: types.SpecStatePassed, RunTime: at(0.012),
					CapturedGinkgoWriterOutput: lookalikes},
				{LeafNodeType: types.NodeTypeIt, LeafNodeText: "fails [FAILED]", LeafNodeLocation: location, State: types.SpecStateFailed, RunTime: at(0.02),
					CapturedGinkgoWriterOutput: lookalikes,
					Failure: types.Failure{Message: "• [FAILED] [0.001 seconds]\nboom", Location: location, FailureNodeType: types.NodeTypeIt,
						FailureNodeContext: types.FailureNodeIsLeafNode, FailureNodeLocation: location}},
				{LeafNodeType: types.NodeTypeIt, LeafNodeText: "P", LeafNodeLocation: location, State: types.SpecStatePending},
				{LeafNodeType: types.NodeTypeIt, LeafNodeText: "S", LeafNodeLocation: location, State: types.SpecStateSkipped},
				{LeafNodeType: types.NodeTypeIt, LeafNodeText: "skips itself", LeafNodeLocation: location, State: types.SpecStateSkipped, RunTime: at(0.003),
					Failure: types.Failure{Message: "S [SKIPPED]", Location: location, FailureNodeType: types.NodeTypeIt, FailureNodeContext: types.FailureNodeIsLeafNode}},
				{LeafNodeType: types.NodeTypeIt, LeafNodeText: "flakes", LeafNodeLocation: location, State: types.SpecStatePassed, RunTime: at(0.5),
					NumAttempts: 2, MaxFlakeAttempts: 3},
				{LeafNodeType: types.NodeTypeIt, LeafNodeText: "times out", LeafNodeLocation: location, State: types.SpecStateTimedout, RunTime: at(1),
					Failure: types.Failure{Message: "timed out", Location: location, FailureNodeType: types.NodeTypeIt, FailureNodeContext: types.FailureNodeIsLeafNode}},
				{LeafNodeType: types.NodeTypeAfterSuite, LeafNodeLocation: location, State: types.SpecStatePanicked, RunTime: at(0.001),
					Failure: types.Failure{Message: "oh no", ForwardedPanic: "oh no", Location: location, FailureNodeType: types.NodeTypeAfterSuite, FailureNodeContext: types.FailureNodeIsLeafNode}},
			}

			// printed is what a serial suite prints: the reporter's output, with what each spec prints itself in the middle of it
			printed := func(conf types.ReporterConfig) string {
				buffer := &bytes.Buffer{}
				reporter := reporters.NewDefaultReporter(conf, buffer)
				buffer.WriteString("compiled " + colored("green", "•") + "\n")
				report := types.Report{SuiteDescription: "Alpha Suite • - 9/9 specs ", SuitePath: "/proj/alpha", SuiteLabels: []string{"S"},
					SuiteConfig: types.SuiteConfig{RandomSeed: 17}, PreRunStats: types.PreRunStats{SpecsThatWillRun: 6, TotalSpecs: 9}}
				reporter.SuiteWillBegin(report)
				for _, spec := range specs {
					reporter.WillRun(spec)
					if !spec.State.Is(types.SpecStatePending | types.SpecStateSkipped) {
						buffer.WriteString(lookalikes + "and a line it leaves open ")
					}
					reporter.DidRun(spec)
					report.SpecReports = append(report.SpecReports, spec)
				}
				reporter.SuiteDidEnd(report)
				return buffer.String()
			}

			DescribeTable("counts every spec once, by its outcome, whatever the specs print themselves",
				func(conf types.ReporterConfig) {
					out := printed(conf)
					feed(out)
					Ω(progress.total).Should(Equal(6))
					Ω(progress.passed).Should(Equal(2), out)
					Ω(progress.failed).Should(Equal(2), out)
					Ω(progress.pending).Should(Equal(1), out)
					Ω(progress.skipped).Should(Equal(2), out)
					Ω(progress.suiteNodeFailed).Should(BeTrue())
					Ω(string(progress.marks)).Should(Equal(".FPSS.FF"))
					Ω(progress.ran()).Should(Equal(4))

					progress = newSpecProgress()
					random := rand.New(rand.NewSource(GinkgoRandomSeed()))
					for rest := out; len(rest) > 0; {
						n := min(len(rest), 1+random.Intn(40))
						progress.feed([]byte(rest[:n]))
						rest = rest[n:]
					}
					Ω(string(progress.marks)).Should(Equal(".FPSS.FF"), "split anywhere")
				},
				Entry("succinct", types.ReporterConfig{Succinct: true}),
				Entry("succinct, with --force-newlines", types.ReporterConfig{Succinct: true, ForceNewlines: true}),
				Entry("normal", types.ReporterConfig{}),
				Entry("-v", types.ReporterConfig{Verbose: true}),
				Entry("-vv", types.ReporterConfig{VeryVerbose: true}),
				Entry("-v with --show-node-events and --github-output", types.ReporterConfig{Verbose: true, ShowNodeEvents: true, GithubOutput: true}),
			)

			It("reads a parallel suite's header", func() {
				reporter := reporters.NewDefaultReporter(types.ReporterConfig{Succinct: true}, writerFunc(func(data []byte) { feed(string(data)) }))
				reporter.SuiteWillBegin(types.Report{SuiteDescription: "Alpha Suite", SuiteConfig: types.SuiteConfig{RandomSeed: 17, ParallelTotal: 4},
					PreRunStats: types.PreRunStats{SpecsThatWillRun: 3, TotalSpecs: 4}})
				Ω(progress.total).Should(Equal(3))
			})

			It("counts a denoter that follows a line a spec left open", func() {
				feed("[1] \x1b[1mAlpha Suite\x1b[0m - 3/4 specs ", colored("green", "•"), "a spec's output, unfinished ", colored("green", "•"))
				Ω(progress.passed).Should(Equal(2))
			})

			It("counts nothing before the header", func() {
				feed(colored("green", "•"), colored("green", "• [0.001 seconds]"), "\n")
				Ω(progress.total).Should(Equal(-1))
				Ω(progress.marks).Should(BeEmpty())
			})

			It("follows the colours the environment gives the reporter", func() {
				os.Setenv("GINKGO_CLI_COLOR_GREEN", "33")
				DeferCleanup(os.Unsetenv, "GINKGO_CLI_COLOR_GREEN")
				progress = newSpecProgress()
				feed("[1] \x1b[1mAlpha Suite\x1b[0m - 3/4 specs ", "\x1b[38;5;33m•\x1b[0m", "\x1b[38;5;10m•\x1b[0m")
				Ω(progress.passed).Should(Equal(1))
			})
		})

		It("keeps the last line for a suite without a header", func() {
			feed("=== RUN   TestMigrations\napplying 01\n\x1b[1mapplying 02\x1b[0m")
			Ω(progress.total).Should(Equal(-1))
			Ω(progress.lastLine()).Should(Equal("applying 02"))
			feed("\r\n------------------------------\n")
			Ω(progress.lastLine()).Should(Equal("applying 02"))
			feed("10%\r20%")
			Ω(progress.lastLine()).Should(Equal("20%"))
		})
	})

	Describe("drawing", func() {
		var screen *virtualScreen
		var panel *planPanel
		var now time.Time
		var width, height int

		BeforeEach(func() {
			screen = &virtualScreen{}
			now = time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
			width, height = 80, 24
			panel = newPlanPanel("test", 8, 3, screen, screen, func() (int, int) { return width, height }, func() time.Time { return now })
		})

		It("draws a line per running suite, in queue order, with a footer", func() {
			web := panel.newSuite(2, "./web", 4)
			api := panel.newSuite(0, "./integration", 2)
			web.begin()
			api.begin()
			now = now.Add(42 * time.Second)
			api.suiteOutput().Stdout.Write([]byte("[1] \x1b[1mIntegration Suite\x1b[0m - 480/500 specs " + strings.Repeat(colored("green", "•"), 4) +
				"\n" + colored("red", "• [FAILED] [1.000 seconds]") + "\n------\n" + strings.Repeat(colored("green", "•"), 3)))
			web.suiteOutput().Stdout.Write([]byte("starting the web server\n"))
			panel.redraw()
			Ω(screen.Screen()).Should(Equal(strings.Join([]string{
				"  ● ./integration   2 procs    0:42   ••••F•••   (8 of 480)",
				"  ● ./web           4 procs    0:42   starting the web server",
				"  plan test   2 running · 1 queued · 0 done · 1 failed · 6/8 procs",
			}, "\n")))
		})

		It("takes a parallel suite's progress from its spec reports, and not from what its reporter prints", func() {
			s := panel.newSuite(0, "./a", 2)
			s.begin()
			reporter := reporters.NewDefaultReporter(types.ReporterConfig{Succinct: true}, s.suiteOutput().ColorStdout)
			progress := s.reporter()
			began := types.Report{SuiteDescription: "A Suite", SuiteConfig: types.SuiteConfig{ParallelTotal: 2}, PreRunStats: types.PreRunStats{SpecsThatWillRun: 4, TotalSpecs: 5}}
			progress.SuiteWillBegin(began)
			reporter.SuiteWillBegin(began)
			for _, state := range []types.SpecState{types.SpecStatePassed, types.SpecStateSkipped, types.SpecStateFailed, types.SpecStatePending} {
				spec := types.SpecReport{LeafNodeType: types.NodeTypeIt, State: state, RunningInParallel: true, CapturedStdOutErr: colored("green", "•")}
				progress.DidRun(spec)
				reporter.DidRun(spec)
			}
			suiteNode := types.SpecReport{LeafNodeType: types.NodeTypeBeforeSuite, State: types.SpecStatePassed, RunningInParallel: true}
			progress.DidRun(suiteNode)
			reporter.DidRun(suiteNode)
			panel.redraw()
			Ω(screen.Screen()).Should(HavePrefix("  ● ./a   2 procs    0:00   •SFP   (2 of 4)\n"))
		})

		It("prints a finished suite's output whole above the panel, never mixed with another suite's", func() {
			a, b := panel.newSuite(0, "./a", 1), panel.newSuite(1, "./b", 1)
			a.begin()
			b.begin()
			a.suiteOutput().Stdout.Write([]byte("a one\n"))
			b.suiteOutput().Stdout.Write([]byte("b one\n"))
			a.suiteOutput().Stderr.Write([]byte("a two\n"))
			b.suiteOutput().Stdout.Write([]byte("b two"))
			panel.redraw()
			Ω(strings.Split(screen.Screen(), "\n")).Should(HaveLen(3), "the panel alone")

			b.finish(true)
			Ω(screen.Screen()).Should(Equal(strings.Join([]string{
				"b one",
				"b two",
				"  ● ./a   1 proc     0:00   a one",
				"  plan test   1 running · 1 queued · 1 done · 1 failed · 1/8 procs",
			}, "\n")))

			a.finish(false)
			Ω(screen.Screen()).Should(HavePrefix("b one\nb two\na one\na two\n  plan test   0 running · 1 queued · 2 done"))
		})

		It("writes the CLI's own output above the panel, on a line of its own", func() {
			panel.newSuite(0, "./a", 1).begin()
			panel.cliStdout().Write([]byte("Failed to compile b:"))
			Ω(screen.Screen()).Should(Equal("Failed to compile b:\n  ● ./a   1 proc     0:00\n  plan test   1 running · 2 queued · 0 done · 0 failed · 1/8 procs"))
		})

		Describe("on a narrow terminal", func() {
			BeforeEach(func() {
				s := panel.newSuite(0, "./a", 1)
				s.begin()
				s.suiteOutput().Stdout.Write([]byte("[1] \x1b[1mA Suite\x1b[0m - 9/9 specs " + strings.Repeat(colored("green", "•"), 9)))
				t := panel.newSuite(1, "./a-suite-with-a-long-name", 1)
				t.begin()
				t.suiteOutput().Stdout.Write([]byte("a very long line that will never fit in a narrow terminal\n"))
			})

			It("gives up the dots before the count", func() {
				width = 65
				panel.redraw()
				Ω(screen.Screen()).Should(HavePrefix("  ● ./a                          1 proc     0:00   ••   (9 of 9)\n"))
			})

			It("cuts every line short of the terminal's last column, with an ellipsis", func() {
				for _, width = range []int{60, 40, 24, 12, 3, 1} {
					screen = &virtualScreen{}
					panel.stdout, panel.drawn, panel.frame = screen, 0, ""
					panel.redraw()
					lines := strings.Split(screen.Screen(), "\n")
					if width > 1 {
						Ω(lines).Should(HaveLen(3), "width %d", width)
					}
					for _, line := range lines {
						Ω(utf8.RuneCountInString(line)).Should(BeNumerically("<=", max(0, width-1)), "width %d: %q", width, line)
					}
					if width == 40 {
						Ω(lines[1]).Should(Equal("  ● ./a-suite-with-a-long-name   1 pro…"))
						Ω(lines[2]).Should(Equal("  plan test   2 running · 1 queued · 0…"))
					}
				}
			})
		})

		It("never draws more lines than the terminal has rows", func() {
			height = 4
			for i := range 3 {
				panel.newSuite(i, "./s"+strconv.Itoa(i), 1).begin()
			}
			Ω(screen.Screen()).Should(Equal(strings.Join([]string{
				"  ● ./s0   1 proc     0:00",
				"  … and 2 more",
				"  plan test   3 running · 0 queued · 0 done · 0 failed · 3/8 procs",
			}, "\n")))
		})

		It("writes nothing when the frame has not changed", func() {
			panel.newSuite(0, "./a", 1).begin()
			before := screen.Screen()
			lines := len(screen.lines)
			panel.redraw()
			Ω(screen.Screen()).Should(Equal(before))
			Ω(screen.lines).Should(HaveLen(lines))
		})

		It("clears itself at once on interrupt, draws nothing after, and still prints each suite whole when it finishes", func() {
			panel.start()
			DeferCleanup(panel.close)
			s := panel.newSuite(0, "./a", 1)
			s.begin()
			s.suiteOutput().Stdout.Write([]byte("a one\n"))
			Ω(screen.Screen()).Should(ContainSubstring("plan test"))
			panel.interrupt()
			Ω(screen.Screen()).Should(BeEmpty())

			now = now.Add(time.Minute)
			panel.newSuite(1, "./b", 1).begin()
			s.suiteOutput().Stdout.Write([]byte("a two\n"))
			panel.cliStdout().Write([]byte("from the CLI\n"))
			Consistently(screen.Screen, 3*planPanelRedrawInterval).Should(Equal("from the CLI"))
			s.finish(false)
			Ω(screen.Screen()).Should(Equal("from the CLI\na one\na two"))
		})

		It("clears itself when it closes, and prints what a suite still holds", func() {
			panel.start()
			s := panel.newSuite(0, "./a", 1)
			s.begin()
			s.suiteOutput().Stdout.Write([]byte("a one\n"))
			panel.close()
			Ω(screen.Screen()).Should(Equal("a one"))
		})
	})

	Describe("when a plan draws one", func() {
		var plan *selectedPlan
		var env map[string]string
		lookupEnv := func(key string) (string, bool) {
			value, ok := env[key]
			return value, ok
		}

		BeforeEach(func() {
			plan = &selectedPlan{entries: []*planEntry{{}, {}}}
			env = map[string]string{"TERM": "xterm-256color"}
		})

		It("draws one on an interactive terminal", func() {
			Ω(planPanelWanted(plan, lookupEnv, true)).Should(BeTrue())
		})

		It("draws one with -v or -vv", func() {
			plan.base.reporterConfig.Verbose = true
			plan.entries[1].reporterConfig.VeryVerbose = true
			Ω(planPanelWanted(plan, lookupEnv, true)).Should(BeTrue())
		})

		It("draws none when stdout is not a terminal", func() {
			Ω(planPanelWanted(plan, lookupEnv, false)).Should(BeFalse())
		})

		DescribeTable("draws none where the reader may not be a person at a terminal, or the output is not in colour",
			func(key, value string) {
				env[key] = value
				Ω(planPanelWanted(plan, lookupEnv, true)).Should(BeFalse())
			},
			Entry("in CI", "CI", "true"),
			Entry("under Claude Code", "CLAUDECODE", "1"),
			Entry("on a dumb terminal", "TERM", "dumb"),
			Entry("without TERM", "TERM", ""),
			Entry("with GINKGO_NO_COLOR", "GINKGO_NO_COLOR", ""),
		)

		It("draws none with --no-color, in the plan or any entry, or when an entry's env turns colour off", func() {
			plan.base.reporterConfig.NoColor = true
			Ω(planPanelWanted(plan, lookupEnv, true)).Should(BeFalse())
			plan.base.reporterConfig.NoColor = false
			plan.entries[1].reporterConfig.NoColor = true
			Ω(planPanelWanted(plan, lookupEnv, true)).Should(BeFalse())
			plan.entries[1].reporterConfig.NoColor = false
			plan.entries[1].env = []string{"A=1", "GINKGO_NO_COLOR=TRUE"}
			Ω(planPanelWanted(plan, lookupEnv, true)).Should(BeFalse())
		})

		DescribeTable("GINKGO_NO_PANEL turns it off with any value but 0 or false",
			func(value string, wanted bool) {
				env["GINKGO_NO_PANEL"] = value
				Ω(planPanelWanted(plan, lookupEnv, true)).Should(Equal(wanted))
			},
			Entry(nil, "1", false),
			Entry(nil, "true", false),
			Entry(nil, "yes", false),
			Entry(nil, "", true),
			Entry(nil, "0", true),
			Entry(nil, "false", true),
			Entry(nil, "FALSE", true),
		)

		It("draws none when the plan sets panel to false", func() {
			plan.noPanel = true
			Ω(planPanelWanted(plan, lookupEnv, true)).Should(BeFalse())
		})
	})
})

type writerFunc func([]byte)

func (w writerFunc) Write(data []byte) (int, error) {
	w(data)
	return len(data), nil
}
