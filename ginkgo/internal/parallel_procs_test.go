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

	startScript := func(contents string) *internal.ParallelProc {
		dir := GinkgoT().TempDir()
		path := filepath.Join(dir, "suite.test")
		Ω(os.WriteFile(path, []byte("#!/bin/sh\n"+contents+"\n"), 0o755)).Should(Succeed())
		return internal.StartParallelProc(internal.TestSuite{Path: dir, PathToCompiledTest: path}, 2, nil, server)
	}

	It("records its exit and output once it has exited", func() {
		proc := startScript("echo hello; exit 3")
		Eventually(proc.Exited(), 10*time.Second).Should(BeClosed())
		Ω(proc.ExitResult()).Should(Equal("exit status 3"))
		Ω(proc.Output()).Should(Equal("hello\n"))
		Ω(proc.Passed()).Should(BeFalse())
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

	It("does not wait forever on a child that inherited its stdout", func() {
		proc := startScript("sleep 15 &\nexit 3")
		Eventually(proc.Exited(), 10*time.Second).Should(BeClosed())
		Ω(proc.ExitResult()).Should(Equal("exit status 3"))
	})
})
