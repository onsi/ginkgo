package internal

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

type PlanOutput struct {
	term           sync.Mutex
	stdout, stderr io.Writer
	now            func() time.Time
	// direct is set when suites print straight to the CLI's own stdout and stderr, holding nothing
	direct bool

	suites             []*PlanSuiteOutput
	midLine, midStderr bool
	owner              *PlanSuiteOutput
	headed             *PlanSuiteOutput
	wroteHeader        bool
}

func NewPlanOutput(stdout, stderr io.Writer, now func() time.Time) *PlanOutput {
	return &PlanOutput{stdout: stdout, stderr: stderr, now: now}
}

// NewDirectPlanOutput is the output of a plan whose suites can never run at once: each suite's processes get the CLI's own stdout and stderr, as without a plan
func NewDirectPlanOutput() *PlanOutput {
	return &PlanOutput{direct: true}
}

// Stdout writes the CLI's own output to the terminal's stdout on a line of its own, never in the middle of a suite's chunk.
// The CLI's own lines take the lock the chunks take, so they land between chunks and never inside one.
func (p *PlanOutput) Stdout() io.Writer {
	if p.direct {
		return os.Stdout
	}
	return planTerminalWriter{plan: p}
}

type planTerminalWriter struct {
	plan *PlanOutput
}

func (w planTerminalWriter) Write(data []byte) (int, error) {
	p := w.plan
	p.term.Lock()
	defer p.term.Unlock()
	if len(data) == 0 {
		return 0, nil
	}
	p.endLine()
	if _, err := p.stdout.Write(data); err != nil {
		return 0, err
	}
	p.wrote(nil, false, data)
	p.headed = nil
	return len(data), nil
}

type PlanSuiteOutput struct {
	plan *PlanOutput
	path string

	running, done bool
	started       time.Time
	elapsed       time.Duration
	result        string
	cut           bool

	lock      sync.Mutex
	streaming bool
	held      []heldWrite
	name      string
	scanned   []byte
	nameDone  bool
}

type heldWrite struct {
	stderr bool
	data   []byte
}

func (p *PlanOutput) NewSuiteOutput(path string) *PlanSuiteOutput {
	o := &PlanSuiteOutput{plan: p, path: path}
	if p.direct {
		return o
	}
	p.term.Lock()
	defer p.term.Unlock()
	kept := p.suites[:0]
	for _, s := range p.suites {
		if !s.done || s.hasHeld() {
			kept = append(kept, s)
		}
	}
	p.suites = append(kept, o)
	return o
}

// SuiteOutput is where the suite prints everything: its processes' output, the CLI's report of it, and the CLI's diagnostics
func (o *PlanSuiteOutput) SuiteOutput() SuiteOutput {
	if o.plan.direct {
		return StandardSuiteOutput()
	}
	stdout, stderr := planSuiteStream{output: o}, planSuiteStream{output: o, stderr: true}
	return SuiteOutput{Stdout: stdout, Stderr: stderr, ColorStdout: stdout, ColorStderr: stderr}
}

func (o *PlanSuiteOutput) Begin() {
	p := o.plan
	if p.direct {
		return
	}
	p.term.Lock()
	defer p.term.Unlock()
	o.running, o.started = true, p.now()
}

func (o *PlanSuiteOutput) Finish(result string) {
	p := o.plan
	if p.direct {
		return
	}
	p.term.Lock()
	defer p.term.Unlock()
	if o.running {
		o.elapsed = p.now().Sub(o.started)
	}
	o.running, o.done, o.result = false, true, result
	o.lock.Lock()
	streamed := o.streaming
	o.streaming = false
	held := o.held
	o.held = nil
	o.lock.Unlock()
	if streamed {
		if len(held) > 0 {
			p.writeHeader(o, "streaming")
			p.writeHeld(o, held)
		}
		p.writeHeader(o, "done")
		return
	}
	if len(held) > 0 {
		p.writeChunk(o, held, "")
	}
	p.writeHeader(o, "done")
}

// SummaryMarker is the [plan] line that ends the last suite's output and precedes the plan's summary, or "" when the plan printed no [plan] line
func (p *PlanOutput) SummaryMarker() string {
	if p.direct {
		return ""
	}
	p.term.Lock()
	defer p.term.Unlock()
	if !p.wroteHeader {
		return ""
	}
	return "[plan] summary\n"
}

func (p *PlanOutput) Reconcile() {
	if p.direct {
		return
	}
	p.term.Lock()
	defer p.term.Unlock()
	running := []*PlanSuiteOutput{}
	for _, s := range p.suites {
		if s.running {
			running = append(running, s)
		}
	}
	switch {
	case len(running) >= 2:
		for _, s := range running {
			if !s.streaming {
				continue
			}
			s.lock.Lock()
			s.streaming = false
			s.lock.Unlock()
			if p.midLine && p.owner == s {
				p.endLine()
			}
		}
	case len(running) == 1 && !running[0].streaming:
		s := running[0]
		s.lock.Lock()
		held := s.held
		if !s.namePending() {
			s.held = nil
		} else {
			held = nil
		}
		s.streaming = true
		s.lock.Unlock()
		if len(held) > 0 {
			p.writeHeader(s, "streaming")
			p.writeHeld(s, held)
		}
	}
}

func (p *PlanOutput) Tick() {
	if p.direct {
		return
	}
	p.term.Lock()
	defer p.term.Unlock()
	p.flushHeld()
}

func (p *PlanOutput) Interrupt() {
	if p.direct {
		return
	}
	p.term.Lock()
	defer p.term.Unlock()
	p.flushHeld()
}

func (p *PlanOutput) Flush() {
	if p.direct {
		return
	}
	p.term.Lock()
	defer p.term.Unlock()
	p.flushHeld()
}

func (p *PlanOutput) flushHeld() {
	for _, s := range p.suites {
		s.lock.Lock()
		held, streaming := s.held, s.streaming
		s.held = nil
		s.lock.Unlock()
		switch {
		case len(held) == 0:
		case streaming:
			p.writeHeader(s, "streaming")
			p.writeHeld(s, held)
		default:
			p.writeChunk(s, held, "")
		}
	}
}

func (o *PlanSuiteOutput) hasHeld() bool {
	o.lock.Lock()
	defer o.lock.Unlock()
	return len(o.held) > 0
}

func (p *PlanOutput) endLine() {
	if !p.midLine {
		return
	}
	p.terminal(p.midStderr).Write([]byte("\n"))
	if p.owner != nil {
		p.owner.cut = true
	}
	p.midLine = false
}

func (p *PlanOutput) terminal(stderr bool) io.Writer {
	if stderr {
		return p.stderr
	}
	return p.stdout
}

func (p *PlanOutput) wrote(from *PlanSuiteOutput, stderr bool, data []byte) {
	p.owner = from
	p.midLine, p.midStderr = data[len(data)-1] != '\n', stderr
}

func (p *PlanOutput) writeHeader(s *PlanSuiteOutput, kind string) {
	p.endLine()
	s.lock.Lock()
	name := s.name
	s.lock.Unlock()
	parts := []string{"[plan] " + s.path}
	if name != "" {
		parts = append(parts, name)
	}
	if s.cut {
		parts[len(parts)-1] += " (cont.)"
	}
	elapsed := s.elapsed
	if s.running {
		elapsed = p.now().Sub(s.started)
	}
	clock := planClock(elapsed)
	switch kind {
	case "done":
		parts = append(parts, "done", clock, s.result)
	case "streaming":
		parts = append(parts, "streaming", clock)
	default:
		parts = append(parts, clock)
	}
	p.stdout.Write([]byte(strings.Join(parts, " · ") + "\n"))
	p.wroteHeader = true
	s.cut, p.headed = false, s
	p.owner, p.midLine = nil, false
}

// planClock is an elapsed time as tenths of a second under a minute, and as minutes and seconds from then on
func planClock(elapsed time.Duration) string {
	if elapsed < time.Minute {
		tenths := int(max(elapsed, 0) / (100 * time.Millisecond))
		return fmt.Sprintf("%d.%ds", tenths/10, tenths%10)
	}
	return fmt.Sprintf("%d:%02d", int(elapsed/time.Minute), int(elapsed%time.Minute/time.Second))
}

// A chunk that stops mid-line ends with a newline, and the suite's next [plan] line says (cont.) after the suite's name, so that dropping both rebuilds the suite's output exactly.
func (p *PlanOutput) writeChunk(s *PlanSuiteOutput, held []heldWrite, kind string) {
	p.writeHeader(s, kind)
	p.writeHeld(s, held)
	p.endLine()
}

func (p *PlanOutput) writeHeld(s *PlanSuiteOutput, held []heldWrite) {
	for _, w := range held {
		p.writeStream(s, w.stderr, w.data)
	}
}

func (p *PlanOutput) writeStream(s *PlanSuiteOutput, stderr bool, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	if p.midLine && p.owner != s {
		p.endLine()
	}
	if _, err := p.terminal(stderr).Write(data); err != nil {
		return err
	}
	p.wrote(s, stderr, data)
	return nil
}

type planSuiteStream struct {
	output *PlanSuiteOutput
	stderr bool
}

func (w planSuiteStream) Write(data []byte) (int, error) {
	o := w.output
	o.lock.Lock()
	if !w.stderr {
		o.noteName(data)
	}
	held := o.hold(w.stderr, data)
	o.lock.Unlock()
	if held {
		return len(data), nil
	}
	p := o.plan
	p.term.Lock()
	defer p.term.Unlock()
	o.lock.Lock()
	held = o.hold(w.stderr, data)
	withheld := o.held
	if !held {
		o.held = nil
	}
	o.lock.Unlock()
	if held {
		return len(data), nil
	}
	if len(withheld) > 0 {
		p.writeHeader(o, "streaming")
		p.writeHeld(o, withheld)
	}
	if o.cut || p.headed != o {
		p.writeHeader(o, "streaming")
	}
	if err := p.writeStream(o, w.stderr, data); err != nil {
		return 0, err
	}
	return len(data), nil
}

func (o *PlanSuiteOutput) hold(stderr bool, data []byte) bool {
	if o.streaming && !o.namePending() {
		return false
	}
	if n := len(o.held); n > 0 && o.held[n-1].stderr == stderr {
		o.held[n-1].data = append(o.held[n-1].data, data...)
	} else {
		o.held = append(o.held, heldWrite{stderr: stderr, data: bytes.Clone(data)})
	}
	return true
}

var (
	ansiEscapePattern    = regexp.MustCompile("\x1b\\[[0-9;]*m")
	succinctNamePattern  = regexp.MustCompile(`^\[\d+\] (.+?) (?:\[[^\]]*\] )*- \d+/\d+ specs`)
	succinctStartPattern = regexp.MustCompile(`^\[\d*$|^\[\d+\] `)
	verboseNamePattern   = regexp.MustCompile(`^Running Suite: (.+) - .+$`)
)

// namePending is whether what the suite has printed so far is the start of a line that names the suite, which a streaming suite's first [plan] line waits for
func (o *PlanSuiteOutput) namePending() bool {
	if o.nameDone || len(o.scanned) == 0 {
		return false
	}
	text := strings.TrimLeft(ansiEscapePattern.ReplaceAllString(string(o.scanned), ""), "\n")
	if text == "" || strings.Contains(text, "\n") {
		return false
	}
	return succinctStartPattern.MatchString(text) || strings.HasPrefix("Running Suite: ", text) || strings.HasPrefix(text, "Running Suite: ")
}

func (o *PlanSuiteOutput) noteName(data []byte) {
	if o.nameDone {
		return
	}
	o.scanned = append(o.scanned, data...)
	lines := strings.Split(ansiEscapePattern.ReplaceAllString(string(o.scanned), ""), "\n")
	for i, line := range lines {
		if m := succinctNamePattern.FindStringSubmatch(line); m != nil {
			o.name = m[1]
		} else if m := verboseNamePattern.FindStringSubmatch(line); m != nil && i < len(lines)-1 {
			o.name = m[1]
		}
		if o.name != "" {
			break
		}
	}
	if o.name != "" || len(o.scanned) > 4096 {
		o.nameDone, o.scanned = true, nil
	}
}
