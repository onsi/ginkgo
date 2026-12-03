package types_test

import (
	"fmt"
	"runtime"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
)

var _ = Describe("CodeLocation", func() {
	clWithSkip := func(skip int) types.CodeLocation {
		return types.NewCodeLocation(skip)
	}

	helperFunction := func() types.CodeLocation {
		GinkgoHelper()
		return types.NewCodeLocation(0)
	}

	Describe("Creating CodeLocations", func() {
		Context("when skip is 0", func() {
			It("returns the location at which types.NewCodeLocation was called", func() {
				_, fname, lnumber, _ := runtime.Caller(0)
				cl := types.NewCodeLocation(0)
				Ω(cl).Should(Equal(types.CodeLocation{
					FileName:   fname,
					LineNumber: lnumber + 1,
				}))
			})
		})

		Context("when skip is > 0", func() {
			It("returns the appropriate location from the stack", func() {
				_, fname, lnumber, _ := runtime.Caller(0)
				cl := clWithSkip(1)
				Ω(cl).Should(Equal(types.CodeLocation{
					FileName:   fname,
					LineNumber: lnumber + 1,
				}))

				_, fname, lnumber, _ = runtime.Caller(0)
				cl = func() types.CodeLocation {
					return clWithSkip(2)
				}() // this is the line that's expected
				Ω(cl).Should(Equal(types.CodeLocation{
					FileName:   fname,
					LineNumber: lnumber + 3,
				}))
			})
		})

		Describe("when a function has been marked as a helper", func() {
			It("does not include that function when generating a code location", func() {
				_, fname, lnumber, _ := runtime.Caller(0)
				cl := helperFunction()
				Ω(cl).Should(Equal(types.CodeLocation{
					FileName:   fname,
					LineNumber: lnumber + 1,
				}))

				_, fname, lnumber, _ = runtime.Caller(0)
				cl = func() types.CodeLocation {
					GinkgoHelper()
					return func() types.CodeLocation {
						types.MarkAsHelper()
						return helperFunction()
					}()
				}() // this is the line that's expected
				Ω(cl).Should(Equal(types.CodeLocation{
					FileName:   fname,
					LineNumber: lnumber + 7,
				}))
			})
		})
	})

	Describe("stringer behavior", func() {
		It("should stringify nicely", func() {
			_, fname, lnumber, _ := runtime.Caller(0)
			cl := types.NewCodeLocation(0)
			Ω(cl.String()).Should(Equal(fmt.Sprintf("%s:%d", fname, lnumber+1)))
		})
	})

	Describe("with a custom message", func() {
		It("emits the custom message", func() {
			cl := types.NewCustomCodeLocation("I'm right here.")
			Ω(cl.String()).Should(Equal("I'm right here."))
		})
	})

	Describe("Fetching the line from the file in question", func() {
		It("works", func() {
			cl := types.NewCodeLocation(0)
			cl.LineNumber = cl.LineNumber - 2
			Ω(cl.ContentsOfLine()).Should(Equal("\tDescribe(\"Fetching the line from the file in question\", func() {"))
		})

		It("returns empty string if the line is not found or is out of bounds", func() {
			cl := types.CodeLocation{
				FileName:   "foo.go",
				LineNumber: 0,
			}
			Ω(cl.ContentsOfLine()).Should(BeZero())

			cl = types.NewCodeLocation(0)
			cl.LineNumber = cl.LineNumber + 1000000
			Ω(cl.ContentsOfLine()).Should(BeZero())
		})
	})

	Describe("IsGinkgoFunction", func() {
		It("recognizes Ginkgo's packages by name, whatever follows the name", func() {
			for _, function := range []string{
				"github.com/onsi/ginkgo/v2.invokeFunction({0x1, 0x2}, {0x3, 0x1, 0x0?})",
				"github.com/onsi/ginkgo/v2/internal.(*Suite).runNode.func3()",
				"created by github.com/onsi/ginkgo/v2/internal.(*Suite).runNode in goroutine 36",
			} {
				Ω(types.IsGinkgoFunction(function)).Should(BeTrue(), function)
			}
		})

		It("does not recognize other packages, even ones named like Ginkgo's", func() {
			for _, function := range []string{
				"example.com/app.init.func1(0x1)",
				"example.com/ginkgo/v2.Helper()",
				"github.com/onsi/ginkgo-extras.Helper()",
				"github.com/onsi/gomega.Expect(...)",
				"reflect.Value.Call({0x1, 0x2, 0x3})",
			} {
				Ω(types.IsGinkgoFunction(function)).Should(BeFalse(), function)
			}
		})
	})

	Describe("PruneStack", func() {
		It("removes Ginkgo's frames by function name and, for legacy-layout paths, the /pkg/testing/ and /pkg/runtime/ frames", func() {
			// The /pkg/ paths are the legacy GOROOT layout; current Go has no /pkg/ in them.
			input := `goroutine 29 [running]:
runtime/debug.Stack()
	/usr/goroot/src/runtime/debug/stack.go:26 +0x5e
github.com/onsi/ginkgo/v2/types.NewCodeLocationWithStackTrace(0x1)
	/Users/whoever/renamed/types/code_location.go:120 +0x40
github.com/onsi/ginkgo/v2/internal.(*Suite).runNode(0x14000123456, {0x1}, 0x2)
	/Users/whoever/renamed/internal/suite.go:900 +0x1c4
github.com/onsi/ginkgo/v2/internal_test.TestHelper(0x1)
	/Users/whoever/renamed/internal/helper_test.go:10 +0x20
github.com/onsi/ginkgo/v2.It({0x1}, {0x2, 0x3, 0x4})
	/Users/whoever/renamed/core_dsl.go:50 +0x30
mycode.Oops(0x1)
	/usr/goroot/src/strings/oops.go:10 +0x44
mycode.MyCode(0x1)
	/home/u/ginkgo/myapp/code.go:10 +0x44
mycode_test.MyCodeTest(0x1)
	/home/u/ginkgo/myapp/code_test.go:10 +0x44
github.com/example/vendored/vendor/github.com/onsi/ginkgo/v2/internal.(*Suite).Run(0x1)
	/Users/whoever/gospace/src/github.com/example/vendored/vendor/github.com/onsi/ginkgo/v2/internal/suite.go:20 +0x44
mycode_test.TestFoo(0x1)
	/Users/whoever/gospace/src/mycode/code_suite_test.go:12 +0x44
testing.tRunner(0x1, 0x2)
	/usr/goroot/pkg/testing/testing.go:12 +0x37
runtime.goexit()
	/usr/goroot/pkg/runtime/asm_arm64.s:12 +0x1
created by github.com/onsi/ginkgo/v2/internal.(*Suite).runNode in goroutine 7
	/Users/whoever/renamed/internal/suite.go:910 +0x80
`
			prunedStack := types.PruneStack(input, 1)
			Ω(prunedStack).Should(Equal(`mycode.Oops(0x1)
	/usr/goroot/src/strings/oops.go:10 +0x44
mycode.MyCode(0x1)
	/home/u/ginkgo/myapp/code.go:10 +0x44
mycode_test.MyCodeTest(0x1)
	/home/u/ginkgo/myapp/code_test.go:10 +0x44
mycode_test.TestFoo(0x1)
	/Users/whoever/gospace/src/mycode/code_suite_test.go:12 +0x44`))
		})

		It("prunes Ginkgo's frames whatever the directory holding Ginkgo's source is called", func() {
			input := `goroutine 1 [running]:
runtime/debug.Stack()
	/usr/goroot/src/runtime/debug/stack.go:26 +0x5e
github.com/onsi/ginkgo/v2/internal.(*Suite).runNode(0x14000123456, 0x2)
	/Users/whoever/renamed/internal/suite.go:900 +0x1c4
mycode.MyCode(0x1)
	/Users/whoever/gospace/src/mycode/code.go:10 +0x44`
			Ω(types.PruneStack(input, 0)).Should(Equal("mycode.MyCode(0x1)\n\t/Users/whoever/gospace/src/mycode/code.go:10 +0x44"))
		})

		It("keeps user frames whose files live under a directory named ginkgo", func() {
			input := `goroutine 1 [running]:
runtime/debug.Stack()
	/usr/goroot/src/runtime/debug/stack.go:26 +0x5e
mycode.MyCode(0x1)
	/home/u/ginkgo/myapp/code.go:10 +0x44`
			Ω(types.PruneStack(input, 0)).Should(Equal("mycode.MyCode(0x1)\n\t/home/u/ginkgo/myapp/code.go:10 +0x44"))
		})

		It("prunes root-package and goroutine-creation frames", func() {
			input := `goroutine 1 [running]:
runtime/debug.Stack()
	/usr/goroot/src/runtime/debug/stack.go:26 +0x5e
github.com/onsi/ginkgo/v2.It({0x1}, {0x2})
	/Users/whoever/renamed/core_dsl.go:50 +0x30
mycode.MyCode(0x1)
	/Users/whoever/gospace/src/mycode/code.go:10 +0x44
created by github.com/onsi/ginkgo/v2/internal.(*Suite).runNode in goroutine 7
	/Users/whoever/renamed/internal/suite.go:910 +0x80`
			Ω(types.PruneStack(input, 0)).Should(Equal("mycode.MyCode(0x1)\n\t/Users/whoever/gospace/src/mycode/code.go:10 +0x44"))
		})

		It("keeps testing frames in the current GOROOT layout", func() {
			input := `goroutine 1 [running]:
runtime/debug.Stack()
	/usr/goroot/src/runtime/debug/stack.go:26 +0x5e
testing.tRunner(0x1, 0x2)
	/usr/goroot/src/testing/testing.go:1934 +0x37`
			Ω(types.PruneStack(input, 0)).Should(Equal("testing.tRunner(0x1, 0x2)\n\t/usr/goroot/src/testing/testing.go:1934 +0x37"))
		})

		It("keeps pairing frames after a frames-elided line", func() {
			input := `goroutine 1 [running]:
runtime/debug.Stack()
	/usr/goroot/src/runtime/debug/stack.go:26 +0x5e
mycode.Recurse(0x1)
	/Users/whoever/gospace/src/mycode/code.go:10 +0x44
...150 frames elided...
github.com/onsi/ginkgo/v2/internal.(*Suite).runNode.func3()
	/Users/whoever/renamed/internal/suite.go:900 +0x1c4
mycode.MyCode(0x1)
	/Users/whoever/gospace/src/mycode/code.go:20 +0x44
created by github.com/onsi/ginkgo/v2/internal.(*Suite).runNode in goroutine 7
	/Users/whoever/renamed/internal/suite.go:910 +0x80
`
			Ω(types.PruneStack(input, 0)).Should(Equal(`mycode.Recurse(0x1)
	/Users/whoever/gospace/src/mycode/code.go:10 +0x44
...150 frames elided...
mycode.MyCode(0x1)
	/Users/whoever/gospace/src/mycode/code.go:20 +0x44`))
		})

		It("prunes frames from the root _test package", func() {
			input := `goroutine 1 [running]:
runtime/debug.Stack()
	/usr/goroot/src/runtime/debug/stack.go:26 +0x5e
github.com/onsi/ginkgo/v2_test.TestX(0x1)
	/Users/whoever/renamed/x_test.go:5 +0x30`
			Ω(types.PruneStack(input, 0)).Should(Equal(""))
		})
	})
})
