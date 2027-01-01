package watch

import (
	"go/build"
	"strings"
)

type Dependencies struct {
	deps        map[string]int
	buildConfig *build.Context
	importDirs  importDirs
}

func NewDependencies(path string, maxDepth int) (Dependencies, error) {
	return newDependencies(path, maxDepth, &build.Default, nil)
}

func newDependencies(path string, maxDepth int, buildConfig *build.Context, dirs importDirs) (Dependencies, error) {
	d := Dependencies{
		deps:        map[string]int{},
		buildConfig: buildConfig,
		importDirs:  dirs,
	}

	if maxDepth == 0 {
		return d, nil
	}

	err := d.seedWithDepsForPackageAtPath(path)
	if err != nil {
		return d, err
	}

	for depth := 1; depth < maxDepth; depth++ {
		n := len(d.deps)
		d.addDepsForDepth(depth)
		if n == len(d.deps) {
			break
		}
	}

	return d, nil
}

func (d Dependencies) Dependencies() map[string]int {
	return d.deps
}

func (d Dependencies) seedWithDepsForPackageAtPath(path string) error {
	pkg, err := d.buildConfig.ImportDir(path, 0)
	if err != nil {
		return err
	}

	d.resolveAndAdd(pkg.Imports, 1)
	d.resolveAndAdd(pkg.TestImports, 1)
	d.resolveAndAdd(pkg.XTestImports, 1)

	delete(d.deps, pkg.Dir)
	return nil
}

func (d Dependencies) addDepsForDepth(depth int) {
	for dep, depDepth := range d.deps {
		if depDepth == depth {
			d.addDepsForDep(dep, depth+1)
		}
	}
}

func (d Dependencies) addDepsForDep(dep string, depth int) {
	pkg, err := d.buildConfig.ImportDir(dep, 0)
	if err != nil {
		return
	}
	d.resolveAndAdd(pkg.Imports, depth)
}

func (d Dependencies) resolveAndAdd(deps []string, depth int) {
	for _, dep := range deps {
		pkg, err := d.buildConfig.Import(dep, ".", 0)
		dir := pkg.Dir
		if err != nil && dir == "" {
			// the directory where the package would appear is watched like any other dependency, so the suite runs once it does
			dir = d.importDirs.dirFor(dep)
		} else if d.importDirs != nil && !pkg.Goroot {
			d.importDirs[dep] = dir
		}
		if dir != "" && !pkg.Goroot && (!matchesGinkgoOrGomega(dir) || matchesGinkgoIntegration(dir)) {
			d.addDepIfNotPresent(dir, depth)
		}
	}
}

func (d Dependencies) addDepIfNotPresent(dep string, depth int) {
	_, ok := d.deps[dep]
	if !ok {
		d.deps[dep] = depth
	}
}

func matchesGinkgoOrGomega(s string) bool {
	return strings.Contains(s, "github.com/onsi/ginkgo") || strings.Contains(s, "github.com/onsi/gomega")
}

func matchesGinkgoIntegration(s string) bool {
	return strings.Contains(s, "github.com/onsi/ginkgo/integration") // allow us to integration test this thing
}
