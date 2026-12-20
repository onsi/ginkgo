//go:build !windows

package lifeline_leak_test

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// TestMain fails the suite if the lifeline the CLI handed it on fd 3 is visible to what this process starts before the suite runs, or if the lifeline
// or a goroutine of Ginkgo's interrupt handling outlives m.Run
func TestMain(m *testing.M) {
	var lifeline syscall.Stat_t
	if err := syscall.Fstat(3, &lifeline); err != nil {
		fmt.Println("the CLI handed this process no lifeline on fd 3")
		os.Exit(1)
	}
	code := 0
	for _, name := range []string{"GINKGO_LIFELINE_FD", "GINKGO_LIFELINE_ID"} {
		if _, found := os.LookupEnv(name); found {
			fmt.Printf("%s is still set before the suite runs\n", name)
			code = 1
		}
	}
	if flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, 3, syscall.F_GETFD, 0); errno != 0 || flags&syscall.FD_CLOEXEC == 0 {
		fmt.Println("fd 3 is not close-on-exec before the suite runs")
		code = 1
	}
	if m.Run() != 0 {
		code = 1
	}
	var now syscall.Stat_t
	if syscall.Fstat(3, &now) == nil && now.Dev == lifeline.Dev && now.Ino == lifeline.Ino {
		fmt.Println("fd 3 outlived the suite")
		code = 1
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		buf := make([]byte, 1<<20)
		stack := string(buf[:runtime.Stack(buf, true)])
		if !strings.Contains(stack, "interrupt_handler.") {
			break
		}
		if time.Now().After(deadline) {
			fmt.Printf("a goroutine of Ginkgo's interrupt handling outlived the suite:\n%s", stack)
			code = 1
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	os.Exit(code)
}

func TestLifelineLeak(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Lifeline Leak Suite")
}

var _ = It("passes", func() {
	Ω(true).Should(BeTrue())
})
