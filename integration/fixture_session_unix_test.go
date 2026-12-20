//go:build !windows

package integration_test

import (
	"os/exec"
	"syscall"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// startFixture runs cmd in a process group of its own, so the cleanup that ends the spec can kill the CLI along with every process it started
func startFixture(cmd *exec.Cmd) *gexec.Session {
	GinkgoHelper()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	session, err := gexec.Start(cmd, GinkgoWriter, GinkgoWriter)
	Ω(err).ShouldNot(HaveOccurred())
	pgid := cmd.Process.Pid
	DeferCleanup(func() { syscall.Kill(-pgid, syscall.SIGKILL) })
	return session
}
