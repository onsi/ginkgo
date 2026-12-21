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

// planInterrupted is the result of a suite that was running when the run was interrupted, and failed
const planInterrupted = "INTERRUPTED"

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
		ps.failedSpecs, ps.suiteName, ps.reported = nil, "", false
		path := ps.failuresReport
		if path == "" {
			path = internal.AbsPathForGeneratedReport(ps.entry.reporterConfig.JSONReport, ps.suite, ps.entry.cliConfig)
		}
		if ps.ended && ps.suite.IsGinkgo && ps.suite.State == internal.TestSuiteStateFailed {
			var err error
			ps.suiteName, ps.failedSpecs, err = internal.ReadFailedSpecs(path)
			ps.reported = err == nil
		}
		if ps.failuresReport != "" {
			os.Remove(ps.failuresReport)
		}
	}
}

// planFailures lists the specs that failed or were interrupted, under the suite that ran them.  It counts the interrupted specs apart from the failures.  A suite with no specs to list
// counts as one failure, unless it was interrupted: the interrupt, not the suite, ended it, so it is a suite to name and not a failure to count.
func planFailures(queue []*planSuite, f formatter.Formatter) string {
	failed := []*planSuite{}
	failures, interrupted, specs := 0, 0, 0
	for _, ps := range queue {
		result, color := planRowResult(ps)
		if color != "red" || strings.HasPrefix(result, "NOT RUN") {
			continue
		}
		failed = append(failed, ps)
		for _, spec := range ps.failedSpecs {
			specs += 1
			if spec.State == types.SpecStateInterrupted {
				interrupted += 1
			} else {
				failures += 1
			}
		}
		if len(ps.failedSpecs) == 0 && result != planInterrupted {
			failures += 1
		}
	}
	if len(failed) == 0 {
		return ""
	}

	out := &strings.Builder{}
	out.WriteString(f.F("\n{{red}}{{bold}}Summarizing %s:{{/}}\n", planFailuresCount(failures, interrupted, len(failed))))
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
			if result == planInterrupted && ps.reported {
				header += " (outside a spec)"
			}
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
	if remaining := specs - listed; remaining > 0 {
		out.WriteString(f.Fi(1, "… and %d more\n", remaining))
	}
	return out.String()
}

// planFailuresCount is what the header counts: the failures and the interrupted specs, whichever there are, in the suites that hold them, or the interrupted suites when every one of
// them was interrupted with no spec to count
func planFailuresCount(failures, interrupted, suites int) string {
	counts := []string{}
	if failures > 0 {
		counts = append(counts, fmt.Sprintf("%d %s", failures, internal.PluralizedWord("Failure", "Failures", failures)))
	}
	if interrupted > 0 {
		counts = append(counts, fmt.Sprintf("%d %s", interrupted, internal.PluralizedWord("Interrupted Spec", "Interrupted Specs", interrupted)))
	}
	if len(counts) == 0 {
		return fmt.Sprintf("%d %s", suites, internal.PluralizedWord("Interrupted Suite", "Interrupted Suites", suites))
	}
	return fmt.Sprintf("%s in %d %s", strings.Join(counts, " and "), suites, internal.PluralizedWord("suite", "suites", suites))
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
