package integration_test

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/gexec"
)

var _ = Describe("Watch", MarkSlow, func() {
	var session *gexec.Session

	BeforeEach(func() {
		fm.MountFixture("watch", "A")
		fm.MountFixture("watch", "B")
		fm.MountFixture("watch", "C")
	})

	createFile := func(path string, contents []byte) {
		time.Sleep(time.Second)
		err := os.WriteFile(path, contents, 0666)
		Ω(err).ShouldNot(HaveOccurred())
	}

	createHiddenTest := func(pkgToModify string) {
		path := filepath.Join(pkgToModify, ".#"+pkgToModify+"_test.go")
		fm.MkEmpty(filepath.Join("watch", pkgToModify))
		createFile(fm.PathTo("watch", path), []byte("//"))
	}

	modifyFile := func(path string) {
		time.Sleep(time.Second)
		content, err := os.ReadFile(path)
		Ω(err).ShouldNot(HaveOccurred())
		content = append(content, []byte("//")...)
		err = os.WriteFile(path, content, 0666)
		Ω(err).ShouldNot(HaveOccurred())
	}

	modifyCode := func(pkgToModify string) {
		path := filepath.Join(pkgToModify, pkgToModify+".go")
		modifyFile(fm.PathTo("watch", path))
	}

	modifyJSON := func(pkgToModify string) {
		path := filepath.Join(pkgToModify, pkgToModify+".json")
		modifyFile(fm.PathTo("watch", path))
	}

	modifyTest := func(pkgToModify string) {
		path := filepath.Join(pkgToModify, pkgToModify+"_test.go")
		modifyFile(fm.PathTo("watch", path))
	}

	AfterEach(func() {
		if session != nil {
			session.Kill().Wait()
		}
	})

	It("should be set up correctly", func() {
		session = startGinkgo(fm.PathTo("watch"), "-r")
		Eventually(session).Should(gexec.Exit(0))
		Ω(session.Out.Contents()).Should(ContainSubstring("A Suite"))
		Ω(session.Out.Contents()).Should(ContainSubstring("B Suite"))
		Ω(session.Out.Contents()).Should(ContainSubstring("C Suite"))
		Ω(session.Out.Contents()).Should(ContainSubstring("Ginkgo ran 3 suites"))
	})

	Context("when watching just one test suite", func() {
		It("honors build tags when discovering and refreshing dependencies", func() {
			for _, file := range []string{"A/A.go", "A/A_suite_test.go", "A/A_test.go", "B/B.go", "C/C.go"} {
				fm.WriteFile("watch", file, "//go:build e2e && db\n\n"+fm.ContentOf("watch", file))
			}
			// Start with A -> B, then add the dependency on C while watching.
			b := fm.ContentOf("watch", "B/B.go")
			fm.WriteFile("watch", "B/B.go", "//go:build db\n\npackage B\nfunc DoIt() string { return \"done!\" }\n")

			session = startGinkgo(fm.PathTo("watch"), "watch", "-succinct", "--tags=e2e,db", "--depth=2", "A")
			Eventually(session).Should(gbytes.Say("A Suite"))
			Ω(session.Out.Contents()).Should(ContainSubstring("Watching 1 suite:"))

			createFile(fm.PathTo("watch", "B", "B.go"), []byte(b))
			Eventually(session).Should(gbytes.Say("Detected changes in"))
			Eventually(session).Should(gbytes.Say("A Suite"))

			modifyCode("C")
			Eventually(session).Should(gbytes.Say("Detected changes in"))
			Eventually(session).Should(gbytes.Say("A Suite"))
		})

		It("should immediately run, and should rerun when the test suite changes", func() {
			session = startGinkgo(fm.PathTo("watch"), "watch", "-succinct", "A")
			Eventually(session).Should(gbytes.Say("A Suite"))
			modifyCode("A")
			Eventually(session).Should(gbytes.Say("Detected changes in"))
			Eventually(session).Should(gbytes.Say("A Suite"))
			session.Kill().Wait()
		})
	})

	Context("when watching just one test suite with an absolute report path", func() {
		It("writes the report after the first run, without waiting for a rerun", func() {
			report := filepath.Join(GinkgoT().TempDir(), "ci", "r.json")
			session = startGinkgo(fm.PathTo("watch"), "watch", "-succinct", "--json-report="+report, "A")
			Eventually(session).Should(gbytes.Say("A Suite"))
			Eventually(report).Should(BeAnExistingFile())
			session.Kill().Wait()
		})
	})

	Context("when watching several test suites", func() {
		It("should not immediately run, but should rerun a test when its code changes", func() {
			session = startGinkgo(fm.PathTo("watch"), "watch", "-succinct", "-r")
			// the baseline of every suite is taken before "Watching" is printed; an edit made earlier is never detected
			Eventually(session).Should(gbytes.Say("Watching 3 suites"))
			Consistently(session).ShouldNot(gbytes.Say("A Suite|B Suite|C Suite"))
			modifyCode("A")
			Eventually(session).Should(gbytes.Say("Detected changes in"))
			Eventually(session).Should(gbytes.Say("A Suite"))
			Consistently(session).ShouldNot(gbytes.Say("B Suite|C Suite"))
			session.Kill().Wait()
		})
	})

	It("warns of a --skip-package name that matches no package once, as it starts", func() {
		session = startGinkgo(fm.PathTo("watch"), "watch", "-succinct", "-r", "--skip-package=C,(x|y)")
		Eventually(session).Should(gbytes.Say("Watching 2 suites"))
		warned := func() int { return strings.Count(string(session.Out.Contents()), "matches no package") }
		// watch looks for suites every second
		Consistently(warned, 2500*time.Millisecond).Should(Equal(1))
		Ω(string(session.Out.Contents())).Should(ContainSubstring(`--skip-package: "(x|y)" matches no package (it is matched as plain text, not as a regular expression)`))
	})

	Describe("watching dependencies", func() {
		Context("with a depth of 2", func() {
			It("should watch down to that depth", func() {
				session = startGinkgo(fm.PathTo("watch"), "watch", "-succinct", "-r", "-depth=2")
				Eventually(session).Should(gbytes.Say("Identified 3 test suites"))
				Eventually(session).Should(gbytes.Say(`A \[`))
				Eventually(session).Should(gbytes.Say(`B \[`))
				Eventually(session).Should(gbytes.Say(`C \[`))

				modifyCode("A")
				Eventually(session).Should(gbytes.Say("Detected changes in"))
				Eventually(session).Should(gbytes.Say("A Suite"))
				Consistently(session).ShouldNot(gbytes.Say("B Suite|C Suite"))

				modifyCode("B")
				Eventually(session).Should(gbytes.Say("Detected changes in"))
				Eventually(session).Should(gbytes.Say("B Suite"))
				Eventually(session).Should(gbytes.Say("A Suite"))
				Consistently(session).ShouldNot(gbytes.Say("C Suite"))

				modifyCode("C")
				Eventually(session).Should(gbytes.Say("Detected changes in"))
				Eventually(session).Should(gbytes.Say("C Suite"))
				Eventually(session).Should(gbytes.Say("B Suite"))
				Eventually(session).Should(gbytes.Say("A Suite"))
			})
		})

		Context("with a depth of 1", func() {
			It("should watch down to that depth", func() {
				session = startGinkgo(fm.PathTo("watch"), "watch", "-succinct", "-r", "-depth=1")
				Eventually(session).Should(gbytes.Say("Identified 3 test suites"))
				Eventually(session).Should(gbytes.Say(`A \[`))
				Eventually(session).Should(gbytes.Say(`B \[`))
				Eventually(session).Should(gbytes.Say(`C \[`))

				modifyCode("A")
				Eventually(session).Should(gbytes.Say("Detected changes in"))
				Eventually(session).Should(gbytes.Say("A Suite"))
				Consistently(session).ShouldNot(gbytes.Say("B Suite|C Suite"))

				modifyCode("B")
				Eventually(session).Should(gbytes.Say("Detected changes in"))
				Eventually(session).Should(gbytes.Say("B Suite"))
				Eventually(session).Should(gbytes.Say("A Suite"))
				Consistently(session).ShouldNot(gbytes.Say("C Suite"))

				modifyCode("C")
				Eventually(session).Should(gbytes.Say("Detected changes in"))
				Eventually(session).Should(gbytes.Say("C Suite"))
				Eventually(session).Should(gbytes.Say("B Suite"))
				Consistently(session).ShouldNot(gbytes.Say("A Suite"))
			})
		})

		Context("with a depth of 0", func() {
			It("should not watch any dependencies", func() {
				session = startGinkgo(fm.PathTo("watch"), "watch", "-succinct", "-r", "-depth=0")
				Eventually(session).Should(gbytes.Say("Identified 3 test suites"))
				Eventually(session).Should(gbytes.Say(`A \[`))
				Eventually(session).Should(gbytes.Say(`B \[`))
				Eventually(session).Should(gbytes.Say(`C \[`))

				modifyCode("A")
				Eventually(session).Should(gbytes.Say("Detected changes in"))
				Eventually(session).Should(gbytes.Say("A Suite"))
				Consistently(session).ShouldNot(gbytes.Say("B Suite|C Suite"))

				modifyCode("B")
				Eventually(session).Should(gbytes.Say("Detected changes in"))
				Eventually(session).Should(gbytes.Say("B Suite"))
				Consistently(session).ShouldNot(gbytes.Say("A Suite|C Suite"))

				modifyCode("C")
				Eventually(session).Should(gbytes.Say("Detected changes in"))
				Eventually(session).Should(gbytes.Say("C Suite"))
				Consistently(session).ShouldNot(gbytes.Say("A Suite|B Suite"))
			})
		})

		It("should not trigger dependents when tests are changed", func() {
			session = startGinkgo(fm.PathTo("watch"), "watch", "-succinct", "-r", "-depth=2")
			Eventually(session).Should(gbytes.Say("Identified 3 test suites"))
			Eventually(session).Should(gbytes.Say(`A \[`))
			Eventually(session).Should(gbytes.Say(`B \[`))
			Eventually(session).Should(gbytes.Say(`C \[`))

			modifyTest("A")
			Eventually(session).Should(gbytes.Say("Detected changes in"))
			Eventually(session).Should(gbytes.Say("A Suite"))
			Consistently(session).ShouldNot(gbytes.Say("B Suite|C Suite"))

			modifyTest("B")
			Eventually(session).Should(gbytes.Say("Detected changes in"))
			Eventually(session).Should(gbytes.Say("B Suite"))
			Consistently(session).ShouldNot(gbytes.Say("A Suite|C Suite"))

			modifyTest("C")
			Eventually(session).Should(gbytes.Say("Detected changes in"))
			Eventually(session).Should(gbytes.Say("C Suite"))
			Consistently(session).ShouldNot(gbytes.Say("A Suite|B Suite"))
		})

		Context("when a hidden test file is created", func() {
			It("shouldn't trigger the test suite", func() {
				session = startGinkgo(fm.PathTo("watch"), "watch", "-r")
				Eventually(session).Should(gbytes.Say("Identified 3 test suites"))
				Eventually(session).Should(gbytes.Say(`A \[`))
				Eventually(session).Should(gbytes.Say(`B \[`))
				Eventually(session).Should(gbytes.Say(`C \[`))

				createHiddenTest("A")
				Consistently(session).ShouldNot(gbytes.Say("Detected changes in"))
			})
		})
	})

	Describe("adjusting the watch regular expression", func() {
		Describe("the default regular expression", func() {
			It("should only trigger when go files are changed", func() {
				session = startGinkgo(fm.PathTo("watch"), "watch", "-succinct", "-r", "-depth=2")
				Eventually(session).Should(gbytes.Say("Identified 3 test suites"))
				Eventually(session).Should(gbytes.Say(`A \[`))
				Eventually(session).Should(gbytes.Say(`B \[`))
				Eventually(session).Should(gbytes.Say(`C \[`))

				modifyJSON("C")
				Consistently(session).ShouldNot(gbytes.Say("Detected changes in"))
				Consistently(session).ShouldNot(gbytes.Say("A Suite|B Suite|C Suite"))
			})
		})

		Describe("modifying the regular expression", func() {
			It("should trigger if the regexp matches", func() {
				session = startGinkgo(fm.PathTo("watch"), "watch", "-succinct", "-r", "-depth=2", `-watch-regexp=\.json$`)
				Eventually(session).Should(gbytes.Say("Identified 3 test suites"))
				Eventually(session).Should(gbytes.Say(`A \[`))
				Eventually(session).Should(gbytes.Say(`B \[`))
				Eventually(session).Should(gbytes.Say(`C \[`))

				modifyJSON("C")
				Eventually(session).Should(gbytes.Say("Detected changes in"))
				Eventually(session).Should(gbytes.Say("C Suite"))
				Eventually(session).Should(gbytes.Say("B Suite"))
				Eventually(session).Should(gbytes.Say("A Suite"))
			})
		})
	})

	Describe("when new test suite is added", func() {
		It("should start monitoring that test suite", func() {
			session = startGinkgo(fm.PathTo("watch"), "watch", "-succinct", "-r", "-depth=1")
			Eventually(session).Should(gbytes.Say("Watching 3 suites"))

			fm.MountFixture("watch", "D")

			Eventually(session).Should(gbytes.Say("Detected 1 new suite"))
			Eventually(session).Should(gbytes.Say(`D \[`))
			Eventually(session).Should(gbytes.Say("D Suite"))

			modifyCode("D")

			Eventually(session).Should(gbytes.Say("Detected changes in"))
			Eventually(session).Should(gbytes.Say("D Suite"))

			modifyCode("C")

			Eventually(session).Should(gbytes.Say("Detected changes in"))
			Eventually(session).Should(gbytes.Say("C Suite"))
			Eventually(session).Should(gbytes.Say("D Suite"))
		})
	})

	Describe("when a test suite is removed and then comes back", func() {
		It("should run it as a new suite and keep monitoring it", func() {
			fm.MountFixture("watch", "D")
			session = startGinkgo(fm.PathTo("watch"), "watch", "-succinct", "-r", "-depth=1")
			Eventually(session).Should(gbytes.Say("Watching 4 suites"))

			Ω(os.RemoveAll(fm.PathTo("watch", "D"))).Should(Succeed())
			// once a later change is detected, the removal has been too
			modifyCode("A")
			Eventually(session).Should(gbytes.Say("Detected changes in"))
			Eventually(session).Should(gbytes.Say("Resuming watch"))

			fm.MountFixture("watch", "D")
			Eventually(session).Should(gbytes.Say("Detected 1 new suite"))
			Eventually(session).Should(gbytes.Say("D Suite"))

			modifyCode("D")
			Eventually(session).Should(gbytes.Say("Detected changes in"))
			Eventually(session).Should(gbytes.Say("D Suite"))
		})
	})

	Describe("when a dependency is removed and then comes back", func() {
		var dependency, elsewhere string

		BeforeEach(func() {
			dependency, elsewhere = fm.PathTo("watch", "B"), fm.PathTo("elsewhere")
		})

		// A imports B, and C depends on neither
		watchAndRemoveDependency := func() {
			GinkgoHelper()
			session = startGinkgo(fm.PathTo("watch"), "watch", "-succinct", "-r", "-depth=1")
			Eventually(session).Should(gbytes.Say("Watching"))

			Ω(os.Rename(dependency, elsewhere)).Should(Succeed())
			Eventually(session).Should(gbytes.Say("Failed to compile A"))
			Eventually(session).Should(gbytes.Say("Resuming watch"))

			// modifyCode sleeps long enough for watch to look again while the dependency is missing
			seen := len(session.Out.Contents())
			modifyCode("C")
			Eventually(session).Should(gbytes.Say("C Suite"))
			Eventually(session).Should(gbytes.Say("Resuming watch"))
			since := string(session.Out.Contents()[seen:])
			Ω(since).ShouldNot(ContainSubstring("Failed to compile"))
			Ω(since).ShouldNot(ContainSubstring(filepath.Join("watch", "B")))
		}

		It("reruns the dependent suite when the dependency, a suite itself, is moved back unchanged", func() {
			watchAndRemoveDependency()

			seen := len(session.Out.Contents())
			Ω(os.Rename(elsewhere, dependency)).Should(Succeed())
			// watch can see that B's files are back before it lists B as a suite, so A and B run in either order
			Eventually(func() string {
				return string(session.Out.Contents()[seen:])
			}).Should(And(ContainSubstring("A Suite"), ContainSubstring("B Suite")))
		})

		It("reruns the dependent suite when the dependency, not a suite, is written again", func() {
			fm.RemoveFile("watch", "B/B_suite_test.go")
			fm.RemoveFile("watch", "B/B_test.go")
			code := fm.ContentOf("watch", "B/B.go")
			watchAndRemoveDependency()

			Ω(os.Mkdir(dependency, 0777)).Should(Succeed())
			fm.WriteFile("watch", "B/B.go", code)
			Eventually(session).Should(gbytes.Say("A Suite"))
		})

		It("reruns the dependent suite when they both went away and the dependent suite came back first", func() {
			session = startGinkgo(fm.PathTo("watch"), "watch", "-succinct", "-r", "-depth=1")
			Eventually(session).Should(gbytes.Say("Watching 3 suites"))

			dependent, dependentElsewhere := fm.PathTo("watch", "A"), fm.PathTo("dependent-elsewhere")
			Ω(os.Rename(dependent, dependentElsewhere)).Should(Succeed())
			Ω(os.Rename(dependency, elsewhere)).Should(Succeed())
			// once a later change is detected, the removals have been too
			modifyCode("C")
			Eventually(session).Should(gbytes.Say("C Suite"))
			Eventually(session).Should(gbytes.Say("Resuming watch"))

			Ω(os.Rename(dependentElsewhere, dependent)).Should(Succeed())
			Eventually(session).Should(gbytes.Say("Detected 1 new suite"))
			Eventually(session).Should(gbytes.Say("Failed to compile A"))
			Eventually(session).Should(gbytes.Say("Resuming watch"))

			Ω(os.Rename(elsewhere, dependency)).Should(Succeed())
			Eventually(session).Should(gbytes.Say("A Suite"))
		})
	})

	It("runs a suite once when a package that it already imports is created", func() {
		session = startGinkgo(fm.PathTo("watch"), "watch", "-succinct", "-r", "-depth=1")
		Eventually(session).Should(gbytes.Say("Watching 3 suites"))

		importsE := strings.NewReplacer("package A", "package C", "B", "E").Replace(fm.ContentOf("watch", "A/A.go"))
		createFile(fm.PathTo("watch", "C", "C.go"), []byte(importsE))
		Eventually(session).Should(gbytes.Say("Failed to compile C"))
		Eventually(session).Should(gbytes.Say("Resuming watch"))

		elsewhere := fm.PathTo("elsewhere")
		Ω(os.Mkdir(elsewhere, 0777)).Should(Succeed())
		Ω(os.WriteFile(filepath.Join(elsewhere, "E.go"), []byte("package E\n\nfunc DoIt() string { return \"done!\" }\n"), 0666)).Should(Succeed())
		Ω(os.Rename(elsewhere, fm.PathTo("watch", "E"))).Should(Succeed())
		Eventually(session).Should(gbytes.Say("C Suite"))
		// watch looks for changes every second
		Consistently(session, 2500*time.Millisecond).ShouldNot(gbytes.Say("Detected changes in"))
		Ω(strings.Count(string(session.Out.Contents()), "Failed to compile C")).Should(Equal(1))
	})

	It("runs the dependent suites when a file is moved into a dependency with an old modification time", func() {
		elsewhere, old := fm.PathTo("old.go"), time.Now().Add(-time.Hour)
		Ω(os.WriteFile(elsewhere, []byte("package B\n"), 0666)).Should(Succeed())
		Ω(os.Chtimes(elsewhere, old, old)).Should(Succeed())

		session = startGinkgo(fm.PathTo("watch"), "watch", "-succinct", "A")
		Eventually(session).Should(gbytes.Say("A Suite"))
		// a file is only too old once watch has run the suite for a change
		modifyCode("A")
		Eventually(session).Should(gbytes.Say("Detected changes in"))
		Eventually(session).Should(gbytes.Say("A Suite"))
		Eventually(session).Should(gbytes.Say("Resuming watch"))

		Ω(os.Rename(elsewhere, fm.PathTo("watch", "B", "old.go"))).Should(Succeed())
		Eventually(session).Should(gbytes.Say("Detected changes in"))
		Eventually(session).Should(gbytes.Say("A Suite"))
	})
})
