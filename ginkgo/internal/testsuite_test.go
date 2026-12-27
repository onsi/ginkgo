package internal_test

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/ginkgo/v2/ginkgo/internal"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
)

func TS(path string, pkgName string, isGinkgo bool, state TestSuiteState) TestSuite {
	return TestSuite{
		Path:        path,
		PackageName: pkgName,
		IsGinkgo:    isGinkgo,
		Precompiled: false,
		State:       state,
	}
}

func PTS(path string, pkgName string, isGinkgo bool, pathToCompiledTest string, state TestSuiteState) TestSuite {
	return TestSuite{
		Path:               path,
		PackageName:        pkgName,
		IsGinkgo:           isGinkgo,
		Precompiled:        true,
		PathToCompiledTest: pathToCompiledTest,
		State:              state,
	}
}

var _ = Describe("TestSuite", func() {
	Describe("AssignReportPrefixes", func() {
		It("numbers the later suites that share a NamespacedName, in suite order, and ignores suites skipped by a filter", func() {
			suites := TestSuites{
				TS("../foo", "foo", true, TestSuiteStateUncompiled),
				TS("./bar", "bar", true, TestSuiteStateUncompiled),
				TS("./foo", "foo", true, TestSuiteStateSkippedByFilter),
				TS("./foo", "foo", true, TestSuiteStateUncompiled),
				TS("./foo_2", "foo_2", true, TestSuiteStateUncompiled),
			}
			AssignReportPrefixes(suites)
			prefixes := []string{}
			for _, suite := range suites {
				prefixes = append(prefixes, suite.ReportPrefix)
			}
			Ω(prefixes).Should(Equal([]string{"foo", "bar", "", "foo_2", "foo_2_2"}))
		})
	})

	Describe("Finding Suites", func() {
		var tmpDir string
		var origWd string
		var cliConf types.CLIConfig

		writeFile := func(folder string, filename string, content string, mode os.FileMode) {
			path := filepath.Join(tmpDir, folder)
			err := os.MkdirAll(path, 0700)
			Ω(err).ShouldNot(HaveOccurred())

			path = filepath.Join(path, filename)
			os.WriteFile(path, []byte(content), mode)
		}

		BeforeEach(func() {
			cliConf = types.CLIConfig{}

			var err error
			tmpDir, err = os.MkdirTemp("/tmp", "ginkgo")
			Ω(err).ShouldNot(HaveOccurred())

			origWd, err = os.Getwd()
			Ω(err).ShouldNot(HaveOccurred())
			Ω(os.Chdir(tmpDir)).Should(Succeed())

			//go files in the root directory (no tests)
			writeFile("/", "main.go", "package main", 0666)

			//non-go files in a nested directory
			writeFile("/redherring", "big_test.jpg", "package ginkgo", 0666)

			//ginkgo tests in ignored go files
			writeFile("/ignored", ".ignore_dot_test.go", `import "github.com/onsi/ginkgo/v2"`, 0666)
			writeFile("/ignored", "_ignore_underscore_test.go", `import "github.com/onsi/ginkgo/v2"`, 0666)

			//non-ginkgo tests in a nested directory
			writeFile("/professorplum", "professorplum_test.go", `import "testing"`, 0666)

			//ginkgo tests in a nested directory
			writeFile("/colonelmustard", "colonelmustard_test.go", `import "github.com/onsi/ginkgo/v2"`, 0666)

			//ginkgo tests in a deeply nested directory
			writeFile("/colonelmustard/library", "library_test.go", `import "github.com/onsi/ginkgo/v2"`, 0666)

			//ginkgo tests in a deeply nested directory
			writeFile("/colonelmustard/library/spanner", "spanner_test.go", `import "github.com/onsi/ginkgo/v2/dsl/core"`, 0666)

			//ginkgo tests deeply nested in a vendored dependency
			writeFile("/vendor/mrspeacock/lounge", "lounge_test.go", `import "github.com/onsi/ginkgo/v2"`, 0666)

			//a precompiled ginkgo test
			writeFile("/precompiled-dir", "precompiled.test", `fake-binary-file`, 0777)
			writeFile("/precompiled-dir", "some-other-binary", `fake-binary-file`, 0777)
			writeFile("/precompiled-dir", "windows.test.exe", `fake-binary-file`, 0666)
			writeFile("/precompiled-dir", "windows.exe", `fake-binary-file`, 0666)
			writeFile("/precompiled-dir", "nonexecutable.test", `fake-binary-file`, 0666)
		})

		AfterEach(func() {
			Ω(os.Chdir(origWd)).Should(Succeed())
			os.RemoveAll(tmpDir)
		})

		Context("when passed no args", func() {
			Context("when told to recurse", func() {
				BeforeEach(func() {
					cliConf.Recurse = true
				})

				It("recurses through the current directory, returning all identified tests and skipping vendored, ignored, and precompiled tests", func() {
					suites := FindSuites([]string{}, cliConf, nil, false)
					Ω(suites).Should(ConsistOf(
						TS("./professorplum", "professorplum", false, TestSuiteStateUncompiled),
						TS("./colonelmustard", "colonelmustard", true, TestSuiteStateUncompiled),
						TS("./colonelmustard/library", "library", true, TestSuiteStateUncompiled),
						TS("./colonelmustard/library/spanner", "spanner", true, TestSuiteStateUncompiled),
					))
				})
			})

			Context("when told to recurse and there is a skip-package filter", func() {
				BeforeEach(func() {
					cliConf.Recurse = true
					cliConf.SkipPackage = "professorplum,library,floop"
				})

				It("recurses through the current directory, returning all identified tests and skipping vendored, ignored, and precompiled tests", func() {
					suites := FindSuites([]string{}, cliConf, nil, false)
					Ω(suites).Should(ConsistOf(
						TS("./professorplum", "professorplum", false, TestSuiteStateSkippedByFilter),
						TS("./colonelmustard", "colonelmustard", true, TestSuiteStateUncompiled),
						TS("./colonelmustard/library", "library", true, TestSuiteStateSkippedByFilter),
						TS("./colonelmustard/library/spanner", "spanner", true, TestSuiteStateSkippedByFilter),
					))
				})

				It("ignores empty entries in the comma-separated skip-package list", func() {
					cliConf.SkipPackage = ",professorplum,,library, ,"
					suites := FindSuites([]string{}, cliConf, nil, false)
					Ω(suites).Should(ConsistOf(
						TS("./professorplum", "professorplum", false, TestSuiteStateSkippedByFilter),
						TS("./colonelmustard", "colonelmustard", true, TestSuiteStateUncompiled),
						TS("./colonelmustard/library", "library", true, TestSuiteStateSkippedByFilter),
						TS("./colonelmustard/library/spanner", "spanner", true, TestSuiteStateSkippedByFilter),
					))
				})
			})

			Context("when there are no tests in the current directory", func() {
				BeforeEach(func() {
					cliConf.Recurse = false
				})

				It("returns empty", func() {
					suites := FindSuites([]string{}, cliConf, nil, false)
					Ω(suites).Should(BeEmpty())
				})
			})

			Context("when told not to recurse", func() {
				BeforeEach(func() {
					Ω(os.Chdir("./colonelmustard")).Should(Succeed())
				})

				It("returns tests in the current directory if present", func() {
					suites := FindSuites([]string{}, cliConf, nil, false)
					Ω(suites).Should(ConsistOf(
						TS(".", "colonelmustard", true, TestSuiteStateUncompiled),
					))
				})
			})
		})

		Context("when passed args", func() {
			Context("when told to recurse", func() {
				BeforeEach(func() {
					cliConf.Recurse = true
				})

				It("recurses through the passed-in directories, returning all identified tests and skipping vendored, ignored, and precompiled tests", func() {
					suites := FindSuites([]string{"precompiled-dir", "colonelmustard"}, cliConf, nil, false)
					Ω(suites).Should(ConsistOf(
						TS("./colonelmustard", "colonelmustard", true, TestSuiteStateUncompiled),
						TS("./colonelmustard/library", "library", true, TestSuiteStateUncompiled),
						TS("./colonelmustard/library/spanner", "spanner", true, TestSuiteStateUncompiled),
					))
				})
			})

			Context("when told to recurse and there is a skip-package filter", func() {
				BeforeEach(func() {
					cliConf.Recurse = true
					cliConf.SkipPackage = "library"
				})

				It("recurses through the passed-in directories, returning all identified tests and skipping vendored, ignored, and precompiled tests", func() {
					suites := FindSuites([]string{"precompiled-dir", "professorplum", "colonelmustard"}, cliConf, nil, false)
					Ω(suites).Should(ConsistOf(
						TS("./professorplum", "professorplum", false, TestSuiteStateUncompiled),
						TS("./colonelmustard", "colonelmustard", true, TestSuiteStateUncompiled),
						TS("./colonelmustard/library", "library", true, TestSuiteStateSkippedByFilter),
						TS("./colonelmustard/library/spanner", "spanner", true, TestSuiteStateSkippedByFilter),
					))
				})
			})

			Context("when told not to recurse", func() {
				BeforeEach(func() {
					cliConf.Recurse = false
				})

				It("returns test packages at the passed in arguments", func() {
					suites := FindSuites([]string{"precompiled-dir", "colonelmustard", "professorplum", "ignored"}, cliConf, nil, false)
					Ω(suites).Should(ConsistOf(
						TS("./professorplum", "professorplum", false, TestSuiteStateUncompiled),
						TS("./colonelmustard", "colonelmustard", true, TestSuiteStateUncompiled),
					))
				})
			})

			Context("when told not to recurse, but an arg has /...", func() {
				BeforeEach(func() {
					cliConf.Recurse = false
				})

				It("recurses through the directories it is told to recurse through, returning all identified tests and skipping vendored, ignored, and precompiled tests", func() {
					suites := FindSuites([]string{"precompiled-dir", "colonelmustard/...", "professorplum/...", "ignored/..."}, cliConf, nil, false)
					Ω(suites).Should(ConsistOf(
						TS("./professorplum", "professorplum", false, TestSuiteStateUncompiled),
						TS("./colonelmustard", "colonelmustard", true, TestSuiteStateUncompiled),
						TS("./colonelmustard/library", "library", true, TestSuiteStateUncompiled),
						TS("./colonelmustard/library/spanner", "spanner", true, TestSuiteStateUncompiled),
					))
				})
			})

			Context("when told not to recurse and there is a skip-package filter", func() {
				BeforeEach(func() {
					cliConf.Recurse = false
					cliConf.SkipPackage = "library,plum"
				})

				It("returns skips packages that match", func() {
					suites := FindSuites([]string{"colonelmustard", "professorplum", "colonelmustard/library"}, cliConf, nil, false)
					Ω(suites).Should(ConsistOf(
						TS("./professorplum", "professorplum", false, TestSuiteStateSkippedByFilter),
						TS("./colonelmustard", "colonelmustard", true, TestSuiteStateUncompiled),
						TS("./colonelmustard/library", "library", true, TestSuiteStateSkippedByFilter),
					))
				})
			})

			Context("when pointed at a directory containing a precompiled test suite", func() {
				It("returns nothing", func() {
					suites := FindSuites([]string{"precompiled-dir"}, cliConf, nil, false)
					Ω(suites).Should(BeEmpty())
				})
			})

			Context("when pointed at a precompiled test suite specifically", func() {
				It("returns the precompiled suite", func() {
					path, err := filepath.Abs("./precompiled-dir/precompiled.test")
					Ω(err).ShouldNot(HaveOccurred())
					suites := FindSuites([]string{"precompiled-dir/precompiled.test"}, cliConf, nil, true)
					Ω(suites).Should(ConsistOf(
						PTS("./precompiled-dir", "precompiled", true, path, TestSuiteStateCompiled),
					))
				})
			})

			Context("when pointed at a precompiled test suite on windows", func() {
				It("returns the precompiled suite", func() {
					path, err := filepath.Abs("./precompiled-dir/windows.exe")
					Ω(err).ShouldNot(HaveOccurred())
					suites := FindSuites([]string{"precompiled-dir/windows.exe"}, cliConf, nil, true)
					Ω(suites).Should(ConsistOf(
						PTS("./precompiled-dir", "windows", true, path, TestSuiteStateCompiled),
					))

					path, err = filepath.Abs("./precompiled-dir/windows.test.exe")
					Ω(err).ShouldNot(HaveOccurred())
					suites = FindSuites([]string{"precompiled-dir/windows.test.exe"}, cliConf, nil, true)
					Ω(suites).Should(ConsistOf(
						PTS("./precompiled-dir", "windows", true, path, TestSuiteStateCompiled),
					))
				})
			})

			Context("when pointed at a fake precompiled test", func() {
				It("returns nothing", func() {
					suites := FindSuites([]string{"precompiled-dir/some-other-binary"}, cliConf, nil, true)
					Ω(suites).Should(BeEmpty())

					suites = FindSuites([]string{"precompiled-dir/nonexecutable.test"}, cliConf, nil, true)
					Ω(suites).Should(BeEmpty())
				})
			})

			Context("when pointed at a precompiled test suite specifically but allowPrecompiled is false", func() {
				It("returns nothing", func() {
					suites := FindSuites([]string{"precompiled-dir/some-other-binary"}, cliConf, nil, false)
					Ω(suites).Should(BeEmpty())
				})
			})
		})

		Context("when build constraints exclude every Go file of a package", func() {
			BeforeEach(func() {
				writeFile("/tagged", "tagged_test.go", "//go:build my_tag\n\npackage tagged_test\n\nimport \"github.com/onsi/ginkgo/v2\"\n", 0666)
				writeFile("/other", "other_test.go", "//go:build other_tag\n\npackage other_test\n\nimport \"github.com/onsi/ginkgo/v2\"\n", 0666)
				writeFile("/other/nested", "nested_test.go", "package nested_test\n\nimport \"github.com/onsi/ginkgo/v2\"\n", 0666)
				writeFile("/plain", "plain_test.go", "package plain_test\n\nimport \"github.com/onsi/ginkgo/v2\"\n", 0666)
				cliConf.Recurse = true
				cliConf.SkipPackage = "colonelmustard,professorplum"
				GinkgoT().Setenv("GOENV", "off")
				GinkgoT().Setenv("GOFLAGS", "")
			})

			recursedSuites := func(tags string, args ...string) TestSuites {
				return FindSuites(args, cliConf, NewBuildConstraintFilter(tags), false).WithoutState(TestSuiteStateSkippedByFilter)
			}

			It("drops the package when recursing, and still finds the packages below it", func() {
				Ω(recursedSuites("")).Should(ConsistOf(
					TS("./other/nested", "nested", true, TestSuiteStateUncompiled),
					TS("./plain", "plain", true, TestSuiteStateUncompiled),
				))
			})

			It("keeps the packages that the tags admit", func() {
				Ω(recursedSuites("my_tag")).Should(ConsistOf(
					TS("./other/nested", "nested", true, TestSuiteStateUncompiled),
					TS("./plain", "plain", true, TestSuiteStateUncompiled),
					TS("./tagged", "tagged", true, TestSuiteStateUncompiled),
				))
				Ω(recursedSuites("my_tag,other_tag")).Should(HaveLen(4))
			})

			It("drops the package when an argument ends in /...", func() {
				cliConf.Recurse = false
				Ω(recursedSuites("my_tag", "tagged/...", "other/...", "plain")).Should(ConsistOf(
					TS("./tagged", "tagged", true, TestSuiteStateUncompiled),
					TS("./other/nested", "nested", true, TestSuiteStateUncompiled),
					TS("./plain", "plain", true, TestSuiteStateUncompiled),
				))
			})

			It("takes the tags from GOFLAGS unless tags are given", func() {
				GinkgoT().Setenv("GOFLAGS", "-tags=my_tag")
				Ω(recursedSuites("")).Should(ContainElement(TS("./tagged", "tagged", true, TestSuiteStateUncompiled)))
				Ω(recursedSuites("")).ShouldNot(ContainElement(HaveField("PackageName", "other")))
				Ω(recursedSuites("other_tag")).Should(ContainElement(TS("./other", "other", true, TestSuiteStateUncompiled)))
				Ω(recursedSuites("other_tag")).ShouldNot(ContainElement(HaveField("PackageName", "tagged")))
			})

			Describe("with a plan's build-env", func() {
				found := func(goFlagsConfig types.GoFlagsConfig, buildEnv ...string) []string {
					GinkgoHelper()
					names := []string{}
					for _, suite := range FindSuites(nil, cliConf, NewPlanBuildConstraintFilter(goFlagsConfig, buildEnv), false).WithoutState(TestSuiteStateSkippedByFilter) {
						names = append(names, suite.PackageName)
					}
					return names
				}

				BeforeEach(func() {
					writeFile("/experiment", "experiment_test.go", "//go:build goexperiment.arenas\n\npackage experiment_test\n", 0666)
					writeFile("/platform", "platform_test.go", "//go:build plan9 && mips && !cgo\n\npackage platform_test\n", 0666)
				})

				It("finds what go would build with it: its tags, its experiments and its platform", func() {
					Ω(found(types.GoFlagsConfig{}, "X=1")).Should(ConsistOf("nested", "plain"))
					Ω(found(types.GoFlagsConfig{}, "GOFLAGS=-tags=my_tag")).Should(ConsistOf("nested", "plain", "tagged"))
					Ω(found(types.GoFlagsConfig{}, "GOEXPERIMENT=arenas")).Should(ConsistOf("nested", "plain", "experiment"))
					Ω(found(types.GoFlagsConfig{}, "GOOS=plan9", "GOARCH=mips", "CGO_ENABLED=0")).Should(ConsistOf("nested", "plain", "platform"))
				})

				It("lets --tags override its GOFLAGS", func() {
					Ω(found(types.GoFlagsConfig{Tags: "other_tag"}, "GOFLAGS=-tags=my_tag")).Should(ConsistOf("nested", "plain", "other"))
				})

				It("keeps every package when go refuses it", func() {
					Ω(found(types.GoFlagsConfig{}, "GOEXPERIMENT=bogus")).Should(ConsistOf("nested", "plain", "tagged", "other", "experiment", "platform"))
				})

				It("finds race-tagged packages no differently than without it", func() {
					writeFile("/raced", "raced_test.go", "//go:build race || msan || asan\n\npackage raced_test\n", 0666)
					Ω(found(types.GoFlagsConfig{Race: true}, "X=1")).Should(ConsistOf("nested", "plain"))
					Ω(found(types.GoFlagsConfig{Race: true})).Should(ConsistOf("nested", "plain"))
				})

				Context("when the go command is a stand-in", func() {
					BeforeEach(func() {
						if runtime.GOOS == "windows" {
							Skip("the stand-in is a shell script")
						}
						writeFile("/bin", "go", "#!/bin/sh\necho \"$(basename \"$PWD\") $*\" >> \"$GO_TRACE\"\n[ -e refuse ] && exit 1\nprintf 'linux amd64 true\\n\\n\\ngo1.1 go9.99\\n'\n", 0777)
						writeFile("/release", "release_test.go", "//go:build go9.99\n\npackage release_test\n", 0666)
						GinkgoT().Setenv("PATH", filepath.Join(tmpDir, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
						GinkgoT().Setenv("GO_TRACE", filepath.Join(tmpDir, "trace"))
					})
					trace := func() []string {
						GinkgoHelper()
						content, err := os.ReadFile(filepath.Join(tmpDir, "trace"))
						Ω(err).ShouldNot(HaveOccurred())
						return strings.Split(strings.TrimSpace(string(content)), "\n")
					}

					It("asks once, in the first directory it filters, with the flags that select files, and takes the release tags from the answer", func() {
						Ω(found(types.GoFlagsConfig{Tags: "a,b", Mod: "mod", ModFile: "alt.mod", Compiler: "gc", Race: true, MSan: true, ASan: true}, "X=1")).Should(ConsistOf("nested", "plain", "release"))
						Ω(trace()).Should(HaveLen(1))
						Ω(trace()[0]).Should(HavePrefix("colonelmustard list "))
						Ω(trace()[0]).Should(And(ContainSubstring(" --tags=a,b "), ContainSubstring(" --mod=mod "), ContainSubstring(" --modfile=alt.mod "), ContainSubstring(" --compiler=gc ")))
						Ω(trace()[0]).ShouldNot(Or(ContainSubstring("race"), ContainSubstring("san")))
					})

					It("keeps a package where go refuses, and asks again in the next one", func() {
						writeFile("/other", "refuse", "", 0666)
						suites := FindSuites([]string{"other/...", "tagged/..."}, cliConf, NewPlanBuildConstraintFilter(types.GoFlagsConfig{}, BuildEnv{"X=1"}), false)
						Ω(suites).Should(ConsistOf(HaveField("PackageName", "other"), HaveField("PackageName", "nested")))
						Ω(trace()).Should(HaveExactElements(HavePrefix("other "), HavePrefix("nested ")))
					})
				})
			})

			It("keeps every package when there is no filter", func() {
				Ω(FindSuites([]string{}, cliConf, nil, false).WithoutState(TestSuiteStateSkippedByFilter)).Should(ConsistOf(
					TS("./tagged", "tagged", true, TestSuiteStateUncompiled),
					TS("./other", "other", true, TestSuiteStateUncompiled),
					TS("./other/nested", "nested", true, TestSuiteStateUncompiled),
					TS("./plain", "plain", true, TestSuiteStateUncompiled),
				))
			})

			It("returns a package named explicitly, so that compiling it fails", func() {
				cliConf.Recurse = false
				Ω(recursedSuites("", "other", "tagged")).Should(ConsistOf(
					TS("./other", "other", true, TestSuiteStateUncompiled),
					TS("./tagged", "tagged", true, TestSuiteStateUncompiled),
				))
			})
		})

		Describe("VerifyPackagePathsExist", func() {
			It("accepts paths that exist, with or without a trailing /..., including directories without tests and precompiled suites", func() {
				Ω(func() {
					VerifyPackagePathsExist([]string{})
					VerifyPackagePathsExist([]string{"colonelmustard", "./colonelmustard/library", "colonelmustard/...", "./...", "redherring", "precompiled-dir/precompiled.test"})
				}).ShouldNot(Panic())
			})

			DescribeTable("aborts, naming the argument, when a path does not exist", func(arg string) {
				Ω(func() {
					VerifyPackagePathsExist([]string{"colonelmustard", arg})
				}).Should(PanicWith(SatisfyAll(
					HaveField("ExitCode", 1),
					HaveField("Error", MatchError(ContainSubstring(fmt.Sprintf("Could not find package %q", arg)))),
				)))
			},
				Entry("a stray flag value", "2"),
				Entry("a missing directory", "colonelmustard/missing"),
				Entry("a missing directory with a trailing /...", "missing/..."),
			)

			It("hints at --procs when the missing path is a bare number", func() {
				Ω(func() {
					VerifyPackagePathsExist([]string{"colonelmustard", "16"})
				}).Should(PanicWith(SatisfyAll(
					HaveField("ExitCode", 1),
					HaveField("Error", MatchError(ContainSubstring("Could not find package \"16\""))),
					HaveField("Error", MatchError(ContainSubstring("-p takes no value; to set the number of parallel processes use --procs=16"))),
				)))
			})

			DescribeTable("does not hint when the missing path is not a bare number", func(arg string) {
				Ω(func() {
					VerifyPackagePathsExist([]string{arg})
				}).Should(PanicWith(HaveField("Error", MatchError(And(
					ContainSubstring("Could not find package"),
					Not(ContainSubstring("--procs")),
				)))))
			},
				Entry("a missing directory", "colonelmustard/missing"),
				Entry("digits inside a name", "2a"),
				Entry("digits with a trailing /...", "2/..."),
			)
		})
	})

	Describe("NamespacedName", func() {
		It("generates a name basd on the relative path to the package", func() {
			plum := TS("./professorplum", "professorplum", false, TestSuiteStateUncompiled)
			library := TS("./colonelmustard/library", "library", true, TestSuiteStateUncompiled)
			root := TS(".", "root", true, TestSuiteStateUncompiled)

			Ω(plum.NamespacedName()).Should(Equal("professorplum"))
			Ω(library.NamespacedName()).Should(Equal("colonelmustard_library"))
			Ω(root.NamespacedName()).Should(Equal("root"))
		})
	})

	Describe("TestSuiteState", func() {
		Describe("Is", func() {
			It("returns true if it matches one of the passed in states", func() {
				Ω(TestSuiteStateCompiled.Is(TestSuiteStateUncompiled, TestSuiteStateCompiled)).Should(BeTrue())
				Ω(TestSuiteStateCompiled.Is(TestSuiteStateUncompiled, TestSuiteStatePassed)).Should(BeFalse())
			})
		})

		Describe("TestSuiteStateFailureStates", func() {
			It("should enumerate the failure states", func() {
				Ω(TestSuiteStateFailureStates).Should(ConsistOf(
					TestSuiteStateFailed,
					TestSuiteStateFailedDueToTimeout,
					TestSuiteStateFailedToCompile,
					TestSuiteStateSkippedDueToInterrupt,
				))
			})
		})
	})

	Describe("TestSuites", func() {
		var A, B, C, D TestSuite
		var suites TestSuites
		BeforeEach(func() {
			A = TS("/A", "A", true, TestSuiteStateUncompiled)
			B = TS("/B", "B", true, TestSuiteStateUncompiled)
			C = TS("/C", "C", true, TestSuiteStateUncompiled)
			D = TS("/D", "D", true, TestSuiteStateUncompiled)
		})

		JustBeforeEach(func() {
			suites = TestSuites{A, B, C, D}
		})

		Describe("AnyHaveProgrammaticFocus", func() {
			Context("when any suites have programmatic focus", func() {
				BeforeEach(func() {
					B.HasProgrammaticFocus = true
				})

				It("returns true", func() {
					Ω(suites.AnyHaveProgrammaticFocus()).Should(BeTrue())
				})
			})
			Context("when any suites do not have programmatic focus", func() {
				It("returns false", func() {
					Ω(suites.AnyHaveProgrammaticFocus()).Should(BeFalse())
				})
			})
		})

		Describe("ThatAreGinkgoSuites", func() {
			BeforeEach(func() {
				B.IsGinkgo = false
				D.IsGinkgo = false
			})
			It("returns the subset that are Ginkgo suites", func() {
				Ω(suites.ThatAreGinkgoSuites()).Should(Equal(TestSuites{A, C}))
			})
		})

		Describe("CountWithState", func() {
			BeforeEach(func() {
				B.State = TestSuiteStateFailed
				D.State = TestSuiteStateFailedToCompile
			})

			It("returns the number with the matching state", func() {
				Ω(suites.CountWithState(TestSuiteStateFailed)).Should(Equal(1))
				Ω(suites.CountWithState(TestSuiteStateFailed, TestSuiteStateFailedToCompile)).Should(Equal(2))
			})
		})

		Describe("WithState", func() {
			BeforeEach(func() {
				A.State = TestSuiteStatePassed
				C.State = TestSuiteStateSkippedByFilter
			})

			It("returns the suites matching the passed-in states", func() {
				Ω(suites.WithState(TestSuiteStatePassed, TestSuiteStateSkippedByFilter)).Should(Equal(TestSuites{A, C}))
			})
		})

		Describe("WithoutState", func() {
			BeforeEach(func() {
				A.State = TestSuiteStatePassed
				C.State = TestSuiteStateSkippedByFilter
			})

			It("returns the suites _not_ matching the passed-in states", func() {
				Ω(suites.WithoutState(TestSuiteStatePassed, TestSuiteStateSkippedByFilter)).Should(Equal(TestSuites{B, D}))
			})
		})

		Describe("ShuffledCopy", func() {
			It("returns a shuffled copy of the test suites", func() {
				shuffled := suites.ShuffledCopy(17)
				Ω(suites).Should(Equal(TestSuites{A, B, C, D}))
				Ω(shuffled).Should(ConsistOf(A, B, C, D))
				Ω(shuffled).ShouldNot(Equal(suites))
			})
		})
	})
})

var _ = Describe("UnmatchedSkipPackages", func() {
	suitesAt := func(paths ...string) TestSuites {
		suites := TestSuites{}
		for _, path := range paths {
			suites = append(suites, TestSuite{Path: path})
		}
		return suites
	}

	It("does not look again when every name is in the path of a suite already found", func() {
		lookAgain := func() TestSuites {
			Fail("looked again")
			return nil
		}
		Ω(UnmatchedSkipPackages([]string{"alpha", "bet"}, suitesAt("./alpha", "./beta"), lookAgain)).Should(BeEmpty())
		Ω(UnmatchedSkipPackages(nil, nil, lookAgain)).Should(BeEmpty())
	})

	It("looks again once, and returns, each once, the names still matched by nothing", func() {
		looks := 0
		lookAgain := func() TestSuites {
			looks += 1
			return suitesAt("./alpha", "./elsewhere")
		}
		Ω(UnmatchedSkipPackages([]string{"alpha", "nosuch", "elsewhere", "nosuch", "other"}, suitesAt("./alpha"), lookAgain)).Should(Equal([]string{"nosuch", "other"}))
		Ω(looks).Should(Equal(1))
	})
})

var _ = DescribeTable("SkipPackageWarning",
	func(name string, hinted bool) {
		warning := fmt.Sprintf(`--skip-package: "%s" matches no package`, name)
		if hinted {
			warning += " (it is matched as plain text, not as a regular expression)"
		}
		Ω(SkipPackageWarning(name)).Should(Equal(warning))
	},
	Entry("a path", "./internal/docs", false),
	Entry("a dot", "yaml.v3", false),
	Entry("parentheses", "a(b)", true),
	Entry("an alternation", "a|b", true),
	Entry("a class", "v[23]", true),
	Entry("an anchor", "^internal", true),
	Entry("an end anchor", "docs$", true),
	Entry("a star", "internal/*", true),
	Entry("a plus", "a+", true),
	Entry("a question mark", "docs?", true),
	Entry("a backslash", `yaml\.v3`, true),
)

var _ = DescribeTable("SplitSkipPackage",
	func(value string, expected []string) {
		Ω(SplitSkipPackage(value)).Should(Equal(expected))
	},
	Entry("trims entries", "a, b", []string{"a", "b"}),
	Entry("ignores a trailing comma", "a,", []string{"a"}),
	Entry("ignores a leading comma", ",a", []string{"a"}),
	Entry("ignores consecutive commas", "a,,b", []string{"a", "b"}),
	Entry("ignores whitespace-only input", " ", []string(nil)),
	Entry("ignores empty input", "", []string(nil)),
)
