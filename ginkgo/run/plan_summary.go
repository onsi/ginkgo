package run

import (
	"fmt"
	"strings"
	"time"

	"github.com/onsi/ginkgo/v2/formatter"
	"github.com/onsi/ginkgo/v2/ginkgo/internal"
)

// planSummary is the table that closes a plan's run: one row per suite, in queue order
func planSummary(plan *selectedPlan, queue []*planSuite, f formatter.Formatter) string {
	header := []string{"Suite", "Flags", "Procs", "Time", "Result"}
	rows := [][]string{}
	colors := []string{}
	for _, ps := range queue {
		result, color := planRowResult(ps)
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
	heading := f.F("{{bold}}Plan %q{{/}}", plan.name)
	switch {
	case plan.flags != "" && len(plan.typed) > 0:
		heading += " · plan flags: " + plan.flags + " · typed: " + strings.Join(plan.typed, " ")
	case plan.flags != "":
		heading += " · plan flags: " + plan.flags
	case len(plan.typed) > 0:
		heading += " · typed: " + strings.Join(plan.typed, " ")
	}
	out.WriteString(heading + "\n")
	out.WriteString(line(header, ""))
	for i, row := range rows {
		out.WriteString(line(row, colors[i]))
	}
	switch dryRuns := dryRunSuites(queue); {
	case dryRuns == len(queue):
		out.WriteString("  dry run: each suite ran in 1 proc\n")
	case dryRuns > 0:
		out.WriteString("  dry run: each suite with --dry-run ran in 1 proc\n")
	}
	out.WriteString(planFailures(queue, f))
	return out.String()
}

// planSuiteCount is "3 suites", or "2 of 3 suites" when some of the suites were not run
func planSuiteCount(queue []*planSuite) string {
	notRun := 0
	for _, ps := range queue {
		if result, _ := planRowResult(ps); strings.HasPrefix(result, "NOT RUN") {
			notRun += 1
		}
	}
	word := internal.PluralizedWord("suite", "suites", len(queue))
	if notRun == 0 {
		return fmt.Sprintf("%d %s", len(queue), word)
	}
	return fmt.Sprintf("%d of %d %s", len(queue)-notRun, len(queue), word)
}

func dryRunSuites(queue []*planSuite) int {
	count := 0
	for _, ps := range queue {
		if ps.entry.suiteConfig.DryRun {
			count += 1
		}
	}
	return count
}

func planRowResult(ps *planSuite) (string, string) {
	if !ps.ended {
		return "NOT RUN", "yellow"
	}
	return planSuiteResult(ps.suite)
}

func planSuiteResult(suite internal.TestSuite) (string, string) {
	switch suite.State {
	case internal.TestSuiteStatePassed:
		if suite.HasProgrammaticFocus {
			return "passed, programmatically focused", "yellow"
		}
		return "passed", "green"
	case internal.TestSuiteStateFailed:
		if suite.Interrupted {
			return planInterrupted, "red"
		}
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
