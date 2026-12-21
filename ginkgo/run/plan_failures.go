package run

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/onsi/ginkgo/v2/formatter"
	"github.com/onsi/ginkgo/v2/ginkgo/internal"
	"github.com/onsi/ginkgo/v2/internal/planreport"
	"github.com/onsi/ginkgo/v2/types"
)

const maxFailedSpecsListed = 20

// failuresDirName is a directory that a suite of a plan makes when it writes the failed specs it reports to the CLI.  The CLI never makes it, so that a CLI that is
// killed outright leaves nothing behind, and a suite writes nothing once it sees that the CLI is gone.
func failuresDirName() string {
	return filepath.Join(os.TempDir(), fmt.Sprintf("ginkgo-plan-%d-%d", os.Getpid(), time.Now().UnixNano()))
}

func (ps *planSuite) env() []string {
	if ps.failuresReport == "" {
		return ps.entry.env
	}
	return append(slices.Clone(ps.entry.env), planreport.EnvVar+"="+ps.failuresReport)
}

// collectFailures reads the failed specs of each suite that failed, from the JSON report the user asked for or else from the one the suite wrote for the CLI
func (r *planRunner) collectFailures(queue []*planSuite) {
	for _, ps := range queue {
		ps.failedSpecs, ps.suiteName = nil, ""
		path := ps.failuresReport
		if path == "" {
			path = internal.AbsPathForGeneratedReport(ps.entry.reporterConfig.JSONReport, ps.suite, ps.entry.cliConfig)
		}
		if ps.ended && ps.suite.IsGinkgo && ps.suite.State == internal.TestSuiteStateFailed {
			ps.suiteName, ps.failedSpecs, _ = internal.ReadFailedSpecs(path)
		}
		if ps.failuresReport != "" {
			os.Remove(ps.failuresReport)
		}
	}
}

// planFailures lists the specs that failed, under the suite that ran them
func planFailures(queue []*planSuite, f formatter.Formatter) string {
	failed := []*planSuite{}
	count := 0
	for _, ps := range queue {
		result, color := planRowResult(ps)
		if color != "red" || strings.HasPrefix(result, "NOT RUN") {
			continue
		}
		failed = append(failed, ps)
		count += max(len(ps.failedSpecs), 1)
	}
	if len(failed) == 0 {
		return ""
	}

	out := &strings.Builder{}
	out.WriteString(f.F("\n{{red}}{{bold}}Summarizing %d %s in %d %s:{{/}}\n", count, internal.PluralizedWord("Failure", "Failures", count), len(failed), internal.PluralizedWord("suite", "suites", len(failed))))
	listed := 0
	for _, ps := range failed {
		if len(ps.failedSpecs) > 0 && listed == maxFailedSpecsListed {
			continue
		}
		header := ps.suite.Path
		if ps.suiteName != "" {
			header += " · " + ps.suiteName
		}
		result, _ := planRowResult(ps)
		if len(ps.failedSpecs) == 0 {
			header += " · " + result
		}
		out.WriteString(f.Fi(1, "{{bold}}%s{{/}}\n", header))
		for _, spec := range ps.failedSpecs {
			if listed == maxFailedSpecsListed {
				break
			}
			listed += 1
			color, heading := failedSpecHeading(spec.State)
			out.WriteString(f.Fi(2, color+"%s{{/}} %s\n", heading, failedSpecText(spec)))
			out.WriteString(f.Fi(3, "{{gray}}%s{{/}}\n", failedSpecLocation(spec)))
		}
	}
	if remaining := count - countWithoutSpecs(failed) - listed; remaining > 0 {
		out.WriteString(f.Fi(1, "… and %d more\n", remaining))
	}
	return out.String()
}

func countWithoutSpecs(suites []*planSuite) int {
	n := 0
	for _, ps := range suites {
		if len(ps.failedSpecs) == 0 {
			n += 1
		}
	}
	return n
}

func failedSpecHeading(state types.SpecState) (string, string) {
	switch state {
	case types.SpecStatePanicked:
		return "{{magenta}}", "[PANICKED!]"
	case types.SpecStateAborted:
		return "{{coral}}", "[ABORTED]"
	case types.SpecStateTimedout:
		return "{{orange}}", "[TIMEDOUT]"
	case types.SpecStateInterrupted:
		return "{{orange}}", "[INTERRUPTED]"
	}
	return "{{red}}", "[FAIL]"
}

// failedSpecText is the spec's full text, with the node that failed in brackets, as a single suite's summary of failures has it
func failedSpecText(spec types.SpecReport) string {
	texts := append([]string{}, spec.ContainerHierarchyTexts...)
	leaf := spec.LeafNodeText
	if spec.LeafNodeType.Is(types.NodeTypesForSuiteLevelNodes) {
		leaf = fmt.Sprintf("[%s] %s", spec.LeafNodeType, leaf)
	}
	texts = append(texts, leaf)
	switch spec.Failure.FailureNodeContext {
	case types.FailureNodeAtTopLevel:
		texts = append([]string{fmt.Sprintf("TOP-LEVEL [%s]", spec.Failure.FailureNodeType)}, texts...)
	case types.FailureNodeInContainer:
		if i := spec.Failure.FailureNodeContainerIndex; i >= 0 && i < len(texts) {
			texts[i] = fmt.Sprintf("%s [%s]", texts[i], spec.Failure.FailureNodeType)
		}
	case types.FailureNodeIsLeafNode:
		texts[len(texts)-1] = fmt.Sprintf("[%s] %s", spec.LeafNodeType, spec.LeafNodeText)
	}
	return strings.Join(texts, " ")
}

func failedSpecLocation(spec types.SpecReport) string {
	if spec.Failure.Location.FileName != "" {
		return spec.Failure.Location.String()
	}
	return spec.LeafNodeLocation.String()
}
