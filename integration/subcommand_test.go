package integration_test

import (
	"go/format"
	"os"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

var _ = Describe("Subcommand", func() {
	Describe("ginkgo bootstrap", func() {
		var pkg string

		BeforeEach(func() {
			pkg = "foo"
			fm.MkEmpty(pkg)
		})

		It("should generate a bootstrap file, as long as one does not exist", func() {
			session := startGinkgo(fm.PathTo(pkg), "bootstrap")
			Eventually(session).Should(gexec.Exit(0))
			output := session.Out.Contents()

			Ω(output).Should(ContainSubstring("foo_suite_test.go"))

			content := fm.ContentOf(pkg, "foo_suite_test.go")
			Ω(content).Should(ContainSubstring("package foo_test"))
			Ω(content).Should(ContainSubstring("func TestFoo(t *testing.T) {"))
			Ω(content).Should(ContainSubstring("RegisterFailHandler"))
			Ω(content).Should(ContainSubstring("RunSpecs"))

			Ω(content).Should(ContainSubstring("\t" + `. "github.com/onsi/ginkgo/v2"`))
			Ω(content).Should(ContainSubstring("\t" + `. "github.com/onsi/gomega"`))

			session = startGinkgo(fm.PathTo(pkg))
			Eventually(session).Should(gexec.Exit(0))

			session = startGinkgo(fm.PathTo(pkg), "bootstrap")
			Eventually(session).Should(gexec.Exit(1))
			output = session.Err.Contents()
			Ω(output).Should(ContainSubstring("foo_suite_test.go"))
			Ω(output).Should(ContainSubstring("already exists"))
		})

		It("should generate a bootstrap file with a working package name if the folder starts with a numeral", func() {
			fm.MkEmpty("7")
			session := startGinkgo(fm.PathTo("7"), "bootstrap")
			Eventually(session).Should(gexec.Exit(0))

			content := fm.ContentOf("7", "7_suite_test.go")
			pkg, _, _ := strings.Cut(content, "\n")
			Ω(pkg).Should(Equal("package seven_test"))

			session = startGinkgo(fm.PathTo("7"))
			Eventually(session).Should(gexec.Exit(0))
		})

		It("should generate a bootstrap file that compiles if the folder has characters that Go identifiers can't have", func() {
			fm.MkEmpty("yaml.v3")
			session := startGinkgo(fm.PathTo("yaml.v3"), "bootstrap")
			Eventually(session).Should(gexec.Exit(0))

			content := fm.ContentOf("yaml.v3", "yaml.v3_suite_test.go")
			Ω(content).Should(ContainSubstring("package yaml_v3_test"))
			Ω(content).Should(ContainSubstring("func TestYamlV3(t *testing.T) {"))

			session = startGinkgo(fm.PathTo("yaml.v3"))
			Eventually(session).Should(gexec.Exit(0))
		})

		It("should generate a test function that compiles in such a folder when it already has a package", func() {
			fm.MkEmpty("yaml.v3")
			fm.WriteFile("yaml.v3", "yaml.go", "package yaml\n")
			session := startGinkgo(fm.PathTo("yaml.v3"), "bootstrap")
			Eventually(session).Should(gexec.Exit(0))

			content := fm.ContentOf("yaml.v3", "yaml.v3_suite_test.go")
			Ω(content).Should(ContainSubstring("package yaml_test"))
			Ω(content).Should(ContainSubstring("func TestYamlV3(t *testing.T) {"))
		})

		It("should import nodot declarations when told to", func() {
			session := startGinkgo(fm.PathTo(pkg), "bootstrap", "--nodot")
			Eventually(session).Should(gexec.Exit(0))
			output := session.Out.Contents()

			Ω(output).Should(ContainSubstring("foo_suite_test.go"))

			content := fm.ContentOf(pkg, "foo_suite_test.go")
			Ω(content).Should(ContainSubstring("package foo_test"))
			Ω(content).Should(ContainSubstring("func TestFoo(t *testing.T) {"))
			Ω(content).Should(ContainSubstring("gomega.RegisterFailHandler"))
			Ω(content).Should(ContainSubstring("ginkgo.RunSpecs"))

			Ω(content).Should(ContainSubstring("\t" + `"github.com/onsi/ginkgo/v2"`))
			Ω(content).Should(ContainSubstring("\t" + `"github.com/onsi/gomega"`))

			session = startGinkgo(fm.PathTo(pkg))
			Eventually(session).Should(gexec.Exit(0))
		})

		It("should generate a bootstrap file using a template when told to", func() {
			fm.WriteFile(pkg, ".bootstrap", `package {{.Package}}

			import (
				{{.GinkgoImport}}
				{{.GomegaImport}}

				"testing"
				"binary"
			)

			func Test{{.FormattedName}}(t *testing.T) {
				// This is a {{.Package}} test
			}`)
			session := startGinkgo(fm.PathTo(pkg), "bootstrap", "--template", ".bootstrap")
			Eventually(session).Should(gexec.Exit(0))
			output := session.Out.Contents()

			Ω(output).Should(ContainSubstring("foo_suite_test.go"))

			content := fm.ContentOf(pkg, "foo_suite_test.go")
			Ω(content).Should(ContainSubstring("package foo_test"))
			Ω(content).Should(ContainSubstring(`. "github.com/onsi/ginkgo/v2"`))
			Ω(content).Should(ContainSubstring(`. "github.com/onsi/gomega"`))
			Ω(content).Should(ContainSubstring(`"binary"`))
			Ω(content).Should(ContainSubstring("// This is a foo_test test"))
		})

		It("should generate a bootstrap file using a template that contains functions when told to", func() {
			fm.WriteFile(pkg, ".bootstrap", `package {{.Package}}

			import (
				{{.GinkgoImport}}
				{{.GomegaImport}}

				"testing"
				"binary"
			)

			func Test{{.FormattedName}}(t *testing.T) {
				// This is a {{.Package | repeat 3}} test
			}`)
			session := startGinkgo(fm.PathTo(pkg), "bootstrap", "--template", ".bootstrap")
			Eventually(session).Should(gexec.Exit(0))
			output := session.Out.Contents()

			Ω(output).Should(ContainSubstring("foo_suite_test.go"))

			content := fm.ContentOf(pkg, "foo_suite_test.go")
			Ω(content).Should(ContainSubstring("package foo_test"))
			Ω(content).Should(ContainSubstring(`. "github.com/onsi/ginkgo/v2"`))
			Ω(content).Should(ContainSubstring(`. "github.com/onsi/gomega"`))
			Ω(content).Should(ContainSubstring(`"binary"`))
			Ω(content).Should(ContainSubstring("// This is a foo_testfoo_testfoo_test test"))
		})

		It("should generate a bootstrap file using a template and custom template data when told to", func() {
			fm.WriteFile(pkg, ".bootstrap", `package {{.Package}}

			import (
				{{.GinkgoImport}}
				{{.GomegaImport}}

				"testing"
				"binary"
			)

			func Test{{.FormattedName}}(t *testing.T) {
				// This is a {{.Package | repeat 3}} test
				// This is a custom data {{.CustomData.suitename}} test
			}`)
			fm.WriteFile(pkg, "custom.json", `{"suitename": "integration"}`)
			session := startGinkgo(fm.PathTo(pkg), "bootstrap", "--template", ".bootstrap", "--template-data", "custom.json")
			Eventually(session).Should(gexec.Exit(0))
			output := session.Out.Contents()

			Ω(output).Should(ContainSubstring("foo_suite_test.go"))

			content := fm.ContentOf(pkg, "foo_suite_test.go")
			Ω(content).Should(ContainSubstring("package foo_test"))
			Ω(content).Should(ContainSubstring(`. "github.com/onsi/ginkgo/v2"`))
			Ω(content).Should(ContainSubstring(`. "github.com/onsi/gomega"`))
			Ω(content).Should(ContainSubstring(`"binary"`))
			Ω(content).Should(ContainSubstring("// This is a foo_testfoo_testfoo_test test"))
			Ω(content).Should(ContainSubstring("// This is a custom data integration test"))
		})

		It("should fail to render a bootstrap file using a template and custom template data when accessing a missing key", func() {
			fm.WriteFile(pkg, ".bootstrap", `package {{.Package}}

			import (
				{{.GinkgoImport}}
				{{.GomegaImport}}

				"testing"
				"binary"
			)

			func Test{{.FormattedName}}(t *testing.T) {
				// This is a {{.Package | repeat 3}} test
				// This is a custom data {{.CustomData.component}} test
			}`)
			fm.WriteFile(pkg, "custom.json", `{"suitename": "integration"}`)
			session := startGinkgo(fm.PathTo(pkg), "bootstrap", "--template", ".bootstrap", "--template-data", "custom.json")
			Eventually(session).Should(gexec.Exit(1))
			output := string(session.Err.Contents())

			Ω(output).Should(ContainSubstring(`executing "bootstrap" at <.CustomData.component>: map has no entry for key "component"`))

		})

		It("should fail to render a bootstrap file using a template and custom template data when data is invalid JSON", func() {
			fm.WriteFile(pkg, ".bootstrap", `package {{.Package}}

			import (
				{{.GinkgoImport}}
				{{.GomegaImport}}

				"testing"
				"binary"
			)

			func Test{{.FormattedName}}(t *testing.T) {
				// This is a {{.Package | repeat 3}} test
				// This is a custom data {{.CustomData.component}} test
			}`)
			fm.WriteFile(pkg, "custom.json", `{'suitename': 'integration']`)
			session := startGinkgo(fm.PathTo(pkg), "bootstrap", "--template", ".bootstrap", "--template-data", "custom.json")
			Eventually(session).Should(gexec.Exit(1))
			output := string(session.Err.Contents())

			Ω(output).Should(ContainSubstring(`Invalid JSON object in custom data file.`))

		})
	})

	Describe("ginkgo generate", func() {
		var pkg string

		BeforeEach(func() {
			pkg = "foo_bar"
			fm.MkEmpty(pkg)
			Eventually(startGinkgo(fm.PathTo(pkg), "bootstrap")).Should(gexec.Exit(0))
		})

		Context("with no arguments", func() {
			It("should generate a test file named after the package", func() {
				session := startGinkgo(fm.PathTo(pkg), "generate")
				Eventually(session).Should(gexec.Exit(0))
				output := session.Out.Contents()

				Ω(output).Should(ContainSubstring("foo_bar_test.go"))

				By("having the correct content")
				content := fm.ContentOf(pkg, "foo_bar_test.go")
				Ω(content).Should(ContainSubstring("package foo_bar_test"))
				Ω(content).Should(ContainSubstring(`var _ = Describe("FooBar", func() {`))
				Ω(content).Should(ContainSubstring("\t" + `. "github.com/onsi/ginkgo/v2"`))
				Ω(content).Should(ContainSubstring("\t" + `. "github.com/onsi/gomega"`))

				By("compiling correctly (we append to the file to make sure gomega is used)")
				fm.WriteFile(pkg, "foo_bar.go", "package foo_bar\nvar TRUE=true\n")
				fm.AppendToFile(pkg, "foo_bar_test.go", strings.Join([]string{``,
					`var _ = It("works", func() {`,
					`    Expect(foo_bar.TRUE).To(BeTrue())`,
					`})`,
				}, "\n"))
				Eventually(startGinkgo(fm.PathTo(pkg))).Should(gexec.Exit(0))

				By("refusing to overwrite the file if generate is called again")
				session = startGinkgo(fm.PathTo(pkg), "generate")
				Eventually(session).Should(gexec.Exit(1))
				output = session.Err.Contents()

				Ω(output).Should(ContainSubstring("foo_bar_test.go"))
				Ω(output).Should(ContainSubstring("already exists"))
			})
		})

		Context("when working out the import path from go.mod", func() {
			generatedImport := func(dir string) string {
				GinkgoHelper()
				Eventually(startGinkgo(fm.PathTo(dir), "generate", "calc")).Should(gexec.Exit(0))
				return fm.ContentOf(dir, "calc_test.go")
			}

			It("finds a module line that comes after a long header", func() {
				fm.MkEmpty(filepath.Join("licensed", "calc"))
				header := strings.Repeat("// This file is licensed under some terms.\n", 10)
				fm.WriteFile("licensed", "go.mod", header+"module example.com/licensed\n\ngo 1.25.0\n")

				Ω(generatedImport(filepath.Join("licensed", "calc"))).Should(ContainSubstring("\t" + `"example.com/licensed/calc"`))
			})

			It("keeps the whole of a long module path", func() {
				modulePath := "example.com/" + strings.Repeat("long/", 30) + "path"
				fm.MkEmpty(filepath.Join("long", "calc"))
				fm.WriteFile("long", "go.mod", "module "+modulePath+"\n\ngo 1.25.0\n")

				Ω(generatedImport(filepath.Join("long", "calc"))).Should(ContainSubstring("\t" + `"` + modulePath + `/calc"`))
			})

			It("handles a module line with nothing after it", func() {
				fm.MkEmpty(filepath.Join("short", "calc"))
				fm.WriteFile("short", "go.mod", "module example.com/short")

				Ω(generatedImport(filepath.Join("short", "calc"))).Should(ContainSubstring("\t" + `"example.com/short/calc"`))
			})

			It("only strips the module root from the start of the path", func() {
				root := fm.AbsPathTo("nested")
				repeated := strings.TrimPrefix(root, filepath.VolumeName(root))
				dir := filepath.Join("nested", repeated, "calc")
				fm.MkEmpty(dir)
				fm.WriteFile("nested", "go.mod", "module example.com/nested\n\ngo 1.25.0\n")

				Ω(generatedImport(dir)).Should(ContainSubstring("\t" + `"example.com/nested` + filepath.ToSlash(repeated) + `/calc"`))
			})
		})

		Context("with template argument", func() {
			It("should generate a test file using a template", func() {
				fm.WriteFile(pkg, ".generate", `package {{.Package}}
				import (
					{{.GinkgoImport}}
					{{.GomegaImport}}

					{{if .ImportPackage}}"{{.PackageImportPath}}"{{end}}
				)

				var _ = Describe("{{.Subject}}", func() {
					// This is a {{.Package}} test
				})`)
				session := startGinkgo(fm.PathTo(pkg), "generate", "--template", ".generate")
				Eventually(session).Should(gexec.Exit(0))
				output := session.Out.Contents()

				Ω(output).Should(ContainSubstring("foo_bar_test.go"))

				content := fm.ContentOf(pkg, "foo_bar_test.go")
				Ω(content).Should(ContainSubstring("package foo_bar_test"))
				Ω(content).Should(ContainSubstring(`. "github.com/onsi/ginkgo/v2"`))
				Ω(content).Should(ContainSubstring(`. "github.com/onsi/gomega"`))
				Ω(content).Should(ContainSubstring(`/foo_bar"`))
				Ω(content).Should(ContainSubstring("// This is a foo_bar_test test"))
			})

			It("should generate a test file using a template that contains functions", func() {
				fm.WriteFile(pkg, ".generate", `package {{.Package}}
				import (
					{{.GinkgoImport}}
					{{.GomegaImport}}

					{{if .ImportPackage}}"{{.PackageImportPath}}"{{end}}
				)

				var _ = Describe("{{.Subject}}", func() {
					// This is a {{.Package | repeat 3 }} test
				})`)
				session := startGinkgo(fm.PathTo(pkg), "generate", "--template", ".generate")
				Eventually(session).Should(gexec.Exit(0))
				output := session.Out.Contents()

				Ω(output).Should(ContainSubstring("foo_bar_test.go"))

				content := fm.ContentOf(pkg, "foo_bar_test.go")
				Ω(content).Should(ContainSubstring("package foo_bar_test"))
				Ω(content).Should(ContainSubstring(`. "github.com/onsi/ginkgo/v2"`))
				Ω(content).Should(ContainSubstring(`. "github.com/onsi/gomega"`))
				Ω(content).Should(ContainSubstring(`/foo_bar"`))
				Ω(content).Should(ContainSubstring("// This is a foo_bar_testfoo_bar_testfoo_bar_test test"))
			})

			It("should generate a test file using a template and custom data when told to", func() {
				fm.WriteFile(pkg, ".generate", `package {{.Package}}
				import (
					{{.GinkgoImport}}
					{{.GomegaImport}}

					{{if .ImportPackage}}"{{.PackageImportPath}}"{{end}}
				)

				var _ = Describe("{{.Subject}}", Label("{{.CustomData.label}}"), func() {
					// This is a {{.Package | repeat 3 }} test
				})`)
				fm.WriteFile(pkg, "custom_spec.json", `{"label": "integration"}`)
				session := startGinkgo(fm.PathTo(pkg), "generate", "--template", ".generate", "--template-data", "custom_spec.json")
				Eventually(session).Should(gexec.Exit(0))
				output := session.Out.Contents()

				Ω(output).Should(ContainSubstring("foo_bar_test.go"))

				content := fm.ContentOf(pkg, "foo_bar_test.go")
				Ω(content).Should(ContainSubstring("package foo_bar_test"))
				Ω(content).Should(ContainSubstring(`. "github.com/onsi/ginkgo/v2"`))
				Ω(content).Should(ContainSubstring(`. "github.com/onsi/gomega"`))
				Ω(content).Should(ContainSubstring(`/foo_bar"`))
				Ω(content).Should(ContainSubstring("// This is a foo_bar_testfoo_bar_testfoo_bar_test test"))
				Ω(content).Should(ContainSubstring(`Label("integration")`))
			})

			It("should fail to render a test file using a template and custom template data when accessing a missing key", func() {
				fm.WriteFile(pkg, ".generate", `package {{.Package}}
				import (
					{{.GinkgoImport}}
					{{.GomegaImport}}

					{{if .ImportPackage}}"{{.PackageImportPath}}"{{end}}
				)

				var _ = Describe("{{.Subject}}", Label("{{.CustomData.component}}"), func() {
					// This is a {{.Package | repeat 3 }} test
				})`)
				fm.WriteFile(pkg, "custom.json", `{"label": "integration"}`)
				session := startGinkgo(fm.PathTo(pkg), "generate", "--template", ".generate", "--template-data", "custom.json")
				Eventually(session).Should(gexec.Exit(1))
				output := string(session.Err.Contents())

				Ω(output).Should(ContainSubstring(`executing "spec" at <.CustomData.component>: map has no entry for key "component"`))

			})

			It("should fail to render a test file using a template and custom template data when data is invalid JSON", func() {
				fm.WriteFile(pkg, ".generate", `package {{.Package}}
				import (
					{{.GinkgoImport}}
					{{.GomegaImport}}

					{{if .ImportPackage}}"{{.PackageImportPath}}"{{end}}
				)

				var _ = Describe("{{.Subject}}", Label("{{.CustomData.label}}"), func() {
					// This is a {{.Package | repeat 3 }} test
				})`)
				fm.WriteFile(pkg, "custom.json", `{'label': 'integration']`)
				session := startGinkgo(fm.PathTo(pkg), "generate", "--template", ".generate", "--template-data", "custom.json")
				Eventually(session).Should(gexec.Exit(1))
				output := string(session.Err.Contents())

				Ω(output).Should(ContainSubstring(`Invalid JSON object in custom data file.`))

			})

		})

		Context("with an argument of the form: foo", func() {
			It("should generate a test file named after the argument", func() {
				session := startGinkgo(fm.PathTo(pkg), "generate", "baz_buzz")
				Eventually(session).Should(gexec.Exit(0))
				output := session.Out.Contents()

				Ω(output).Should(ContainSubstring("baz_buzz_test.go"))

				content := fm.ContentOf(pkg, "baz_buzz_test.go")
				Ω(content).Should(ContainSubstring("package foo_bar_test"))
				Ω(content).Should(ContainSubstring(`var _ = Describe("BazBuzz", func() {`))
			})
		})

		Context("with an argument of the form: foo.go", func() {
			It("should generate a test file named after the argument", func() {
				session := startGinkgo(fm.PathTo(pkg), "generate", "baz_buzz.go")
				Eventually(session).Should(gexec.Exit(0))
				output := session.Out.Contents()

				Ω(output).Should(ContainSubstring("baz_buzz_test.go"))

				content := fm.ContentOf(pkg, "baz_buzz_test.go")
				Ω(content).Should(ContainSubstring("package foo_bar_test"))
				Ω(content).Should(ContainSubstring(`var _ = Describe("BazBuzz", func() {`))

			})
		})

		Context("with an argument of the form: foo_test", func() {
			It("should generate a test file named after the argument", func() {
				session := startGinkgo(fm.PathTo(pkg), "generate", "baz_buzz_test")
				Eventually(session).Should(gexec.Exit(0))
				output := session.Out.Contents()

				Ω(output).Should(ContainSubstring("baz_buzz_test.go"))

				content := fm.ContentOf(pkg, "baz_buzz_test.go")
				Ω(content).Should(ContainSubstring("package foo_bar_test"))
				Ω(content).Should(ContainSubstring(`var _ = Describe("BazBuzz", func() {`))
			})
		})

		Context("with an argument of the form: foo-test", func() {
			It("should generate a test file named after the argument", func() {
				session := startGinkgo(fm.PathTo(pkg), "generate", "baz-buzz-test")
				Eventually(session).Should(gexec.Exit(0))
				output := session.Out.Contents()

				Ω(output).Should(ContainSubstring("baz_buzz_test.go"))

				content := fm.ContentOf(pkg, "baz_buzz_test.go")
				Ω(content).Should(ContainSubstring("package foo_bar_test"))
				Ω(content).Should(ContainSubstring(`var _ = Describe("BazBuzz", func() {`))
			})
		})

		Context("with an argument of the form: foo_test.go", func() {
			It("should generate a test file named after the argument", func() {
				session := startGinkgo(fm.PathTo(pkg), "generate", "baz_buzz_test.go")
				Eventually(session).Should(gexec.Exit(0))
				output := session.Out.Contents()

				Ω(output).Should(ContainSubstring("baz_buzz_test.go"))

				content := fm.ContentOf(pkg, "baz_buzz_test.go")
				Ω(content).Should(ContainSubstring("package foo_bar_test"))
				Ω(content).Should(ContainSubstring(`var _ = Describe("BazBuzz", func() {`))
			})
		})

		DescribeTable("with an argument that contains _test or .go before its end",
			func(argument string, expectedFile string, expectedDescribe string) {
				session := startGinkgo(fm.PathTo(pkg), "generate", argument)
				Eventually(session).Should(gexec.Exit(0))
				Ω(session.Out.Contents()).Should(ContainSubstring(expectedFile))

				content := fm.ContentOf(pkg, expectedFile)
				Ω(content).Should(ContainSubstring(`var _ = Describe("` + expectedDescribe + `", func() {`))
			},
			Entry("load_tester.go", "load_tester.go", "load_tester_test.go", "LoadTester"),
			Entry("load_tester_test.go", "load_tester_test.go", "load_tester_test.go", "LoadTester"),
			Entry("load-testing", "load-testing", "load_testing_test.go", "LoadTesting"),
			Entry("api.google.go", "api.google.go", "api.google_test.go", "Api.Google"),
		)

		DescribeTable("with build tags",
			func(tags string, expectedConstraint string) {
				session := startGinkgo(fm.PathTo(pkg), "generate", "--tags", tags, "baz")
				Eventually(session).Should(gexec.Exit(0))
				Ω(fm.ContentOf(pkg, "baz_test.go")).Should(HavePrefix("//go:build " + expectedConstraint + "\n\npackage foo_bar_test"))
			},
			Entry("a single tag", "e2e", "e2e"),
			Entry("a comma-separated list", "e2e,!unit", "e2e && !unit"),
			Entry("a comma-separated list with spaces", "e2e, linux, !unit", "e2e && linux && !unit"),
			Entry("an expression", "(e2e || linux) && !unit", "(e2e || linux) && !unit"),
		)

		Context("with multiple arguments", func() {
			It("should generate a test file named after the argument", func() {
				session := startGinkgo(fm.PathTo(pkg), "generate", "baz", "buzz")
				Eventually(session).Should(gexec.Exit(0))
				output := session.Out.Contents()

				Ω(output).Should(ContainSubstring("baz_test.go"))
				Ω(output).Should(ContainSubstring("buzz_test.go"))

				content := fm.ContentOf(pkg, "baz_test.go")
				Ω(content).Should(ContainSubstring("package foo_bar_test"))
				Ω(content).Should(ContainSubstring(`var _ = Describe("Baz", func() {`))

				content = fm.ContentOf(pkg, "buzz_test.go")
				Ω(content).Should(ContainSubstring("package foo_bar_test"))
				Ω(content).Should(ContainSubstring(`var _ = Describe("Buzz", func() {`))
			})
		})

		Context("with nodot", func() {
			It("should not import ginkgo or gomega", func() {
				session := startGinkgo(fm.PathTo(pkg), "generate", "--nodot")
				Eventually(session).Should(gexec.Exit(0))
				output := session.Out.Contents()

				Ω(output).Should(ContainSubstring("foo_bar_test.go"))

				content := fm.ContentOf(pkg, "foo_bar_test.go")
				Ω(content).Should(ContainSubstring("package foo_bar_test"))
				Ω(content).ShouldNot(ContainSubstring("\t" + `. "github.com/onsi/ginkgo/v2"`))
				Ω(content).ShouldNot(ContainSubstring("\t" + `. "github.com/onsi/gomega"`))
				Ω(content).Should(ContainSubstring("\t" + `"github.com/onsi/ginkgo/v2"`))
				Ω(content).Should(ContainSubstring("\t" + `"github.com/onsi/gomega"`))

				By("compiling correctly (we append to the file to make sure gomega is used)")
				fm.WriteFile(pkg, "foo_bar.go", "package foo_bar\nvar TRUE=true\n")
				fm.AppendToFile(pkg, "foo_bar_test.go", strings.Join([]string{``,
					`var _ = ginkgo.It("works", func() {`,
					`    gomega.Expect(foo_bar.TRUE).To(gomega.BeTrue())`,
					`})`,
				}, "\n"))
				Eventually(startGinkgo(fm.PathTo(pkg))).Should(gexec.Exit(0))
			})
		})
	})

	Describe("ginkgo bootstrap/generate", func() {
		var pkg string
		BeforeEach(func() {
			pkg = "some-crazy-thing"
			fm.MkEmpty(pkg)
		})

		Context("when the working directory is empty", func() {
			It("generates correctly named bootstrap and generate files with a package name derived from the directory", func() {
				session := startGinkgo(fm.PathTo(pkg), "bootstrap")
				Eventually(session).Should(gexec.Exit(0))

				content := fm.ContentOf(pkg, "some_crazy_thing_suite_test.go")
				Ω(content).Should(ContainSubstring("package some_crazy_thing_test"))
				Ω(content).Should(ContainSubstring("SomeCrazyThing Suite"))

				session = startGinkgo(fm.PathTo(pkg), "generate")
				Eventually(session).Should(gexec.Exit(0))

				content = fm.ContentOf(pkg, "some_crazy_thing_test.go")
				Ω(content).Should(ContainSubstring("package some_crazy_thing_test"))
				Ω(content).Should(ContainSubstring("SomeCrazyThing"))
			})
		})

		Context("when the working directory contains a file with a package name", func() {
			BeforeEach(func() {
				fm.WriteFile(pkg, "foo.go", "package main\n\nfunc main() {}")
			})

			It("generates correctly named bootstrap and generate files with the package name", func() {
				session := startGinkgo(fm.PathTo(pkg), "bootstrap")
				Eventually(session).Should(gexec.Exit(0))

				content := fm.ContentOf(pkg, "some_crazy_thing_suite_test.go")
				Ω(content).Should(ContainSubstring("package main_test"))
				Ω(content).Should(ContainSubstring("SomeCrazyThing Suite"))

				session = startGinkgo(fm.PathTo(pkg), "generate")
				Eventually(session).Should(gexec.Exit(0))

				content = fm.ContentOf(pkg, "some_crazy_thing_test.go")
				Ω(content).Should(ContainSubstring("package main_test"))
				Ω(content).Should(ContainSubstring("SomeCrazyThing"))
			})
		})
	})

	Describe("Go module and ginkgo bootstrap/generate", func() {
		var (
			pkg         string
			savedGoPath string
		)

		BeforeEach(func() {
			pkg = "myamazingmodule"
			fm.MkEmpty(pkg)
			fm.WriteFile(pkg, "go.mod", "module fake.com/me/myamazingmodule\n")
			savedGoPath = os.Getenv("GOPATH")
			Expect(os.Setenv("GOPATH", "")).To(Succeed())
			Expect(os.Setenv("GO111MODULE", "on")).To(Succeed()) // needed pre-Go 1.13
		})

		AfterEach(func() {
			Expect(os.Setenv("GOPATH", savedGoPath)).To(Succeed())
			Expect(os.Setenv("GO111MODULE", "")).To(Succeed())
		})

		It("generates correctly named bootstrap and generate files with the module name", func() {
			session := startGinkgo(fm.PathTo(pkg), "bootstrap")
			Eventually(session).Should(gexec.Exit(0))

			content := fm.ContentOf(pkg, "myamazingmodule_suite_test.go")
			Expect(content).To(ContainSubstring("package myamazingmodule_test"), string(content))
			Expect(content).To(ContainSubstring("Myamazingmodule Suite"), string(content))

			session = startGinkgo(fm.PathTo(pkg), "generate")
			Eventually(session).Should(gexec.Exit(0))

			content = fm.ContentOf(pkg, "myamazingmodule_test.go")
			Expect(content).To(ContainSubstring("package myamazingmodule_test"), string(content))
			Expect(content).To(ContainSubstring("fake.com/me/myamazingmodule"), string(content))
			Expect(content).To(ContainSubstring("Myamazingmodule"), string(content))
		})
	})

	Describe("a template that fails", func() {
		var pkg string

		BeforeEach(func() {
			pkg = "foo"
			fm.MkEmpty(pkg)
			fm.WriteFile(pkg, ".good", "package {{.Package}}\n\n// from the good template\n")
		})

		DescribeTable("leaves no test file behind, so the next run can succeed",
			func(command, generatedFile, brokenTemplate string) {
				fm.WriteFile(pkg, ".broken", brokenTemplate)

				session := startGinkgo(fm.PathTo(pkg), command, "--template", ".broken")
				Eventually(session).Should(gexec.Exit(1))
				Ω(fm.ListDir(pkg)).ShouldNot(ContainElement(generatedFile))

				session = startGinkgo(fm.PathTo(pkg), command, "--template", ".good")
				Eventually(session).Should(gexec.Exit(0))
				Ω(fm.ContentOf(pkg, generatedFile)).Should(ContainSubstring("// from the good template"))
			},
			Entry("bootstrap that does not parse", "bootstrap", "foo_suite_test.go", "package {{.Package"),
			Entry("bootstrap that does not render", "bootstrap", "foo_suite_test.go", "package {{.Package}}\n// {{.CustomData.missing}}"),
			Entry("generate that does not parse", "generate", "foo_test.go", "package {{.Package"),
			Entry("generate that does not render", "generate", "foo_test.go", "package {{.Package}}\n// {{.CustomData.missing}}"),
		)
	})

	Describe("default templates in the module root", func() {
		var module, workingDir string

		writeDefaultTemplate := func(name, content string) {
			fm.MkEmpty(filepath.Join(module, ".ginkgo"))
			fm.WriteFile(filepath.Join(module, ".ginkgo"), name, content)
		}

		BeforeEach(func() {
			module = "defaults"
			workingDir = module
			fm.MkEmpty(filepath.Join(module, "nested", "deeper"))
			fm.WriteFile(module, "go.mod", "module fake.com/me/defaults\n")
		})

		DescribeTable("uses the default template and says so",
			func(command, templateName, generatedFile string) {
				writeDefaultTemplate(templateName, "package {{.Package}}\n\n// from the default "+command+" template\n")

				session := startGinkgo(fm.PathTo(workingDir), command)
				Eventually(session).Should(gexec.Exit(0))

				Ω(string(session.Out.Contents())).Should(ContainSubstring("Using template .ginkgo/" + templateName + " from the module root"))
				content := fm.ContentOf(workingDir, generatedFile)
				Ω(content).Should(ContainSubstring("package defaults_test"))
				Ω(content).Should(ContainSubstring("// from the default " + command + " template"))
				Ω(content).ShouldNot(ContainSubstring("RunSpecs"))
			},
			Entry("bootstrap", "bootstrap", "bootstrap.tmpl", "defaults_suite_test.go"),
			Entry("generate", "generate", "generate.tmpl", "defaults_test.go"),
		)

		DescribeTable("finds the default template from a subdirectory of the module",
			func(command, templateName, generatedFile string) {
				writeDefaultTemplate(templateName, "package {{.Package}}\n\n// from the default "+command+" template\n")

				session := startGinkgo(fm.PathTo(module, "nested", "deeper"), command)
				Eventually(session).Should(gexec.Exit(0))

				Ω(string(session.Out.Contents())).Should(ContainSubstring("Using template .ginkgo/" + templateName + " from the module root"))
				Ω(fm.ContentOf(filepath.Join(module, "nested", "deeper"), generatedFile)).Should(ContainSubstring("// from the default " + command + " template"))
			},
			Entry("bootstrap", "bootstrap", "bootstrap.tmpl", "deeper_suite_test.go"),
			Entry("generate", "generate", "generate.tmpl", "deeper_test.go"),
		)

		DescribeTable("lets --template override the default template",
			func(command, templateName, generatedFile string) {
				writeDefaultTemplate(templateName, "package {{.Package}}\n\n// from the default "+command+" template\n")
				fm.WriteFile(workingDir, ".custom", "package {{.Package}}\n\n// from the custom "+command+" template\n")

				session := startGinkgo(fm.PathTo(workingDir), command, "--template", ".custom")
				Eventually(session).Should(gexec.Exit(0))

				Ω(string(session.Out.Contents())).ShouldNot(ContainSubstring("Using template"))
				content := fm.ContentOf(workingDir, generatedFile)
				Ω(content).Should(ContainSubstring("// from the custom " + command + " template"))
				Ω(content).ShouldNot(ContainSubstring("// from the default"))
			},
			Entry("bootstrap", "bootstrap", "bootstrap.tmpl", "defaults_suite_test.go"),
			Entry("generate", "generate", "generate.tmpl", "defaults_test.go"),
		)

		DescribeTable("renders the default template with --template-data",
			func(command, templateName, generatedFile string) {
				writeDefaultTemplate(templateName, "package {{.Package}}\n\n// component: {{.CustomData.component}}\n")
				fm.WriteFile(workingDir, "custom.json", `{"component": "gadget"}`)

				session := startGinkgo(fm.PathTo(workingDir), command, "--template-data", "custom.json")
				Eventually(session).Should(gexec.Exit(0))

				Ω(fm.ContentOf(workingDir, generatedFile)).Should(ContainSubstring("// component: gadget"))
			},
			Entry("bootstrap", "bootstrap", "bootstrap.tmpl", "defaults_suite_test.go"),
			Entry("generate", "generate", "generate.tmpl", "defaults_test.go"),
		)

		DescribeTable("generates the built-in file when the module has no default template",
			func(command, generatedFile, builtInContent string) {
				session := startGinkgo(fm.PathTo(workingDir), command)
				Eventually(session).Should(gexec.Exit(0))

				Ω(string(session.Out.Contents())).ShouldNot(ContainSubstring("Using template"))
				Ω(fm.ContentOf(workingDir, generatedFile)).Should(ContainSubstring(builtInContent))
			},
			Entry("bootstrap", "bootstrap", "defaults_suite_test.go", "RunSpecs"),
			Entry("generate", "generate", "defaults_test.go", `var _ = Describe("Defaults"`),
		)

		DescribeTable("fails and names the file when the default template is broken",
			func(command, templateName, content, problem string) {
				writeDefaultTemplate(templateName, content)

				session := startGinkgo(fm.PathTo(workingDir), command)
				Eventually(session).Should(gexec.Exit(1))

				output := string(session.Err.Contents())
				Ω(output).Should(ContainSubstring(filepath.Join(".ginkgo", templateName)))
				Ω(output).Should(ContainSubstring(problem))
			},
			Entry("bootstrap that does not parse", "bootstrap", "bootstrap.tmpl", "package {{.Package", "Failed to parse"),
			Entry("generate that does not parse", "generate", "generate.tmpl", "package {{.Package", "Failed to parse"),
			Entry("bootstrap that does not render", "bootstrap", "bootstrap.tmpl", "package {{.Package}}\n// {{.CustomData.missing}}", "Failed to render"),
			Entry("generate that does not render", "generate", "generate.tmpl", "package {{.Package}}\n// {{.CustomData.missing}}", "Failed to render"),
		)
	})

	Describe("ginkgo unfocus", func() {
		It("should unfocus tests", Label("slow"), func() {
			fm.MountFixture("focused")

			session := startGinkgo(fm.PathTo("focused"), "--no-color", "-r")
			Eventually(session).Should(gexec.Exit(types.GINKGO_FOCUS_EXIT_CODE))
			output := session.Out.Contents()

			Ω(string(output)).Should(ContainSubstring("Detected Programmatic Focus"))

			session = startGinkgo(fm.PathTo("focused"), "unfocus")
			Eventually(session).Should(gexec.Exit(0))
			output = session.Out.Contents()
			Ω(string(output)).ShouldNot(ContainSubstring("expected 'package'"))

			session = startGinkgo(fm.PathTo("focused"), "--no-color", "-r")
			Eventually(session).Should(gexec.Exit(0))
			output = session.Out.Contents()
			Ω(string(output)).Should(ContainSubstring("Ginkgo ran 2 suites"))
			Ω(string(output)).Should(ContainSubstring("Test Suite Passed"))
			Ω(string(output)).ShouldNot(ContainSubstring("Detected Programmatic Focus"))

			original := fm.ContentOfFixture("focused", "README.md")
			updated := fm.ContentOf("focused", "README.md")
			Ω(original).Should(Equal(updated))
		})

		It("should only remove Focus decorators, wherever they are in the arguments and however Ginkgo is imported", func() {
			fm.MountFixture("unfocus")

			session := startGinkgo(fm.PathTo("unfocus"), "--no-color")
			Eventually(session).Should(gexec.Exit(types.GINKGO_FOCUS_EXIT_CODE))
			Ω(string(session.Out.Contents())).Should(ContainSubstring("Ran 14 of 16 Specs"))

			session = startGinkgo(fm.PathTo("unfocus"), "unfocus")
			Eventually(session).Should(gexec.Exit(0))

			session = startGinkgo(fm.PathTo("unfocus"), "--no-color")
			Eventually(session).Should(gexec.Exit(0))
			output := string(session.Out.Contents())
			Ω(output).Should(ContainSubstring("Ran 16 of 16 Specs"))
			Ω(output).ShouldNot(ContainSubstring("Detected Programmatic Focus"))

			dotImport := fm.ContentOf("unfocus", "dot_import_fixture_test.go")
			Ω(dotImport).ShouldNot(ContainSubstring("Focus"))
			Ω(dotImport).ShouldNot(MatchRegexp(`\bF[A-Z]`))

			namedImport := fm.ContentOf("unfocus", "named_import_fixture_test.go")
			Ω(namedImport).ShouldNot(MatchRegexp(`(ginkgo|deco)\.Focus`))
			Ω(namedImport).ShouldNot(MatchRegexp(`(ginkgo|table)\.F[A-Z]`))

			By("leaving a field and a method named Focus alone")
			Ω(namedImport).Should(ContainSubstring("Focus bool"))
			Ω(namedImport).Should(ContainSubstring("func (page) Focus(selector string) string"))
			Ω(namedImport).Should(ContainSubstring("options{Focus: true}"))
			Ω(namedImport).Should(ContainSubstring(`(page{}).Focus("#name")`))
		})

		It("should remove repeated Focus decorators without leaving a stray comma", func() {
			fm.MountFixture("unfocus_scope")

			session := startGinkgo(fm.PathTo("unfocus_scope"), "--no-color")
			Eventually(session).Should(gexec.Exit(types.GINKGO_FOCUS_EXIT_CODE))
			Ω(string(session.Out.Contents())).Should(ContainSubstring("Ran 6 of 7 Specs"))

			session = startGinkgo(fm.PathTo("unfocus_scope"), "unfocus")
			Eventually(session).Should(gexec.Exit(0))

			session = startGinkgo(fm.PathTo("unfocus_scope"), "--no-color")
			Eventually(session).Should(gexec.Exit(0))
			output := string(session.Out.Contents())
			Ω(output).Should(ContainSubstring("Ran 7 of 7 Specs"))
			Ω(output).ShouldNot(ContainSubstring("Detected Programmatic Focus"))

			repeated := fm.ContentOf("unfocus_scope", "repeated_focus_fixture_test.go")
			Ω(repeated).Should(ContainSubstring(`It("twolast", func() {})`))
			Ω(repeated).Should(ContainSubstring(`It("threelast", func() {})`))
			Ω(repeated).Should(ContainSubstring(`It("twofirst", func() {})`))
			Ω(repeated).Should(ContainSubstring(`It("split", Label("a"), func() {})`))
			Ω(repeated).Should(ContainSubstring("It(\"ownlines\",\n\t\tfunc() {},\n\t)"))
			Ω(repeated).ShouldNot(MatchRegexp(`\bFocus\b`))

			By("leaving the file gofmt-clean")
			formatted, err := format.Source([]byte(repeated))
			Ω(err).ShouldNot(HaveOccurred())
			Ω(string(formatted)).Should(Equal(repeated))
		})

		DescribeTable("should leave Focus and FIt identifiers alone in a file that does not dot-import Ginkgo",
			func(file string, usage string) {
				fm.MountFixture("unfocus_scope")

				session := startGinkgo(fm.PathTo("unfocus_scope"), "unfocus")
				Eventually(session).Should(gexec.Exit(0))

				original := fm.ContentOfFixture("unfocus_scope", file)
				Ω(original).Should(ContainSubstring(usage))
				Ω(fm.ContentOf("unfocus_scope", file)).Should(Equal(original))
			},
			Entry("a file with no Ginkgo import", "plain/plain.go", "f(Focus)"),
			Entry("a file that dot-imports Ginkgo V1, which has no Focus", "plain/v1_dot_import.go", "f(1, Focus)"),
			Entry("a file that declares its own FIt", "ownf/own_f.go", `FIt("focused", 1)`),
		)

		It("should rename a bare FIt in a file that dot-imports Ginkgo V1", func() {
			fm.MountFixture("unfocus_scope")

			session := startGinkgo(fm.PathTo("unfocus_scope"), "unfocus")
			Eventually(session).Should(gexec.Exit(0))

			Ω(fm.ContentOfFixture("unfocus_scope", "plain/v1_focused_call.go")).Should(ContainSubstring(`FIt("focused"`))
			Ω(fm.ContentOf("unfocus_scope", "plain/v1_focused_call.go")).Should(ContainSubstring(`= It("focused"`))
		})

		It("should ignore the 'vendor' folder", func() {
			fm.MountFixture("focused_with_vendor")

			session := startGinkgo(fm.PathTo("focused_with_vendor"), "unfocus")
			Eventually(session).Should(gexec.Exit(0))

			session = startGinkgo(fm.PathTo("focused_with_vendor"), "--no-color")
			Eventually(session).Should(gexec.Exit(0))
			output := session.Out.Contents()
			Expect(string(output)).To(ContainSubstring("11 Passed"))
			Expect(string(output)).To(ContainSubstring("0 Skipped"))

			originalVendorPath := fm.PathToFixtureFile("focused_with_vendor", "vendor")
			updatedVendorPath := fm.PathTo("focused_with_vendor", "vendor")

			Expect(sameFolder(originalVendorPath, updatedVendorPath)).To(BeTrue())
		})
	})

	Describe("ginkgo version", func() {
		It("should print out the version info", func() {
			session := startGinkgo("", "version")
			Eventually(session).Should(gexec.Exit(0))
			output := session.Out.Contents()

			Ω(output).Should(MatchRegexp(`Ginkgo Version \d+\.\d+\.\d+`))
		})
	})

	Describe("ginkgo help", func() {
		It("should print out usage information", func() {
			session := startGinkgo("", "help")
			Eventually(session).Should(gexec.Exit(0))
			output := string(session.Out.Contents())

			Ω(output).Should(MatchRegexp(`Ginkgo Version \d+\.\d+\.\d+`))
			Ω(output).Should(ContainSubstring("watch"))
			Ω(output).Should(ContainSubstring("generate"))
			Ω(output).Should(ContainSubstring("run"))
		})

		It("should print out usage information for subcommands", func() {
			session := startGinkgo("", "help", "run")
			Eventually(session).Should(gexec.Exit(0))
			output := string(session.Out.Contents())

			Ω(output).Should(ContainSubstring("-succinct"))
			Ω(output).Should(ContainSubstring("-procs"))
		})

		DescribeTable("should refer to Go's help for sanitizer requirements", func(flag, sanitizer string) {
			cmd := ginkgoCommand("", "help", "build")
			cmd.Env = append(os.Environ(), "GINKGO_NO_COLOR=1")
			session := startFixture(cmd)
			Eventually(session).Should(gexec.Exit(0))
			output := strings.Join(strings.Fields(string(session.Out.Contents())), " ")

			Ω(output).Should(ContainSubstring("--" + flag + " enable interoperation with " + sanitizer + " sanitizer. See 'go help build' for supported platforms and requirements."))
		},
			Entry("address sanitizer", "asan", "address"),
			Entry("memory sanitizer", "msan", "memory"),
		)
	})
})
