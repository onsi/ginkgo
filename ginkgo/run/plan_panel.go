package run

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/onsi/ginkgo/v2/formatter"
	"github.com/onsi/ginkgo/v2/ginkgo/internal"
	"github.com/onsi/ginkgo/v2/reporters"
	"github.com/onsi/ginkgo/v2/types"
)

const planPanelRedrawInterval = 125 * time.Millisecond

// planPanelWanted reports whether a plan whose suites can overlap draws a panel.  It draws one only on an interactive terminal, and in colour:
// the panel reads a suite's progress from the colours its reporter prints.
func planPanelWanted(plan *selectedPlan, lookupEnv func(string) (string, bool), stdoutIsTerminal bool) bool {
	getenv := func(name string) string {
		value, _ := lookupEnv(name)
		return value
	}
	if !stdoutIsTerminal || plan.noPanel {
		return false
	}
	if off := strings.TrimSpace(getenv("GINKGO_NO_PANEL")); off != "" && off != "0" && !strings.EqualFold(off, "false") {
		return false
	}
	// in CI, or under an agent's harness, no person is watching the terminal, and a redrawn panel is only noise in what is read back
	for _, name := range []string{"CI", "CLAUDECODE"} {
		if getenv(name) != "" {
			return false
		}
	}
	if term := getenv("TERM"); term == "" || term == "dumb" {
		return false
	}
	if _, noColor := lookupEnv("GINKGO_NO_COLOR"); noColor || plan.base.reporterConfig.NoColor {
		return false
	}
	for _, entry := range plan.entries {
		if entry.reporterConfig.NoColor || slices.ContainsFunc(entry.env, func(kv string) bool { return strings.HasPrefix(kv, "GINKGO_NO_COLOR=") }) {
			return false
		}
	}
	return true
}

// planPanel is the block of lines a plan redraws at the bottom of the terminal while its queue runs: one line per running suite, and a footer.
// Every suite holds what it prints, and prints it whole above the panel when it finishes.
type planPanel struct {
	lock           sync.Mutex
	stdout, stderr io.Writer
	size           func() (int, int)
	now            func() time.Time
	f              formatter.Formatter
	name           string
	maxProcs       int
	total          int
	suites         []*panelSuite
	// running is in queue order
	running        []*panelSuite
	done, failed   int
	drawn          int
	frame          string
	lastDraw       time.Time
	midLine        bool
	off            bool
	stop, finished chan struct{}
}

func newPlanPanel(name string, maxProcs, total int, stdout, stderr io.Writer, size func() (int, int), now func() time.Time) *planPanel {
	return &planPanel{
		stdout: stdout, stderr: stderr, size: size, now: now,
		f:    formatter.NewWithNoColorBool(false),
		name: name, maxProcs: maxProcs, total: total,
	}
}

// terminalPanelSize is the size of the terminal on stdout, or 80x24 when the terminal doesn't say
func terminalPanelSize() (int, int) {
	width, height, _ := terminalSize(os.Stdout)
	if width <= 0 {
		width = 80
	}
	if height <= 0 {
		height = 24
	}
	return width, height
}

// start redraws the panel on a ticker, so that the clocks move while no suite prints
func (p *planPanel) start() {
	p.stop, p.finished = make(chan struct{}), make(chan struct{})
	go func() {
		defer close(p.finished)
		ticker := time.NewTicker(planPanelRedrawInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				p.redraw()
			case <-p.stop:
				return
			}
		}
	}()
	p.redraw()
}

func (p *planPanel) redraw() {
	p.lock.Lock()
	defer p.lock.Unlock()
	p.draw()
}

// close takes the panel off the terminal for good, and prints anything a suite still holds
func (p *planPanel) close() {
	if p.stop != nil {
		close(p.stop)
		<-p.finished
		p.stop = nil
	}
	p.interrupt()
	p.lock.Lock()
	defer p.lock.Unlock()
	for _, s := range p.suites {
		s.printHeld()
	}
}

// interrupt takes the panel off the terminal.  Suites still hold their output and print it whole when they finish.
func (p *planPanel) interrupt() {
	p.lock.Lock()
	defer p.lock.Unlock()
	p.erase()
	p.off = true
}

// cliStdout writes the CLI's own output above the panel, on a line of its own
func (p *planPanel) cliStdout() io.Writer {
	return panelCLIWriter{panel: p}
}

type panelCLIWriter struct {
	panel *planPanel
}

func (w panelCLIWriter) Write(data []byte) (int, error) {
	p := w.panel
	p.lock.Lock()
	defer p.lock.Unlock()
	p.erase()
	if p.midLine && len(data) > 0 {
		p.write(false, []byte("\n"))
	}
	n, err := p.write(false, data)
	p.draw()
	return n, err
}

func (p *planPanel) write(stderr bool, data []byte) (int, error) {
	if stderr {
		return p.stderr.Write(data)
	}
	if len(data) > 0 {
		p.midLine = data[len(data)-1] != '\n'
	}
	return p.stdout.Write(data)
}

// erase moves to where the panel starts and clears from there down.  The cursor rests at the start of the line below the panel.
func (p *planPanel) erase() {
	if p.drawn > 0 {
		fmt.Fprintf(p.stdout, "\r\x1b[%dA\x1b[J", p.drawn)
		p.drawn, p.frame = 0, ""
	}
}

// draw redraws the panel over itself, line by line, writing nothing when the frame has not changed
func (p *planPanel) draw() {
	if p.off {
		return
	}
	lines := p.render()
	frame := strings.Join(lines, "\n")
	if frame == p.frame {
		return
	}
	out := &strings.Builder{}
	if p.midLine {
		out.WriteString("\n")
		p.midLine = false
	}
	if p.drawn > 0 {
		fmt.Fprintf(out, "\r\x1b[%dA", p.drawn)
	}
	for _, line := range lines {
		out.WriteString(line + "\x1b[K\n")
	}
	out.WriteString("\x1b[J")
	p.stdout.Write([]byte(out.String()))
	p.drawn, p.frame, p.lastDraw = len(lines), frame, p.now()
}

// render is the panel's lines.  None reaches the terminal's last column, where some terminals wrap, and there are never more lines than the
// terminal has rows, because the cursor can't move above the top of the screen.
func (p *planPanel) render() []string {
	width, height := p.size()
	width -= 1
	now := p.now()
	labelWidth := 0
	for _, s := range p.running {
		labelWidth = max(labelWidth, displayWidth(s.label))
	}
	shown, hidden := p.running, 0
	if limit := max(1, height-2); len(shown) > limit {
		shown, hidden = shown[:limit-1], len(shown)-(limit-1)
	}
	lines := []string{}
	for _, s := range shown {
		lines = append(lines, s.render(p.f, width, labelWidth, now))
	}
	if hidden > 0 {
		line := newPanelLine(p.f, width)
		line.add("gray", fmt.Sprintf("  … and %d more", hidden))
		lines = append(lines, line.String())
	}
	return append(lines, p.footer(width))
}

func (p *planPanel) footer(width int) string {
	procs := 0
	for _, s := range p.running {
		procs += s.procs
	}
	queued := p.total - len(p.running) - p.done
	failed := p.failed
	for _, s := range p.running {
		if s.progress.failing() {
			failed += 1
		}
	}
	line := newPanelLine(p.f, width)
	line.add("bold", "  plan "+p.name)
	line.add("gray", fmt.Sprintf("   %d running · %d queued · %d done · ", len(p.running), queued, p.done))
	if failed > 0 {
		line.add("red", fmt.Sprintf("%d failed", failed))
	} else {
		line.add("gray", "0 failed")
	}
	line.add("gray", fmt.Sprintf(" · %d/%d procs", procs, p.maxProcs))
	return line.String()
}

// panelSuite is one suite's part of the panel: what it has printed, held until it finishes, and how far its specs have got
type panelSuite struct {
	panel    *planPanel
	idx      int
	label    string
	procs    int
	started  time.Time
	held     []panelWrite
	progress specProgress
}

type panelWrite struct {
	stderr bool
	data   []byte
}

func (p *planPanel) newSuite(idx int, label string, procs int) *panelSuite {
	s := &panelSuite{panel: p, idx: idx, label: label, procs: procs, progress: newSpecProgress()}
	p.lock.Lock()
	p.suites = append(p.suites, s)
	p.lock.Unlock()
	return s
}

func (s *panelSuite) suiteOutput() internal.SuiteOutput {
	stdout, stderr := panelSuiteStream{suite: s}, panelSuiteStream{suite: s, stderr: true}
	return internal.SuiteOutput{Stdout: stdout, Stderr: stderr, ColorStdout: stdout, ColorStderr: stderr}
}

// reporter follows the spec reports of a parallel suite, which the CLI receives whole.  The suite's printed output then only gives its last line.
func (s *panelSuite) reporter() reporters.Reporter {
	return panelReporter{suite: s}
}

// begin gives the suite a line in the panel
func (s *panelSuite) begin() {
	p := s.panel
	p.lock.Lock()
	defer p.lock.Unlock()
	s.started = p.now()
	at := len(p.running)
	for i, other := range p.running {
		if other.idx > s.idx {
			at = i
			break
		}
	}
	p.running = append(p.running[:at], append([]*panelSuite{s}, p.running[at:]...)...)
	p.draw()
}

// finish takes the suite's line out of the panel and prints what the suite held, whole, above the panel
func (s *panelSuite) finish(failed bool) {
	p := s.panel
	p.lock.Lock()
	defer p.lock.Unlock()
	for i, other := range p.running {
		if other == s {
			p.running = append(p.running[:i], p.running[i+1:]...)
			break
		}
	}
	p.done += 1
	if failed {
		p.failed += 1
	}
	p.erase()
	s.printHeld()
	p.draw()
}

func (s *panelSuite) printHeld() {
	p := s.panel
	if len(s.held) > 0 && p.midLine {
		p.write(false, []byte("\n"))
	}
	for _, w := range s.held {
		p.write(w.stderr, w.data)
	}
	s.held = nil
}

func (s *panelSuite) render(f formatter.Formatter, width, labelWidth int, now time.Time) string {
	line := newPanelLine(f, width)
	if s.progress.failing() {
		line.add("red", "  ●")
	} else {
		line.add("green", "  ●")
	}
	elapsed := now.Sub(s.started)
	label := s.label + strings.Repeat(" ", max(0, labelWidth-displayWidth(s.label)))
	procs := fmt.Sprintf("%d %s", s.procs, internal.PluralizedWord("proc", "procs", s.procs))
	line.add("", fmt.Sprintf(" %s   %-8s   %d:%02d", label, procs, int(elapsed/time.Minute), int(elapsed%time.Minute/time.Second)))

	if s.progress.total < 0 {
		if last := s.progress.lastLine(); last != "" {
			line.add("gray", "   "+last)
		}
		return line.String()
	}
	count := fmt.Sprintf("(%d of %d)", s.progress.ran(), s.progress.total)
	if room := line.room - 3 - 3 - len(count); room > 0 && len(s.progress.marks) > 0 {
		marks := s.progress.marks[max(0, len(s.progress.marks)-room):]
		line.add("", "   ")
		for start := 0; start < len(marks); {
			end := start
			for end < len(marks) && marks[end] == marks[start] {
				end += 1
			}
			color, denoter := specMarkStyle(marks[start])
			line.add(color, strings.Repeat(denoter, end-start))
			start = end
		}
	}
	line.add("", "   "+count)
	return line.String()
}

func specMarkStyle(mark byte) (string, string) {
	switch mark {
	case 'F':
		return "red", "F"
	case 'P':
		return "yellow", "P"
	case 'S':
		return "cyan", "S"
	default:
		return "green", "•"
	}
}

type panelSuiteStream struct {
	suite  *panelSuite
	stderr bool
}

func (w panelSuiteStream) Write(data []byte) (int, error) {
	s := w.suite
	p := s.panel
	p.lock.Lock()
	defer p.lock.Unlock()
	if n := len(s.held); n > 0 && s.held[n-1].stderr == w.stderr {
		s.held[n-1].data = append(s.held[n-1].data, data...)
	} else {
		s.held = append(s.held, panelWrite{stderr: w.stderr, data: bytes.Clone(data)})
	}
	if !w.stderr {
		s.progress.feed(data)
	}
	if p.now().Sub(p.lastDraw) >= planPanelRedrawInterval {
		p.draw()
	}
	return len(data), nil
}

type panelReporter struct {
	reporters.NoopReporter
	suite *panelSuite
}

func (r panelReporter) SuiteWillBegin(report types.Report) {
	r.suite.panel.lock.Lock()
	defer r.suite.panel.lock.Unlock()
	r.suite.progress.structured = true
	r.suite.progress.total = report.PreRunStats.SpecsThatWillRun
}

func (r panelReporter) DidRun(report types.SpecReport) {
	r.suite.panel.lock.Lock()
	defer r.suite.panel.lock.Unlock()
	progress := &r.suite.progress
	suiteLevel := report.LeafNodeType.Is(types.NodeTypesForSuiteLevelNodes)
	switch {
	case report.State.Is(types.SpecStateFailureStates):
		progress.record(specFailed, suiteLevel)
	case suiteLevel:
	case report.State == types.SpecStatePassed:
		progress.record(specPassed, false)
	case report.State == types.SpecStatePending:
		progress.record(specPending, false)
	case report.State == types.SpecStateSkipped:
		progress.record(specSkipped, false)
	}
}

// panelLine builds one line of the panel, in colour, cutting it off at the width it is given
type panelLine struct {
	f    formatter.Formatter
	out  strings.Builder
	room int
}

func newPanelLine(f formatter.Formatter, width int) *panelLine {
	return &panelLine{f: f, room: width}
}

func (l *panelLine) add(color, text string) {
	if l.room <= 0 || text == "" {
		return
	}
	if displayWidth(text) > l.room {
		cut, width := 0, 0
		for i, r := range text {
			if width+runeWidth(r) > l.room-1 {
				cut = i
				break
			}
			width += runeWidth(r)
		}
		text = text[:cut] + "…"
	}
	l.room -= displayWidth(text)
	if color == "" {
		l.out.WriteString(text)
	} else {
		l.out.WriteString(l.f.F("{{"+color+"}}%s{{/}}", text))
	}
}

func (l *panelLine) String() string {
	return l.out.String()
}

func displayWidth(s string) int {
	width := 0
	for _, r := range s {
		width += runeWidth(r)
	}
	return width
}

// runeWidth is how many columns a rune takes: two for the wide East Asian and emoji ranges, and one for everything else
func runeWidth(r rune) int {
	switch {
	case r >= 0x1100 && r <= 0x115F, r >= 0x2E80 && r <= 0xA4CF, r >= 0xAC00 && r <= 0xD7A3, r >= 0xF900 && r <= 0xFAFF,
		r >= 0xFE30 && r <= 0xFE4F, r >= 0xFF00 && r <= 0xFF60, r >= 0xFFE0 && r <= 0xFFE6, r >= 0x1F300 && r <= 0x1FAFF, r >= 0x20000:
		return 2
	}
	return 1
}

type specOutcome byte

const (
	specPassed  specOutcome = '.'
	specFailed  specOutcome = 'F'
	specPending specOutcome = 'P'
	specSkipped specOutcome = 'S'
)

// specProgress is how far a suite's specs have got: the count of specs that will run, and what became of each spec so far.  A parallel suite's
// spec reports give it whole.  Otherwise it is read from what the suite prints, at any verbosity.
//
// The reporter prints each spec's outcome as one run of text in one colour, opened by a lone colour escape and closed by a reset: a denoter
// (• P S) or a header ("• [FAILED] [0.012 seconds]", "P [PENDING]").  Every one of them is counted, wherever it falls on a line, and nothing
// else is: a spec's own output must print the very escapes the reporter does, around the very text, to be counted.
type specProgress struct {
	// total is -1 until the suite's header gives the count of specs that will run
	total            int
	passed, failed   int
	pending, skipped int
	suiteNodeFailed  bool
	// structured is set once spec reports arrive whole, and what the suite prints then counts for nothing
	structured bool
	marks      []byte
	// raw is the current line as printed, escapes and all, and plain is the same line without its escapes
	raw           []byte
	rawOverflowed bool
	plain         []byte
	last          string
	escape        []byte
	afterCR       bool
	// styled is set while any style is in effect, and inToken while the one style in effect is a lone colour, whose text is token
	styled     bool
	inToken    bool
	tokenColor string
	token      []byte
	colors     map[string]string
}

const (
	specProgressMarks     = 256
	specProgressLineLimit = 4096
	specProgressPlainKeep = 512
	specProgressTokenMax  = 128
)

var (
	succinctHeader = regexp.MustCompile(`^\[\d+\] \x1b\[1m.*?\x1b\[0m (?:.* )?- (\d+)/\d+ specs $`)
	verboseHeader  = regexp.MustCompile(`^Will run \x1b\[1m(\d+)\x1b\[0m of \x1b\[1m(\d+)\x1b\[0m specs$`)
	loneColor      = regexp.MustCompile(`^38;5;\d+$`)

	specRunTime       = ` \[\d+\.\d{3} seconds\]`
	passedHeader      = regexp.MustCompile(`^(•|•` + specRunTime + `|↺ \[FLAKEY TEST - TOOK \d+ ATTEMPTS TO PASS\](` + specRunTime + `)?)$`)
	pendingHeader     = regexp.MustCompile(`^P( \[PENDING\])?$`)
	skippedHeader     = regexp.MustCompile(`^S( \[SKIPPED\](` + specRunTime + `)?)?$`)
	failedHeader      = regexp.MustCompile(`^(•|\[(?:BeforeSuite|SynchronizedBeforeSuite|AfterSuite|SynchronizedAfterSuite|ReportBeforeSuite|ReportAfterSuite|DeferCleanup \(Suite\))\]) \[(FAILED|TIMEDOUT|PANICKED|INTERRUPTED|ABORTED)\]( DURING REPETITION #\d+)?` + specRunTime + `$`)
	failedHeaderColor = map[string]string{"FAILED": "red", "TIMEDOUT": "orange", "PANICKED": "magenta", "INTERRUPTED": "orange", "ABORTED": "coral"}
)

func newSpecProgress() specProgress {
	// the escapes the reporter prints for each colour, which the environment can change
	f := formatter.New(formatter.ColorModeTerminal)
	colors := map[string]string{}
	for _, color := range []string{"green", "yellow", "cyan", "red", "orange", "magenta", "coral"} {
		colors[color] = f.F("{{" + color + "}}")
	}
	return specProgress{total: -1, colors: colors}
}

// ran is how many specs have run to an end, passing or failing
func (p *specProgress) ran() int {
	return p.passed + p.failed
}

func (p *specProgress) failing() bool {
	return p.failed > 0 || p.suiteNodeFailed
}

func (p *specProgress) record(outcome specOutcome, suiteLevel bool) {
	switch {
	case suiteLevel:
		p.suiteNodeFailed = true
	case outcome == specPassed:
		p.passed += 1
	case outcome == specFailed:
		p.failed += 1
	case outcome == specPending:
		p.pending += 1
	case outcome == specSkipped:
		p.skipped += 1
	}
	if len(p.marks) >= specProgressMarks {
		p.marks = append(p.marks[:0], p.marks[len(p.marks)-specProgressMarks/2:]...)
	}
	p.marks = append(p.marks, byte(outcome))
}

func (p *specProgress) feed(data []byte) {
	for _, b := range data {
		p.byte(b)
	}
}

func (p *specProgress) byte(b byte) {
	if len(p.escape) > 0 {
		p.escape = append(p.escape, b)
		if len(p.escape) == 2 && b != '[' {
			p.escape = p.escape[:0]
		} else if len(p.escape) > 2 && b >= 0x40 && b <= 0x7e {
			p.sequence(p.escape)
			p.escape = p.escape[:0]
		} else if len(p.escape) > 32 {
			p.escape = p.escape[:0]
			p.inToken = false
		}
		return
	}
	if p.afterCR {
		p.afterCR = false
		if b != '\n' {
			p.startLine()
		}
	}
	switch {
	case b == 0x1b:
		p.escape = append(p.escape, b)
	case b == '\n':
		p.endLine()
	case b == '\r':
		p.afterCR = true
	case b < 0x20 && b != '\t' || b == 0x7f:
	default:
		p.appendRaw(b)
		if len(p.plain) >= 2*specProgressPlainKeep {
			cut := len(p.plain) - specProgressPlainKeep
			for cut < len(p.plain) && !utf8.RuneStart(p.plain[cut]) {
				cut += 1
			}
			p.plain = append(p.plain[:0], p.plain[cut:]...)
		}
		p.plain = append(p.plain, b)
		if p.inToken {
			if len(p.token) >= specProgressTokenMax {
				p.inToken = false
			} else {
				p.token = append(p.token, b)
			}
		}
		if b == ' ' && p.total < 0 && !p.structured && bytes.HasSuffix(p.raw, []byte("specs ")) {
			if match := succinctHeader.FindSubmatch(p.raw); match != nil {
				p.total, _ = strconv.Atoi(string(match[1]))
			}
		}
	}
}

func (p *specProgress) appendRaw(data ...byte) {
	if p.rawOverflowed {
		return
	}
	if len(p.raw)+len(data) > specProgressLineLimit {
		p.rawOverflowed, p.raw = true, p.raw[:0]
		return
	}
	p.raw = append(p.raw, data...)
}

// sequence handles a complete CSI escape sequence
func (p *specProgress) sequence(seq []byte) {
	p.appendRaw(seq...)
	if seq[len(seq)-1] != 'm' {
		p.inToken = false
		return
	}
	params := string(seq[2 : len(seq)-1])
	switch {
	case params == "" || params == "0":
		if p.inToken {
			p.countToken(p.tokenColor, string(p.token))
		}
		p.styled, p.inToken = false, false
	case !p.styled && loneColor.MatchString(params):
		p.styled, p.inToken, p.tokenColor, p.token = true, true, string(seq), p.token[:0]
	default:
		p.styled, p.inToken = true, false
	}
}

// countToken counts a run of text the reporter could have printed in one colour, if it is a spec's denoter or header
func (p *specProgress) countToken(color, text string) {
	if p.total < 0 || p.structured {
		return
	}
	switch {
	case color == p.colors["green"] && passedHeader.MatchString(text):
		p.record(specPassed, false)
	case color == p.colors["yellow"] && pendingHeader.MatchString(text):
		p.record(specPending, false)
	case color == p.colors["cyan"] && skippedHeader.MatchString(text):
		p.record(specSkipped, false)
	default:
		if match := failedHeader.FindStringSubmatch(text); match != nil && color == p.colors[failedHeaderColor[match[2]]] {
			p.record(specFailed, match[1] != "•")
		}
	}
}

func (p *specProgress) startLine() {
	p.raw, p.rawOverflowed, p.plain, p.inToken = p.raw[:0], false, p.plain[:0], false
}

func (p *specProgress) endLine() {
	if p.total < 0 && !p.structured && !p.rawOverflowed {
		if match := verboseHeader.FindSubmatch(p.raw); match != nil {
			p.total, _ = strconv.Atoi(string(match[1]))
		}
	}
	if trimmed := strings.TrimSpace(strings.ToValidUTF8(string(p.plain), "")); strings.Trim(trimmed, "-=") != "" {
		p.last = trimmed
	}
	p.startLine()
}

// lastLine is the last thing the suite printed, on one line: what it is printing now, or the last line it finished
func (p *specProgress) lastLine() string {
	if current := strings.TrimSpace(strings.ToValidUTF8(string(p.plain), "")); current != "" {
		return current
	}
	return p.last
}
