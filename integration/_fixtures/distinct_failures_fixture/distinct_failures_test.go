package distinct_failures_fixture

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
)

func TestDistinctFailures(t *testing.T) {
	RunSpecs(t, "Distinct Failures Suite")
}

var _ = It("passes", func() {})

func TestPlainGoFailureOnLowProcesses(t *testing.T) {
	if proc := GinkgoParallelProcess(); proc <= 2 {
		t.Fatalf("plain test failure unique to process %d", proc)
	}
}
