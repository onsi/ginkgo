package run

import (
	"fmt"
	"os"
	"runtime"

	"github.com/onsi/ginkgo/v2/ginkgo/command"
	"github.com/onsi/ginkgo/v2/ginkgo/internal/planfile"
	"github.com/onsi/ginkgo/v2/internal/planlayers"
	"github.com/onsi/ginkgo/v2/types"
)

type selectedPlan struct {
	name     string
	entry    int
	packages []string
	procs    int
	maxProcs int
	env      []string
}

// checkRunsOneAtATime refuses an entry that would run suites side by side, which plans cannot do yet: the entry's suites run one after another,
// so it needs either a single suite, or procs that use all of max-procs.
func (p *selectedPlan) checkRunsOneAtATime(suites int) {
	if suites > 1 && p.procs != p.maxProcs {
		command.AbortWith("plan %q: entry %d selects %d suites at procs %d under max-procs %d; running suites side by side is not supported yet", p.name, p.entry, suites, p.procs, p.maxProcs)
	}
}

// selectPlan carries out -plan: it layers the plan's flags under the typed ones, makes the plan's directory the working directory, and sets the entry's procs.
// It returns nil when -plan was not typed.
func selectPlan(flags types.GinkgoFlagSet, args []string, cliConfig *types.CLIConfig) *selectedPlan {
	name := flags.Lookup("plan").Value.String()
	scaleText := flags.Lookup("plan-proc-scale").Value.String()
	if flags.WasSet("plan-proc-scale") && scaleText == "" {
		command.AbortWith("-plan-proc-scale needs a number greater than 0, or \"fit\"")
	}
	if !flags.WasSet("plan") {
		if scaleText != "" {
			command.AbortWith("-plan-proc-scale needs -plan to name the plan it scales")
		}
		return nil
	}
	if name == "" {
		command.AbortWith("-plan needs the name of a plan")
	}
	if len(args) > 0 {
		command.AbortWith("-plan=%s chooses the packages itself, so it does not take package arguments (found %s)", name, args[0])
	}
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
	if len(plan.Entries) > 1 {
		command.AbortWith("-plan=%s: %s has %d run entries, but plans with more than one entry are not supported yet", name, path, len(plan.Entries))
	}
	entry := plan.Entries[0]

	layers := plan.Layers
	if entry.Layer != nil {
		layers = append(layers, *entry.Layer)
	}
	if err := planlayers.Apply(flags, layers); err != nil {
		command.AbortWith("-plan=%s: %s", name, err)
	}

	factor := plan.Apply(scale, runtime.GOMAXPROCS(0))
	entry = plan.Entries[0]
	cliConfig.Procs = entry.Procs

	command.AbortIfError("Could not change to the plan's directory:", os.Chdir(plan.Dir))

	banner := fmt.Sprintf("Running plan %q from %s: max-procs %d", name, plan.Dir, plan.MaxProcs)
	if scale.Fit {
		banner += fmt.Sprintf(", scaled by %.3g to fit this machine", factor)
	} else if scale.Given {
		banner += fmt.Sprintf(", scaled by %.3g", factor)
	}
	fmt.Println(banner)

	return &selectedPlan{name: name, entry: 1, packages: entry.Packages, procs: entry.Procs, maxProcs: plan.MaxProcs, env: entry.Env}
}
