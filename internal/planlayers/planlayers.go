// Package planlayers is the hook through which the ginkgo CLI merges a plan's flags into the run command's flag set, which package types owns.
package planlayers

// Layer is one layer of flags that -plan merges into the run command's flags: a plan's flags, or a run entry's.
type Layer struct {
	// Name identifies the layer in error messages
	Name string
	// Flags is split into words by the rules --exec uses, unless Args is set
	Flags string
	// Args are the layer's words, taken verbatim
	Args []string
	// Entry marks a run entry's flags, which may not hold flags that apply to the whole run
	Entry bool
}

// Apply merges the layers, in order, and then the flags already typed, into the types.GinkgoFlagSet it is given.
// Package types installs it.  It takes the flag set as an any because package types cannot be imported here without a cycle.
var Apply func(flagSet any, layers []Layer) error
