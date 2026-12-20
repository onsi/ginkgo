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
	"unicode"
	"unicode/utf8"

	"github.com/onsi/ginkgo/v2/formatter"
	"github.com/onsi/ginkgo/v2/ginkgo/internal"
	"github.com/onsi/ginkgo/v2/reporters"
	"github.com/onsi/ginkgo/v2/types"
)

const planPanelRedrawInterval = 125 * time.Millisecond

// planPanelWriteGrace is how long one write to the terminal may take before close gives up on a renderer that the CLI has stopped waiting for
const planPanelWriteGrace = 2 * time.Second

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
//
// Suites, reporters and the scheduler only change the panel's state, under a lock they hold briefly.  One renderer writes everything to the
// terminal, never under that lock, so a terminal that stops reading holds up nothing but the renderer.
type planPanel struct {
	stdout, stderr io.Writer
	// sharedStderr is set when stderr writes to the terminal stdout does, so that what it prints moves the same cursor
	sharedStderr bool
	// abandon, once closed, lets close stop waiting for a renderer whose write has taken longer than writeGrace.  A nil one never closes.
	abandon    <-chan struct{}
	writeGrace time.Duration
	size       func() (int, int)
	now        func() time.Time
	f          formatter.Formatter
	name       string
	maxProcs   int
	total      int

	lock   sync.Mutex
	suites []*panelSuite
	// running is in queue order
	running      []*panelSuite
	done, failed int
	// outbox is what waits to print above the panel, in order
	outbox       []panelWrite
	off, closing bool
	abandoned    bool
	// writing is when the renderer's current write to the terminal began, and zero between writes
	writing       time.Time
	wake          chan struct{}
	finished      chan struct{}
	started, shut bool

	// the renderer's own: how many rows the panel takes, what they show, and whether the cursor is in the middle of a line
	drawn   int
	frame   string
	midLine bool
}

type panelWrite struct {
	stderr bool
	data   []byte
	// ownLine starts the write on a line of its own
	ownLine bool
}

func newPlanPanel(name string, maxProcs, total int, stdout, stderr io.Writer, size func() (int, int), now func() time.Time) *planPanel {
	return &planPanel{
		stdout: stdout, stderr: stderr, sharedStderr: true, size: size, now: now,
		f:    formatter.NewWithNoColorBool(false),
		name: name, maxProcs: maxProcs, total: total,
		wake: make(chan struct{}, 1), finished: make(chan struct{}), writeGrace: planPanelWriteGrace,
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

// start runs the renderer, which redraws the panel on a ticker, so that the clocks move while no suite prints, and as soon as there is output
// to print or the panel is to clear
func (p *planPanel) start() {
	p.lock.Lock()
	p.started = true
	p.lock.Unlock()
	go func() {
		defer close(p.finished)
		ticker := time.NewTicker(planPanelRedrawInterval)
		defer ticker.Stop()
		for !p.redraw() {
			select {
			case <-p.wake:
			case <-ticker.C:
			}
		}
	}()
}

func (p *planPanel) wakeRenderer() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// close prints what is still to print, then anything a suite still holds, and takes the panel off the terminal for good
func (p *planPanel) close() {
	p.lock.Lock()
	if p.shut {
		p.lock.Unlock()
		return
	}
	p.shut, p.closing = true, true
	for _, s := range p.suites {
		p.post(s.held, true)
		s.held = nil
	}
	started := p.started
	p.lock.Unlock()
	if started {
		p.wakeRenderer()
		p.awaitRenderer()
		return
	}
	for !p.redraw() {
	}
}

// awaitRenderer waits for the renderer to print everything it owes.  Once the CLI has stopped waiting for its children's output, it gives up on a
// renderer only if one write to the terminal has been in progress for longer than writeGrace: a terminal that takes each write, however slowly,
// is always waited for.
func (p *planPanel) awaitRenderer() {
	select {
	case <-p.finished:
		return
	case <-p.abandon:
	}
	poll := time.NewTicker(max(time.Millisecond, p.writeGrace/10))
	defer poll.Stop()
	for {
		select {
		case <-p.finished:
			return
		case <-poll.C:
			p.lock.Lock()
			stuck := !p.writing.IsZero() && time.Since(p.writing) > p.writeGrace
			p.abandoned = p.abandoned || stuck
			p.lock.Unlock()
			if stuck {
				return
			}
		}
	}
}

// write is the renderer's one way to the terminal, which records when a write began so that close can tell a terminal that has stopped reading
func (p *planPanel) write(w io.Writer, data []byte) {
	p.lock.Lock()
	p.writing = time.Now()
	p.lock.Unlock()
	w.Write(data)
	p.lock.Lock()
	p.writing = time.Time{}
	p.lock.Unlock()
}

// interrupt takes the panel off the terminal.  Suites still hold their output and print it whole when they finish.
func (p *planPanel) interrupt() {
	p.lock.Lock()
	p.off = true
	p.lock.Unlock()
	p.wakeRenderer()
}

// post queues writes to print above the panel, the first on a line of its own when ownLine is set.  The caller holds the lock.
func (p *planPanel) post(writes []panelWrite, ownLine bool) {
	for i, w := range writes {
		w.ownLine = ownLine && i == 0
		p.outbox = append(p.outbox, w)
	}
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
	if len(data) == 0 {
		return 0, nil
	}
	p.lock.Lock()
	p.post([]panelWrite{{data: bytes.Clone(data)}}, true)
	p.lock.Unlock()
	p.wakeRenderer()
	return len(data), nil
}

// redraw is one pass of the renderer: it prints what waits to print, and draws the panel below it, or clears it.  It reports whether the panel
// has closed and has nothing left to print.
func (p *planPanel) redraw() bool {
	p.lock.Lock()
	if p.abandoned {
		p.lock.Unlock()
		return true
	}
	outbox := p.outbox
	p.outbox = nil
	var lines []string
	if !p.off && !p.closing {
		lines = p.render()
	}
	closing := p.closing
	p.lock.Unlock()

	frame := strings.Join(lines, "\n")
	if len(outbox) > 0 || len(lines) == 0 {
		p.erase()
	}
	for _, w := range outbox {
		if p.isAbandoned() {
			return true
		}
		p.emit(w)
	}
	if len(lines) > 0 && frame != p.frame && p.drawable() {
		p.draw(lines, frame)
	}
	if !closing {
		return false
	}
	p.lock.Lock()
	defer p.lock.Unlock()
	return len(p.outbox) == 0
}

func (p *planPanel) isAbandoned() bool {
	p.lock.Lock()
	defer p.lock.Unlock()
	return p.abandoned
}

// drawable reports whether the panel may still be drawn.  The renderer asks after it has printed, which can take long enough for an interrupt to
// arrive.
func (p *planPanel) drawable() bool {
	p.lock.Lock()
	defer p.lock.Unlock()
	return !p.off && !p.closing && !p.abandoned
}

func (p *planPanel) emit(w panelWrite) {
	if w.ownLine && p.midLine && len(w.data) > 0 {
		p.write(p.stdout, []byte("\n"))
		p.midLine = false
	}
	if w.stderr {
		p.write(p.stderr, w.data)
	} else {
		p.write(p.stdout, w.data)
	}
	if len(w.data) > 0 && (!w.stderr || p.sharedStderr) {
		p.midLine = w.data[len(w.data)-1] != '\n'
	}
}

// erase moves to where the panel starts and clears from there down.  The cursor rests at the start of the line below what was printed.
func (p *planPanel) erase() {
	if p.drawn > 0 {
		p.write(p.stdout, fmt.Appendf(nil, "\r\x1b[%dA\x1b[J", p.drawn))
		p.drawn, p.frame = 0, ""
	}
}

// draw draws the panel over itself, line by line, or below what was printed, on a line of its own.  No line reaches the terminal's last
// column, so each takes one row.
func (p *planPanel) draw(lines []string, frame string) {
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
	p.write(p.stdout, []byte(out.String()))
	p.drawn, p.frame = len(lines), frame
}

// render is the panel's lines, or none on a terminal too short to hold a suite's line and the footer above the cursor.  There are never more
// lines than the terminal has rows, because the cursor can't move above the top of the screen.  The caller holds the lock.
func (p *planPanel) render() []string {
	width, height := p.size()
	if height <= 2 {
		return nil
	}
	width -= 1
	now := p.now()
	labelWidth := 0
	for _, s := range p.running {
		labelWidth = max(labelWidth, displayWidth(s.label))
	}
	shown, hidden := p.running, 0
	if limit := height - 2; len(shown) > limit {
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

// newSuite adds a suite to the panel.  env is what the suite's processes add to the CLI's environment.
func (p *planPanel) newSuite(idx int, label string, procs int, env ...string) *panelSuite {
	s := &panelSuite{panel: p, idx: idx, label: label, procs: procs, progress: newSpecProgress(env...)}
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
	s.started = p.now()
	at := len(p.running)
	for i, other := range p.running {
		if other.idx > s.idx {
			at = i
			break
		}
	}
	p.running = append(p.running[:at], append([]*panelSuite{s}, p.running[at:]...)...)
	p.lock.Unlock()
	p.wakeRenderer()
}

// finish takes the suite's line out of the panel and has what the suite held print whole, above the panel
func (s *panelSuite) finish(failed bool) {
	p := s.panel
	p.lock.Lock()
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
	p.post(s.held, true)
	s.held = nil
	p.lock.Unlock()
	p.wakeRenderer()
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
	room := line.room - 3 - 3 - len(count)
	first := len(s.progress.marks)
	for first > 0 {
		_, denoter := specMarkStyle(s.progress.marks[first-1])
		if room -= displayWidth(denoter); room < 0 {
			break
		}
		first -= 1
	}
	if marks := s.progress.marks[first:]; len(marks) > 0 {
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
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)
	if displayWidth(text) > l.room {
		ellipsis := cells('…')
		if l.room < ellipsis {
			l.room = 0
			return
		}
		cut, width := 0, 0
		for i, r := range text {
			if width+cells(r) > l.room-ellipsis {
				cut = i
				break
			}
			width += cells(r)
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

// displayWidth is how many columns s may take: the columns the panel allows each of its runes
func displayWidth(s string) int {
	width := 0
	for _, r := range s {
		width += cells(r)
	}
	return width
}

// cells is how many columns the panel allows a rune.  It is never fewer than a terminal draws: a rune whose width varies between terminals, as an
// East Asian Ambiguous one does, is allowed two, so that no line of the panel can wrap.
func cells(r rune) int {
	switch {
	case r < 0x80:
		return 1
	case runeWidth(r) == 2, inRanges(ambiguousRunes, r):
		return 2
	case r < 0x0300, r >= 0x0370 && r < 0x0530:
		return 1
	}
	return 2
}

// wideRunes are the East Asian Wide and Fullwidth ranges, and the emoji that are drawn wide by default
var wideRunes = [][2]rune{
	{0x1100, 0x115F}, {0x231A, 0x231B}, {0x2329, 0x232A}, {0x23E9, 0x23EC}, {0x23F0, 0x23F0}, {0x23F3, 0x23F3}, {0x25FD, 0x25FE},
	{0x2614, 0x2615}, {0x2648, 0x2653}, {0x267F, 0x267F}, {0x2693, 0x2693}, {0x26A1, 0x26A1}, {0x26AA, 0x26AB}, {0x26BD, 0x26BE},
	{0x26C4, 0x26C5}, {0x26CE, 0x26CE}, {0x26D4, 0x26D4}, {0x26EA, 0x26EA}, {0x26F2, 0x26F3}, {0x26F5, 0x26F5}, {0x26FA, 0x26FA},
	{0x26FD, 0x26FD}, {0x2705, 0x2705}, {0x270A, 0x270B}, {0x2728, 0x2728}, {0x274C, 0x274C}, {0x274E, 0x274E}, {0x2753, 0x2755},
	{0x2757, 0x2757}, {0x2795, 0x2797}, {0x27B0, 0x27B0}, {0x27BF, 0x27BF}, {0x2B1B, 0x2B1C}, {0x2B50, 0x2B50}, {0x2B55, 0x2B55},
	{0x2E80, 0x303E}, {0x3041, 0x33FF}, {0x3400, 0x4DBF}, {0x4E00, 0x9FFF}, {0xA000, 0xA4CF}, {0xA960, 0xA97F}, {0xAC00, 0xD7A3},
	{0xF900, 0xFAFF}, {0xFE10, 0xFE19}, {0xFE30, 0xFE6F}, {0xFF00, 0xFF60}, {0xFFE0, 0xFFE6}, {0x16FE0, 0x16FE4}, {0x17000, 0x18AFF},
	{0x1B000, 0x1B2FF}, {0x1F004, 0x1F004}, {0x1F0CF, 0x1F0CF}, {0x1F18E, 0x1F18E}, {0x1F191, 0x1F19A}, {0x1F200, 0x1F2FF},
	{0x1F300, 0x1F64F}, {0x1F680, 0x1F6FF}, {0x1F7E0, 0x1F7EB}, {0x1F90C, 0x1F9FF}, {0x1FA70, 0x1FAFF}, {0x20000, 0x3FFFD},
}

// ambiguousRunes are the East Asian Ambiguous runes that cells would otherwise allow one column: those below U+0530 that are not combining marks
var ambiguousRunes = [][2]rune{
	{0xA1, 0xA1}, {0xA4, 0xA4}, {0xA7, 0xA8}, {0xAA, 0xAA}, {0xAD, 0xAE}, {0xB0, 0xB4}, {0xB6, 0xBA}, {0xBC, 0xBF}, {0xC6, 0xC6}, {0xD0, 0xD0},
	{0xD7, 0xD8}, {0xDE, 0xE1}, {0xE6, 0xE6}, {0xE8, 0xEA}, {0xEC, 0xED}, {0xF0, 0xF0}, {0xF2, 0xF3}, {0xF7, 0xFA}, {0xFC, 0xFC}, {0xFE, 0xFE},
	{0x101, 0x101}, {0x111, 0x111}, {0x113, 0x113}, {0x11B, 0x11B}, {0x126, 0x127}, {0x12B, 0x12B}, {0x131, 0x133}, {0x138, 0x138},
	{0x13F, 0x142}, {0x144, 0x144}, {0x148, 0x14B}, {0x14D, 0x14D}, {0x152, 0x153}, {0x166, 0x167}, {0x16B, 0x16B}, {0x1CE, 0x1CE},
	{0x1D0, 0x1D0}, {0x1D2, 0x1D2}, {0x1D4, 0x1D4}, {0x1D6, 0x1D6}, {0x1D8, 0x1D8}, {0x1DA, 0x1DA}, {0x1DC, 0x1DC}, {0x251, 0x251},
	{0x261, 0x261}, {0x2C4, 0x2C4}, {0x2C7, 0x2C7}, {0x2C9, 0x2CB}, {0x2CD, 0x2CD}, {0x2D0, 0x2D0}, {0x2D8, 0x2DB}, {0x2DD, 0x2DD},
	{0x2DF, 0x2DF}, {0x391, 0x3A1}, {0x3A3, 0x3A9}, {0x3B1, 0x3C1}, {0x3C3, 0x3C9}, {0x401, 0x401}, {0x410, 0x44F}, {0x451, 0x451},
}

// inRanges reports whether r is in one of the sorted, closed ranges
func inRanges(ranges [][2]rune, r rune) bool {
	for _, span := range ranges {
		if r < span[0] {
			return false
		}
		if r <= span[1] {
			return true
		}
	}
	return false
}

// runeWidth is how many columns a terminal draws a rune in: two for the wide ranges, and one for everything else
func runeWidth(r rune) int {
	if inRanges(wideRunes, r) {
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
	// style is what is in effect, and inToken is set while that is a lone colour, set with nothing else in effect, whose text is token
	style      sgrStyle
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
	succinctHeader = regexp.MustCompile(`\[-?\d+\] \x1b\[1m.*?\x1b\[0m (?:.* )?- (\d+)/\d+ specs $`)
	verboseHeader  = regexp.MustCompile(`^Will run \x1b\[1m(\d+)\x1b\[0m of \x1b\[1m(\d+)\x1b\[0m specs$`)
	loneColor      = regexp.MustCompile(`^38;5;\d+$`)

	specRunTime       = ` \[\d+\.\d{3} seconds\]`
	passedHeader      = regexp.MustCompile(`^(•|•` + specRunTime + `|↺ \[FLAKEY TEST - TOOK \d+ ATTEMPTS TO PASS\](` + specRunTime + `)?)$`)
	pendingHeader     = regexp.MustCompile(`^P( \[PENDING\])?$`)
	skippedHeader     = regexp.MustCompile(`^S( \[SKIPPED\](` + specRunTime + `)?)?$`)
	failedHeader      = regexp.MustCompile(`^(•|\[(?:BeforeSuite|SynchronizedBeforeSuite|AfterSuite|SynchronizedAfterSuite|ReportBeforeSuite|ReportAfterSuite|DeferCleanup \(Suite\))\]) \[(FAILED|TIMEDOUT|PANICKED|INTERRUPTED|ABORTED)\]( DURING REPETITION #\d+)?` + specRunTime + `$`)
	failedHeaderColor = map[string]string{"FAILED": "red", "TIMEDOUT": "orange", "PANICKED": "magenta", "INTERRUPTED": "orange", "ABORTED": "coral"}
)

// newSpecProgress follows a suite whose processes add env to the CLI's environment
func newSpecProgress(env ...string) specProgress {
	return specProgress{total: -1, colors: reporterColors(os.Getenv, env)}
}

// reporterColorDefaults are the formatter's escapes for the colours a reporter prints a spec's outcome in
var reporterColorDefaults = map[string]string{
	"green": "\x1b[38;5;10m", "yellow": "\x1b[38;5;11m", "cyan": "\x1b[38;5;14m", "red": "\x1b[38;5;9m",
	"orange": "\x1b[38;5;214m", "magenta": "\x1b[38;5;13m", "coral": "\x1b[38;5;204m",
}

// reporterColors are the escapes a suite's reporter prints for each colour, as the formatter chooses them from the suite's environment: the CLI's,
// with env added
func reporterColors(getenv func(string) string, env []string) map[string]string {
	aliases := map[string]int{"black": 0, "red": 1, "green": 2, "yellow": 3, "blue": 4, "magenta": 5, "cyan": 6, "white": 7}
	for alias, n := range aliases {
		aliases["bright-"+alias] = n + 8
	}
	colors := map[string]string{}
	for color, escape := range reporterColorDefaults {
		key := "GINKGO_CLI_COLOR_" + strings.ToUpper(color)
		value := getenv(key)
		for _, kv := range env {
			if k, v, ok := strings.Cut(kv, "="); ok && k == key {
				value = v
			}
		}
		if n, ok := aliases[value]; ok {
			escape = fmt.Sprintf("\x1b[38;5;%dm", n)
		} else if n, err := strconv.Atoi(value); value != "" && err == nil && n >= 0 && n <= 255 {
			escape = fmt.Sprintf("\x1b[38;5;%dm", n)
		}
		colors[color] = escape
	}
	return colors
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
		if b == '\t' {
			p.plain = append(p.plain, ' ')
		} else {
			p.plain = append(p.plain, b)
		}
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
		p.inToken = false
	case p.style.plain() && loneColor.MatchString(params):
		p.inToken, p.tokenColor, p.token = true, string(seq), p.token[:0]
	default:
		p.inToken = false
	}
	p.style.apply(params)
}

// sgrStyle is the style that SGR escapes leave in effect: whether a foreground or background colour is set, and which attributes
type sgrStyle struct {
	fg, bg     bool
	attributes uint16
}

func (s sgrStyle) plain() bool {
	return !s.fg && !s.bg && s.attributes == 0
}

func (s *sgrStyle) apply(params string) {
	codes := strings.Split(params, ";")
	for i := 0; i < len(codes); i++ {
		code, err := strconv.Atoi(codes[i])
		if codes[i] == "" {
			code, err = 0, nil
		}
		if err != nil {
			continue
		}
		switch {
		case code == 0:
			*s = sgrStyle{}
		case code >= 1 && code <= 9:
			s.attributes |= 1 << code
		case code == 21 || code == 22:
			s.attributes &^= 1<<1 | 1<<2
		case code >= 23 && code <= 29:
			s.attributes &^= 1 << (code - 20)
			if code == 25 {
				s.attributes &^= 1 << 6
			}
		case code >= 30 && code <= 37, code >= 90 && code <= 97:
			s.fg = true
		case code == 39:
			s.fg = false
		case code >= 40 && code <= 47, code >= 100 && code <= 107:
			s.bg = true
		case code == 49:
			s.bg = false
		case code == 38 || code == 48:
			if code == 38 {
				s.fg = true
			} else {
				s.bg = true
			}
			if i+1 < len(codes) && codes[i+1] == "5" {
				i += 2
			} else if i+1 < len(codes) && codes[i+1] == "2" {
				i += 4
			}
		}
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
