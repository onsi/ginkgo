package watch

import (
	"os"
	"path/filepath"
	"regexp"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/onsi/ginkgo/v2/ginkgo/internal"
)

var _ = Describe("DeltaTracker", func() {
	var root string
	var tracker *DeltaTracker

	write := func(file string, content string) {
		GinkgoHelper()
		Ω(os.MkdirAll(filepath.Dir(file), 0777)).Should(Succeed())
		Ω(os.WriteFile(file, []byte(content), 0666)).Should(Succeed())
	}

	move := func(from string, to string) {
		GinkgoHelper()
		Ω(os.Rename(from, to)).Should(Succeed())
	}

	startWatching := func(depth int) {
		tracker = NewDeltaTracker(depth, regexp.MustCompile(`\.go$`))
	}

	// look does what watch does at each tick, and returns the paths of the suites that watch would run
	look := func(paths ...string) []string {
		GinkgoHelper()
		suites := internal.TestSuites{}
		for _, path := range paths {
			suites = append(suites, internal.TestSuite{Path: path})
		}
		delta, errors := tracker.Delta(suites)
		Ω(errors).Should(BeEmpty())

		willRun := []string{}
		for _, suite := range append(delta.NewSuites, delta.ModifiedSuites()...) {
			Ω(tracker.WillRun(suite.Suite)).Should(Succeed())
			willRun = append(willRun, suite.Suite.Path)
		}
		return willRun
	}

	dependenciesOfA := func() map[string]int {
		return tracker.suites["./a"].Dependencies.Dependencies()
	}

	goAwayAndComeBack := func(dir string) {
		GinkgoHelper()
		elsewhere := filepath.Join(root, "elsewhere")
		move(dir, elsewhere)
		Ω(look("./a")).Should(ConsistOf("./a"))
		Ω(look("./a")).Should(BeEmpty())
		move(elsewhere, dir)
		Ω(look("./a")).Should(ConsistOf("./a"))
		Ω(look("./a")).Should(BeEmpty())
	}

	BeforeEach(func() {
		GinkgoT().Setenv("GOWORK", "off")
		GinkgoT().Chdir(GinkgoT().TempDir())
		var err error
		root, err = os.Getwd()
		Ω(err).ShouldNot(HaveOccurred())

		write("go.mod", "module example.com/main\n\ngo 1.26.0\n\nrequire example.com/replaced v0.0.0\nreplace example.com/replaced => ./other/replaced\n")
		write("other/replaced/go.mod", "module example.com/replaced\n\ngo 1.26.0\n")
		write("other/replaced/r/r.go", "package r\n")
		write("a/a.go", "package a\n\nimport _ \"example.com/main/b\"\nimport _ \"example.com/replaced/r\"\n")
		write("b/b.go", "package b\n\nimport _ \"example.com/main/c\"\n")
		write("c/c.go", "package c\n")
	})

	It("runs a suite once when a package it imports appears for the first time", func() {
		startWatching(1)
		Ω(look("./a")).Should(ConsistOf("./a"))

		write("a/new.go", "package a\n\nimport _ \"example.com/main/new/pkg\"\n")
		Ω(look("./a")).Should(ConsistOf("./a"))
		Ω(look("./a")).Should(BeEmpty())
		Ω(os.MkdirAll("new/pkg", 0777)).Should(Succeed())
		Ω(look("./a")).Should(BeEmpty())

		write("new/pkg/pkg.go", "package pkg\n")
		Ω(look("./a")).Should(ConsistOf("./a"))
		Ω(look("./a")).Should(BeEmpty())
	})

	It("runs a suite that came back before its dependencies once as each of them comes back", func() {
		startWatching(1)
		Ω(look("./a")).Should(ConsistOf("./a"))

		move("a", "other/a")
		move("b", "other/b")
		move("other/replaced/r", "other/r")
		Ω(look()).Should(BeEmpty())

		move("other/a", "a")
		Ω(look("./a")).Should(ConsistOf("./a"))
		Ω(look("./a")).Should(BeEmpty())

		move("other/b", "b")
		Ω(look("./a")).Should(ConsistOf("./a"))
		Ω(look("./a")).Should(BeEmpty())

		move("other/r", "other/replaced/r")
		Ω(look("./a")).Should(ConsistOf("./a"))
		Ω(look("./a")).Should(BeEmpty())
	})

	It("notices a missing package that only a dependency imports, within the depth", func() {
		move("c", "other/c")
		startWatching(2)
		Ω(look("./a")).Should(ConsistOf("./a"))
		Ω(dependenciesOfA()).Should(HaveKeyWithValue(filepath.Join(root, "c"), 2))

		move("other/c", "c")
		Ω(look("./a")).Should(ConsistOf("./a"))
		Ω(look("./a")).Should(BeEmpty())
	})

	It("notices when a dependency that could not be read is fixed", func() {
		write("b/b.go", "pakkage b\n")
		startWatching(1)
		Ω(look("./a")).Should(ConsistOf("./a"))

		write("b/b.go", "package b\n")
		Ω(look("./a")).Should(ConsistOf("./a"))
	})

	It("still knows what a suite depends on when the go command fails as it runs", func() {
		startWatching(1)
		Ω(look("./a")).Should(ConsistOf("./a"))
		before := dependenciesOfA()

		move("go.mod", "other/go.mod")
		move("b", "other/b")
		Ω(look("./a")).Should(ConsistOf("./a"))
		Ω(dependenciesOfA()).Should(Equal(before))

		move("other/go.mod", "go.mod")
		move("other/b", "b")
		Ω(look("./a")).Should(ConsistOf("./a"))
	})

	It("still finds a package that resolved once a go.mod that was broken as watch started has been fixed", func() {
		goMod, err := os.ReadFile("go.mod")
		Ω(err).ShouldNot(HaveOccurred())
		write("go.mod", "not a go.mod\n")
		startWatching(1)
		Ω(look("./a")).Should(ConsistOf("./a"))

		write("go.mod", string(goMod))
		write("a/new.go", "package a\n")
		Ω(look("./a")).Should(ConsistOf("./a"))

		goAwayAndComeBack("b")
	})

	It("looks for a package where it last resolved", func() {
		startWatching(1)
		Ω(look("./a")).Should(ConsistOf("./a"))

		write("moved/go.mod", "module example.com/replaced\n\ngo 1.26.0\n")
		write("moved/r/r.go", "package r\n")
		write("go.mod", "module example.com/main\n\ngo 1.26.0\n\nrequire example.com/replaced v0.0.0\nreplace example.com/replaced => ./moved\n")
		write("a/new.go", "package a\n")
		Ω(look("./a")).Should(ConsistOf("./a"))

		goAwayAndComeBack("moved/r")
	})

	It("finds a vendored package that goes away and comes back", func() {
		write("go.mod", "module example.com/main\n\ngo 1.26.0\n\nrequire example.com/vendored v1.0.0\n")
		write("vendor/modules.txt", "# example.com/vendored v1.0.0\n## explicit; go 1.26.0\nexample.com/vendored/v\n")
		write("vendor/example.com/vendored/v/v.go", "package v\n")
		write("a/a.go", "package a\n\nimport _ \"example.com/vendored/v\"\n")
		startWatching(1)
		Ω(look("./a")).Should(ConsistOf("./a"))

		goAwayAndComeBack("vendor/example.com/vendored")
	})

	It("finds a GOPATH package that goes away and comes back", func() {
		GinkgoT().Setenv("GO111MODULE", "off")
		write("gopath/src/example.com/a/a.go", "package a\n\nimport _ \"example.com/b\"\n")
		write("gopath/src/example.com/b/b.go", "package b\n")
		GinkgoT().Chdir("gopath/src/example.com")
		startWatching(1)
		// build.Default took GOPATH from the environment as the process started
		tracker.buildConfig.GOPATH = filepath.Join(root, "gopath")
		Ω(look("./a")).Should(ConsistOf("./a"))

		goAwayAndComeBack("b")
	})

	It("forgets a missing package that the suite no longer imports", func() {
		startWatching(1)
		Ω(look("./a")).Should(ConsistOf("./a"))

		move("b", "other/b")
		Ω(look("./a")).Should(ConsistOf("./a"))
		Ω(dependenciesOfA()).Should(HaveLen(2))

		write("a/a.go", "package a\n")
		Ω(look("./a")).Should(ConsistOf("./a"))
		Ω(dependenciesOfA()).Should(BeEmpty())

		move("other/b", "b")
		Ω(look("./a")).Should(BeEmpty())
	})

	It("does not watch for an import that is in no local module", func() {
		write("a/a.go", "package a\n\nimport _ \"fmtt\"\nimport _ \"github.com/nobody/nothing\"\nimport _ \"example.com/mainly/b\"\n")
		startWatching(1)
		Ω(look("./a")).Should(ConsistOf("./a"))
		Ω(dependenciesOfA()).Should(BeEmpty())
	})

	It("runs a suite when a file with an old modification time is moved into a dependency, and when it is removed again", func() {
		write("other/old.go", "package b\n")
		old := time.Now().Add(-time.Hour)
		Ω(os.Chtimes("other/old.go", old, old)).Should(Succeed())
		startWatching(1)
		Ω(look("./a")).Should(ConsistOf("./a"))

		move("other/old.go", "b/old.go")
		Ω(look("./a")).Should(ConsistOf("./a"))
		Ω(look("./a")).Should(BeEmpty())

		move("b/old.go", "other/old.go")
		Ω(look("./a")).Should(ConsistOf("./a"))
		Ω(look("./a")).Should(BeEmpty())
	})
})
