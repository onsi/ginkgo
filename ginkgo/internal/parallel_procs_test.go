package internal_test

import (
	"os"
	"path/filepath"
	"runtime"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/onsi/ginkgo/v2/ginkgo/internal"
	"github.com/onsi/ginkgo/v2/internal/parallel_support"
	"github.com/onsi/ginkgo/v2/reporters"
	"github.com/onsi/ginkgo/v2/types"
)

var _ = Describe("a supervised parallel process", func() {
	var server parallel_support.Server

	BeforeEach(func() {
		if runtime.GOOS == "windows" {
			Skip("uses a shell script")
		}
		var err error
		server, err = parallel_support.NewServer(2, reporters.NoopReporter{})
		Ω(err).ShouldNot(HaveOccurred())
		server.Start()
		DeferCleanup(server.Close)
	})

	startScriptWithOutputCaptureLimit := func(contents string, outputCaptureLimit int) *internal.ParallelProc {
		dir := GinkgoT().TempDir()
		path := filepath.Join(dir, "suite.test")
		Ω(os.WriteFile(path, []byte("#!/bin/sh\n"+contents+"\n"), 0o755)).Should(Succeed())
		return internal.StartParallelProc(internal.TestSuite{Path: dir, PathToCompiledTest: path}, nil, 2, nil, server, outputCaptureLimit)
	}

	startScript := func(contents string) *internal.ParallelProc {
		return startScriptWithOutputCaptureLimit(contents, 10*1024*1024)
	}

	It("records its exit and output once it has exited", func() {
		proc := startScript("echo hello; exit 3")
		Eventually(proc.Exited(), 10*time.Second).Should(BeClosed())
		Ω(proc.ExitResult()).Should(Equal("exit status 3"))
		Ω(proc.Output()).Should(Equal("hello\n"))
		Ω(proc.Passed()).Should(BeFalse())
	})

	It("keeps the start and the end of output past its limit, and says how much it dropped", func() {
		proc := startScriptWithOutputCaptureLimit("echo first; i=0; while [ $i -lt 1000 ]; do echo 123456789; i=$((i+1)); done; echo last", 64)
		Eventually(proc.Exited(), 10*time.Second).Should(BeClosed())
		// 6 bytes of "first\n", 1000 lines of 10 bytes and 5 bytes of "last\n", of which 64 are kept
		Ω(proc.Output()).Should(Equal("first\n123456789\n123456789\n123456" +
			"\n…[9947 bytes truncated, see --output-capture-limit]…\n" +
			"456789\n123456789\n123456789\nlast\n"))
	})

	It("tells the server it exited before it publishes the exit", func() {
		proc := startScript("exit 0")
		Eventually(proc.Exited(), 10*time.Second).Should(BeClosed())
		Ω(proc.Passed()).Should(BeTrue())
		client := parallel_support.NewClient(server.Address())
		Eventually(client.Connect).Should(BeTrue())
		DeferCleanup(client.Close)
		Ω(client.BlockUntilNonprimaryProcsHaveFinished()).Should(Succeed())
	})

	It("tells the server how it exited and what it printed, so the server can report a spec it was running", func() {
		dying := parallel_support.NewClient(server.Address())
		Eventually(dying.Connect).Should(BeTrue())
		Ω(dying.PostSuiteWillBegin(types.Report{SuiteConfig: types.SuiteConfig{ParallelProcess: 2}}, nil)).Should(Succeed())
		dying.PostSpecWillRun(parallel_support.SpecWillRun{Proc: 2, Seq: 1, LeafNodeType: types.NodeTypeIt, LeafNodeText: "creates a cluster"})
		Ω(dying.Close()).Should(Succeed())

		proc := startScript("echo 'panic: boom'; exit 3")
		Eventually(proc.Exited(), 10*time.Second).Should(BeClosed())

		client := parallel_support.NewClient(server.Address())
		Eventually(client.Connect).Should(BeTrue())
		DeferCleanup(client.Close)
		report, err := client.BlockUntilAggregatedNonprimaryProcsReport()
		Ω(err).ShouldNot(HaveOccurred())
		Ω(report.SpecialSuiteFailureReasons).Should(ConsistOf(HavePrefix("Parallel process 2 exited before reporting its results (exit status 3), while running [It] creates a cluster")))
		Ω(report.SpecReports).Should(HaveLen(1))
		Ω(report.SpecReports[0].CapturedStdOutErr).Should(Equal("panic: boom"))
	})

	It("does not wait forever on a child that inherited its stdout", func() {
		proc := startScript("sleep 15 &\nexit 3")
		Eventually(proc.Exited(), 10*time.Second).Should(BeClosed())
		Ω(proc.ExitResult()).Should(Equal("exit status 3"))
	})
})
