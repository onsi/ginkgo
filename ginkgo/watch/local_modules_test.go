package watch

import (
	"os"
	"path/filepath"
	"runtime"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Finding the local modules", func() {
	BeforeEach(func() {
		GinkgoT().Chdir(GinkgoT().TempDir())
		// nothing of the environment that runs these specs, whether variables or go env -w, is to decide what the go command fetches
		GinkgoT().Setenv("GOENV", "off")
		GinkgoT().Setenv("GOWORK", "off")
		GinkgoT().Setenv("GOFLAGS", "-modcacherw")
		GinkgoT().Setenv("GOPATH", GinkgoT().TempDir())
		GinkgoT().Setenv("GOMODCACHE", GinkgoT().TempDir())
		GinkgoT().Setenv("GOPRIVATE", "")
		GinkgoT().Setenv("GONOPROXY", "")
	})

	It("does not fetch a private module that is missing from the module cache", func() {
		if runtime.GOOS == "windows" {
			Skip("the fake git is a shell script")
		}
		bin := GinkgoT().TempDir()
		gitWasCalled := filepath.Join(bin, "called")
		Ω(os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\ntouch '"+gitWasCalled+"'\nexit 1\n"), 0777)).Should(Succeed())
		GinkgoT().Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		GinkgoT().Setenv("GOPRIVATE", "corp.example.com")
		// the .git has the go command run git at once, rather than first ask corp.example.com which repository this is
		Ω(os.WriteFile("go.mod", []byte("module example.com/main\n\ngo 1.26.0\n\nrequire corp.example.com/private.git v1.0.0\n"), 0666)).Should(Succeed())

		Ω(findLocalModules()).Should(HaveKeyWithValue("example.com/main", Not(BeEmpty())))
		Ω(gitWasCalled).ShouldNot(BeAnExistingFile())
	})
})
