package planfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode"

	"github.com/onsi/ginkgo/v2/ginkgo/internal"
	"github.com/onsi/ginkgo/v2/internal/interrupt_handler"
)

// MaxProcsLimit is the largest procs value, in the file or after scaling
const MaxProcsLimit = 1 << 20

// RelativePath is where a plan file lives, relative to the directory that holds it
var RelativePath = filepath.Join(".ginkgo", "plans.jsonc")

// File is a parsed .ginkgo/plans.jsonc
type File struct {
	// Path is the plan file
	Path string
	// Dir is the directory holding .ginkgo: the run behaves as if typed there
	Dir string

	plans map[string]*plan
	order []string
}

type flagSpec struct {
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
	buildEnv    map[string]string
	run         []entry
	hasRun      bool
	// panel is nil unless the plan says whether to draw the panel
	panel *bool
}

type entry struct {
	pos         string
	packages    []string
	packagesPos []string
	skip        []string
	skipPos     []string
	procs       int
	procsPos    string
	flags       *flagSpec
	env         map[string]string
	alone       bool
}

// Find returns the plan file closest to dir, looking in dir and then each parent up to the root of the Go module, or of the go.work workspace when one is in use
func Find(dir string) (string, error) {
	gomod, gowork, err := goEnvRoots(dir)
	if err != nil {
		return "", fmt.Errorf("could not find the root of the Go module with go env GOMOD GOWORK: %w", err)
	}

	root, kind := "", ""
	switch {
	case gowork != "" && gowork != "off":
		root, kind = filepath.Dir(gowork), "workspace"
	case gomod != "" && gomod != os.DevNull:
		root, kind = filepath.Dir(gomod), "module"
	}

	realRoot, outside := "", false
	if root != "" {
		realRoot = resolved(root)
		outside = !within(realRoot, resolved(dir))
	}
	walk := root != "" && !outside

	current := dir
	for {
		// a symlink can make the path as spelled longer or shorter than the real one, so where each step really is decides where the walk stops
		here := resolved(current)
		if walk && !within(realRoot, here) {
			break
		}
		path := filepath.Join(current, RelativePath)
		info, err := os.Stat(path)
		if err == nil && !info.IsDir() {
			return path, nil
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
			return "", fmt.Errorf("could not look for %s: %w", path, err)
		}
		if !walk || here == realRoot || filepath.Dir(current) == current {
			break
		}
		current = filepath.Dir(current)
	}

	name := filepath.ToSlash(RelativePath)
	switch {
	case root == "":
		return "", fmt.Errorf("no %s found in %s, which is not in a Go module", name, dir)
	case outside:
		return "", fmt.Errorf("no %s found in %s, which is outside the %s root %s", name, dir, kind, root)
	}
	return "", fmt.Errorf("no %s found in %s or its parent directories up to the %s root %s", name, dir, kind, root)
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func resolved(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return path
}

// The roots come from the go command, not a walk up for go.mod, so that GOWORK and GOFLAGS are honoured.
var goEnvRoots = func(dir string) (gomod, gowork string, err error) {
	cmd := exec.Command("go", "env", "GOMOD", "GOWORK")
	cmd.Dir = dir
	stderr := &bytes.Buffer{}
	cmd.Stderr = stderr
	out, err := internal.ChildOutput(cmd)
	if err != nil {
		if len(bytes.TrimSpace(stderr.Bytes())) > 0 {
			return "", "", fmt.Errorf("%w: %s", err, bytes.TrimSpace(stderr.Bytes()))
		}
		return "", "", err
	}
	lines := strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n")
	if len(lines) < 2 {
		return "", "", fmt.Errorf("unexpected output %q", out)
	}
	return lines[0], lines[1], nil
}

// Load reads and checks the plans file at path.  An error in its contents names a line and column.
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
			p := parser{path: path, src: src, flagErrors: &[]string{}, plansWithFlagErrors: new(int), plansParsed: new(int)}
			file, err := p.file(root)
			return file, p.withFlagErrors(err)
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
	// flagErrors holds a line for each flags that is a string, in the order the file has them.  A string of flags does not stop the parse, so that one error names them all.
	flagErrors          *[]string
	plansParsed         *int
	plansWithFlagErrors *int
}

type fileError struct{ message string }

func (e fileError) Error() string { return e.message }

func (p parser) errorf(offset int, format string, args ...any) error {
	return fileError{fmt.Sprintf("%s: %s", position(p.path, p.src, offset), fmt.Sprintf(format, args...))}
}

func (p parser) pos(offset int) string { return position(p.path, p.src, offset) }

// withFlagErrors adds the strings of flags the parse found to err, which is nil when nothing else was wrong
func (p parser) withFlagErrors(err error) error {
	if len(*p.flagErrors) == 0 {
		return err
	}
	lines := strings.Join(*p.flagErrors, "\n")
	if err != nil {
		return fileError{lines + "\n" + err.Error()}
	}
	if *p.plansWithFlagErrors < *p.plansParsed {
		return fileError{lines + "\nThe file's other plans are fine, but no plan can run until this is fixed."}
	}
	return fileError{lines + "\nNo plan can run until this is fixed."}
}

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
		case "plans":
			sawPlans = true
			if m.val.kind != kindObject {
				return nil, p.errorf(m.val.pos, "plans must be an object of named plans, found %s", m.val.kind)
			}
			for _, c := range m.val.members {
				if c.key == "" {
					return nil, p.errorf(c.keyPos, "a plan's name cannot be empty")
				}
				if strings.IndexFunc(c.key, unicode.IsControl) >= 0 {
					return nil, p.errorf(c.keyPos, "plan %q cannot have a control character, such as a tab, a newline or an escape, in its name", c.key)
				}
				flagErrorsBefore := len(*p.flagErrors)
				parsed, err := p.plan(c.key, c.val)
				if err != nil {
					return nil, err
				}
				*p.plansParsed++
				if len(*p.flagErrors) > flagErrorsBefore {
					*p.plansWithFlagErrors++
				}
				file.plans[c.key] = parsed
				file.order = append(file.order, c.key)
			}
		default:
			return nil, p.errorf(m.keyPos, "unknown key %q: expected $schema or plans", m.key)
		}
	}
	if !sawPlans {
		return nil, p.errorf(root.pos, `the file has no "plans" key`)
	}
	return file, nil
}

func (p parser) plan(name string, n *node) (*plan, error) {
	if n.kind != kindObject {
		return nil, p.errorf(n.pos, "plan %q must be an object, found %s", name, n.kind)
	}
	c := &plan{}
	for _, m := range n.members {
		var err error
		switch m.key {
		case "extends":
			c.extends, err = p.nonEmptyString(m, "extends")
			c.extendsPos = p.pos(m.val.pos)
		case "max-procs":
			c.maxProcs, err = p.procs(m.val, "max-procs")
			c.maxProcsPos = p.pos(m.val.pos)
		case "flags":
			c.flags, err = p.flags(m.val, fmt.Sprintf("plan %q", name))
		case "env":
			c.env, err = p.env(m.val, "env")
		case "build-env":
			c.buildEnv, err = p.env(m.val, "build-env")
		case "run":
			c.run, err = p.run(m.val, name)
			c.hasRun = true
		case "panel":
			if m.val.kind != kindBool {
				return nil, p.errorf(m.val.pos, "panel must be true or false, found %s", m.val.kind)
			}
			c.panel = &m.val.boolean
		default:
			err = p.errorf(m.keyPos, "unknown key %q in plan %q: expected extends, max-procs, flags, env, build-env, run or panel", m.key, name)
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
		return 0, p.errorf(n.pos, "%s must be an integer from 1 to %d, found %s", what, MaxProcsLimit, n.kind)
	}
	value, err := n.num.Int64()
	if err != nil || value < 1 || value > MaxProcsLimit {
		return 0, p.errorf(n.pos, "%s must be an integer from 1 to %d, found %s", what, MaxProcsLimit, n.num)
	}
	return int(value), nil
}

// flags reads the flags of where, which names the plan, or the plan and its run entry, for an error
func (p parser) flags(n *node, where string) (*flagSpec, error) {
	spec := &flagSpec{pos: p.pos(n.pos)}
	switch n.kind {
	case kindString:
		words := shellWords(n.str)
		list := &bytes.Buffer{}
		encoder := json.NewEncoder(list)
		encoder.SetEscapeHTML(false)
		encoder.Encode(words)
		*p.flagErrors = append(*p.flagErrors, p.errorf(n.pos, `%s: flags must be a list of strings, one argument each, but found a string; write "flags": %s%s`, where, strings.ReplaceAll(strings.TrimSpace(list.String()), `","`, `", "`), spacedValueHint(words)).Error())
		return &flagSpec{pos: spec.pos, args: []string{}}, nil
	case kindArray:
		spec.args = []string{}
		for _, elem := range n.elems {
			if elem.kind != kindString {
				return nil, p.errorf(elem.pos, "flags must be a list of strings, one argument each, but the list holds %s", elem.kind)
			}
			spec.args = append(spec.args, elem.str)
		}
	default:
		return nil, p.errorf(n.pos, "flags must be a list of strings, one argument each, found %s", n.kind)
	}
	return spec, nil
}

// env reads the environment that what names: env or build-env
func (p parser) env(n *node, what string) (map[string]string, error) {
	if n.kind != kindObject {
		return nil, p.errorf(n.pos, "%s must be an object of strings, found %s", what, n.kind)
	}
	env := map[string]string{}
	for _, m := range n.members {
		if m.val.kind != kindString {
			return nil, p.errorf(m.val.pos, "%s %q must be a string, found %s", what, m.key, m.val.kind)
		}
		if m.key == "" || strings.Contains(m.key, "=") {
			return nil, p.errorf(m.keyPos, "%s cannot set %q: it is not a valid environment variable name", what, m.key)
		}
		if name := strings.ToUpper(m.key); name == interrupt_handler.LIFELINE_FD_ENV || name == interrupt_handler.LIFELINE_ID_ENV {
			return nil, p.errorf(m.keyPos, "%s cannot set %q: Ginkgo sets %s and %s itself", what, m.key, interrupt_handler.LIFELINE_FD_ENV, interrupt_handler.LIFELINE_ID_ENV)
		}
		env[m.key] = m.val.str
	}
	return env, nil
}

func (p parser) run(n *node, plan string) ([]entry, error) {
	if n.kind != kindArray {
		return nil, p.errorf(n.pos, "run must be an array of entries, found %s", n.kind)
	}
	if len(n.elems) == 0 {
		return nil, p.errorf(n.pos, "run must hold at least one entry")
	}
	entries := []entry{}
	for i, elem := range n.elems {
		parsed, err := p.entry(elem, fmt.Sprintf("plan %q run entry %d", plan, i+1))
		if err != nil {
			return nil, err
		}
		entries = append(entries, parsed)
	}
	return entries, nil
}

func (p parser) entry(n *node, where string) (entry, error) {
	if n.kind != kindObject {
		return entry{}, p.errorf(n.pos, "a run entry must be an object, found %s", n.kind)
	}
	e := entry{pos: p.pos(n.pos)}
	seen := map[string]bool{}
	for _, m := range n.members {
		seen[m.key] = true
		var err error
		switch m.key {
		case "packages":
			e.packages, e.packagesPos, err = p.packages(m.val)
		case "skip":
			e.skip, e.skipPos, err = p.skip(m.val)
		case "procs":
			e.procs, err = p.procs(m.val, "procs")
			e.procsPos = p.pos(m.val.pos)
		case "flags":
			e.flags, err = p.flags(m.val, where)
		case "env":
			e.env, err = p.env(m.val, "env")
		case "build-env":
			err = p.errorf(m.keyPos, "build-env belongs on the plan, not on a run entry: a plan's suites are compiled together")
		case "alone":
			if m.val.kind != kindBool {
				return entry{}, p.errorf(m.val.pos, "alone must be true or false, found %s", m.val.kind)
			}
			e.alone = m.val.boolean
		default:
			err = p.errorf(m.keyPos, "unknown key %q in a run entry: expected packages, skip, procs, flags, env or alone", m.key)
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

func (p parser) packages(n *node) ([]string, []string, error) {
	const message = "packages must be a non-empty array of package paths"
	if n.kind != kindArray || len(n.elems) == 0 {
		return nil, nil, p.errorf(n.pos, "%s", message)
	}
	return p.packagePaths(n, message)
}

func (p parser) skip(n *node) ([]string, []string, error) {
	const message = "skip must be an array of package paths"
	if n.kind != kindArray {
		return nil, nil, p.errorf(n.pos, "%s", message)
	}
	return p.packagePaths(n, message)
}

// packagePaths reads the elements of n, and where each is written.  message is the error for an element that is not a path.
func (p parser) packagePaths(n *node, message string) ([]string, []string, error) {
	var paths, positions []string
	for _, elem := range n.elems {
		if elem.kind != kindString || elem.str == "" {
			return nil, nil, p.errorf(elem.pos, "%s", message)
		}
		if strings.HasSuffix(elem.str, ".test") {
			return nil, nil, p.errorf(elem.pos, "%q is a precompiled test binary: plans run packages, not .test files", elem.str)
		}
		paths = append(paths, elem.str)
		positions = append(positions, p.pos(elem.pos))
	}
	return paths, positions, nil
}

// Names lists the plans the file defines, sorted
func (f *File) Names() []string {
	names := slices.Clone(f.order)
	slices.Sort(names)
	return names
}

// shellWords splits s as a shell would: at whitespace, where single or double quotes group text, wherever they begin, and are dropped.
// An unterminated quote leaves the text after it in one word.
func shellWords(s string) []string {
	words := []string{}
	var word strings.Builder
	inWord := false
	var quote rune
	for _, r := range s {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			word.WriteRune(r)
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case unicode.IsSpace(r):
			if inWord {
				words = append(words, word.String())
				word.Reset()
				inWord = false
			}
		default:
			word.WriteRune(r)
			inWord = true
		}
	}
	if inWord {
		words = append(words, word.String())
	}
	return words
}

// spacedValueHint explains that a value with spaces is one element, using the first such value in words with the flag it belongs to
func spacedValueHint(words []string) string {
	for i, word := range words {
		if !strings.ContainsAny(word, " \t\n") {
			continue
		}
		example := word
		if i > 0 && !strings.HasPrefix(word, "-") && strings.HasPrefix(words[i-1], "-") && !strings.Contains(words[i-1], "=") {
			example = words[i-1] + "=" + word
		}
		return fmt.Sprintf(" (a value with spaces is one element: %q)", example)
	}
	return ""
}
