package abandoned_late_cleanup_test

import (
	"os"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestAbandonedLateCleanup(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "AbandonedLateCleanup Suite")
}

var release, lateCleanupRan = make(chan struct{}), make(chan struct{})

var _ = Describe("a spec that ignores its context", func() {
	AfterEach(func() {
		close(release)
		select {
		case <-lateCleanupRan:
		case <-time.After(10 * time.Second):
		}
	})

	It("calls DeferCleanup after Ginkgo has moved on", GracePeriod(500*time.Millisecond), func(ctx SpecContext) {
		Ω(os.WriteFile("blocking", []byte("blocking"), 0666)).Should(Succeed())
		<-release
		DeferCleanup(os.WriteFile, "late-cleanup-ran", []byte("ran"), os.FileMode(0666))
		close(lateCleanupRan)
	})
})
