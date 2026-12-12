package parallel_proc_vanishes_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestParallelProcVanishes(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Parallel Proc Vanishes Suite")
}

func recordDir() string { return os.Getenv("PROC_VANISHES_RECORD_DIR") }

// rendezvous holds this spec until another process is in a spec that is waiting on the same name, which also guarantees the two specs ran on different processes
func rendezvous(name string) {
	GinkgoHelper()
	Expect(os.WriteFile(filepath.Join(recordDir(), fmt.Sprintf("%s-proc-%d", name, GinkgoParallelProcess())), nil, 0666)).To(Succeed())
	Eventually(func() int {
		entries, _ := filepath.Glob(filepath.Join(recordDir(), name+"-proc-*"))
		return len(entries)
	}).WithTimeout(30 * time.Second).WithPolling(10 * time.Millisecond).Should(Equal(2))
}

func vanishIfChosen() {
	chosen, _ := strconv.Atoi(os.Getenv("PROC_VANISHES_PROC"))
	if GinkgoParallelProcess() == chosen {
		fmt.Printf("about to vanish: proc %d\n", chosen)
		go func() { panic(fmt.Sprintf("boom-from-proc-%d", chosen)) }()
		time.Sleep(time.Minute)
	}
}

// failIfChosen fails the spec on the chosen process, when asked to
func failIfChosen() {
	GinkgoHelper()
	chosen, _ := strconv.Atoi(os.Getenv("PROC_VANISHES_PROC"))
	if os.Getenv("PROC_VANISHES_FAIL_FIRST") != "" && GinkgoParallelProcess() == chosen {
		Expect(GinkgoParallelProcess()).To(Equal(0), "failed before the process vanished")
	}
}

var _ = Describe("Clusters", func() {
	It("meets another process (1)", func() { rendezvous("first") })
	It("meets another process (2)", func() { rendezvous("first") })
	It("fails before the process vanishes (1)", func() { rendezvous("failing"); failIfChosen() })
	It("fails before the process vanishes (2)", func() { rendezvous("failing"); failIfChosen() })
	It("vanishes on the chosen process (1)", func() { rendezvous("second"); vanishIfChosen() })
	It("vanishes on the chosen process (2)", func() { rendezvous("second"); vanishIfChosen() })
	It("passes at the end (1)", func() {})
	It("passes at the end (2)", func() {})
})

var _ = ReportAfterSuite("record what the report says", func(report Report) {
	record, err := json.Marshal(map[string]any{
		"SuiteSucceeded":             report.SuiteSucceeded,
		"SpecialSuiteFailureReasons": report.SpecialSuiteFailureReasons,
		"NumSpecReports":             len(report.SpecReports),
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(os.WriteFile(filepath.Join(recordDir(), "report-after-suite.json"), record, 0666)).To(Succeed())
})
