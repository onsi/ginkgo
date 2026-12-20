package types

import (
	"flag"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/onsi/ginkgo/v2/internal/planlayers"
)

func init() {
	planlayers.Apply = func(flagSet any, layers []planlayers.Layer) error {
		f, ok := flagSet.(GinkgoFlagSet)
		if !ok {
			return fmt.Errorf("cannot apply plan layers to a %T", flagSet)
		}
		return f.applyPlanLayers(layers)
	}
	planlayers.Typed = func(flagSet any) []string {
		f, ok := flagSet.(GinkgoFlagSet)
		if !ok {
			return nil
		}
		return f.typedFlags()
	}
	planlayers.Describe = func(flagSet any, layers []planlayers.Layer) []string {
		f, ok := flagSet.(GinkgoFlagSet)
		if !ok {
			return nil
		}
		return f.describeLayers(layers)
	}
}

// planSelection holds the flags that choose a plan.  They can only be typed.
type planSelection struct {
	Plan      string
	ProcScale string
}

// applyPlanLayers merges the layers, in order, and then the flags already parsed into f, which are the typed ones.
// A flag a layer sets (as WasSet reports it) replaces the earlier layers' value: a list flag is replaced whole, and --x=false counts as setting x.
// The merged values are written to f's bindings, and WasSet reports every flag that any layer set.
// Each call layers afresh: WasSet forgets the flags that earlier calls' layers set.
func (f GinkgoFlagSet) applyPlanLayers(layers []planlayers.Layer) error {
	clear(f.layeredSet)
	merged := newPlanLayerBindings()
	touched := map[string]GinkgoFlag{}
	names := map[string]bool{}

	for _, layer := range layers {
		layerFlags, err := bindFlagSet(GinkgoFlagSet{flags: f.flags, bindings: newPlanLayerBindings(), sections: f.sections}, nil)
		if err != nil {
			return err
		}
		if err := layerFlags.flagSet.Parse(layer.Args); err != nil {
			return fmt.Errorf("%s: %w", layer.Name, err)
		}
		if rest := layerFlags.flagSet.Args(); len(rest) > 0 {
			return fmt.Errorf("%s: flags may only hold flags, but found %q", layer.Name, rest[0])
		}
		err = layerFlags.mergeSetFlags(merged, touched, names, func(flag GinkgoFlag, spelled string) error {
			switch {
			case spelled == flag.DeprecatedName && spelled != flag.Name && flag.Name != "":
				return fmt.Errorf("%s: %s is a deprecated spelling; use %s in plans", layer.Name, dashed(spelled), dashed(flag.Name))
			case spelled == flag.DeprecatedName && spelled != flag.Name:
				return fmt.Errorf("%s: %s is a deprecated or removed flag, and plans do not accept it", layer.Name, dashed(spelled))
			case flag.planScope == scopeTypedOnly:
				return fmt.Errorf("%s: %s can only be typed on the command line", layer.Name, dashed(spelled))
			case flag.planScope == scopeEntry, flag.planScope == scopeRun && !layer.Entry:
				return nil
			case flag.planScope == scopeRun:
				return fmt.Errorf("%s: %s applies to the whole run, so it cannot be set in an entry's flags", layer.Name, dashed(spelled))
			default:
				return fmt.Errorf("%s: %s cannot be used with -plan%s", layer.Name, dashed(spelled), procsHint(flag))
			}
		})
		if err != nil {
			return err
		}
	}

	err := f.mergeSetFlags(merged, touched, names, func(flag GinkgoFlag, spelled string) error {
		if flag.planScope == scopeRefused || flag.planScope == scopeUnclassified {
			return fmt.Errorf("%s cannot be used with -plan%s", dashed(spelled), procsHint(flag))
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

func procsHint(flag GinkgoFlag) string {
	if flag.Name == "p" || flag.Name == "procs" || flag.Name == "nodes" {
		return "; the plan sets each suite's procs: scale them with -plan-proc-scale"
	}
	return ""
}

func dashed(name string) string {
	if len(name) == 1 {
		return "-" + name
	}
	return "--" + name
}

// typedFlags lists the flags that were typed, other than the ones that choose a plan, in name order, each as name=value.
// The value is what the flag parsed to, so it can be spelled differently from what was typed (a duration of 5m comes back as 5m0s).
// A value that holds whitespace is quoted.
func (f GinkgoFlagSet) typedFlags() []string {
	typed := []string{}
	for _, set := range f.setFlags() {
		if set.name != "plan" && set.name != "plan-proc-scale" {
			typed = append(typed, set.texts...)
		}
	}
	return typed
}

// describeLayers lists the flags the layers set, each once, at the value that wins when the layers merge in order
func (f GinkgoFlagSet) describeLayers(layers []planlayers.Layer) []string {
	winning := map[string]setFlag{}
	for _, layer := range layers {
		layerFlags, err := bindFlagSet(GinkgoFlagSet{flags: f.flags, bindings: newPlanLayerBindings(), sections: f.sections}, nil)
		if err != nil || layerFlags.flagSet.Parse(layer.Args) != nil {
			return nil
		}
		for _, set := range layerFlags.setFlags() {
			winning[set.keyPath] = set
		}
	}
	sets := make([]setFlag, 0, len(winning))
	for _, set := range winning {
		sets = append(sets, set)
	}
	slices.SortFunc(sets, func(a, b setFlag) int { return strings.Compare(a.name, b.name) })
	described := []string{}
	for _, set := range sets {
		described = append(described, set.texts...)
	}
	return described
}

// setFlag is a flag that was set, with its text as name=value, once for each value of a list
type setFlag struct {
	name    string
	keyPath string
	texts   []string
}

// setFlags lists the flags that were set, in name order
func (f GinkgoFlagSet) setFlags() []setFlag {
	sets := []setFlag{}
	f.flagSet.Visit(func(set *flag.Flag) {
		for _, gf := range f.flags {
			if gf.Name != set.Name && gf.DeprecatedName != set.Name {
				continue
			}
			value, ok := valueAtKeyPath(f.bindings, gf.KeyPath)
			if !ok {
				return
			}
			flagSet := setFlag{name: set.Name, keyPath: gf.KeyPath}
			switch v := value.Interface().(type) {
			case bool:
				if v {
					flagSet.texts = append(flagSet.texts, dashed(set.Name))
				} else {
					flagSet.texts = append(flagSet.texts, dashed(set.Name)+"=false")
				}
			case []string:
				for _, elem := range v {
					flagSet.texts = append(flagSet.texts, dashed(set.Name)+"="+quotedIfSpaced(elem))
				}
			default:
				flagSet.texts = append(flagSet.texts, dashed(set.Name)+"="+quotedIfSpaced(fmt.Sprint(v)))
			}
			sets = append(sets, flagSet)
			return
		}
	})
	return sets
}

func quotedIfSpaced(value string) string {
	if strings.ContainsAny(value, " \t\n") {
		return strconv.Quote(value)
	}
	return value
}
