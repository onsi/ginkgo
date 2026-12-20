package run

import (
	"fmt"
	"os"
	"runtime"

	"github.com/onsi/ginkgo/v2/ginkgo/command"
	"github.com/onsi/ginkgo/v2/ginkgo/internal/planfile"
	"github.com/onsi/ginkgo/v2/internal/planname"
	"github.com/onsi/ginkgo/v2/types"
)

type selectedPlan struct {
	packages []string
	env      []string
}

// selectPlan carries out -plan: it layers the plan's flags under the typed ones, makes the plan's directory the working directory, and sets the entry's procs.
// It returns nil when -plan was not typed.
func selectPlan(flags types.GinkgoFlagSet, args []string, cliConfig *types.CLIConfig) *selectedPlan {
	name := flags.Lookup(planname.Noun).Value.String()
	scaleText := flags.Lookup(planname.ScaleFlag[1:]).Value.String()
	if !flags.WasSet(planname.Noun) {
		if scaleText != "" {
			command.AbortWith(planname.ScaleFlag + " needs " + planname.Flag + " to name the " + planname.Noun + " it scales")
		}
		return nil
	}
	if name == "" {
		command.AbortWith(planname.Flag + " needs the name of a " + planname.Noun)
	}
	if len(args) > 0 {
		command.AbortWith(planname.Flag+"=%s chooses the packages itself, so it does not take package arguments (found %s)", name, args[0])
	}
	scale, err := planfile.ParseScale(scaleText)
	if err != nil {
		command.AbortWith("%s", err)
	}

	cwd, err := os.Getwd()
	command.AbortIfError("Could not find the working directory:", err)
	path, err := planfile.Find(cwd)
	if err != nil {
		command.AbortWith(planname.Flag+"=%s: %s", name, err)
	}
	file, err := planfile.Load(path)
	if err != nil {
		command.AbortWith("%s", err)
	}
	plan, err := file.Resolve(name)
	if err != nil {
		command.AbortWith(planname.Flag+"=%s: %s", name, err)
	}
	if len(plan.Entries) > 1 {
		command.AbortWith(planname.Flag+"=%s: %s has %d run entries, but "+planname.Plural+" with more than one entry are not supported yet", name, path, len(plan.Entries))
	}
	entry := plan.Entries[0]

	layers := plan.Layers
	if entry.Layer != nil {
		layers = append(layers, *entry.Layer)
	}
	if err := flags.ApplyPlanLayers(layers); err != nil {
		command.AbortWith(planname.Flag+"=%s: %s", name, err)
	}

	factor := plan.Apply(scale, runtime.GOMAXPROCS(0))
	entry = plan.Entries[0]
	cliConfig.Procs = entry.Procs

	command.AbortIfError("Could not change to the "+planname.Noun+"'s directory:", os.Chdir(plan.Dir))

	banner := fmt.Sprintf("Running "+planname.Noun+" %q from %s: max-procs %d", name, plan.Dir, plan.MaxProcs)
	if scale.Fit {
		banner += fmt.Sprintf(", scaled by %.3g to fit this machine", factor)
	} else if scale.Given {
		banner += fmt.Sprintf(", scaled by %.3g", factor)
	}
	fmt.Println(banner)

	return &selectedPlan{packages: entry.Packages, env: entry.Env}
}
