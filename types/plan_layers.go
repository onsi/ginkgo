package types

import (
	"flag"
	"fmt"
	"reflect"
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

// typedFlags lists the flags that were typed, other than the ones that choose a plan, each as it was typed, in the order typed.
// A flag typed more than once appears once, at its last value, unless it is a list, which lists every value.
// A value that holds whitespace is quoted.
func (f GinkgoFlagSet) typedFlags() []string {
	typed := []spelledFlag{}
	for _, set := range f.spelled() {
		if set.name != "plan" && set.name != "plan-proc-scale" {
			typed = append(typed, set)
		}
	}
	return spelledTexts(f, typed)
}

// describeLayers lists the flags the layers set, as each layer spelled them, in the order the layers give them.
// A flag appears once, at the value that wins when the layers merge in order, and a flag that was typed does not appear, as the typed value replaces it.
func (f GinkgoFlagSet) describeLayers(layers []planlayers.Layer) []string {
	typedKeyPaths := map[string]bool{}
	for _, set := range f.spelled() {
		typedKeyPaths[set.keyPath] = true
	}
	described := []spelledFlag{}
	for _, layer := range layers {
		layerFlags, err := bindFlagSet(GinkgoFlagSet{flags: f.flags, bindings: newPlanLayerBindings(), sections: f.sections}, nil)
		if err != nil || layerFlags.flagSet.Parse(layer.Args) != nil {
			return nil
		}
		set := layerFlags.spelled()
		described = slices.DeleteFunc(described, func(earlier spelledFlag) bool {
			return slices.ContainsFunc(set, func(s spelledFlag) bool { return s.keyPath == earlier.keyPath })
		})
		described = append(described, set...)
	}
	described = slices.DeleteFunc(described, func(s spelledFlag) bool { return typedKeyPaths[s.keyPath] })
	return spelledTexts(f, described)
}

// spelledFlag is a flag as it was set: by its name and the text of its value
type spelledFlag struct {
	name    string
	keyPath string
	raw     string
	isBool  bool
}

func (s spelledFlag) text() string {
	if s.isBool && s.raw == "true" {
		return dashed(s.name)
	}
	return dashed(s.name) + "=" + quotedIfSpaced(s.raw)
}

// spelledTexts is the text of each flag, with all but the last value of a flag that is not a list dropped
func spelledTexts(f GinkgoFlagSet, sets []spelledFlag) []string {
	texts := []string{}
	for i, set := range sets {
		if value, ok := valueAtKeyPath(f.bindings, set.keyPath); ok && value.Kind() != reflect.Slice {
			if slices.ContainsFunc(sets[i+1:], func(later spelledFlag) bool { return later.keyPath == set.keyPath }) {
				continue
			}
		}
		texts = append(texts, set.text())
	}
	return texts
}

// spelled lists the flags that were set through f's flag set, in the order they were set
func (f GinkgoFlagSet) spelled() []spelledFlag {
	if f.spelling == nil {
		return nil
	}
	return slices.Clone(*f.spelling)
}

// spellingValue records the text each Set call receives, in the order the calls come
type spellingValue struct {
	flag.Value
	name, keyPath string
	record        *[]spelledFlag
}

func (v *spellingValue) Set(s string) error {
	if err := v.Value.Set(s); err != nil {
		return err
	}
	*v.record = append(*v.record, spelledFlag{name: v.name, keyPath: v.keyPath, raw: s, isBool: v.IsBoolFlag()})
	return nil
}

func (v *spellingValue) String() string {
	if v.Value == nil {
		return ""
	}
	return v.Value.String()
}

func (v *spellingValue) IsBoolFlag() bool {
	b, ok := v.Value.(interface{ IsBoolFlag() bool })
	return ok && b.IsBoolFlag()
}

func (v *spellingValue) Get() any {
	if g, ok := v.Value.(flag.Getter); ok {
		return g.Get()
	}
	return nil
}

func quotedIfSpaced(value string) string {
	if strings.ContainsAny(value, " \t\n") {
		return strconv.Quote(value)
	}
	return value
}
