//go:build !windows

package internal_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/ginkgo/v2/ginkgo/internal"
	"github.com/onsi/ginkgo/v2/internal/interrupt_handler"
	. "github.com/onsi/gomega"
)

var _ = Describe("The processes the CLI starts", func() {
	BeforeEach(func() {
		ResetChildren()
		DeferCleanup(ResetChildren)
	})

	It("kills at once a process that starts after the kill deadline of a third interrupt has passed", func() {
		KillChildrenAfterBailOut()
		cmd := exec.Command("sleep", "30")
		Ω(StartChild(cmd)).Should(Succeed())
		t := time.Now()
		var exitErr *exec.ExitError
		Ω(errors.As(WaitForChild(cmd), &exitErr)).Should(BeTrue())
		Ω(exitErr.Sys().(syscall.WaitStatus).Signal()).Should(Equal(syscall.SIGKILL))
		Ω(time.Since(t)).Should(BeNumerically("<", 5*time.Second))
	})

	It("stops waiting a little after the kill deadline for output that a process's leftover child holds open, even once the process has exited", func() {
		pidFile := filepath.Join(GinkgoT().TempDir(), "pid")
		cmd := exec.Command("sh", "-c", "sleep 30 & echo $! > "+pidFile)
		output := &bytes.Buffer{}
		cmd.Stdout, cmd.Stderr = output, output
		Ω(StartChild(cmd)).Should(Succeed())
		Eventually(func() string { content, _ := os.ReadFile(pidFile); return string(content) }).Should(HaveSuffix("\n"))
		content, _ := os.ReadFile(pidFile)
		pid, err := strconv.Atoi(strings.TrimSpace(string(content)))
		Ω(err).ShouldNot(HaveOccurred())
		DeferCleanup(syscall.Kill, pid, syscall.SIGKILL)
		KillChildrenAfterBailOut()
		t := time.Now()
		WaitForChild(cmd)
		Ω(time.Since(t)).Should(BeNumerically("<", 10*time.Second))
	})
})

var _ = Describe("The lifeline's environment variables", func() {
	BeforeEach(func() {
		ResetChildren()
		DeferCleanup(ResetChildren)
	})

	It("forgets only the lifeline's own variables of those the CLI inherited", func() {
		GinkgoT().Setenv("GINKGO_LIFELINE_FD", "7")
		GinkgoT().Setenv("GINKGO_LIFELINE_ID", "1:2")
		GinkgoT().Setenv("GINKGO_LIFELINE_MODE", "kept")
		ForgetInheritedLifeline()
		_, found := os.LookupEnv("GINKGO_LIFELINE_FD")
		Ω(found).Should(BeFalse())
		_, found = os.LookupEnv("GINKGO_LIFELINE_ID")
		Ω(found).Should(BeFalse())
		Ω(os.Getenv("GINKGO_LIFELINE_MODE")).Should(Equal("kept"))
	})

	It("replaces only the lifeline's own variables in the environment of a suite's process", func() {
		cmd := exec.Command("env")
		cmd.Env = append(os.Environ(), "GINKGO_LIFELINE_FD=7", "GINKGO_LIFELINE_ID=1:2", "GINKGO_LIFELINE_MODE=kept")
		output := &bytes.Buffer{}
		cmd.Stdout = output
		Ω(StartChildWithLifeline(cmd)).Should(Succeed())
		Ω(WaitForChild(cmd)).Should(Succeed())
		lines := strings.Split(output.String(), "\n")
		Ω(lines).Should(ContainElement("GINKGO_LIFELINE_FD=3"))
		Ω(lines).ShouldNot(ContainElement("GINKGO_LIFELINE_FD=7"))
		Ω(lines).ShouldNot(ContainElement("GINKGO_LIFELINE_ID=1:2"))
		Ω(lines).Should(ContainElement("GINKGO_LIFELINE_MODE=kept"))
	})

	DescribeTable("says in the lifeline's ID whether only the CLI reads the process's stdout and stderr",
		func(stdout, stderr func(*bytes.Buffer) io.Writer, pipes bool) {
			cmd := exec.Command("sh", "-c", `echo "id=$GINKGO_LIFELINE_ID" > "$0"`, filepath.Join(GinkgoT().TempDir(), "env"))
			output := &bytes.Buffer{}
			cmd.Stdout, cmd.Stderr = stdout(output), stderr(output)
			Ω(StartChildWithLifeline(cmd)).Should(Succeed())
			Ω(WaitForChild(cmd)).Should(Succeed())
			env, err := os.ReadFile(cmd.Args[3])
			Ω(err).ShouldNot(HaveOccurred())
			Ω(strings.HasSuffix(strings.TrimSpace(string(env)), interrupt_handler.LIFELINE_PIPES)).Should(Equal(pipes))
		},
		Entry("when both go to writers that aren't files", func(b *bytes.Buffer) io.Writer { return b }, func(b *bytes.Buffer) io.Writer { return io.MultiWriter(b) }, true),
		Entry("when stdout is the CLI's own", func(*bytes.Buffer) io.Writer { return os.Stdout }, func(b *bytes.Buffer) io.Writer { return b }, false),
		Entry("when stderr is the CLI's own", func(b *bytes.Buffer) io.Writer { return b }, func(*bytes.Buffer) io.Writer { return os.Stderr }, false),
		Entry("when stderr is discarded", func(b *bytes.Buffer) io.Writer { return b }, func(*bytes.Buffer) io.Writer { return nil }, false),
	)
})

var _ = Describe("Ending an interrupted run", func() {
	BeforeEach(func() {
		ResetExitSignal()
		DeferCleanup(ResetExitSignal)
	})

	It("ends by the first signal the run received, however the run ends", func() {
		handler := interrupt_handler.NewInterruptHandler(nil, syscall.SIGUSR2)
		DeferCleanup(handler.Stop)
		EndBySignalOnceInterrupted(handler)
		Ω(ExitSignalFor(0)).Should(BeEquivalentTo(0))
		sig, code := ExitSignalFor(197)
		Ω(sig).Should(BeZero())
		Ω(code).Should(Equal(197))

		Ω(syscall.Kill(syscall.Getpid(), syscall.SIGUSR2)).Should(Succeed())
		Eventually(handler.FirstSignal).Should(Equal(syscall.SIGUSR2))
		for _, code := range []int{0, 1, 197} {
			sig, exitCode := ExitSignalFor(code)
			Ω(sig).Should(Equal(syscall.SIGUSR2))
			Ω(exitCode).Should(Equal(128 + int(syscall.SIGUSR2)))
		}
	})
})

var _ = DescribeTable("Marking a suite an interrupt kept from running",
	func(suite TestSuite, expected TestSuiteState) {
		MarkUnrunSuiteInterrupted(&suite)
		Ω(suite.State).Should(Equal(expected))
	},
	Entry("an uncompiled suite", TestSuite{State: TestSuiteStateUncompiled}, TestSuiteStateSkippedDueToInterrupt),
	Entry("a compiled suite", TestSuite{State: TestSuiteStateCompiled}, TestSuiteStateSkippedDueToInterrupt),
	Entry("a suite whose compile the interrupt kept from starting, or killed", TestSuite{State: TestSuiteStateFailedToCompile, CompileInterrupted: true}, TestSuiteStateSkippedDueToInterrupt),
	Entry("a suite whose compile failed of itself", TestSuite{State: TestSuiteStateFailedToCompile}, TestSuiteStateFailedToCompile),
	Entry("a suite with no test files", TestSuite{State: TestSuiteStateSkippedDueToEmptyCompilation}, TestSuiteStateSkippedDueToEmptyCompilation),
	Entry("a suite that passed on an earlier attempt", TestSuite{State: TestSuiteStatePassed}, TestSuiteStateSkippedDueToInterrupt),
)
