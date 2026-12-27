package planfile

import (
	"fmt"
	"math"
	"math/big"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/onsi/ginkgo/v2/internal/planlayers"
	"github.com/onsi/ginkgo/v2/types"
)

// Resolved is a named plan with its extends chain applied
type Resolved struct {
	Name string
	// Dir is the directory holding .ginkgo
	Dir string
	// MaxProcs is the plan's max-procs: the most procs the run may use at once
	MaxProcs int
	// UnscaledMaxProcs is the max-procs the plan had before Apply scaled it
	UnscaledMaxProcs int
	// Layers are the flags set at plan level, the root of the extends chain first
	Layers  []planlayers.Layer
	Entries []Entry
	// BuildEnv is the environment for compiling the plan's suites, as KEY=VALUE pairs in key order
	BuildEnv []string
	// NoPanel is set when the plan, or the nearest plan it extends that says, sets panel to false
	NoPanel bool
}

type Entry struct {
	// Pos is the file:line:col of the entry
	Pos      string
	Packages []string
	// PackagesPos holds the file:line:col of each of Packages
	PackagesPos []string
	// Skip holds the packages that Packages reach and the entry leaves out
	Skip []string
	// SkipPos holds the file:line:col of each of Skip
	SkipPos []string
	Procs   int
	Alone   bool
	// Layer holds the entry's own flags, and is nil when it has none
	Layer *planlayers.Layer
	// Env is the plan's environment overlaid with the entry's, as KEY=VALUE pairs in key order
	Env []string
}

// Resolve applies name's extends chain and checks the result
func (f *File) Resolve(name string) (*Resolved, error) {
	if _, ok := f.plans[name]; !ok {
		if len(f.plans) == 0 {
			return nil, fmt.Errorf("%s defines no plans", f.Path)
		}
		return nil, fmt.Errorf("%s has no plan named %q.  Available plans: %s", f.Path, name, strings.Join(f.Names(), ", "))
	}

	chain := []string{}
	for current := name; current != ""; current = f.plans[current].extends {
		if slices.Contains(chain, current) {
			return nil, fmt.Errorf("%s: plans cannot extend each other in a cycle: %s", f.plans[chain[len(chain)-1]].extendsPos, strings.Join(append(chain, current), " -> "))
		}
		chain = append(chain, current)
		parent := f.plans[current].extends
		if parent != "" {
			if _, ok := f.plans[parent]; !ok {
				return nil, fmt.Errorf("%s: plan %q extends %q, which the file does not define.  Available plans: %s", f.plans[current].extendsPos, current, parent, strings.Join(f.Names(), ", "))
			}
		}
	}
	slices.Reverse(chain)

	resolved := &Resolved{Name: name, Dir: f.Dir}
	env, buildEnv := map[string]string{}, map[string]string{}
	var run []entry
	for _, link := range chain {
		c := f.plans[link]
		if c.maxProcs > 0 {
			resolved.MaxProcs = c.maxProcs
		}
		if c.hasRun {
			run = c.run
		}
		if c.panel != nil {
			resolved.NoPanel = !*c.panel
		}
		env = overlay(envKeysAreCaseInsensitive, env, c.env)
		buildEnv = overlay(envKeysAreCaseInsensitive, buildEnv, c.buildEnv)
		if c.flags != nil {
			layer := planlayers.Layer{Name: fmt.Sprintf("plan %q", link), Args: c.flags.args}
			if err := checkFlags(c.flags.pos, layer); err != nil {
				return nil, err
			}
			resolved.Layers = append(resolved.Layers, layer)
		}
	}
	if resolved.MaxProcs == 0 {
		return nil, fmt.Errorf("%s: plan %q has no max-procs, and nothing it extends sets it", f.Path, name)
	}
	if len(run) == 0 {
		return nil, fmt.Errorf("%s: plan %q has no run entries, and nothing it extends has any", f.Path, name)
	}

	for i, e := range run {
		if e.procs > resolved.MaxProcs {
			return nil, fmt.Errorf("%s: run entry %d asks for %d procs, but procs must be at most plan %q's max-procs of %d", e.procsPos, i+1, e.procs, name, resolved.MaxProcs)
		}
		resolved.Entries = append(resolved.Entries, Entry{Pos: e.pos, Packages: e.packages, PackagesPos: e.packagesPos, Skip: e.skip, SkipPos: e.skipPos, Procs: e.procs, Alone: e.alone})
		out := &resolved.Entries[i]
		if e.flags != nil {
			out.Layer = &planlayers.Layer{Name: fmt.Sprintf("plan %q run entry %d", name, i+1), Args: e.flags.args, Entry: true}
			if err := checkFlags(e.flags.pos, *out.Layer); err != nil {
				return nil, err
			}
		}
		out.Env = envPairs(overlay(envKeysAreCaseInsensitive, env, e.env))
	}
	resolved.BuildEnv = envPairs(buildEnv)
	return resolved, nil
}

var envKeysAreCaseInsensitive = runtime.GOOS == "windows"

// overlay merges env layers, later ones winning.  On Windows a variable name differing only in case is the same variable, and the later layer's spelling is kept.
func overlay(caseInsensitive bool, layers ...map[string]string) map[string]string {
	merged := map[string]string{}
	spelledAs := map[string]string{}
	for _, layer := range layers {
		for _, k := range sortedKeys(layer) {
			id := k
			if caseInsensitive {
				id = strings.ToUpper(k)
				delete(merged, spelledAs[id])
				spelledAs[id] = k
			}
			merged[k] = layer[k]
		}
	}
	return merged
}

func envPairs(env map[string]string) []string {
	var pairs []string
	for _, key := range sortedKeys(env) {
		pairs = append(pairs, key+"="+env[key])
	}
	return pairs
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// checkFlags applies the layer to a throwaway run command flag set, which rejects unknown flags, leftover words, and flags the layer may not hold
func checkFlags(pos string, layer planlayers.Layer) error {
	suiteConfig, reporterConfig, cliConfig, goFlagsConfig := types.NewDefaultSuiteConfig(), types.NewDefaultReporterConfig(), types.NewDefaultCLIConfig(), types.NewDefaultGoFlagsConfig()
	flags, err := types.BuildRunCommandFlagSet(&suiteConfig, &reporterConfig, &cliConfig, &goFlagsConfig)
	if err != nil {
		return err
	}
	if err := planlayers.Apply(flags, []planlayers.Layer{layer}); err != nil {
		return fmt.Errorf("%s: %w", pos, err)
	}
	return nil
}

// Scale is the value of -plan-proc-scale
type Scale struct {
	// Given is false when -plan-proc-scale was not typed
	Given bool
	// Fit means the factor is min(1, GOMAXPROCS / max-procs)
	Fit    bool
	Factor float64
	// MaxProcs is N when the scale was typed as max-procs:N: the factor is N over the plan's max-procs
	MaxProcs int

	// ratio is Factor as typed, as an exact fraction, so that halves round up whatever the float says
	ratio *big.Rat
}

func ParseScale(text string) (Scale, error) {
	if text == "" {
		return Scale{}, nil
	}
	if text == "fit" {
		return Scale{Given: true, Fit: true}, nil
	}
	if digits, ok := strings.CutPrefix(text, "max-procs:"); ok {
		n, err := strconv.Atoi(digits)
		if err != nil || digits != strconv.Itoa(n) || n < 1 || n > MaxProcsLimit {
			return Scale{}, fmt.Errorf("-plan-proc-scale=max-procs:N needs N to be a whole number from 1 to %d, but was %q", MaxProcsLimit, text)
		}
		return Scale{Given: true, MaxProcs: n}, nil
	}
	factor, err := strconv.ParseFloat(text, 64)
	if err != nil || !(factor > 0) || math.IsInf(factor, 0) {
		return Scale{}, fmt.Errorf(`-plan-proc-scale must be a number greater than 0, "fit", or max-procs:N for a whole number N, but was %q`, text)
	}
	ratio, ok := new(big.Rat).SetString(text)
	if !ok {
		ratio = new(big.Rat).SetFloat64(factor)
	}
	return Scale{Given: true, Factor: factor, ratio: ratio}, nil
}

// Apply scales max-procs and every entry's procs, and returns the factor it used.  Fit never scales up.
func (r *Resolved) Apply(scale Scale, gomaxprocs int) float64 {
	r.UnscaledMaxProcs = r.MaxProcs
	if !scale.Given {
		return 1
	}
	scaled := func(procs int) int {
		if scale.ratio == nil {
			return procs
		}
		return scaleByRatio(procs, scale.ratio)
	}
	factor := scale.Factor
	if scale.MaxProcs > 0 {
		ratio := big.NewRat(int64(scale.MaxProcs), int64(r.MaxProcs))
		factor, _ = ratio.Float64()
		scaled = func(procs int) int { return scaleByRatio(procs, ratio) }
	}
	if scale.Fit {
		maxProcs := r.MaxProcs
		factor = math.Min(1, float64(gomaxprocs)/float64(maxProcs))
		scaled = func(procs int) int {
			if gomaxprocs >= maxProcs {
				return procs
			}
			// 2*procs*G/max, plus a half, in integers: exact round-half-up
			return max(1, int((2*int64(procs)*int64(gomaxprocs)+int64(maxProcs))/(2*int64(maxProcs))))
		}
	}
	r.MaxProcs = scaled(r.MaxProcs)
	for i := range r.Entries {
		r.Entries[i].Procs = scaled(r.Entries[i].Procs)
	}
	return factor
}

func scaleByRatio(procs int, ratio *big.Rat) int {
	product := new(big.Rat).Mul(ratio, new(big.Rat).SetInt64(int64(procs)))
	rounded := new(big.Int).Div(
		new(big.Int).Add(new(big.Int).Mul(product.Num(), big.NewInt(2)), product.Denom()),
		new(big.Int).Mul(product.Denom(), big.NewInt(2)),
	)
	if rounded.Cmp(big.NewInt(MaxProcsLimit)) > 0 {
		return MaxProcsLimit
	}
	return max(1, int(rounded.Int64()))
}
