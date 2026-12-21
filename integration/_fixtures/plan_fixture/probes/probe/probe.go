// Package probe is the whole of the probe suites, which the plan specs use to watch how a plan schedules suites.
// A probe records when it starts and ends in the file $PROBE_LOG, and says so on stdout.  Without $PROBE_LOG it does neither.
// It does what its PROBE_<NAME>_* variables tell it to:
//
//	AWAIT=line    wait until $PROBE_LOG holds line, such as "start two"
//	HOLD=path     wait until the file at path exists
//	TREEHOLD=path wait until the file at path exists, while the suite is still being set up, before it runs any spec or suite-level node
//	FAIL=1        fail
//	TIMEOUT=1     print the suite's timeout
//	STDOUT=1      print whether its stdout is a regular file
//	PARTIAL=1     leave a line unfinished until it is done waiting
//	LINES=n       once done waiting, print n numbered lines, 50ms apart
package probe

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func Define(name string) bool {
	setting := func(key string) string {
		return os.Getenv("PROBE_" + strings.ToUpper(name) + "_" + key)
	}

	if path := setting("TREEHOLD"); path != "" {
		say("%s: building\n", name)
		for deadline := time.Now().Add(2 * time.Minute); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if _, err := os.Stat(path); err == nil {
				break
			}
		}
	}

	SynchronizedBeforeSuite(func() {
		record("start " + name)
		say("%s: started\n", name)
		if setting("TIMEOUT") != "" {
			suiteConfig, _ := GinkgoConfiguration()
			fmt.Printf("%s: timeout %s\n", name, suiteConfig.Timeout)
		}
	}, func() {})

	It("probes", func(ctx SpecContext) {
		if setting("PARTIAL") != "" {
			say("%s: working ", name)
		}
		if line := setting("AWAIT"); line != "" {
			await(ctx, "the line "+line, func() bool { return slices.Contains(lines(), line) })
		}
		if path := setting("HOLD"); path != "" {
			await(ctx, path, func() bool {
				_, err := os.Stat(path)
				return err == nil
			})
		}
		lineCount, _ := strconv.Atoi(setting("LINES"))
		for i := 1; i <= lineCount; i++ {
			say("%s: line %d\n", name, i)
			time.Sleep(50 * time.Millisecond)
		}
		if setting("STDOUT") != "" {
			info, err := os.Stdout.Stat()
			Expect(err).NotTo(HaveOccurred())
			say("%s: stdout is a file: %t\n", name, info.Mode().IsRegular())
		}
		if setting("FAIL") != "" {
			Fail(name + " was told to fail")
		}
		say("%s: finished\n", name)
	})

	SynchronizedAfterSuite(func() {}, func() {
		record("end " + name)
	})
	return true
}

func await(ctx SpecContext, what string, done func() bool) {
	deadline := time.After(2 * time.Minute)
	for !done() {
		select {
		case <-ctx.Done():
			Fail("interrupted while waiting for " + what)
		case <-deadline:
			Fail("gave up waiting for " + what)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func say(format string, args ...any) {
	if os.Getenv("PROBE_LOG") != "" {
		fmt.Printf(format, args...)
	}
}

func record(line string) {
	path := os.Getenv("PROBE_LOG")
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o666)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	if _, err := f.WriteString(line + "\n"); err != nil {
		panic(err)
	}
}

func lines() []string {
	content, _ := os.ReadFile(os.Getenv("PROBE_LOG"))
	return strings.Split(strings.TrimSpace(string(content)), "\n")
}
