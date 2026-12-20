package run

import (
	"bytes"
	"fmt"
	"math/rand"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/onsi/ginkgo/v2/formatter"
	"github.com/onsi/ginkgo/v2/reporters"
	"github.com/onsi/ginkgo/v2/types"
)

// virtualScreen is a terminal of a fixed size, with scrollback, that understands the escapes the panel uses, so specs can look at what a person
// would see.  It wraps at the last column, moves to tab stops, scrolls at the bottom row, and keeps the cursor from moving above the top row.  A
// terminal that is resized keeps its rows as they are, cut to the new width.
type virtualScreen struct {
	lock sync.Mutex
	// size is the screen's width and height; 80x24 when it is nil
	size func() (int, int)
	// ambiguousWide has the screen draw East Asian Ambiguous runes two columns wide, as a terminal set to do so does
	ambiguousWide bool
	width         int
	scrollback    []string
	rows          [][]rune
	row, col      int
	wrapNext      bool
	pending       string
}

var screenEscape = regexp.MustCompile(`^\x1b\[([0-9;?]*)([A-Za-z])`)

// wideCell marks the column a wide rune spills into
const wideCell = rune(-1)

// screenRuneWidth is how many columns the virtual screen draws a rune in.  It is the screen's own, so that the panel's arithmetic is checked
// against it.
func screenRuneWidth(r rune) int {
	switch {
	case r >= 0x1100 && r <= 0x115F, r >= 0x231A && r <= 0x231B, r >= 0x2E80 && r <= 0xA4CF, r >= 0xAC00 && r <= 0xD7A3, r >= 0xF900 && r <= 0xFAFF,
		r >= 0xFF00 && r <= 0xFF60, r >= 0x1F300 && r <= 0x1FAFF, r >= 0x20000:
		return 2
	}
	return 1
}

// ambiguousOnScreen are runes of the East Asian Ambiguous class, among them every one the panel draws itself
const ambiguousOnScreen = "●•…·§±×÷éÆÐßαβγΩДЖ"

func (s *virtualScreen) runeWidth(r rune) int {
	if s.ambiguousWide && strings.ContainsRune(ambiguousOnScreen, r) {
		return 2
	}
	return screenRuneWidth(r)
}

func (s *virtualScreen) dimensions() (int, int) {
	if s.size == nil {
		return 80, 24
	}
	return s.size()
}

func (s *virtualScreen) fit() {
	width, height := s.dimensions()
	for len(s.rows) < height {
		s.rows = append(s.rows, []rune{})
	}
	if width < s.width {
		for i, row := range s.rows {
			s.rows[i] = row[:min(len(row), width)]
		}
		s.col = min(s.col, width-1)
	}
	s.width = width
}

func (s *virtualScreen) lineFeed() {
	if s.row == len(s.rows)-1 {
		s.scrollback = append(s.scrollback, cellsString(s.rows[0]))
		s.rows = append(s.rows[1:], []rune{})
	} else {
		s.row += 1
	}
}

func (s *virtualScreen) Write(data []byte) (int, error) {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.fit()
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
				s.row, s.wrapNext = max(0, s.row-n), false
			case "K":
				s.rows[s.row] = s.rows[s.row][:min(s.col, len(s.rows[s.row]))]
			case "J":
				s.rows[s.row] = s.rows[s.row][:min(s.col, len(s.rows[s.row]))]
				for i := s.row + 1; i < len(s.rows); i++ {
					s.rows[i] = []rune{}
				}
			}
			continue
		}
		r, size := utf8.DecodeRuneInString(text)
		text = text[size:]
		switch {
		case r == '\r':
			s.col, s.wrapNext = 0, false
		case r == '\n':
			s.lineFeed()
			s.col, s.wrapNext = 0, false
		case r == '\t':
			s.col, s.wrapNext = min(s.width-1, (s.col/8+1)*8), false
		case r < 0x20:
		default:
			w := s.runeWidth(r)
			if s.wrapNext || s.col+w > s.width {
				s.lineFeed()
				s.col, s.wrapNext = 0, false
			}
			s.put(r)
			if w == 2 {
				s.put(wideCell)
			}
			if s.col >= s.width {
				s.col, s.wrapNext = s.width-1, true
			}
		}
	}
	return len(data), nil
}

func (s *virtualScreen) put(r rune) {
	row := s.rows[s.row]
	for len(row) <= s.col {
		row = append(row, ' ')
	}
	row[s.col] = r
	s.rows[s.row] = row
	s.col += 1
}

func cellsString(row []rune) string {
	out := []rune{}
	for _, r := range row {
		if r != wideCell {
			out = append(out, r)
		}
	}
	return strings.TrimRight(string(out), " ")
}

// Screen is every row of the scrollback and the screen, the panel's last
func (s *virtualScreen) Screen() string {
	s.lock.Lock()
	defer s.lock.Unlock()
	lines := slices.Clone(s.scrollback)
	for _, row := range s.rows {
		lines = append(lines, cellsString(row))
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

// blockingTerminal is a terminal that stops reading until it is released, as one does after ^S
type blockingTerminal struct {
	screen   *virtualScreen
	released chan struct{}
	blocked  atomic.Bool
}

func (t *blockingTerminal) Write(data []byte) (int, error) {
	t.blocked.Store(true)
	<-t.released
	return t.screen.Write(data)
}

// stallingTerminal holds the write that carries a marker until it is released, and keeps every write it gets
type stallingTerminal struct {
	screen  *virtualScreen
	marker  string
	stalled atomic.Bool
	release chan struct{}

	lock   sync.Mutex
	writes []string
}

func (t *stallingTerminal) Write(data []byte) (int, error) {
	if strings.Contains(string(data), t.marker) {
		t.stalled.Store(true)
		<-t.release
	}
	t.lock.Lock()
	t.writes = append(t.writes, string(data))
	t.lock.Unlock()
	return t.screen.Write(data)
}

func (t *stallingTerminal) written() []string {
	t.lock.Lock()
	defer t.lock.Unlock()
	return slices.Clone(t.writes)
}

// slowTerminal takes each write a while, and always takes it
type slowTerminal struct {
	screen *virtualScreen
	delay  time.Duration
}

func (t *slowTerminal) Write(data []byte) (int, error) {
	time.Sleep(t.delay)
	return t.screen.Write(data)
}

// countingTerminal counts the writes that reach it
type countingTerminal struct {
	screen *virtualScreen
	writes atomic.Int64
}

func (t *countingTerminal) Write(data []byte) (int, error) {
	t.writes.Add(1)
	return t.screen.Write(data)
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

			It("reads the header of a suite run with a negative seed", func() {
				feed("[-1] \x1b[1mAlpha Suite\x1b[0m - 3/4 specs ", colored("green", "•"))
				Ω(progress.total).Should(Equal(3))
				Ω(progress.passed).Should(Equal(1))
			})

			It("reads the header after a line the suite left unfinished before it", func() {
				feed("init says hi [1] \x1b[1mAlpha Suite\x1b[0m - 3/4 specs ", colored("green", "•"), colored("green", "•"))
				Ω(progress.total).Should(Equal(3))
				Ω(progress.passed).Should(Equal(2))
			})

			It("counts a denoter after spec output that closes its own colour without a full reset", func() {
				feed("[1] \x1b[1mAlpha Suite\x1b[0m - 3/3 specs ", colored("green", "•"), "\x1b[31mlog line\x1b[39m\n", colored("green", "•"),
					"\x1b[1;4mbold\x1b[22;24m ", colored("green", "•"), "\x1b[1mstill bold ", colored("green", "•"))
				Ω(progress.passed).Should(Equal(3), "the last denoter is printed while bold is in effect")
			})

			It("follows the colours the suite's own env gives the reporter", func() {
				progress = newSpecProgress("GINKGO_CLI_COLOR_GREEN=42")
				feed("[1] \x1b[1mAlpha Suite\x1b[0m - 3/4 specs ", "\x1b[38;5;42m•\x1b[0m", "\x1b[38;5;42m•\x1b[0m", "\x1b[38;5;10m•\x1b[0m")
				Ω(progress.passed).Should(Equal(2))
			})

			It("chooses the colours as the formatter does", func() {
				DeferCleanup(os.Unsetenv, "GINKGO_CLI_COLOR_GREEN")
				DeferCleanup(os.Unsetenv, "GINKGO_CLI_COLOR_CORAL")
				for _, value := range []string{"", "42", "bright-green", "blue", "256", "-1", "nope"} {
					os.Setenv("GINKGO_CLI_COLOR_GREEN", value)
					os.Setenv("GINKGO_CLI_COLOR_CORAL", value)
					f := formatter.New(formatter.ColorModeTerminal)
					colors := reporterColors(os.Getenv, nil)
					for color, escape := range colors {
						Ω(escape).Should(Equal(f.F("{{"+color+"}}")), "%s with %q", color, value)
					}
					Ω(reporterColors(func(string) string { return "" }, []string{"GINKGO_CLI_COLOR_GREEN=" + value})["green"]).Should(Equal(f.F("{{green}}")), value)
				}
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
		size := func() (int, int) { return width, height }

		BeforeEach(func() {
			width, height = 80, 24
			screen = &virtualScreen{size: size}
			now = time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
			panel = newPlanPanel("test", 8, 3, screen, screen, size, func() time.Time { return now })
		})

		// panelRows is how many of the screen's rows hold a line of the panel
		panelRows := func() int {
			return len(regexp.MustCompile(`(?m)^  (●|plan test)`).FindAllString(screen.Screen(), -1))
		}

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

		It("reads a serial suite's progress in the colours its env gives the reporter", func() {
			s := panel.newSuite(0, "./a", 1, "GINKGO_CLI_COLOR_GREEN=42", "GINKGO_CLI_COLOR_RED=1")
			s.begin()
			s.suiteOutput().Stdout.Write([]byte("[1] \x1b[1mA Suite\x1b[0m - 3/3 specs \x1b[38;5;42m•\x1b[0m" + colored("green", "•") +
				"\n\x1b[38;5;1m• [FAILED] [0.010 seconds]\x1b[0m\n"))
			panel.redraw()
			Ω(screen.Screen()).Should(HavePrefix("  ● ./a   1 proc     0:00   •F   (2 of 3)\n"))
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
			panel.redraw()
			Ω(screen.Screen()).Should(Equal(strings.Join([]string{
				"b one",
				"b two",
				"  ● ./a   1 proc     0:00   a one",
				"  plan test   1 running · 1 queued · 1 done · 1 failed · 1/8 procs",
			}, "\n")))

			a.finish(false)
			panel.redraw()
			Ω(screen.Screen()).Should(HavePrefix("b one\nb two\na one\na two\n  plan test   0 running · 1 queued · 2 done"))
		})

		It("keeps a line a suite leaves unfinished on stderr, and draws the panel below it", func() {
			a, b := panel.newSuite(0, "./a", 1), panel.newSuite(1, "./b", 1)
			a.begin()
			b.begin()
			a.suiteOutput().Stderr.Write([]byte(`Found no test suites, did you forget to run "ginkgo bootstrap"?`))
			a.finish(true)
			panel.redraw()
			now = now.Add(2 * time.Second)
			panel.redraw()
			b.suiteOutput().Stdout.Write([]byte("b one\n"))
			b.finish(false)
			panel.redraw()
			Ω(screen.Screen()).Should(Equal(strings.Join([]string{
				`Found no test suites, did you forget to run "ginkgo bootstrap"?`,
				"b one",
				"  plan test   0 running · 1 queued · 2 done · 1 failed · 0/8 procs",
			}, "\n")))
		})

		It("writes the CLI's own output above the panel, on a line of its own", func() {
			panel.newSuite(0, "./a", 1).begin()
			panel.cliStdout().Write([]byte("Failed to compile b:"))
			panel.redraw()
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
				width = 66
				panel.redraw()
				Ω(screen.Screen()).Should(HavePrefix("  ● ./a                          1 proc     0:00   •   (9 of 9)\n"))
			})

			It("cuts every line short of the terminal's last column, with an ellipsis", func() {
				for _, width = range []int{60, 40, 24, 12, 3} {
					screen = &virtualScreen{size: size}
					panel.stdout, panel.drawn, panel.frame = screen, 0, ""
					panel.redraw()
					lines := strings.Split(screen.Screen(), "\n")
					Ω(lines).Should(HaveLen(3), "width %d", width)
					for _, line := range lines {
						Ω(utf8.RuneCountInString(line)).Should(BeNumerically("<=", max(0, width-1)), "width %d: %q", width, line)
					}
					if width == 40 {
						Ω(lines[1]).Should(Equal("  ● ./a-suite-with-a-long-name   1 p…"))
						Ω(lines[2]).Should(Equal("  plan test   2 running · 1 queued …"))
					}
				}
			})
		})

		Describe("lines whose columns are not their runes", func() {
			var s *panelSuite
			BeforeEach(func() {
				s = panel.newSuite(0, "./a", 1)
				s.begin()
			})

			// redrawsCleanly redraws the panel as its clock moves, and checks that it is drawn once, with nothing of an earlier frame left over
			redrawsCleanly := func() {
				GinkgoHelper()
				for range 5 {
					now = now.Add(time.Second)
					panel.redraw()
				}
				Ω(panelRows()).Should(Equal(2), screen.Screen())
				Ω(strings.Split(screen.Screen(), "\n")).Should(HaveLen(2), screen.Screen())
			}

			It("draws a tab as a space", func() {
				s.suiteOutput().Stdout.Write([]byte(strings.Repeat("column\t", 12) + "end\n"))
				redrawsCleanly()
				Ω(screen.Screen()).Should(ContainSubstring("column column column"))
			})

			It("allows a wide rune two columns", func() {
				s.suiteOutput().Stdout.Write([]byte(strings.Repeat("⌚", 40) + "\n"))
				redrawsCleanly()
				s.suiteOutput().Stdout.Write([]byte(strings.Repeat("漢字", 40) + "\n"))
				redrawsCleanly()
			})

			Describe("on a terminal that draws ambiguous runes two columns wide", func() {
				BeforeEach(func() {
					screen.ambiguousWide = true
				})

				It("allows a long run of passed specs the columns they take", func() {
					s.suiteOutput().Stdout.Write([]byte("[1] \x1b[1mA Suite\x1b[0m - 900/900 specs " + strings.Repeat(colored("green", "•"), 600)))
					redrawsCleanly()
					for _, width = range []int{120, 79, 40, 20} {
						redrawsCleanly()
					}
				})

				It("allows the runes of a suite's text the columns they take", func() {
					s.suiteOutput().Stdout.Write([]byte(strings.Repeat("§±×÷éÆ●", 30) + "\n"))
					redrawsCleanly()
					for _, width = range []int{60, 30} {
						redrawsCleanly()
					}
				})

				It("allows the runes of a suite's label", func() {
					panel.newSuite(1, "./"+strings.Repeat("é§", 40), 1).begin()
					panel.redraw()
					Ω(panelRows()).Should(Equal(3), screen.Screen())
				})

				It("gives every rune the panel draws two columns", func() {
					for _, r := range "●•…·" {
						Ω(cells(r)).Should(Equal(2), string(r))
					}
					for _, r := range ambiguousOnScreen {
						Ω(cells(r)).Should(BeNumerically(">=", screen.runeWidth(r)), string(r))
					}
				})
			})

			It("draws a control character in a label or the plan's name as a space", func() {
				panel = newPlanPanel("night\tbuild\n\x1b[2J", 8, 3, screen, screen, size, func() time.Time { return now })
				s = panel.newSuite(0, "./a\tb\n\x1b[2J\u009bX", 1)
				s.begin()
				s.suiteOutput().Stdout.Write([]byte("last\x00line\u009b\n"))
				for range 3 {
					panel.redraw()
				}
				lines := strings.Split(screen.Screen(), "\n")
				Ω(lines).Should(HaveLen(2), screen.Screen())
				Ω(lines[0]).Should(HavePrefix("  ● ./a b  [2J X   1 proc     0:00   last"))
				Ω(lines[1]).Should(HavePrefix("  plan night build  [2J   1 running"))
			})

			It("redraws after the terminal narrows", func() {
				s.suiteOutput().Stdout.Write([]byte(strings.Repeat("⌚\t", 20) + "\n"))
				width = 100
				redrawsCleanly()
				width = 50
				redrawsCleanly()
				width = 30
				redrawsCleanly()
			})
		})

		It("never draws more lines than the terminal has rows", func() {
			height = 4
			for i := range 3 {
				panel.newSuite(i, "./s"+strconv.Itoa(i), 1).begin()
			}
			panel.redraw()
			Ω(screen.Screen()).Should(Equal(strings.Join([]string{
				"  ● ./s0   1 proc     0:00",
				"  … and 2 more",
				"  plan test   3 running · 0 queued · 0 done · 0 failed · 3/8 procs",
			}, "\n")))
		})

		It("draws nothing on a terminal of two rows or fewer, and still prints each suite whole", func() {
			height = 2
			a, b := panel.newSuite(0, "./a", 1), panel.newSuite(1, "./b", 1)
			a.begin()
			b.begin()
			a.suiteOutput().Stdout.Write([]byte("a one\n"))
			panel.redraw()
			Ω(screen.Screen()).Should(BeEmpty())
			a.finish(false)
			panel.redraw()
			Ω(screen.Screen()).Should(Equal("a one"))
		})

		It("writes nothing when the frame has not changed", func() {
			panel.newSuite(0, "./a", 1).begin()
			panel.redraw()
			before := screen.Screen()
			lines := len(screen.rows)
			panel.redraw()
			Ω(screen.Screen()).Should(Equal(before))
			Ω(screen.rows).Should(HaveLen(lines))
		})

		It("leaves the terminal to the renderer: what a suite prints reaches it only when the renderer runs", func() {
			terminal := &countingTerminal{screen: screen}
			panel.stdout, panel.stderr = terminal, terminal
			s := panel.newSuite(0, "./a", 1)
			s.begin()
			panel.redraw()
			writes := terminal.writes.Load()
			for i := range 10 {
				now = now.Add(time.Second)
				s.suiteOutput().Stdout.Write([]byte(fmt.Sprintf("line %d\n", i)))
			}
			Ω(terminal.writes.Load()).Should(Equal(writes))
			panel.redraw()
			Ω(terminal.writes.Load()).Should(Equal(writes + 1))
		})

		It("never holds up a suite, a reporter or the scheduler while the terminal stops reading, and prints everything in order once it reads again", func() {
			terminal := &blockingTerminal{screen: screen, released: make(chan struct{})}
			panel.stdout, panel.stderr = terminal, terminal
			panel.start()
			done := make(chan struct{})
			go func() {
				defer GinkgoRecover()
				defer close(done)
				a, b := panel.newSuite(0, "./a", 1), panel.newSuite(1, "./b", 2)
				a.begin()
				Eventually(terminal.blocked.Load).Should(BeTrue())
				a.suiteOutput().Stdout.Write([]byte("a one\n"))
				panel.cliStdout().Write([]byte("compiled b\n"))
				b.begin()
				b.reporter().SuiteWillBegin(types.Report{PreRunStats: types.PreRunStats{SpecsThatWillRun: 1}})
				b.reporter().DidRun(types.SpecReport{LeafNodeType: types.NodeTypeIt, State: types.SpecStatePassed})
				b.suiteOutput().Stdout.Write([]byte(strings.Repeat("b says a lot\n", 1000)))
				a.suiteOutput().Stderr.Write([]byte("a two\n"))
				a.finish(false)
				panel.interrupt()
				b.finish(false)
			}()
			Eventually(done).Should(BeClosed())
			close(terminal.released)
			panel.close()
			Ω(screen.Screen()).Should(Equal("compiled b\na one\na two\n" + strings.TrimSuffix(strings.Repeat("b says a lot\n", 1000), "\n")))
		})

		It("clears itself at once on interrupt, draws nothing after, and still prints each suite whole when it finishes", func() {
			panel.start()
			DeferCleanup(panel.close)
			s := panel.newSuite(0, "./a", 1)
			s.begin()
			s.suiteOutput().Stdout.Write([]byte("a one\n"))
			Eventually(screen.Screen).Should(ContainSubstring("plan test"))
			panel.interrupt()
			Eventually(screen.Screen).Should(BeEmpty())

			now = now.Add(time.Minute)
			panel.newSuite(1, "./b", 1).begin()
			s.suiteOutput().Stdout.Write([]byte("a two\n"))
			panel.cliStdout().Write([]byte("from the CLI\n"))
			Eventually(screen.Screen).Should(Equal("from the CLI"))
			Consistently(screen.Screen, 3*planPanelRedrawInterval).Should(Equal("from the CLI"))
			s.finish(false)
			Eventually(screen.Screen).Should(Equal("from the CLI\na one\na two"))
		})

		It("draws no frame it drew before an interrupt, after the interrupt, when the interrupt arrives while it prints", func() {
			terminal := &stallingTerminal{screen: screen, marker: "BIG", release: make(chan struct{})}
			panel.stdout, panel.stderr = terminal, terminal
			panel.start()
			DeferCleanup(panel.close)
			a, b := panel.newSuite(0, "./a", 1), panel.newSuite(1, "./b", 1)
			a.begin()
			b.begin()
			Eventually(screen.Screen).Should(ContainSubstring("plan test"))

			b.suiteOutput().Stdout.Write([]byte("BIG\n" + strings.Repeat("a long finished suite\n", 1000)))
			b.finish(false)
			Eventually(terminal.stalled.Load).Should(BeTrue())
			panel.interrupt()
			close(terminal.release)

			Eventually(screen.Screen).Should(And(HavePrefix("BIG\n"), HaveSuffix("a long finished suite")))
			Consistently(screen.Screen, 3*planPanelRedrawInterval).ShouldNot(ContainSubstring("plan test"))
			writes := terminal.written()
			after := slices.IndexFunc(writes, func(w string) bool { return strings.Contains(w, "BIG") })
			Ω(after).Should(BeNumerically(">=", 0))
			for _, w := range writes[after+1:] {
				Ω(w).ShouldNot(ContainSubstring("plan test"), "a frame drawn after the interrupt")
			}
		})

		Describe("when the terminal never reads again", func() {
			var terminal *blockingTerminal
			var abandon chan struct{}
			var release func()

			BeforeEach(func() {
				terminal = &blockingTerminal{screen: screen, released: make(chan struct{})}
				abandon = make(chan struct{})
				panel.stdout, panel.stderr, panel.abandon, panel.writeGrace = terminal, terminal, abandon, 200*time.Millisecond
				var once sync.Once
				release = func() { once.Do(func() { close(terminal.released) }) }
				DeferCleanup(func() {
					release()
					Eventually(panel.finished).Should(BeClosed())
				})
				panel.start()
				a := panel.newSuite(0, "./a", 1)
				a.begin()
				Eventually(terminal.blocked.Load).Should(BeTrue())
				a.suiteOutput().Stdout.Write([]byte("a one\n"))
				a.finish(false)
			})

			It("waits for what it still owes while the CLI has not given up on the terminal, and stops waiting when it has", func() {
				closed := make(chan struct{})
				go func() {
					defer close(closed)
					panel.close()
				}()
				Consistently(closed, 3*planPanelRedrawInterval).ShouldNot(BeClosed())
				close(abandon)
				Eventually(closed, 3*time.Second).Should(BeClosed())
			})

			It("prints nothing more once it has stopped waiting", func() {
				closed := make(chan struct{})
				go func() {
					defer close(closed)
					panel.close()
				}()
				close(abandon)
				Eventually(closed, 3*time.Second).Should(BeClosed())
				release()
				Eventually(panel.finished).Should(BeClosed())
				Ω(screen.Screen()).ShouldNot(ContainSubstring("a one"))
			})
		})

		Describe("when the CLI has stopped waiting for its children's output and the terminal still reads", func() {
			var abandon chan struct{}

			BeforeEach(func() {
				abandon = make(chan struct{})
				close(abandon)
				panel.abandon = abandon
			})

			holdOutput := func(suites int) string {
				want := []string{}
				for i := range suites {
					s := panel.newSuite(i, fmt.Sprintf("./s%d", i), 1)
					s.begin()
					for j := range 6 {
						line := fmt.Sprintf("suite %d line %d\n", i, j)
						want = append(want, line)
						if j%2 == 0 {
							s.suiteOutput().Stdout.Write([]byte(line))
						} else {
							s.suiteOutput().Stderr.Write([]byte(line))
						}
					}
				}
				return strings.TrimSuffix(strings.Join(want, ""), "\n")
			}

			It("prints everything a suite held, in order, when it closes", func() {
				panel.start()
				want := holdOutput(5)
				panel.close()
				Ω(screen.Screen()).Should(Equal(want))
			})

			It("prints everything to a terminal that takes each write slowly, however long that takes in all", func() {
				panel.stdout, panel.stderr, panel.writeGrace = &slowTerminal{screen: screen, delay: 50 * time.Millisecond}, &slowTerminal{screen: screen, delay: 50 * time.Millisecond}, 400*time.Millisecond
				panel.start()
				want := holdOutput(4)
				started := time.Now()
				panel.close()
				Ω(time.Since(started)).Should(BeNumerically(">", 2*panel.writeGrace), "the whole takes longer than the grace for one write")
				Ω(screen.Screen()).Should(Equal(want))
			})
		})

		It("clears itself when it closes, and prints what a suite still holds", func() {
			panel.start()
			s := panel.newSuite(0, "./a", 1)
			s.begin()
			s.suiteOutput().Stdout.Write([]byte("a one\n"))
			Eventually(screen.Screen).Should(ContainSubstring("plan test"))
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

		DescribeTable("GINKGO_NO_PANEL turns it off with any value, trimmed, but empty, 0, or false in any case",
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
			Entry(nil, "False", true),
			Entry(nil, " 0 ", true),
			Entry(nil, " false\t", true),
			Entry(nil, "  ", true),
			Entry(nil, "00", false),
			Entry(nil, "no", false),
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
