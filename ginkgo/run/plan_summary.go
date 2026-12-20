package run

import (
	"fmt"
	"strings"
	"time"

	"github.com/onsi/ginkgo/v2/formatter"
	"github.com/onsi/ginkgo/v2/ginkgo/internal"
)

// planSummary is the table that closes a plan's run: one row per suite, in queue order
func planSummary(name string, queue []*planSuite, f formatter.Formatter) string {
	header := []string{"Suite", "Flags", "Procs", "Time", "Result"}
	rows := [][]string{}
	colors := []string{}
	for _, ps := range queue {
		result, color := "NOT RUN", "yellow"
		if ps.ended {
			result, color = planSuiteResult(ps.suite)
		}
		duration := "-"
		if ps.duration > 0 {
			duration = ps.duration.Round(time.Millisecond).String()
		}
		rows = append(rows, []string{ps.suite.Path, ps.entry.flags, fmt.Sprint(ps.entry.procs), duration, result})
		colors = append(colors, color)
	}

	widths := make([]int, len(header))
	for _, row := range append([][]string{header}, rows...) {
		for i, cell := range row {
			widths[i] = max(widths[i], len(cell))
		}
	}
	line := func(row []string, color string) string {
		cells := make([]string, len(row))
		for i, cell := range row {
			padded := fmt.Sprintf("%-*s", widths[i], cell)
			if i == len(row)-1 {
				padded = strings.TrimRight(padded, " ")
				if color != "" {
					padded = f.F("{{"+color+"}}%s{{/}}", padded)
				}
			}
			cells[i] = padded
		}
		return "  " + strings.Join(cells, "  ") + "\n"
	}

	out := &strings.Builder{}
	out.WriteString(f.F("{{bold}}Plan %q:{{/}}\n", name))
	out.WriteString(line(header, ""))
	for i, row := range rows {
		out.WriteString(line(row, colors[i]))
	}
	return out.String()
}

func planSuiteResult(suite internal.TestSuite) (string, string) {
	switch suite.State {
	case internal.TestSuiteStatePassed:
		if suite.HasProgrammaticFocus {
			return "passed, programmatically focused", "yellow"
		}
		return "passed", "green"
	case internal.TestSuiteStateFailed:
		return "FAILED", "red"
	case internal.TestSuiteStateFailedToCompile:
		return "FAILED TO COMPILE", "red"
	case internal.TestSuiteStateFailedDueToTimeout:
		return "NOT RUN: timeout elapsed", "red"
	case internal.TestSuiteStateSkippedDueToEmptyCompilation:
		return "no test files", ""
	default:
		return "NOT RUN", "yellow"
	}
}
