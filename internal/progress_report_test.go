package internal_test

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/internal"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
)

func recurseThenCapture(depth int, capture func()) int {
	if depth == 0 {
		capture()
		return 0
	}
	return recurseThenCapture(depth-1, capture) + 1
}

func allGoroutinesStack() []byte {
	for size := 64 * 1024; ; size *= 2 {
		stack := make([]byte, size)
		if n := runtime.Stack(stack, true); n < size {
			return stack[:n]
		}
	}
}

func currentGoroutineID() uint64 {
	buf := make([]byte, 64)
	buf = buf[:runtime.Stack(buf, false)]
	var id uint64
	fmt.Sscanf(string(buf), "goroutine %d ", &id)
	return id
}

var _ = Describe("ParseGoroutines", func() {
	It("parses a goroutine dump from the runtime", func() {
		goroutines, err := internal.ParseGoroutines(allGoroutinesStack())
		Ω(err).ShouldNot(HaveOccurred())
		Ω(goroutines).ShouldNot(BeEmpty())
		Ω(goroutines[0].State).Should(Equal("running"))
		Ω(goroutines[0].Stack).ShouldNot(BeEmpty())
	})

	It("parses the stack of a goroutine with so many frames that the runtime elides some", func() {
		var dump []byte
		var goroutineID uint64
		done := make(chan struct{})
		go func() {
			defer close(done)
			recurseThenCapture(300, func() {
				dump = allGoroutinesStack()
				goroutineID = currentGoroutineID()
			})
		}()
		<-done

		Ω(string(dump)).Should(MatchRegexp(`\.\.\.\d+ frames elided\.\.\.`))
		goroutines, err := internal.ParseGoroutines(dump)
		Ω(err).ShouldNot(HaveOccurred())

		var deep types.Goroutine
		for _, goroutine := range goroutines {
			if goroutine.ID == goroutineID {
				deep = goroutine
			}
		}
		Ω(deep.ID).Should(Equal(goroutineID))
		Ω(deep.State).Should(Equal("running"))

		recursiveFrames := 0
		for _, call := range deep.Stack {
			Ω(call.Function).ShouldNot(ContainSubstring("frames elided"))
			Ω(call.Filename).ShouldNot(BeEmpty())
			Ω(call.Line).ShouldNot(BeZero())
			if strings.Contains(call.Function, "recurseThenCapture") {
				recursiveFrames++
			}
		}
		Ω(recursiveFrames).Should(BeNumerically(">", 50))
		Ω(recursiveFrames).Should(BeNumerically("<", 300))
		Ω(deep.Stack[len(deep.Stack)-1].Function).Should(ContainSubstring("internal_test."))
		Ω(deep.Stack[len(deep.Stack)-1].Function).Should(ContainSubstring(" in goroutine "))
	})

	It("parses the headers, ancestors and elided frames of the other shapes the runtime prints", func() {
		dump := "goroutine 7 gp=0xc000102000 m=3 mp=0xc000100008 [chan receive, 5 minutes, locked to thread] {role=worker}:\n" +
			"main.deep(...)\n\t/src/main.go:10 +0x1d\n" +
			"...2 frames elided...\n" +
			"main.outer(...)\n\t/src/main.go:20 +0x2e fp=0xc00006af80 sp=0xc00006af70 pc=0x1234\n" +
			"created by main.start in goroutine 1\n\t/src/main.go:30 +0x4f\n" +
			"[originating from goroutine 1]:\n" +
			"main.main(...)\n\t/src/main.go:40 +0x5f\n" +
			"...additional frames elided...\n" +
			"created by main.init in goroutine 2\n\t/src/main.go:50 +0x6f\n" +
			"\n" +
			"goroutine 8 [running]:\n" +
			"main.other(...)\n\t/src/other.go:5 +0x1\n"

		goroutines, err := internal.ParseGoroutines([]byte(dump))
		Ω(err).ShouldNot(HaveOccurred())
		Ω(goroutines).Should(HaveLen(2))
		Ω(goroutines[0].ID).Should(Equal(uint64(7)))
		Ω(goroutines[0].State).Should(Equal("chan receive, 5 minutes, locked to thread"))
		Ω(goroutines[0].Stack).Should(HaveLen(3))
		Ω(goroutines[0].Stack[0].Function).Should(Equal("main.deep(...)"))
		Ω(goroutines[0].Stack[1].Function).Should(Equal("main.outer(...)"))
		Ω(goroutines[0].Stack[1].Line).Should(Equal(20))
		Ω(goroutines[0].Stack[2].Function).Should(Equal("main.start in goroutine 1"))
		Ω(goroutines[1].ID).Should(Equal(uint64(8)))
		Ω(goroutines[1].State).Should(Equal("running"))
		Ω(goroutines[1].Stack).Should(HaveLen(1))
	})
})

var _ = Describe("ProgressReport", func() {
	Describe("The goroutine stack", func() {
		It("is better tested in the internal integration tests because this test package lives in internal which is a key part of the logic for how the goroutine stack is analyzed...", func() {
			//empty
		})

	})

	Context("when includeAll is false", func() {
		It("does not include any other goroutines", func() {
			pr, err := internal.NewProgressReport(false, types.SpecReport{}, Node{}, time.Now(), types.SpecEvent{}, "", types.TimelineLocation{}, []string{}, []string{}, false, nil)
			Ω(err).ShouldNot(HaveOccurred())

			Ω(pr.OtherGoroutines()).Should(HaveLen(0))
		})
	})

	Context("when includeAll is true", func() {
		It("includes all other goroutines", func() {
			pr, err := internal.NewProgressReport(false, types.SpecReport{}, Node{}, time.Now(), types.SpecEvent{}, "", types.TimelineLocation{}, []string{}, []string{}, true, nil)
			Ω(err).ShouldNot(HaveOccurred())

			Ω(pr.OtherGoroutines()).ShouldNot(HaveLen(0))
		})
	})
})
