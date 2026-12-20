package types

import (
	"flag"
	"fmt"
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
		words := layer.Args
		if words == nil {
			var err error
			words, err = splitExecPrefix(layer.Flags)
			if err != nil {
				return fmt.Errorf("%s: flags: %w", layer.Name, err)
			}
		}
		hint := ""
		if layer.Args == nil && wordsHaveStrayQuote(words) {
			hint = " (plan flags split on spaces like a shell; write --exec 'sudo -E' or use the array form)"
		}
		layerFlags, err := bindFlagSet(GinkgoFlagSet{flags: f.flags, bindings: newPlanLayerBindings(), sections: f.sections}, nil)
		if err != nil {
			return err
		}
		if err := layerFlags.flagSet.Parse(words); err != nil {
			return fmt.Errorf("%s: %w%s", layer.Name, err, hint)
		}
		if rest := layerFlags.flagSet.Args(); len(rest) > 0 {
			return fmt.Errorf("%s: flags may only hold flags, but found %q%s", layer.Name, rest[0], hint)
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

// wordsHaveStrayQuote reports whether a word starts or ends with a quote, or sets a flag to a value that starts with one
func wordsHaveStrayQuote(words []string) bool {
	for _, word := range words {
		if word == "" {
			continue
		}
		if strings.ContainsAny(word[:1], `'"`) || strings.ContainsAny(word[len(word)-1:], `'"`) || strings.Contains(word, "='") || strings.Contains(word, `="`) {
			return true
		}
	}
	return false
}

func procsHint(flag GinkgoFlag) string {
	if flag.Name == "p" {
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

// TypedFlags lists the flags that were typed, other than the ones that choose a plan, as they would be typed, in name order
func (f GinkgoFlagSet) TypedFlags() []string {
	typed := []string{}
	f.flagSet.Visit(func(set *flag.Flag) {
		if set.Name == "plan" || set.Name == "plan-proc-scale" {
			return
		}
		for _, gf := range f.flags {
			if gf.Name != set.Name && gf.DeprecatedName != set.Name {
				continue
			}
			value, ok := valueAtKeyPath(f.bindings, gf.KeyPath)
			if !ok {
				return
			}
			switch v := value.Interface().(type) {
			case bool:
				if v {
					typed = append(typed, dashed(set.Name))
				} else {
					typed = append(typed, dashed(set.Name)+"=false")
				}
			case []string:
				for _, elem := range v {
					typed = append(typed, dashed(set.Name)+"="+elem)
				}
			default:
				typed = append(typed, fmt.Sprintf("%s=%v", dashed(set.Name), v))
			}
			return
		}
	})
	return typed
}
