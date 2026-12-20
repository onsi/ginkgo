package internal

import (
	"bytes"
	"io"
	"os"
	"regexp"
	"sync"
)

// PlanOutput is the terminal that the suites of a plan share.  One suite at a time streams to it; the others hold what they print
// until they finish or begin to stream, and then print it whole.
type PlanOutput struct {
	lock           sync.Mutex
	stdout, stderr io.Writer
	// midLine is set when what was last written to stdout did not end a line, and owner is the suite that wrote it, or nil for the CLI
	midLine bool
	owner   *PlanSuiteOutput
	// direct is set when suites print straight to the CLI's own stdout and stderr, holding nothing
	direct bool
}

func NewPlanOutput(stdout, stderr io.Writer) *PlanOutput {
	return &PlanOutput{stdout: stdout, stderr: stderr}
}

// NewDirectPlanOutput is the output of a plan whose suites can never run at once: each suite's processes get the CLI's own stdout and stderr, as without a plan
func NewDirectPlanOutput() *PlanOutput {
	return &PlanOutput{direct: true}
}

// Stdout writes the CLI's own output to the terminal's stdout on a line of its own, never in the middle of a suite's held output
func (p *PlanOutput) Stdout() io.Writer {
	if p.direct {
		return os.Stdout
	}
	return planTerminalWriter{plan: p}
}

// write sends data to the terminal, first ending a line that another writer left unfinished.  A suite that finds another writer's output
// between its own starts with the prefix its output began with, so that what it goes on to print is attributed to it.
// When the suite's own line was the one that got ended, a "\n" that begins its next write would only leave the prefix line empty, so the prefix takes its place.
func (p *PlanOutput) write(from *PlanSuiteOutput, stderr bool, data []byte) (int, error) {
	if stderr {
		return p.stderr.Write(data)
	}
	if len(data) == 0 {
		return p.stdout.Write(data)
	}
	n, last := len(data), data[len(data)-1]
	if p.midLine && (from == nil || from != p.owner) {
		p.stdout.Write([]byte("\n"))
	}
	if from != nil {
		if from.header != "" && !from.headed {
			from.headed = true
			p.stdout.Write([]byte(from.header + "\n"))
		}
		if from.wrote && from != p.owner && from.prefix != "" {
			switch {
			case data[0] != '\n':
				p.stdout.Write([]byte(from.prefix))
			case from.open:
				p.stdout.Write([]byte(from.prefix))
				data = data[1:]
			}
		}
		from.wrote = true
		from.open = last != '\n'
	}
	p.owner = from
	if len(data) == 0 {
		p.midLine = true
		return n, nil
	}
	p.midLine = data[len(data)-1] != '\n'
	if _, err := p.stdout.Write(data); err != nil {
		return 0, err
	}
	return n, nil
}

type planTerminalWriter struct {
	plan *PlanOutput
}

func (w planTerminalWriter) Write(data []byte) (int, error) {
	w.plan.lock.Lock()
	defer w.plan.lock.Unlock()
	return w.plan.write(nil, false, data)
}

// PlanSuiteOutput is what one suite of a plan prints, held in order, stdout and stderr apart, until the suite streams
type PlanSuiteOutput struct {
	plan      *PlanOutput
	lock      sync.Mutex
	streaming bool
	held      []heldWrite
	// prefix is how the suite's output began, through its name: "[1700000000] Suite Name - "
	prefix     string
	firstLine  []byte
	prefixDone bool
	// wrote is set once the suite has written to stdout: its first write carries the prefix itself, so only a later one needs the prefix put back
	wrote bool
	// open is set when the suite's last write to stdout did not end a line
	open bool
	// header, once the suite has written anything, is the line that is printed before its first write, for a suite whose own output has no prefix
	header string
	headed bool
}

// suitePrefixPattern matches the reporter's succinct header through the end of the suite's name, labels and constraints, and captures it without its closing dash.
var suitePrefixPattern = regexp.MustCompile(`^(\[\d+\] .*?)- \d+/\d+ specs`)

func (o *PlanSuiteOutput) notePrefix(data []byte) {
	if o.prefixDone {
		return
	}
	o.firstLine = append(o.firstLine, data...)
	line, _, ended := bytes.Cut(o.firstLine, []byte("\n"))
	if m := suitePrefixPattern.FindSubmatch(line); m != nil {
		o.prefix, o.prefixDone, o.firstLine = string(m[1])+"- ", true, nil
	} else if ended || len(o.firstLine) > 1024 {
		o.prefixDone, o.firstLine = true, nil
	}
}

type heldWrite struct {
	stderr bool
	data   []byte
}

func (p *PlanOutput) NewSuiteOutput() *PlanSuiteOutput {
	return &PlanSuiteOutput{plan: p}
}

// SetHeader has the suite print header, on a line of its own, before anything else it prints: for a suite whose output has no prefix of its own to say whose it is
func (o *PlanSuiteOutput) SetHeader(header string) {
	o.lock.Lock()
	defer o.lock.Unlock()
	o.plan.lock.Lock()
	defer o.plan.lock.Unlock()
	o.header = header
}

// SuiteOutput is where the suite prints everything: its processes' output, the CLI's report of it, and the CLI's diagnostics
func (o *PlanSuiteOutput) SuiteOutput() SuiteOutput {
	if o.plan.direct {
		return StandardSuiteOutput()
	}
	stdout, stderr := planSuiteStream{output: o}, planSuiteStream{output: o, stderr: true}
	return SuiteOutput{Stdout: stdout, Stderr: stderr, ColorStdout: stdout, ColorStderr: stderr}
}

// Stream prints what the suite has held, once, starting on a line of its own, and passes everything it prints from then on straight through
func (o *PlanSuiteOutput) Stream() {
	if o.plan.direct {
		return
	}
	o.lock.Lock()
	defer o.lock.Unlock()
	o.plan.lock.Lock()
	defer o.plan.lock.Unlock()
	for _, w := range o.held {
		o.plan.write(o, w.stderr, w.data)
	}
	o.held = nil
	o.streaming = true
}

type planSuiteStream struct {
	output *PlanSuiteOutput
	stderr bool
}

func (s planSuiteStream) Write(data []byte) (int, error) {
	o := s.output
	o.lock.Lock()
	defer o.lock.Unlock()
	if o.streaming {
		o.plan.lock.Lock()
		defer o.plan.lock.Unlock()
		n, err := o.plan.write(o, s.stderr, data)
		if !s.stderr {
			// a write that completes the header must not reprint the header it is part of
			o.notePrefix(data)
		}
		return n, err
	}
	if !s.stderr {
		o.notePrefix(data)
	}
	if n := len(o.held); n > 0 && o.held[n-1].stderr == s.stderr {
		o.held[n-1].data = append(o.held[n-1].data, data...)
	} else {
		o.held = append(o.held, heldWrite{stderr: s.stderr, data: bytes.Clone(data)})
	}
	return len(data), nil
}
