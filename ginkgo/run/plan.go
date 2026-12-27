package run

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"runtime"
	"slices"
	"strings"

	"github.com/onsi/ginkgo/v2/ginkgo/command"
	"github.com/onsi/ginkgo/v2/ginkgo/internal"
	"github.com/onsi/ginkgo/v2/ginkgo/internal/planfile"
	"github.com/onsi/ginkgo/v2/internal/planlayers"
	"github.com/onsi/ginkgo/v2/types"
)

type selectedPlan struct {
	name     string
	maxProcs int
	// noPanel is set when the plan file turns the panel off
	noPanel bool
	flags   string
	typed   []string
	// base is the run's configuration: the plan's flags under the typed ones.  The flags that apply to the whole run come from it.
	base    planConfig
	entries []*planEntry
	// buildEnv goes to the go commands that find, describe and compile the suites, and never to the suites
	buildEnv internal.BuildEnv
	// skipped are the suites that no entry runs, as an entry skips each
	skipped internal.TestSuites
}

// planConfig is the configuration that one set of layered flags makes
type planConfig struct {
	suiteConfig    types.SuiteConfig
	reporterConfig types.ReporterConfig
	cliConfig      types.CLIConfig
	goFlagsConfig  types.GoFlagsConfig
	seedWasSet     bool
	succinctWasSet bool
}

type planEntry struct {
	number      int
	pos         string
	packages    []string
	packagesPos []string
	skip        []string
	skipPos     []string
	procs       int
	alone       bool
	env         []string
	// flags are the entry's own flags, as written
	flags string
	// suites are the suites the entry's packages select, and skipped the ones a filter skips
	suites, skipped internal.TestSuites
	planConfig
}

// entryProcs is the procs an entry's suites run with: the entry's own, or one under --dry-run
func entryProcs(procs int, dryRun bool) int {
	if dryRun {
		// the library refuses to dry-run in parallel
		return 1
	}
	return procs
}

// selectPlan carries out -plan: it layers the plan's flags under the typed ones, once for the run and once for each entry, and makes the plan's directory the working directory.
// It returns nil when -plan was not typed.
func selectPlan(flags types.GinkgoFlagSet, args []string, suiteConfig *types.SuiteConfig, reporterConfig *types.ReporterConfig, cliConfig *types.CLIConfig, goFlagsConfig *types.GoFlagsConfig) *selectedPlan {
	name := flags.Lookup("plan").Value.String()
	scaleText := flags.Lookup("plan-proc-scale").Value.String()
	if flags.WasSet("plan-proc-scale") && scaleText == "" {
		command.AbortWith("-plan-proc-scale needs a number greater than 0, \"fit\", or max-procs:N")
	}
	if !flags.WasSet("plan") {
		if scaleText != "" {
			command.AbortWith("-plan-proc-scale needs -plan to name the plan it scales")
		}
		if flags.WasSet("plan-output-interval") {
			command.AbortWith("--plan-output-interval needs -plan")
		}
		return nil
	}
	if name == "" {
		command.AbortWith("-plan needs the name of a plan")
	}
	if len(args) > 0 {
		command.AbortWith("-plan=%s chooses the packages itself, so it does not take package arguments (found %s)", name, args[0])
	}
	typedFlags := planlayers.Typed(flags)
	scale, err := planfile.ParseScale(scaleText)
	if err != nil {
		command.AbortWith("%s", err)
	}

	cwd, err := os.Getwd()
	command.AbortIfError("Could not find the working directory:", err)
	path, err := planfile.Find(cwd)
	if err != nil {
		command.AbortWith("-plan=%s: %s", name, err)
	}
	file, err := planfile.Load(path)
	if err != nil {
		command.AbortWith("%s", err)
	}
	plan, err := file.Resolve(name)
	if err != nil {
		command.AbortWith("-plan=%s: %s", name, err)
	}
	factor := plan.Apply(scale, runtime.GOMAXPROCS(0))

	typed := planConfig{suiteConfig: *suiteConfig, reporterConfig: *reporterConfig, cliConfig: *cliConfig, goFlagsConfig: *goFlagsConfig}
	layered := func(layers []planlayers.Layer) planConfig {
		*suiteConfig, *reporterConfig, *cliConfig, *goFlagsConfig = typed.suiteConfig, typed.reporterConfig, typed.cliConfig, typed.goFlagsConfig
		if err := planlayers.Apply(flags, layers); err != nil {
			command.AbortWith("-plan=%s: %s", name, err)
		}
		return planConfig{suiteConfig: *suiteConfig, reporterConfig: *reporterConfig, cliConfig: *cliConfig, goFlagsConfig: *goFlagsConfig, seedWasSet: flags.WasSet("seed"), succinctWasSet: flags.WasSet("succinct")}
	}

	selected := &selectedPlan{name: name, maxProcs: plan.MaxProcs, noPanel: plan.NoPanel, typed: typedFlags, base: layered(plan.Layers), buildEnv: plan.BuildEnv}
	selected.flags = describeFlags(flags, plan.Layers)
	compilers := 0
	if factor < 1 && !flags.WasSet("compilers") {
		compilers = plan.MaxProcs
		selected.base.cliConfig.NumCompilers = compilers
	}
	for i, entry := range plan.Entries {
		layers := plan.Layers
		flagsText := ""
		if entry.Layer != nil {
			layers = append(slices.Clone(layers), *entry.Layer)
			flagsText = describeFlags(flags, []planlayers.Layer{*entry.Layer})
		}
		e := &planEntry{number: i + 1, pos: entry.Pos, packages: entry.Packages, packagesPos: entry.PackagesPos, skip: entry.Skip, skipPos: entry.SkipPos, procs: entry.Procs, alone: entry.Alone, env: entry.Env, flags: flagsText, planConfig: layered(layers)}
		e.procs = entryProcs(entry.Procs, e.suiteConfig.DryRun)
		e.cliConfig.Procs = e.procs
		selected.entries = append(selected.entries, e)
	}

	command.AbortIfError("Could not change to the plan's directory:", os.Chdir(plan.Dir))

	selection := internal.NewPlanSelection()
	filter := internal.NewPlanBuildConstraintFilter(selected.base.goFlagsConfig, selected.buildEnv)
	warnings := ""
	// for each --skip-package name, the entries whose configuration carries it: the packages they list and the suites found there
	skipPackageNames := []string{}
	carriedBy, foundFor := map[string][]string{}, map[string]internal.TestSuites{}
	for _, e := range selected.entries {
		mustExist := func(verb string, packages, positions []string) {
			for i, pkg := range packages {
				if _, err := os.Stat(strings.TrimSuffix(pkg, "/...")); err != nil {
					if errors.Is(err, fs.ErrNotExist) {
						command.AbortWith("-plan=%s: %s: entry %d %s %q, which doesn't exist", name, positions[i], e.number, verb, pkg)
					}
					command.AbortWith("-plan=%s: %s: entry %d %s %q: %s", name, positions[i], e.number, verb, pkg, err)
				}
			}
		}
		mustExist("names", e.packages, e.packagesPos)
		mustExist("skips", e.skip, e.skipPos)
		suites, notes, err := selection.Select(e.number, e.packages, e.skip, e.cliConfig, filter)
		var overlap *internal.PlanOverlapError
		if errors.As(err, &overlap) {
			command.AbortWith("-plan=%s: %s: %s", name, e.packagesPos[overlap.Selector], err)
		}
		var unreached *internal.PlanUnreachedSkipError
		if errors.As(err, &unreached) {
			command.AbortWith("-plan=%s: %s: %s", name, e.skipPos[unreached.Skip], err)
		}
		command.AbortIfError("Could not select the plan's packages:", err)
		e.skipped = suites.WithState(internal.TestSuiteStateSkippedByFilter)
		e.suites = suites.WithoutState(internal.TestSuiteStateSkippedByFilter)
		for _, i := range notes.NothingNew {
			warnings += fmt.Sprintf("  warning: %s: entry %d selects nothing new through %q, as every package it reaches was already selected\n", e.packagesPos[i], e.number, e.packages[i])
		}
		for _, i := range notes.NoTestFiles {
			warnings += fmt.Sprintf("  warning: %s: entry %d names %q, which has no test files\n", e.packagesPos[i], e.number, e.packages[i])
		}
		if len(e.suites) == 0 && len(e.skipped) > 0 {
			warnings += fmt.Sprintf("  warning: %s: entry %d runs nothing, as skip or --skip-package leaves out every package it would run\n", e.pos, e.number)
		}
		for _, skipName := range internal.SplitSkipPackage(e.cliConfig.SkipPackage) {
			if !slices.Contains(skipPackageNames, skipName) {
				skipPackageNames = append(skipPackageNames, skipName)
			}
			carriedBy[skipName] = append(carriedBy[skipName], e.packages...)
			foundFor[skipName] = append(foundFor[skipName], notes.Found...)
		}
	}
	selected.skipped = selection.Skipped()
	walked := map[string]internal.TestSuites{}
	for _, skipName := range skipPackageNames {
		// No build-constraint filter in this second look: a name for a package of another platform or set of tags is not a mistake
		lookAgain := func() internal.TestSuites {
			suites := internal.TestSuites{}
			for _, selector := range carriedBy[skipName] {
				if _, ok := walked[selector]; !ok {
					walked[selector] = internal.FindSuites([]string{selector}, selected.base.cliConfig, nil, false)
				}
				suites = append(suites, walked[selector]...)
			}
			return suites
		}
		for _, unmatched := range internal.UnmatchedSkipPackages([]string{skipName}, foundFor[skipName], lookAgain) {
			warnings += "  warning: " + internal.SkipPackageWarning(unmatched) + "\n"
		}
	}

	fmt.Print(planBanner(name, plan, scale, factor, compilers), warnings)

	return selected
}

// planBanner is the lines that open a plan's run: where the plan came from, its max-procs, and the procs each entry has after scaling.
// compilers is the number of compilers a scaled plan lowered the default to, and 0 when it did not.
func planBanner(name string, plan *planfile.Resolved, scale planfile.Scale, factor float64, compilers int) string {
	banner := fmt.Sprintf("Running plan %q from %s: max-procs %d", name, plan.Dir, plan.MaxProcs)
	if factor != 1 {
		if scale.Fit {
			banner += fmt.Sprintf(", scaled by %.3g to fit this machine", factor)
		} else if scale.MaxProcs > 0 {
			banner += fmt.Sprintf(" (max-procs:%d scaled the plan's %d by %.3g)", scale.MaxProcs, plan.UnscaledMaxProcs, factor)
		} else {
			banner += fmt.Sprintf(", scaled by %.3g", factor)
		}
	}
	if compilers > 0 {
		banner += fmt.Sprintf(" · compiling with %d", compilers)
	}
	entries := make([]string, len(plan.Entries))
	for i, entry := range plan.Entries {
		entries[i] = fmt.Sprintf("%s %d", planPackagesText(entry.Packages), entry.Procs)
		if entry.Alone {
			entries[i] += " (alone)"
		}
	}
	return banner + "\n  " + strings.Join(entries, " · ") + "\n"
}

// maxPackagesTextLength is how long an entry's packages may run on the start line before the middle of the list is left out
const maxPackagesTextLength = 60

// planPackagesText lists an entry's packages, or its first two and how many more there are when the list is long
func planPackagesText(packages []string) string {
	text := strings.Join(packages, ", ")
	if len(text) <= maxPackagesTextLength || len(packages) <= 2 {
		return text
	}
	return fmt.Sprintf("%s, %s, … (+%d)", packages[0], packages[1], len(packages)-2)
}

// describeFlags is the flags that layers set, as they stand once the layers are merged, each once and with a value that has spaces in quotes
func describeFlags(flags types.GinkgoFlagSet, layers []planlayers.Layer) string {
	described := planlayers.Describe(flags, layers)
	if described == nil {
		for _, layer := range layers {
			described = append(described, layer.Args...)
		}
	}
	return strings.Join(described, " ")
}
