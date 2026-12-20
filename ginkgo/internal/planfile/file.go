package planfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/onsi/ginkgo/v2/internal/planname"
)

const (
	noun   = planname.Noun
	plural = planname.Plural
)

// RelativePath is where a plan file lives, relative to the directory that holds it
var RelativePath = filepath.Join(planname.Dir, planname.FileName)

// File is a parsed .ginkgo/plan.jsonc
type File struct {
	// Path is the plan file
	Path string
	// Dir is the directory holding .ginkgo: the run behaves as if typed there
	Dir string

	plans map[string]*plan
	order []string
}

type flagSpec struct {
	text string
	args []string
	pos  string
}

type plan struct {
	extends     string
	extendsPos  string
	maxProcs    int
	maxProcsPos string
	flags       *flagSpec
	env         map[string]string
	run         []entry
	hasRun      bool
}

type entry struct {
	pos      string
	packages []string
	procs    int
	procsPos string
	flags    *flagSpec
	env      map[string]string
	alone    bool
}

// Find returns the plan file closest to dir, looking in dir and then each parent
func Find(dir string) (string, error) {
	for current := dir; ; current = filepath.Dir(current) {
		path := filepath.Join(current, RelativePath)
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path, nil
		}
		if filepath.Dir(current) == current {
			return "", fmt.Errorf("no %s found in %s or any of its parent directories", filepath.ToSlash(RelativePath), dir)
		}
	}
}

// Load reads and checks the plan file at path.  Every error names a line and column of the file.
func Load(path string) (*File, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	file, err := Parse(path, src)
	if err != nil {
		return nil, err
	}
	file.Dir = filepath.Dir(filepath.Dir(path))
	return file, nil
}

// Parse checks the contents of a plan file that is known by path
func Parse(path string, src []byte) (*File, error) {
	stripped, err := Strip(src)
	if err == nil {
		var root *node
		root, err = parseTree(stripped)
		if err == nil {
			p := parser{path: path, src: src}
			return p.file(root)
		}
	}
	var syntaxErr *SyntaxError
	if errors.As(err, &syntaxErr) {
		return nil, fmt.Errorf("%s: %s", position(path, src, syntaxErr.Offset), syntaxErr.Message)
	}
	return nil, err
}

type parser struct {
	path string
	src  []byte
}

type fileError struct{ message string }

func (e fileError) Error() string { return e.message }

func (p parser) errorf(offset int, format string, args ...any) error {
	return fileError{fmt.Sprintf("%s: %s", position(p.path, p.src, offset), fmt.Sprintf(format, args...))}
}

func (p parser) pos(offset int) string { return position(p.path, p.src, offset) }

func (p parser) file(root *node) (*File, error) {
	if root.kind != kindObject {
		return nil, p.errorf(root.pos, "expected an object at the top level of the file, found %s", root.kind)
	}
	file := &File{Path: p.path, plans: map[string]*plan{}}
	var sawPlans bool
	for _, m := range root.members {
		switch m.key {
		case "$schema":
			if m.val.kind != kindString {
				return nil, p.errorf(m.val.pos, "$schema must be a string, found %s", m.val.kind)
			}
		case planname.Plural:
			sawPlans = true
			if m.val.kind != kindObject {
				return nil, p.errorf(m.val.pos, plural+" must be an object of named "+plural+", found %s", m.val.kind)
			}
			for _, c := range m.val.members {
				if _, duplicate := file.plans[c.key]; duplicate {
					return nil, p.errorf(c.keyPos, noun+" %q is defined twice", c.key)
				}
				if c.key == "" {
					return nil, p.errorf(c.keyPos, "a "+noun+"'s name cannot be empty")
				}
				parsed, err := p.plan(c.key, c.val)
				if err != nil {
					return nil, err
				}
				file.plans[c.key] = parsed
				file.order = append(file.order, c.key)
			}
		default:
			return nil, p.errorf(m.keyPos, "unknown key %q: expected $schema or "+plural, m.key)
		}
	}
	if !sawPlans {
		return nil, p.errorf(root.pos, `the file has no "`+plural+`" key`)
	}
	return file, nil
}

func (p parser) plan(name string, n *node) (*plan, error) {
	if n.kind != kindObject {
		return nil, p.errorf(n.pos, noun+" %q must be an object, found %s", name, n.kind)
	}
	c := &plan{}
	seen := map[string]bool{}
	for _, m := range n.members {
		if seen[m.key] {
			return nil, p.errorf(m.keyPos, noun+" %q sets %q twice", name, m.key)
		}
		seen[m.key] = true
		var err error
		switch m.key {
		case "extends":
			c.extends, err = p.nonEmptyString(m, "extends")
			c.extendsPos = p.pos(m.val.pos)
		case "max-procs":
			c.maxProcs, err = p.procs(m.val, "max-procs")
			c.maxProcsPos = p.pos(m.val.pos)
		case "flags":
			c.flags, err = p.flags(m.val)
		case "env":
			c.env, err = p.env(m.val)
		case "run":
			c.run, err = p.run(m.val)
			c.hasRun = true
		default:
			err = p.errorf(m.keyPos, "unknown key %q in "+noun+" %q: expected extends, max-procs, flags, env or run", m.key, name)
		}
		if err != nil {
			return nil, err
		}
	}
	return c, nil
}

func (p parser) nonEmptyString(m member, what string) (string, error) {
	if m.val.kind != kindString {
		return "", p.errorf(m.val.pos, "%s must be a string, found %s", what, m.val.kind)
	}
	if m.val.str == "" {
		return "", p.errorf(m.val.pos, "%s cannot be empty", what)
	}
	return m.val.str, nil
}

func (p parser) procs(n *node, what string) (int, error) {
	if n.kind != kindNumber {
		return 0, p.errorf(n.pos, "%s must be an integer of at least 1, found %s", what, n.kind)
	}
	value, err := n.num.Int64()
	if err != nil || value < 1 || value > 1<<20 {
		return 0, p.errorf(n.pos, "%s must be an integer of at least 1, found %s", what, n.num)
	}
	return int(value), nil
}

func (p parser) flags(n *node) (*flagSpec, error) {
	spec := &flagSpec{pos: p.pos(n.pos)}
	switch n.kind {
	case kindString:
		spec.text = n.str
	case kindArray:
		spec.args = []string{}
		for _, elem := range n.elems {
			if elem.kind != kindString {
				return nil, p.errorf(elem.pos, "flags must be a string or an array of strings, but the array holds %s", elem.kind)
			}
			spec.args = append(spec.args, elem.str)
		}
	default:
		return nil, p.errorf(n.pos, "flags must be a string or an array of strings, found %s", n.kind)
	}
	return spec, nil
}

func (p parser) env(n *node) (map[string]string, error) {
	if n.kind != kindObject {
		return nil, p.errorf(n.pos, "env must be an object of strings, found %s", n.kind)
	}
	env := map[string]string{}
	for _, m := range n.members {
		if m.val.kind != kindString {
			return nil, p.errorf(m.val.pos, "env %q must be a string, found %s", m.key, m.val.kind)
		}
		if m.key == "" || strings.Contains(m.key, "=") {
			return nil, p.errorf(m.keyPos, "%q is not a valid environment variable name", m.key)
		}
		env[m.key] = m.val.str
	}
	return env, nil
}

func (p parser) run(n *node) ([]entry, error) {
	if n.kind != kindArray {
		return nil, p.errorf(n.pos, "run must be an array of entries, found %s", n.kind)
	}
	if len(n.elems) == 0 {
		return nil, p.errorf(n.pos, "run must hold at least one entry")
	}
	entries := []entry{}
	for _, elem := range n.elems {
		parsed, err := p.entry(elem)
		if err != nil {
			return nil, err
		}
		entries = append(entries, parsed)
	}
	return entries, nil
}

func (p parser) entry(n *node) (entry, error) {
	if n.kind != kindObject {
		return entry{}, p.errorf(n.pos, "a run entry must be an object, found %s", n.kind)
	}
	e := entry{pos: p.pos(n.pos)}
	seen := map[string]bool{}
	for _, m := range n.members {
		if seen[m.key] {
			return entry{}, p.errorf(m.keyPos, "run entry sets %q twice", m.key)
		}
		seen[m.key] = true
		var err error
		switch m.key {
		case "packages":
			e.packages, err = p.packages(m.val)
		case "procs":
			e.procs, err = p.procs(m.val, "procs")
			e.procsPos = p.pos(m.val.pos)
		case "flags":
			e.flags, err = p.flags(m.val)
		case "env":
			e.env, err = p.env(m.val)
		case "alone":
			if m.val.kind != kindBool {
				return entry{}, p.errorf(m.val.pos, "alone must be true or false, found %s", m.val.kind)
			}
			e.alone = m.val.boolean
		default:
			err = p.errorf(m.keyPos, "unknown key %q in a run entry: expected packages, procs, flags, env or alone", m.key)
		}
		if err != nil {
			return entry{}, err
		}
	}
	if !seen["packages"] {
		return entry{}, p.errorf(n.pos, "a run entry needs packages")
	}
	if !seen["procs"] {
		return entry{}, p.errorf(n.pos, "a run entry needs procs")
	}
	return e, nil
}

func (p parser) packages(n *node) ([]string, error) {
	if n.kind != kindArray || len(n.elems) == 0 {
		return nil, p.errorf(n.pos, "packages must be a non-empty array of package paths")
	}
	var packages []string
	for _, elem := range n.elems {
		if elem.kind != kindString || elem.str == "" {
			return nil, p.errorf(elem.pos, "packages must be a non-empty array of package paths")
		}
		if strings.HasSuffix(elem.str, ".test") {
			return nil, p.errorf(elem.pos, "%q is a precompiled test binary: "+plural+" run packages, not .test files", elem.str)
		}
		packages = append(packages, elem.str)
	}
	return packages, nil
}

// Names lists the plans the file defines, sorted
func (f *File) Names() []string {
	names := slices.Clone(f.order)
	slices.Sort(names)
	return names
}
