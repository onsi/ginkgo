// Package planlayers is the hook through which the ginkgo CLI merges a plan's flags into the run command's flag set, which package types owns.
package planlayers

// Layer is one layer of flags that -plan merges into the run command's flags: a plan's flags, or a run entry's.
type Layer struct {
	// Name identifies the layer in error messages
	Name string
	// Args are the layer's words, one argument each
	Args []string
	// Entry marks a run entry's flags, which may not hold flags that apply to the whole run
	Entry bool
}

// Apply merges the layers, in order, and then the flags already typed, into the types.GinkgoFlagSet it is given.
// Package types installs it.  It takes the flag set as an any because package types cannot be imported here without a cycle.
var Apply func(flagSet any, layers []Layer) error

// Typed lists the flags that were typed on the command line into the types.GinkgoFlagSet it is given, other than the ones that choose a plan, in name order.
// Each is spelled name=value, with the value as the flag parsed it, quoted when it holds a space.  Package types installs it.
var Typed func(flagSet any) []string

// Describe lists the flags that the layers set, as the layers merge in order: each flag once, with the value that wins, in name order.
// Each is spelled as Typed spells it.  Package types installs it.  It returns nil for layers that do not parse.
var Describe func(flagSet any, layers []Layer) []string
