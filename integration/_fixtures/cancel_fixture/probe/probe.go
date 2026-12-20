// Package probe is the whole of the cancel suites, which the cancellation specs interrupt.  A probe records what it does as lines in the file
// $CANCEL_LOG, each naming the suite and the parallel process.  Without $CANCEL_LOG it records nothing.
// It does what its CANCEL_<NAME>_* variables tell it to:
//
//	WAIT=1     run two specs that each wait to be interrupted, for at most 20 seconds, or for as long as WAIT says, as in WAIT=2s
//	CLEANUP=d  have each waiting spec's cleanup take d, rather than 300ms
//	FAIL=1     fail each spec
//	LINGER=1   once the suite has run, ignore SIGINT and SIGTERM and stay running, beside a child that holds its stderr
//	HOLD=1     leave behind a child that holds its stderr
//	STALL=f    once the file f exists, ignore SIGINT and SIGTERM and stay running instead of running the suite; until then, create it and run
package probe

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func setting(name, key string) string {
	return os.Getenv("CANCEL_" + strings.ToUpper(name) + "_" + key)
}

// Define is the body of the suite's one container
func Define(name string) func() {
	AfterSuite(func() {
		record("after-suite %s", name)
	})
	return func() { specs(name) }
}

func specs(name string) {
	for i := range 2 {
		It(fmt.Sprintf("spec %d", i), func(ctx SpecContext) {
			if setting(name, "FAIL") != "" {
				Fail("told to fail")
			}
			wait := setting(name, "WAIT")
			if wait == "" {
				return
			}
			limit, err := time.ParseDuration(wait)
			if err != nil {
				limit = 20 * time.Second
			}
			cleanup, err := time.ParseDuration(setting(name, "CLEANUP"))
			if err != nil {
				cleanup = 300 * time.Millisecond
			}
			DeferCleanup(func() {
				// a second interrupt arriving now would skip what follows
				time.Sleep(cleanup)
				record("cleanup %s", name)
			})
			if setting(name, "HOLD") != "" {
				record("holding %s %d", name, holdStderr())
			}
			record("pid %s %d", name, os.Getpid())
			record("start %s", name)
			select {
			case <-ctx.Done():
				record("interrupted %s", name)
			case <-time.After(limit):
				record("not interrupted %s", name)
			}
		})
	}
}

// Run runs the suite
func Run(t *testing.T, name string) {
	if stall := setting(name, "STALL"); stall != "" {
		if _, err := os.Stat(stall); err == nil {
			signal.Ignore(syscall.SIGINT, syscall.SIGTERM)
			record("stalling %s", name)
			time.Sleep(time.Hour)
		}
		if err := os.WriteFile(stall, nil, 0o666); err != nil {
			panic(err)
		}
	}
	RegisterFailHandler(Fail)
	RunSpecs(t, strings.ToUpper(name)+" Suite")

	if setting(name, "LINGER") != "" {
		signal.Ignore(syscall.SIGINT, syscall.SIGTERM)
		record("lingering %s %d %d", name, os.Getpid(), holdStderr())
		time.Sleep(time.Hour)
	}
}

// holdStderr starts a child that holds this process's stderr open for an hour, and returns its pid
func holdStderr() int {
	holder := exec.Command("sleep", "3600")
	holder.Stderr = os.Stderr
	if err := holder.Start(); err != nil {
		panic(err)
	}
	return holder.Process.Pid
}

func record(format string, args ...any) {
	path := os.Getenv("CANCEL_LOG")
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o666)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	if _, err := fmt.Fprintf(f, format+" %d\n", append(args, GinkgoParallelProcess())...); err != nil {
		panic(err)
	}
}
