// Package planname holds the user-facing names of the run plans feature, so renaming it touches one file.
package planname

const (
	// Noun names one entry of the file: -plan=NAME, "plan NAME" in messages
	Noun = "plan"
	// Plural is the file's top-level key
	Plural = "plans"
	// Flag and ScaleFlag are the typed spellings of the command line flags
	Flag      = "-" + Noun
	ScaleFlag = Flag + "-proc-scale"
	// Dir and FileName locate the file relative to the directory a run behaves as if typed in
	Dir      = ".ginkgo"
	FileName = "plans.jsonc"
)
