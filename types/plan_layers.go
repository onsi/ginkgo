package types

import (
	"flag"
	"fmt"
	"strings"

	"github.com/onsi/ginkgo/v2/internal/planname"
)

// PlanFlagLayer is one layer of flags that -plan merges into the run command's flags: a plan's flags, or a run entry's.
type PlanFlagLayer struct {
	// Name identifies the layer in error messages
	Name string
	// Flags is split into words by the rules --exec uses, unless Args is set
	Flags string
	// Args are the layer's words, taken verbatim
	Args []string
	// Entry marks a run entry's flags, which may not hold flags that apply to the whole run
	Entry bool
}

// planSelection holds the flags that choose a plan.  They can only be typed.
type planSelection struct {
	Plan      string
	ProcScale string
}

// ApplyPlanLayers merges the layers, in order, and then the flags already parsed into f, which are the typed ones.
// A flag a layer sets (as WasSet reports it) replaces the earlier layers' value: a list flag is replaced whole, and --x=false counts as setting x.
// The merged values are written to f's bindings, and WasSet reports every flag that any layer set.
func (f GinkgoFlagSet) ApplyPlanLayers(layers []PlanFlagLayer) error {
	merged := newPlanLayerBindings()
	touched := map[string]GinkgoFlag{}
	names := map[string]bool{}

	for _, layer := range layers {
		words := layer.Args
		if words == nil {
			var err error
			words, err = splitExecPrefix(layer.Flags)
			if err != nil {
				return fmt.Errorf("%s: flags: %w", layer.Name, err)
			}
		}
		layerFlags, err := bindFlagSet(GinkgoFlagSet{flags: f.flags, bindings: newPlanLayerBindings(), sections: f.sections}, nil)
		if err != nil {
			return err
		}
		if err := layerFlags.flagSet.Parse(words); err != nil {
			return fmt.Errorf("%s: %w", layer.Name, err)
		}
		if rest := layerFlags.flagSet.Args(); len(rest) > 0 {
			return fmt.Errorf("%s: flags may only hold flags, but found %q", layer.Name, rest[0])
		}
		err = layerFlags.mergeSetFlags(merged, touched, names, func(flag GinkgoFlag, spelled string) error {
			switch {
			case flag.configScope == scopeTypedOnly:
				return fmt.Errorf("%s: %s can only be typed on the command line", layer.Name, dashed(spelled))
			case flag.configScope == scopeEntry, flag.configScope == scopeRun && !layer.Entry:
				return nil
			case flag.configScope == scopeRun:
				return fmt.Errorf("%s: %s applies to the whole run, so it cannot be set in an entry's flags", layer.Name, dashed(spelled))
			default:
				return fmt.Errorf("%s: %s cannot be used with "+planname.Flag, layer.Name, dashed(spelled))
			}
		})
		if err != nil {
			return err
		}
	}

	err := f.mergeSetFlags(merged, touched, names, func(flag GinkgoFlag, spelled string) error {
		if flag.configScope == scopeRefused || flag.configScope == scopeUnclassified {
			return fmt.Errorf("%s cannot be used with "+planname.Flag, dashed(spelled))
		}
		return nil
	})
	if err != nil {
		return err
	}

	for _, flag := range touched {
		src, _ := valueAtKeyPath(merged, flag.KeyPath)
		dst, _ := valueAtKeyPath(f.bindings, flag.KeyPath)
		dst.Set(src)
	}
	for name := range names {
		f.layeredSet[name] = true
	}
	return nil
}

// mergeSetFlags copies each flag f's flagSet saw set onto dst, after check approves it
func (f GinkgoFlagSet) mergeSetFlags(dst any, touched map[string]GinkgoFlag, names map[string]bool, check func(GinkgoFlag, string) error) error {
	var err error
	f.flagSet.Visit(func(set *flag.Flag) {
		if err != nil {
			return
		}
		for _, gf := range f.flags {
			if gf.Name != set.Name && gf.DeprecatedName != set.Name {
				continue
			}
			if err = check(gf, set.Name); err != nil {
				return
			}
			names[set.Name] = true
			if gf.Name != "" {
				names[gf.Name] = true
			}
			if strings.HasPrefix(gf.KeyPath, "D.") || strings.HasPrefix(gf.KeyPath, "X.") {
				return
			}
			src, _ := valueAtKeyPath(f.bindings, gf.KeyPath)
			target, _ := valueAtKeyPath(dst, gf.KeyPath)
			target.Set(src)
			touched[gf.KeyPath] = gf
			return
		}
	})
	return err
}

func newPlanLayerBindings() map[string]any {
	suiteConfig, reporterConfig, cliConfig, goFlagsConfig := NewDefaultSuiteConfig(), NewDefaultReporterConfig(), NewDefaultCLIConfig(), NewDefaultGoFlagsConfig()
	return map[string]any{
		"S":  &suiteConfig,
		"R":  &reporterConfig,
		"C":  &cliConfig,
		"Go": &goFlagsConfig,
		"D":  &deprecatedConfig{},
		"X":  &planSelection{},
	}
}

func dashed(name string) string {
	if len(name) == 1 {
		return "-" + name
	}
	return "--" + name
}
