//go:build !windows

package cli_death_cleanup_test

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestMain(m *testing.M) {
	code := m.Run()
	record("exited")
	os.Exit(code)
}

func TestCLIDeathCleanup(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "CLI Death Cleanup Suite")
}

var _ = SynchronizedBeforeSuite(func() []byte {
	child := exec.Command("sleep", "3600")
	child.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	Ω(child.Start()).Should(Succeed())
	pid := child.Process.Pid
	record("child %d", pid)
	DeferCleanup(func() {
		fmt.Println("killing the child")
		syscall.Kill(-pid, syscall.SIGKILL)
		child.Wait()
		record("killed child")
	})
	return nil
}, func() {
	DeferCleanup(func() {
		fmt.Println("cleaning up")
		record("cleanup")
	})
})

var _ = SynchronizedAfterSuite(func() {
	record("after-suite all procs")
}, func() {
	record("after-suite proc 1")
})

var _ = Describe("specs", func() {
	for i := range 6 {
		It(fmt.Sprintf("waits %d", i), func(ctx SpecContext) {
			record("start")
			GinkgoWriter.Println("waiting")
			select {
			case <-ctx.Done():
				record("interrupted")
			case <-time.After(20 * time.Second):
			}
		})
	}
})

func record(format string, args ...any) {
	f, err := os.OpenFile(os.Getenv("CLI_DEATH_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o666)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	fmt.Fprintf(f, format+" %d\n", append(args, GinkgoParallelProcess())...)
}
